# 业务模块 3：轻量实时缴费与模拟支付渠道（`service/billing` & `cmd/pay-mock`）

> **一句话职责**：承接看病大脑开出的处方建立待缴账单；患者点击支付时实时调模拟三方渠道扣款，扣款成功立刻通知药房扣库存吐出取药码——若药房刚售罄或下架，当场自动触发三方原路退款。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.3 billing.thrift`、`§4.3~§4.4`、`§5~§7`、`§8.3`）
> **工作量建议**：轻量订单状态机 + 极简 HTTP Mock 进程，**工作量轻**。

---

## 1. 职责边界与“从简四不做”

- **你的代码领地（仅修改以下目录）**：
  - `service/billing/`、`cmd/billing/`
  - `cmd/pay-mock/`（独立模拟三方支付服务，监听 `:9080`）
  - `migrations/billing/`
- **从简四不做（严禁过度设计）**：
  1. **不做**复式记账与账户余额表；
  2. **不做**分账抽佣与异步 Webhook 回调验签（全走实时同步 HTTP 结算）；
  3. **不做** T+1 对账批处理；
  4. **不做**后台退款重试定时任务（`pay-mock /refund` 设计为无状态高可用幂等接口）。

---

## 2. 交付产物 A：模拟三方支付独立进程（`cmd/pay-mock`，监听 `:9080`）

编入 `deploy/docker-compose.yml`，内存 `sync.RWMutex + map` 维护状态即可（无需连 MySQL）：

1. **`POST /mockpay/charge`（实时扣款）**
   - Req：`{"order_no": "ORD_xxx", "amount_cents": 3500, "subject": "无人医院处方缴费"}`
   - Resp：`{"status": "SUCCESS" | "FAILED", "channel_trade_no": "MOCK_...", "fail_reason": ""}`
   - **关键幂等规则**：**仅当该 `order_no` 已有 `SUCCESS` 记录时幂等返回原 `channel_trade_no`**；若前次为 `FAILED`，允许后续重试重新扣款（防止一次失败永久锁死订单）。
2. **`POST /mockpay/refund`（原路退款）**
   - Req：`{"order_no": "ORD_xxx", "channel_trade_no": "MOCK_...", "amount_cents": 3500, "reason": "药房库存不足"}`
   - Resp：`{"status": "REFUNDED", "refund_trade_no": "MOCK_RF_..."}`（按 `order_no` 幂等，**恒定高可用立即成功，不受下方故障模式影响**）。
3. **`POST /admin/mockpay/mode`（压测与单测故障注入开关）**
   - Req：`{"mode": "SUCCESS" | "FAIL" | "TIMEOUT", "delay_ms": 0}`（默认 `"SUCCESS", 0`；**仅作用于 `/mockpay/charge`**，如设 `TIMEOUT` 或 `delay_ms: 3000` 可直接验证 `billing` `2s` 客户端超时）。

---

## 3. 交付产物 B：`BillingService` 3 个 RPC 实现规范（`idl/billing.thrift`）

### 3.1 `CreateOrder`（按处方号幂等建单）
- 校验 `prescription_id`、`session_id`、`patient_id`、`items` 非空，每项 `boxes >= 1`、无重复 `drug_id`，且 `total_amount_cents > 0`（违者返 `40001`；直接信任 `consult` 传入的总价，无需反查药房）。
- 以 `prescription_id UNIQUE` 插入 `pay_orders`（`order_no` 用 `idgen.NewOrderNo()`，初始 `status = "UNPAID"`）；若命中唯一键冲突，直接查出已有订单幂等返回 `code = 0`。

### 3.2 `PayOrder`（核心状态机，满足 `下游最坏6s < 网关8s < PAYING租约12s`）

```mermaid
stateDiagram-v2
    [*] --> UNPAID: CreateOrder
    UNPAID --> PAYING: DB 原子抢占
    FAILED --> PAYING: 患者重试支付 (DB 原子抢占)
    PAYING --> PAYING: 原请求崩溃/超时 > 12s 后允许重入抢占
    PAYING --> FAILED: /mockpay/charge 返 FAILED 或 2s 超时
    PAYING --> PAID: 扣款成功 + DispenseDrugs 成功拿取药码
    PAYING --> REFUNDED: 扣款成功 + DispenseDrugs 返 40902/40001 -> 调 /mockpay/refund
    PAYING --> DISPENSE_PENDING: 扣款成功 + DispenseDrugs 超时/50001 (保存流水号)
    DISPENSE_PENDING --> PAID: 重调 PayOrder (跳过扣款, 幂等重调 DispenseDrugs 成功)
    DISPENSE_PENDING --> REFUNDED: 重调 DispenseDrugs 返 40902/40001 -> 调 /mockpay/refund
```

1. **查单与归属权校验**：按 `order_no` 查单（不存在返 `40401`）；校验 `req.PatientId == order.PatientID`（不符返 `40101`）；校验 `channel` 属于 `"mockpay" | "alipay" | "wxpay"`（否则返 `40001`）。
2. **前置状态幂等分流**：
   - `status == "PAID"`：直接返回 `code = 0` + 完整 `OrderResp`（含已有 `pickup_code`）；
   - `status == "REFUNDED"`：直接返回 `BaseResp{Code: order.FailCode}`（`40902` 或 `40001`）+ `OrderResp{Status: "REFUNDED"}`；
   - `status == "DISPENSE_PENDING"`：**跳过第 3、4 步三方扣款**，直接进入第 5 步重调 `pharmacy.DispenseDrugs`。
3. **DB 原子抢占 `PAYING`（防并发连点双扣 & 防进程崩溃僵尸单）**：
   - 执行：`UPDATE pay_orders SET status = 'PAYING', channel = ?, updated_at_ms = ? WHERE order_no = ? AND (status IN ('UNPAID', 'FAILED') OR (status = 'PAYING' AND updated_at_ms < ? - 12000))`；
   - 若 `RowsAffected == 0`：返回 **`40901 (ErrSessionBusy)`** 提示请勿重复点击。
4. **同步调 `pay-mock /mockpay/charge`（HTTP Client 硬超时 `2s`，0 重试）**：
   - 若 HTTP 超时：将订单置回 `status = 'FAILED'`，返回 `50401 (ErrUpstreamTimeout)`；
   - 若返回 `status == "FAILED"`：将订单置回 `status = 'FAILED'`，返回 `40001`。
5. **扣款成功 → 同步调 `pharmacy.DispenseDrugs(order_no, prescription_id, items)`**：
   - **分支 A（`code == 0` 成功出码）**：
     - 更新订单 `status = 'PAID'`, `pickup_code`, `channel_trade_no`, `paid_at_ms`, `updated_at_ms`；
     - 调注入的 `EventPublisher.PublishConsultEvent` 发送 `SESSION_CLOSED`（使用 `contract.SessionClosedPayload{FinalState: "S5_PAID_DISPENSED", OrderNo, PrescriptionID, PickupCode}`，`SessionID` 与 `PatientID` 取自订单行）；
     - 返回 `code = 0` + `OrderResp`（含 `pickup_code`）。
   - **分支 B（收到确定性拒绝 `code == 40902` 缺货 或 `code == 40001` 停售）**：
     - 立即调 `POST /mockpay/refund`（`2s` 超时）；
     - 更新订单 `status = 'REFUNDED'`, `fail_code = resp.Base.Code`, `channel_trade_no`, `updated_at_ms`；
     - 返回 `BaseResp{Code: resp.Base.Code, Msg: ...}` + `OrderResp{Status: "REFUNDED"}`。
   - **分支 C（RPC 超时或 `50001` 等结果未知）**：
     - **严禁调退款**！更新订单 `status = 'DISPENSE_PENDING'`, 并**必须同步保存 `channel`, `channel_trade_no`, `paid_at_ms`**；
     - 返回 `50401`（或 `50001`），患者再次点击支付即走第 2 步免扣款幂等补拿取药码。

### 3.3 `GetOrder`
- 查单（不存在返 `40401`）并校验 `patient_id` 归属权（不符返 `40101`），原样返回 9 字段 `OrderResp`。

---

## 4. 数据库表规范（`hospital_billing` 库）

- **`pay_orders`**：
  `order_no VARCHAR(64) PK`, `prescription_id VARCHAR(64) NOT NULL UNIQUE`, `session_id VARCHAR(64) NOT NULL INDEX`, `patient_id VARCHAR(64) NOT NULL INDEX`, `items_json JSON NOT NULL`, `total_amount_cents BIGINT NOT NULL`, `status VARCHAR(32) NOT NULL`, `fail_code INT NOT NULL DEFAULT 0`, `channel VARCHAR(32) NOT NULL DEFAULT ''`, `channel_trade_no VARCHAR(64) NOT NULL DEFAULT ''`, `pickup_code VARCHAR(32) NOT NULL DEFAULT ''`, `paid_at_ms BIGINT NOT NULL DEFAULT 0`, `created_at_ms BIGINT NOT NULL`, `updated_at_ms BIGINT NOT NULL`

---

## 5. 自测验收标准（`go test ./service/billing/... -race`）

1. 同 `prescription_id` 并发 `CreateOrder` 仅建 1 单且返回同一 `order_no`；
2. 正常 `PayOrder` 一次返回 `PAID` + `pickup_code` 并触发 1 次 `SESSION_CLOSED` 事件；
3. 同 `order_no` 并发连点 `PayOrder` 仅 1 个调三方渠道，其余返 `40901`；成功后再次调用幂等直返原 `pickup_code`；
4. Mock 药房返 `40902`（或 `40001`）时自动触发 `/mockpay/refund`，状态变 `REFUNDED`，再次调用幂等返原错误码；
5. Mock 药房首次超时置 `DISPENSE_PENDING`（保留 `channel_trade_no` 与 `paid_at_ms`），第二次调 `PayOrder` 不再调 `/charge` 直接补拿取药码转 `PAID`。
