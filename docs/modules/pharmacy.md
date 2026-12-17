# 业务模块 2：无人药房写侧、防超卖扣库存与取药码（`service/pharmacy` 写侧）

> **一句话职责**：管好药房 MySQL 药品库存底表，负责管理端补货/上下架，以及患者缴费成功后**在数据库单事务内防超卖原子扣减库存、吐出 6 位线下自动化取药码（如 `PICK-8A9K2M`）**。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.2 pharmacy.thrift`、`§5~§7`）
> **工作量建议**：标准事务 CRUD + 并发锁控制，**工作量中偏轻**（可与业务模块 3 由同一名同学包办“开方后交易发药闭环”，或独立 1 人负责）。

---

## 1. 职责边界（你管什么 vs 架构组管什么）

`pharmacy` 服务内部采用**读写物理分治**，你完全不需要碰任何 Redis 代码：

| 模块子域 | 归属方 | 具体内容 |
|---|---|---|
| **写路径 + 库表 + 药品 Seed** | **你（业务包 2）** | `service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}`、`migrations/pharmacy/000002_pharmacy.{up,down}.sql`、`cmd/seed-drugs/` |
| **读路径 + Redis 缓存 + Handler 组装** | **架构组（队长）** | `QueryDrugSpecs`、`TriggerWarmup`、`service/pharmacy/cache/`（Lua/熔断/预热）、`service/pharmacy/handler/`、`migrations/pharmacy/000001_outbox.{up,down}.sql` |

- **外部服务依赖**：**0 个**（不调用任何其他微服务 RPC，仅操作自己的 MySQL `hospital_pharmacy` 库并调用架构组注入的 `contract.DrugCacheSyncer` 钩子）。

---

## 2. 冻结导出签名（供架构组 `handler/` 无缝组装）

请在 `service/pharmacy/biz` 包中严格导出以下构造函数与方法签名：

```go
package biz

type DrugWriter struct { /* ... */ }

func NewDrugWriter(db *sqlx.DB, syncer contract.DrugCacheSyncer) *DrugWriter

func (w *DrugWriter) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error)
func (w *DrugWriter) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error)
```

---

## 3. 核心写接口实现规范（`idl/pharmacy.thrift`）

### 3.1 `DispenseDrugs`（缴费后幂等扣库存 + 出取药码）

1. **前置参数校验**（非法直接返 `errno.ErrInvalidParam [40001]`，`err = nil`）：
   - `order_no` 非空、`prescription_id` 非空、`len(items) > 0`；
   - 每项 `boxes >= 1`，且 **`items` 中严禁出现重复 `drug_id`**。
2. **单事务 3 步严格顺序（防高并发抢最后一盒超时重试误返 `40902` + 防交叉死锁）**：
   - **第 1 步：先 `INSERT dispense_orders` 抢占 `order_no UNIQUE` 行锁**
     - 生成取药码 `pickupCode := idgen.NewPickupCode()`（若极端随机撞了 `pickup_code UNIQUE` 可重生成一次）；
     - 执行 `INSERT INTO dispense_orders (order_no, prescription_id, items_json, pickup_code, status, ...) VALUES (...)`；
     - **关键幂等逻辑**：若捕获 MySQL `1062 Duplicate entry`（`order_no` 冲突，注意若并发前序事务未提交，此句会自动阻塞等待前序提交后再报 `1062`），立即回滚当前事务，在事务外执行 `SELECT pickup_code FROM dispense_orders WHERE order_no = ?` 原样返回已有 `pickup_code`（`code = 0`）！
   - **第 2 步：按 `drug_id ASC` 升序排列后逐项条件扣减库存**
     - 将 `req.Items` 按 `DrugId` 从小到大排序（**彻底消除多药订单交叉加锁导致的 MySQL 死锁**）；
     - 逐项执行：`UPDATE drugs SET stock = stock - ?, data_version = data_version + 1 WHERE drug_id = ? AND stock >= ? AND status = 1`；
     - 若某项 `RowsAffected == 0`：立即 `SELECT stock, status FROM drugs WHERE drug_id = ?` 区分原因并**回滚整个事务**——若药品不存在或 `status == 0` 返 **`40001`**；若 `stock < item.Boxes` 返 **`40902 (ErrInsufficientStock)`**。
   - **第 3 步：同事务查询完整 7 字段并记录 Outbox**
     - 在同一 `tx` 内查出所有变更药品更新后的完整行（`drug_id, name, spec, unit_price_cents, stock, status, data_version`，**7 个字段必须全部填满，严禁留零值/空串覆盖 Redis**）构造 `[]contract.DrugSnapshot`；
     - 逐项调用 `syncer.RecordOutboxInTx(ctx, tx, snap)`（失败则回滚事务返 `50001`）。
3. **提交后触发快通道同步**：
   - `tx.Commit()` 成功后，遍历刚才的快照列表调用 `syncer.SyncAfterCommit(ctx, snap)`，最后返回 `pickup_code`。

### 3.2 `UpdateDrugStock`（管理端补货 / 上下架）

1. 校验 `req.Stock >= 0` 且 `req.Status` 为 `0` 或 `1`（否则返 `40001`）；**不允许修改 `drugs.name`**。
2. 开启事务：
   - 执行 `UPDATE drugs SET stock = ?, status = ?, data_version = data_version + 1 WHERE drug_id = ?`（若 `RowsAffected == 0` 回滚返 **`40401 (ErrNotFound)`**）；
   - 同事务 `SELECT` 查出完整 7 字段构造 `contract.DrugSnapshot`，调用 `syncer.RecordOutboxInTx(ctx, tx, snap)`。
3. `tx.Commit()` 成功后调用 `syncer.SyncAfterCommit(ctx, snap)`，返回最新 `data_version`。

---

## 4. 数据库表与药品 Seed 规范（`hospital_pharmacy` 库）

### 4.1 迁移 SQL（`migrations/pharmacy/000002_pharmacy.up.sql`）
*(注：`000001_outbox.up.sql` 由架构组在 M0 预置，请勿覆盖)*

- **`drugs`**：`drug_id BIGINT PK`, `name VARCHAR(128) NOT NULL UNIQUE`, `spec VARCHAR(128) NOT NULL`, `unit_price_cents BIGINT NOT NULL`, `stock INT NOT NULL`, `status TINYINT NOT NULL DEFAULT 1`, `data_version BIGINT NOT NULL DEFAULT 1`, `updated_at TIMESTAMP`
- **`dispense_orders`**：`id BIGINT AUTO_INCREMENT PK`, `order_no VARCHAR(64) NOT NULL UNIQUE`, `prescription_id VARCHAR(64) NOT NULL UNIQUE`, `items_json JSON NOT NULL`, `pickup_code VARCHAR(32) NOT NULL UNIQUE`, `status VARCHAR(32) NOT NULL`, `created_at TIMESTAMP`

### 4.2 独立药品初始化工具（`cmd/seed-drugs`）
- 直接 `import` 公共同源包 `pkg/drugcatalog` 中的 30~50 种标准药品，使用 `INSERT INTO drugs ... ON DUPLICATE KEY UPDATE` 幂等刷入 `hospital_pharmacy.drugs`（确保与 `consult` Prompt 中的药名白名单 100% 同源）。

---

## 5. 自测验收标准（`go test ./service/pharmacy/... -race`）

1. **百人抢购防超卖**：库存设 `5`，起 `100` 个并发 Goroutine 不同 `order_no` 同时调用 `DispenseDrugs`（各买 1 盒）——最终 DB `stock == 0`、`data_version` 精确 `+5`、恰好 `5` 个成功拿不同取药码、`95` 个返回 `40902`。
2. **并发重入幂等**：同一 `order_no` 并发起 `10` 个 Goroutine 抢最后 `1` 盒库存——`10` 个调用**全部返回 `code=0` 且拿到完全相同的 `pickup_code`**，绝不误报 `40902`，库存仅扣 `1` 次。
3. **多药交叉无死锁**：并发交替扣减 `[drug 1, drug 2]` 与 `[drug 2, drug 1]` 零死锁报错。
