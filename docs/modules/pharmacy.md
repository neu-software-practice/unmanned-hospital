# 业务模块 2：无人药房写侧、防超卖扣库存、退药回库与核销（`service/pharmacy` 写侧）

> **一句话职责**：管好药房 MySQL 药品库存底表与 `dispense_orders` 发药单底表，负责管理端补货/上下架、缴费后**单事务防超卖原子扣库存发取药码（`READY`）**、**原生持有待取药队列（`ListPickupQueue`）与自助发药机/药房工作台刷码核销（`RedeemPickup` / `ConfirmPickup` -> `PICKED_UP`）**，以及**未取药订单手动退单时的原子库存回加（`CANCELLED`）**。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.2 pharmacy.thrift`、`§5~§7`）

---

## 1. 职责边界（你管什么 vs 架构组管什么）

`pharmacy` 服务内部采用**读写物理分治**，你完全不需要手写任何 Redis 代码；管理端库存分页是为后台展示新增的**独立 MySQL 读入口**，不属于公共 Redis 读链路：

| 模块子域 | 归属方 | 具体内容 |
|---|---|---|
| **写路径 + 发药核销与队列 + 业务表 + 药品 Seed** | **你（业务模块 2）** | `service/pharmacy/{dal/,biz/}`（`DispenseDrugs`、`CancelDispense`、`ConfirmPickup`、`RedeemPickup`、`ListPickupQueue`、`UpdateDrugStock`、`CreateDrug`、`UpdateDrug`）、`migrations/pharmacy/000002_pharmacy.{up,down}.sql`、`migrations/pharmacy/000003_pickup_queue.{up,down}.sql`、`cmd/seed-drugs/` |
| **读路径 + Redis 缓存 + Handler 组装** | **架构组（队长）** | `QueryDrugSpecs`、`TriggerWarmup`、`service/pharmacy/cache/`（Lua/熔断/预热）、`service/pharmacy/handler/`、`migrations/pharmacy/000001_outbox.{up,down}.sql` |

- **外部服务依赖**：**0 个**（仅操作 `hospital_pharmacy` 库并调用架构组注入的 `contract.DrugCacheSyncer` 钩子）。

---

## 2. 冻结导出签名（供架构组 `handler/` 无缝组装）

请在 `service/pharmacy/biz` 包中严格导出以下构造函数与 6 个写方法：

```go
package biz

type DrugWriter struct { /* ... */ }

func NewDrugWriter(db *sqlx.DB, syncer contract.DrugCacheSyncer) *DrugWriter

func (w *DrugWriter) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error)
func (w *DrugWriter) CancelDispense(ctx context.Context, req *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error)
func (w *DrugWriter) ConfirmPickup(ctx context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error)
func (w *DrugWriter) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error)
func (w *DrugWriter) CreateDrug(ctx context.Context, req *pharmacy.CreateDrugReq) (*pharmacy.CreateDrugResp, error)
func (w *DrugWriter) UpdateDrug(ctx context.Context, req *pharmacy.UpdateDrugReq) (*pharmacy.UpdateDrugResp, error)
```

---

## 3. 发药单状态机与写接口实现规范

```mermaid
stateDiagram-v2
    [*] --> READY: DispenseDrugs (原子扣库存 + 生成取药码 PICK-xxxxxx)
    READY --> PICKED_UP: ConfirmPickup / RedeemPickup (自助发药机或药房工作台刷码核销, 终态不可再退)
    READY --> CANCELLED: CancelDispense (前端未取药手动退单, 原子回加库存 + Lua 刷 Redis, 终态)
```

### 3.1 `DispenseDrugs`（结算后幂等扣库存 + 出取药码）
1. 校验 `order_no`、`prescription_id`、`items` 非空，每项 `boxes >= 1` 且**无重复 `drug_id`**（违者返 `40001`）。
2. 开启 MySQL 事务（**严格 3 步顺序**）：
   - **第 1 步（先抢唯一键锁防重试误判 `40902`）**：先 `INSERT INTO dispense_orders (order_no, prescription_id, items_json, item_details_json, pickup_code, status='READY', source, paid_at_ms, ...)`（取药码用 `idgen.NewPickupCode()`；`source` 省略默认 `ONLINE`，`paid_at_ms` 省略或 `<=0` 按发药时间写入；`item_details` 省略时在同一发药事务内按 `drugs` 表回填药名与规格快照）。若捕获 MySQL `1062`（`order_no` 冲突），回滚并在事务外查出该单：若原单为 `READY`/`PICKED_UP` 直接幂等返回原 `pickup_code`（`code=0`）；
   - **第 2 步（按 `drug_id ASC` 升序扣库存防死锁）**：将 `items` 按 `DrugId` 从小到大排序，逐项执行 `UPDATE drugs SET stock = stock - ?, data_version = data_version + 1 WHERE drug_id = ? AND stock >= ? AND status = 1`。任一项 `RowsAffected == 0` 立即查原因并整事务回滚：不存在或 `status == 0` 返 `40001`，`stock < boxes` 返 **`40902`**；
   - **第 3 步（同事务写缓存 Outbox）**：在同事务内查出所有变更药品的**完整 7 字段**构造 `[]contract.DrugSnapshot`，逐药调 `syncer.RecordOutboxInTx(ctx, tx, snap)`。
3. `tx.Commit()` 成功后逐药调 `syncer.SyncAfterCommit(ctx, snap)`，返回 `pickup_code`。

### 3.2 `CancelDispense`（前端未取药手动退单 · 回加库存并同步 Redis）
1. 校验 `order_no` 非空（否则返 `40001`）。
2. 开启 MySQL 事务：
   - `SELECT status, items_json FROM dispense_orders WHERE order_no = ? FOR UPDATE`：
     - 不存在 → 回滚返 **`40401`**；
     - `status == "CANCELLED"` → 回滚并直接幂等返回 **`code = 0`**（不重复回加库存！）；
     - `status == "PICKED_UP"` → 回滚返 **`40001`**（“药品已从发药机取出，不可退单”）；
   - 更新状态：`UPDATE dispense_orders SET status = 'CANCELLED' WHERE order_no = ? AND status = 'READY'`；
   - **按 `drug_id ASC` 升序回加库存**（与扣库加锁顺序严格一致，**杜绝并发买药与退药交叉死锁**）：逐项执行 `UPDATE drugs SET stock = stock + ?, data_version = data_version + 1 WHERE drug_id = ?`；
   - 同事务查出变更药品完整 7 字段构造 `[]contract.DrugSnapshot`，逐项调 `syncer.RecordOutboxInTx(ctx, tx, snap)`。
3. `tx.Commit()` 成功后逐项调 `syncer.SyncAfterCommit(ctx, snap)`，返回 `code = 0`。

### 3.3 `ConfirmPickup`（患者端模拟发药机刷码取药核销）
1. 校验 `order_no` 与 `pickup_code` 非空。
2. 开启事务 `SELECT pickup_code, status, items_json FROM dispense_orders WHERE order_no = ? FOR UPDATE`：
   - 不存在返 `40401`；`pickup_code` 不一致返 `40001`；
   - 已是 `PICKED_UP` → 直接幂等返 `code = 0` + `items`；
   - 已是 `CANCELLED` → 返 `40001`（“该取药码已退单作废”）；
   - `status == "READY"` → `UPDATE dispense_orders SET status = 'PICKED_UP' WHERE order_no = ?`，提交事务返回 `code = 0` + `items`（无需改 `drugs` 库存，已于发码时扣减）。

### 3.3.1 `ListPickupQueue`（药房原生待取药队列查询）
- 完全由 `pharmacy` 基于 `dispense_orders` 原生提供，不依赖 `billing` 扫描 `pay_orders`。
- 校验 `limit`（`0` 默认 `20`，最大 `100`）与 `offset >= 0`；走复合索引 `idx_dispense_pickup_queue(status, paid_at_ms, order_no)` 仅查询 `status = 'READY'` 的记录，按 `paid_at_ms ASC, order_no ASC` 稳定分页返回 `PickupQueueEntry{order_no, source, paid_at_ms, items}` 与 `total`，禁止返回 `pickup_code` 及患者标识。

### 3.3.2 `RedeemPickup`（自助发药机预览/确认与药房工作台人工核销）
- 基于 `dispense_orders.pickup_code` 唯一索引直接定位发药单（不回查 `billing`），支持 `confirm=false`（自助端预览）与 `confirm=true`（确认发药核销），可选 `order_no`（药房人工核销必填）：
  - 不存在返 `40401`；已 `CANCELLED` 返 `40001`；提供 `order_no` 且不匹配返 `40401`/`40001`；
  - `confirm == false`：只读返回 `status`（`READY` 或 `PICKED_UP`）、`items`（`PickupItem` 仅含分发所需药品名称/规格/盒数）、`order_no` 与 `newly_picked=false`（网关面向自助端将 `READY` 映射为 `PAID` 且隐藏 `pickup_code`）；
  - `confirm == true`：事务内 `FOR UPDATE` 锁行；若为 `READY` 则原子置为 `PICKED_UP` 并返回 `newly_picked=true`；若已 `PICKED_UP`，携带 `order_no` 的药房人工核销返 `40901` 防重复发放，自助端幂等返 `status="PICKED_UP", newly_picked=false`。核销返回 `order_no` 供网关异步调用 `billing.MarkOrderPickedUp` 收敛总账单状态。

### 3.4 `UpdateDrugStock`（管理端补货 / 上下架）
- 校验 `stock >= 0`、`status` 为 `0` 或 `1`（不允许改 `name`）；事务内更新并 `data_version + 1`（不存在返 `40401`）→ 查完整 7 字段调 `RecordOutboxInTx` → 提交后调 `SyncAfterCommit`。

### 3.5 `ListDrugs`（管理端药品库存分页，直查 DB · v3.7）

- 只注册在运维管理口 `:8090` 的 `GET /admin/drugs?limit=&offset=`，校验 `ADMIN_TOKEN`；不得挂到 `:8080` 的患者/医生读链路，也不得修改 `QueryDrugSpecs` 的纯 Redis、失败即 `50301` 语义。
- `service/pharmacy/biz` 新增独立的 `DrugInventoryReader`（持有本服务 MySQL 连接），`ListDrugs(limit, offset)` 直接查询 `drugs`，按 `drug_id ASC` 稳定分页，返回 `AdminDrugInfo`：`drug_id/name/spec/unit_price_cents/stock/status/data_version/updated_at_ms`。不得读缓存、写 outbox 或调用 Redis。
- `limit` 省略或为 `0` 默认 `20`，超过 `100` 按 `100` 处理；`limit < 0` 或 `offset < 0` 返回 `40001`，无数据返回空数组。数据库异常由 RPC `error` 上报并由网关映射稳定 `50001`，不泄露 SQL 细节。
- 列表严格只读，不增量更新 `data_version`，不修改库存或状态；管理端补货/上下架仍走 `UpdateDrugStock`，每次药品写操作仍必须遵守 `data_version + 1`、同事务 outbox、提交后同步。

### 3.6 `CreateDrug`（管理端新增药品）
- 只注册在运维管理口 `:8090` 的 `POST /admin/drugs`（校验 `ADMIN_TOKEN`）。
- 校验 `drug_id >= 0`（为 `0` 时在事务内按 `COALESCE(MAX(drug_id), 0) + 1` 自动分配）、`name` / `spec` 去首尾空白后非空且 `<= 128` 字符、`unit_price_cents > 0`、`stock >= 0`、`status` 为 `0` 或 `1`（非法返 `40001`）。
- 事务内以 `data_version = 1` 插入 `drugs`（捕获唯一键冲突返 `40901`），读取完整 7 字段调 `RecordOutboxInTx`，`Commit()` 后调 `SyncAfterCommit`，返回 `AdminDrugInfo`。

### 3.7 `UpdateDrug`（管理端编辑药品基础信息与库存）
- 只注册在运维管理口 `:8090` 的 `PUT /admin/drugs/:drug_id`（校验 `ADMIN_TOKEN`，路径 `drug_id > 0`）。
- 支持部分更新 `name`、`spec`、`unit_price_cents`、`stock`、`status`（至少提供一个字段，否则返 `40001`），可选传 `data_version`（`> 0`）做乐观锁校验。
- 事务内 `SELECT ... FOR UPDATE` 锁行（不存在返 `40401`），校验 `ExpectedVersion`（不符返 `40901`），按 `WHERE drug_id = ? AND data_version = ?` 更新并递增 `data_version + 1`（名称唯一键冲突返 `40901`）；同事务写 Outbox，提交后调 `SyncAfterCommit`，返回最新 `AdminDrugInfo`。

### 3.8 药品改名与 Redis `name_idx` 一致性（Lua CAS + Warmup 清理）
- **Lua CAS 原子清理旧索引（`service/pharmacy/cache/sync.go`）**：缓存写入脚本按十进制字符串比较 `data_version` 防乱序旧版本回写覆盖（避免 Lua double 对 `int64` 截断）；确认新版本更大后，先从药品 Hash 读取旧名称 `old = HGET KEYS[1] name`，仅当 `old` 存在、`old != new_name` 且 `HGET hospital:drug:name_idx old == drug_id` 时原子 `HDEL` 旧名称，再 `HSET` 新的 `name_idx` 映射和完整 7 字段 Hash。既消除改名后的幽灵索引，又避免误删已被其他药品复用的同名映射。
- **Warmup 孤儿索引剪枝（`pruneStaleIndex`）**：若改名发生在 Redis 不可用或部分 Key 丢失期间，`Warmup()` 分页回填完 MySQL 全部药品并记录 `seenNames[name] = drug_id` 后，扫描 `hospital:drug:name_idx`：对未命中的条目复核目标药品 Hash 的 `name` 字段（不存在或已变更为其他名称即视为孤儿），批量 `HDEL` 清理后再置 `cache_ready = 1`。

---

## 4. 数据库表与药品 Seed（`hospital_pharmacy` 库）

- **`000002_pharmacy.up.sql` & `000003_pickup_queue.up.sql`**（`000001_outbox.up.sql` 由架构组预置）：
  - `drugs (drug_id BIGINT PK, name VARCHAR(128) UNIQUE, spec VARCHAR(128), unit_price_cents BIGINT, stock INT, status TINYINT DEFAULT 1, data_version BIGINT DEFAULT 1, updated_at TIMESTAMP)`
  - `dispense_orders (id BIGINT AUTO_INCREMENT PK, order_no VARCHAR(64) UNIQUE, prescription_id VARCHAR(64) UNIQUE, items_json JSON, item_details_json JSON NULL, pickup_code VARCHAR(32) UNIQUE, status VARCHAR(32) NOT NULL DEFAULT 'READY', source VARCHAR(16) NOT NULL DEFAULT 'ONLINE', paid_at_ms BIGINT NOT NULL DEFAULT 0, created_at TIMESTAMP, updated_at TIMESTAMP)`
  - 关键索引：`pickup_code` 唯一索引支撑 `RedeemPickup` O(log N) 核销定位；`idx_dispense_pickup_queue (status, paid_at_ms, order_no)` 支撑 `ListPickupQueue` 零 filesort 队列扫描。
- **`cmd/seed-drugs`**：直接从同源 `pkg/drugcatalog` 幂等刷入 30~50 种标准药品。

---

## 5. 自测验收标准（`go test ./service/pharmacy/... -race`）

1. 100 并发抢购最后 5 盒库存：精确 5 单成功、95 单返 `40902`、库存归 `0` 无超卖；同 `order_no` 10 并发重入均返同一 `pickup_code`；
2. 并发交替执行多药 `DispenseDrugs` 与 `CancelDispense` 零死锁，退单后库存与 `data_version` 精确回升且幂等不重复回加；
3. `ConfirmPickup` 核销后再次调 `CancelDispense` 被 `40001` 严格拦截；`CancelDispense` 退单后再次调 `ConfirmPickup` 被 `40001` 拦截。
4. `ListDrugs` 只通过 `:8090` 暴露；能以有限分页直查 `drugs` 的库存/价格/状态/版本/更新时间，拒绝负分页，且不影响 `QueryDrugSpecs` 在 Redis 离线时仍快速返回 `50301`。
5. `CreateDrug` / `UpdateDrug` 严格校验入参、唯一键与乐观锁版本（`40001`/`40401`/`40901`），药品改名后通过 Lua CAS 原子清理旧 `name_idx` 且忽略乱序旧版本，`Warmup()` 能自动剪枝孤儿 `name_idx` 条目。
