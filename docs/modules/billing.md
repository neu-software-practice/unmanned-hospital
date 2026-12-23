# 业务模块 3：预存钱包账目、自动扣款、补差价结算与模拟支付（`service/billing` & `cmd/pay-mock`）

> **一句话职责**：维护患者**预存钱包（含 `⚡自动扣款` 开关）与幂等资金流水**；开方时若开关开启且余额够则**自动扣预存当场联动药房出取药码**，否则交前端自由选择**“余额抵扣+补差价 / 直接全额付款 / 先充值”**；同时支撑前端**模拟发药机取药核销**、**手动退预存余额**、**患者本人订单历史分页查询**以及**未取药处方单原路拆分退药退钱**。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.3 billing.thrift`、`§4.3~§4.4`、`§5~§7`、`§8.2~§8.3`）

---

## 1. 职责边界与“高内聚不折腾”原则

- **你的代码领地（仅修改以下目录）**：
  - `service/billing/`、`cmd/billing/`
  - `cmd/pay-mock/`（独立模拟三方支付进程，监听 `:9080`）
  - `cmd/seed-billing/`（初始化测试账号预存余额：`P10001` `¥500.00`、`P10002` `¥10.00`）
  - `migrations/billing/`
- **设计边界**：采用 **“预存账户表 + 单表唯一幂等流水表 + 处方订单表”** 极简高并发三表模型（不做跨库双分片复式记账、不做异步 Webhook 回调、不做 T+1 对账）。

---

## 2. 交付产物 A：模拟三方支付独立进程（`cmd/pay-mock`，监听 `:9080`）

内存 `sync.RWMutex + map` 维护状态即可：
1. `POST /mockpay/charge`：仅对已 `SUCCESS` 的 `order_no` 幂等返回原成功流水；前次 `FAILED` 允许重试扣款。
2. `POST /mockpay/refund`：按 `order_no` 幂等，**恒定高可用立即返回 `REFUNDED`（不受故障模式影响）**。
3. `POST /admin/mockpay/mode`：`{"mode": "SUCCESS"|"FAIL"|"TIMEOUT", "delay_ms": 0}`（**仅作用于 `/mockpay/charge`**，支撑 M2 压测与超时演练）。

---

## 3. 交付产物 B：`BillingService` 10 个 RPC 实现规范（`idl/billing.thrift`）

> **核心资金恒等式**：任意已支付订单恒满足 `balance_paid_cents + channel_paid_cents == total_amount_cents`；退单时严格按此两列原路退回（`channel_paid_cents` 退三方渠道，`balance_paid_cents` 退回预存钱包），绝不串账。

### 3.1 预存钱包管理（4 个方法）
1. **`GetAccount(patient_id, ledger_limit)`**：
   - 若 `patient_accounts` 无记录，无需报错，返回默认态 `balance_cents = 0, auto_deduct = true, recent_ledgers = []`（`code = 0`）。
2. **`UpdateAccountSettings(patient_id, auto_deduct)`**：
   - `INSERT INTO patient_accounts ... ON DUPLICATE KEY UPDATE auto_deduct = ?`，返回最新 `AccountResp`。
3. **`RechargeAccount(patient_id, request_id, amount_cents, channel)`**：
   - 校验 `amount_cents > 0`、`request_id` 非空；若 `account_ledgers` 已存在 `biz_no = request_id` 直接幂等返回最新账户；
   - 调 `pay-mock /mockpay/charge`（以 `request_id` 为单号，`2s` 超时）→ 成功后在单事务内 `UPSERT patient_accounts (balance_cents + amount_cents)` 并插入 `RECHARGE` 流水（`biz_no = request_id UNIQUE`）。
4. **`WithdrawAccount(patient_id, request_id, amount_cents)`（前端手动退预存余额）**：
   - 若 `account_ledgers` 已存在 `biz_no = request_id` 直接幂等返回；
   - 开启本地事务查账户 `FOR UPDATE`：若 `amount_cents == 0` 取当前全部 `balance_cents`（若余额本就为 `0` 返 `40001`）；若 `amount_cents > balance_cents` 返 `40001`；
   - 先在事务内条件扣减 `UPDATE patient_accounts SET balance_cents = balance_cents - ? WHERE patient_id = ? AND balance_cents >= ?` 并写入 `BALANCE_WITHDRAW` 流水（**严防一边看病自动扣款一边手动退钱并发双花**），提交事务后调 `pay-mock /mockpay/refund` 退钱。

### 3.2 开方自动扣预存与自由补差价结算（5 个订单方法）

```mermaid
stateDiagram-v2
    [*] --> PAID: CreateAndSettleOrder (auto_deduct=开 且 balance>=total -> 自动扣预存 + DispenseDrugs出码)
    [*] --> UNPAID: CreateAndSettleOrder (auto_deduct=关 或 balance<total)
    UNPAID --> PAYING: PayOrder (DB 12s租约原子抢占 + 按 use_balance 预扣可用余额)
    FAILED --> PAYING: PayOrder 重试
    PAYING --> FAILED: 三方扣差额失败/超时 (本地回加刚预扣的预存余额)
    PAYING --> PAID: 资金收齐 + DispenseDrugs 成功拿取药码
    PAYING --> REFUNDED: DispenseDrugs 返 40902/40001 (按原构成自动退钱)
    PAYING --> DISPENSE_PENDING: DispenseDrugs 超时/50001 (保留已扣款状态供免重扣补发)
    DISPENSE_PENDING --> PAID: 重调 PayOrder 跳过扣款直接补拿取药码
    PAID --> PICKED_UP: PickupOrder (前端模拟发药机刷取药码 -> 锁死退单)
    PAID --> REFUNDED: RefundOrder (未取药手动退单: CancelDispense回库 + 原路拆分退钱)
```

1. **`CreateAndSettleOrder`（`consult` 开方调用）**：
   - **会话级防双扣幂等**：先按 `session_id`（或 `prescription_id`）查是否已有未作废订单（`UNPAID/PAYING/DISPENSE_PENDING/PAID/PICKED_UP`），若有直接幂等返回该单；
   - 查询患者钱包：若 **`auto_deduct == true` 且 `balance_cents >= total_amount_cents`**：
     - 本地事务原子扣减预存 `balance_cents - total_amount_cents`（若并发下余额刚被提现扣走导致 `RowsAffected == 0`，自动降级走下方建 `UNPAID` 单逻辑）；
     - 调 `pharmacy.DispenseDrugs`：
       - **成功（`code == 0`）**：落库 `PAID` 订单（`balance_paid_cents = total, channel_paid_cents = 0, pickup_code`）+ `ORDER_PAY` 流水，返回 `OrderResp`（`consult` 当轮直达 `S5_PAID_DISPENSED`）；
       - **刚售罄/停售（`40902`/`40001`）**：**本地立即回加刚才扣减的预存余额，不留阻塞订单行**，返回 `BaseResp{Code: 40902或40001}`（供 `consult` 在 `S3` 当轮回喂大模型自纠换药！）；
       - **超时/`50001`**：落库 `DISPENSE_PENDING` 订单供后续补拿码；
   - 若 `auto_deduct == false` 或 `balance_cents < total_amount_cents`：直接插入 `UNPAID` 订单并返回 `current_balance_cents`。
2. **`PayOrder(order_no, patient_id, channel, use_balance)`（前端三选一结算：纯余额 / 余额抵扣补差价 / 直接全额付）**：
   - 校验归属权（不符返 `40101`）；`PAID`/`PICKED_UP` 幂等直返；`REFUNDED` 返 `fail_code`；`DISPENSE_PENDING` 跳过扣款直接重调 `DispenseDrugs`；
   - 在本地事务内抢占 `PAYING`（含 `>12000ms` 过期租约恢复，冲突返 `40901`）：
     - 若 `use_balance == true`：同事务内查询并原子预扣 `deduct := min(account.balance_cents, total_amount_cents)`，记 `ORDER_PAY` 流水，剩余差额 `diff := total_amount_cents - deduct`；
     - 若 `use_balance == false`：`deduct = 0`，`diff = total_amount_cents`；
   - 若 `diff > 0`：调 `pay-mock /mockpay/charge`（`2s` 超时）实扣差额 `diff`；**若三方超时或 `FAILED`，立即在本地补偿事务将刚才预扣的 `deduct`（若有）加回 `patient_accounts`（记 `ORDER_PAY_ROLLBACK` 流水）并将订单置 `FAILED`**；
   - 资金收齐后调 `pharmacy.DispenseDrugs`：
     - 成功：更新 `PAID` + `pickup_code`，发 `SESSION_CLOSED (S5_PAID_DISPENSED)` 事件；
     - `40902`/`40001`：若 `diff > 0` 调 `/mockpay/refund` 退三方，若 `deduct > 0` 本地加回预存钱包（记 `ORDER_REFUND` 流水），置 `REFUNDED` 并存 `fail_code`；
     - 超时：置 `DISPENSE_PENDING` 并保存 `balance_paid_cents=deduct, channel_paid_cents=diff, channel_trade_no, paid_at_ms`。
3. **`PickupOrder(order_no, patient_id, pickup_code)`（前端模拟发药机取药）**：
   - 校验归属权；已 `PICKED_UP` 幂等返 `code=0`；非 `PAID` 返 `40001`；
   - 调 `pharmacy.ConfirmPickup(order_no, pickup_code)` 成功后，更新 `pay_orders.status = 'PICKED_UP'`，发 `ORDER_STATUS_CHANGED (PICKED_UP)` 事件并返回。
4. **`RefundOrder(order_no, patient_id, reason)`（前端未取药订单手动退药退钱）**：
   - 校验归属权；已 `REFUNDED` 幂等返 `code=0`；若 `status == "PICKED_UP"` 返 `40001`（已取药禁退）；非 `PAID` 返 `40001`；
   - 第一步：调 `pharmacy.CancelDispense(order_no)` 回加药房库存并作废取药码（若药房返 `40001` 已取药则同步修正本地状态并拒绝）；
   - 第二步：**按原支付构成原路退钱**——若 `channel_paid_cents > 0` 调 `pay-mock /mockpay/refund` 退三方；若 `balance_paid_cents > 0` 本地事务加回 `patient_accounts.balance_cents` 并写 `ORDER_REFUND` 流水；更新订单 `status = 'REFUNDED'`，发 `ORDER_STATUS_CHANGED (REFUNDED)` 事件并返回最新余额。
5. **`GetOrder`**：校验归属权，返回 `OrderResp`（附带最新 `current_balance_cents`）。

### 3.3 患者订单历史分页：`ListOrders`（v3.7）

- 仅经 `/v1` 患者网关暴露 `GET /v1/billing/orders?limit=&offset=&status=`；必填 `patient_id` 只由网关取自已验签的 PATIENT JWT `sub`，查询条件强制包含 `patient_id`，不得返回其他患者订单。
- `limit` 省略或 `0` 默认 `20`，超过 `100` 按 `100` 处理；`limit < 0` 或 `offset < 0` 返回 `40001`。`status` 为空表示全部，否则只接受 `OrderState`（`UNPAID/PAYING/PAID/PICKED_UP/DISPENSE_PENDING/REFUNDING/REFUNDED/FAILED`），非法状态返回 `40001`。
- 只读本服务 `pay_orders`，按 `created_at_ms DESC, order_no DESC` 稳定倒序分页；无数据时返回空数组而非 `null`。响应 `orders` 为订单摘要（含 `created_at_ms`、支付构成、状态、渠道与取药码），`current_balance_cents` 是当前钱包余额；不触发支付、退款或发药，不改变现有状态机。
- `ListOrders` 与单号详情 `GetOrder` 使用同一归属边界：查不到本人订单时列表为空，绝不借筛选状态探测他人单号。仓储/数据库异常只返稳定 `50001`，不向客户端透传 SQL 错误。

---

## 4. 数据库表与测试账目 Seed（`hospital_billing` 库）

- **`patient_accounts`**：`patient_id VARCHAR(64) PK`, `balance_cents BIGINT NOT NULL DEFAULT 0`, `auto_deduct TINYINT NOT NULL DEFAULT 1`, `version BIGINT NOT NULL DEFAULT 1`, `updated_at_ms BIGINT NOT NULL`
- **`account_ledgers`**：`ledger_id VARCHAR(64) PK`, `biz_no VARCHAR(64) NOT NULL UNIQUE`, `patient_id VARCHAR(64) NOT NULL INDEX`, `change_type VARCHAR(32) NOT NULL`, `delta_cents BIGINT NOT NULL`, `balance_after_cents BIGINT NOT NULL`, `related_order_no VARCHAR(64) NOT NULL DEFAULT ''`, `channel_trade_no VARCHAR(64) NOT NULL DEFAULT ''`, `remark VARCHAR(255) NOT NULL DEFAULT ''`, `created_at_ms BIGINT NOT NULL`
- **`pay_orders`**：`order_no VARCHAR(64) PK`, `prescription_id VARCHAR(64) NOT NULL UNIQUE`, `session_id VARCHAR(64) NOT NULL INDEX`, `patient_id VARCHAR(64) NOT NULL INDEX`, `items_json JSON NOT NULL`, `total_amount_cents BIGINT NOT NULL`, `balance_paid_cents BIGINT NOT NULL DEFAULT 0`, `channel_paid_cents BIGINT NOT NULL DEFAULT 0`, `status VARCHAR(32) NOT NULL`, `fail_code INT NOT NULL DEFAULT 0`, `channel VARCHAR(32) NOT NULL DEFAULT ''`, `channel_trade_no VARCHAR(64) NOT NULL DEFAULT ''`, `pickup_code VARCHAR(32) NOT NULL DEFAULT ''`, `paid_at_ms BIGINT NOT NULL DEFAULT 0`, `created_at_ms BIGINT NOT NULL`, `updated_at_ms BIGINT NOT NULL`
- **`cmd/seed-billing`**：幂等预置 `P10001` 余额 `50000` 分（`¥500.00, auto_deduct=1`）、`P10002` 余额 `1000` 分（`¥10.00, auto_deduct=1`）。

---

## 5. 自测验收标准（`go test ./service/billing/... -race`）

1. `auto_deduct=true` 且余额充足时 `CreateAndSettleOrder` 一步出取药码；`auto_deduct=false` 时不扣余额建 `UNPAID` 单；
2. 余额 `1000` 分付 `3500` 分订单：`use_balance=true` 精确扣 `1000` 分预存 + 调三方扣 `2500` 分（三方失败时 `1000` 分预存自动退回）；`use_balance=false` 预存不变、三方扣 `3500` 分；
3. 组合支付订单调 `RefundOrder`：药房回库成功，`2500` 分退三方、`1000` 分回到预存钱包；调 `PickupOrder` 后再调 `RefundOrder` 被 `40001` 拦截；
4. 并发执行“买药自动扣款”与“手动 `WithdrawAccount` 全额退余额”，账户余额始终 `>= 0` 绝不透支。
5. `ListOrders` 分页无重复/遗漏、同时间按单号倒序，状态筛选准确，只返回 JWT 患者订单，默认 20/上限 100，非法分页或状态返 `40001`。
