# 无人医院 AI 诊疗系统 — 跨业务接口规范（SSOT 契约 · v3.5）

> **文档定位**：全项目**唯一跨服务接口真相源（Single Source of Truth）**，供各业务组及各自 Coding Agent 直接对照实现与 Mock 联调。
> **适用范围**：`gateway`、`consult`、`pharmacy`、`billing`、`record`、`pay-mock` 之间的同步 Kitex RPC、异步 Kafka 事件、Go 内部注入接口、对外 HTTP API 与媒体共享卷约定。
> **关联总纲**：[全局架构与分工总纲](./architecture.md) · **前端动线**：[前端视角全功能使用流程](./frontend-user-flow.md)
> **架构底座分册**：[网关治理](./infra/gateway-and-resilience.md) / [药房 Redis 缓存一致性](./infra/pharmacy-redis-cache.md) / [压测混沌](./infra/loadtest-and-chaos.md)
> **业务模块手册**：[1. consult](./modules/consult.md) · [2. pharmacy](./modules/pharmacy.md) · [3. billing](./modules/billing.md) · [4. record](./modules/record.md) · [5. client](./modules/client.md)

---

## 1. 跨服务通信总则（全员必守 5 条铁律）

1. **业务错误走 `BaseResp`，系统故障走 `error`**：
   - 业务可预期失败（参数错、库存不足、余额不足、会话并发冲突、Redis 熔断 `50301`）一律**正常返回 Response 并在 `BaseResp{Code, Msg}` 中填错误码，RPC 函数返回 `err = nil`**。
   - 仅网络断连、序列化失败、未捕获异常或超时才由 Kitex 返回 `err != nil`。
2. **数据口径硬统一**：
   - **金额**：一律用人民币**分**（`i64`），字段名必须带 `_cents` 后缀，**严禁 `double`/`float`**。
   - **时间**：RPC 与 Kafka 统一用 **Unix 毫秒时间戳（`i64`，后缀 `_at_ms`）**；外部检查报告日期字符串统一 `YYYY-MM-DD`。
   - **ID 前缀规范**（由 `pkg/idgen` 生成）：会话 `SES_`、处方 `RX_`、缴费单 `ORD_`、事件 `EVT_`、检查报告 `RPT_`、上传图片 `IMG_`、账目流水 `LDG_`、提现退钱单 `WDR_`、取药码 `PICK-`（6 位大写字母数字，如 `PICK-8A9K2M`）。
   - **多媒体文件禁入 RPC / Redis / Kafka**：患者上传图片统一由网关落盘至 Docker 本地共享卷 `/data/hospital-media`（`consult` 只读挂载），跨服务 RPC、Redis 快照与 Kafka 消息**仅传递轻量 `media_id`（`IMG_xxx`）字符串**。
3. **Trace、Deadline 与公共上下文透传**：
   - 所有 Kitex Client/Server 必须统一启用 `transport.TTHeader` 并挂载 `pkg/obs` 中间件，通过 `metainfo` 透传 `traceparent`、`x-request-id`、`x-patient-id` 及 RPC 超时 Deadline。
4. **幂等性要求**：所有**写类 RPC** 与 **Kafka 消费**必须天然幂等（见下表幂等键），重复调用不得产生重复扣款、重复充值、重复扣/退库存或重复落库。
5. **严禁跨库直连**：任何服务禁止连接其他服务的 MySQL 数据库；跨业务数据获取一律走本规范定义的 RPC 或 Kafka 事件。

---

## 2. 同步 RPC 跨服务调用矩阵（超时 / 重试 / 幂等 / 降级）

| 调用链路 | RPC 方法 | 超时 | 重试策略 | 幂等键 | 关键错误码与调用方必做处理 |
|---|---|---:|---|---|---|
| `gateway -> consult` | `StartSession` / `Chat` / `SubmitExamResult` | `15s` | **0 次**（禁重试） | `session_id`（会话锁防重） | `40901` 提示请勿重复点击；`42901` 限流拒绝；`50301` 提示繁忙且保留进度 |
| `gateway -> billing` | `PayOrder` / `RechargeAccount` / `WithdrawAccount` / `RefundOrder` | `8s` | **0 次** | `order_no` / `request_id` | `40902` 提示缺货已自动退款；`50401` 提示重新点击确认（幂等不重扣） |
| `gateway -> billing` | `PickupOrder` / `UpdateAccountSettings` | `2s` / `1s` | 0 次 / 1 次 | `order_no` / `patient_id` | 已取药后前端锁死退单按钮 |
| `gateway -> billing` | `GetOrder` / `GetAccount` | `500ms` | 1 次 | 天然幂等 | 常规透传 |
| `gateway -> record` | `GetSessionDetail` / `ListPatientRecords` / `GetPatientProfile` | `500ms` | 1 次 | 天然幂等 | 新患者查 `GetPatientProfile` 返回 `code=0, is_initialized=false` |
| `gateway -> record` | `UpsertPatientProfile` | `1s` | 1 次 | `patient_id` | 仅在前端用户显式点击“保存档案”按钮时调用 |
| `gateway(:8090) -> pharmacy` | `UpdateDrugStock` / `TriggerWarmup` | `2s` / `30s` | 0 次 | — | 管理口需校验 `Authorization: Bearer <ADMIN_TOKEN>` |
| **`consult -> record`** | `GetPatientMedicalRecord` | `500ms` | 1 次 | 天然幂等 | 在 `StartSession` (`S0_LOAD_RECORD`) 调用；新患者无档案返回空 `MedicalRecordSummary` + `code=0` |
| **`consult -> record`** | `GetPatientProfile` | `500ms` | 1 次 | 天然幂等 | 在进入 `S3_PRESCRIBE` 过敏原 Guard 校验前调用，与初始快照 `allergies` 取并集，确保患者诊中点击“保存档案”新增的过敏史对当前问诊立即生效 |
| **`consult -> record`** | `GetSessionSnapshot` | `500ms` | 1 次 | 天然幂等 | **仅 `SubmitExamResult` 在 `SessionStore.Load` 返回 `ErrSessionNotFound`（Redis 正常过期）时调用**，且必须校验 `fsm_state == "S_WAIT_EXAM"`；唤醒后若剩余追问配额 `< 2` 自动补足 2 轮核实配额；**Redis 故障 `50301` 严禁调用** |
| **`consult -> pharmacy`** | `QueryDrugSpecs` | `200ms` | **0 次** | 天然幂等 | **红线：收到 `50301` 必须立刻中断，返回 `code=50301` + `ConsultStepResp{fsm_state:"S_BUSY"}`，不覆写原 `S1` 快照，严禁让 LLM 编造药品** |
| **`consult -> billing`** | `CreateAndSettleOrder` | `3s` | **0 次** | `session_id` + `prescription_id` | 1. 若钱包开启 `auto_deduct` 且预存余额充足，当场扣预存并调药房出码，返回 `status="PAID"` + `pickup_code`（`consult` 直达 `S5_PAID_DISPENSED`）；若此时药房刚好返 `40902` 售罄，`billing` 本地回滚预存不留阻塞单并返回 `40902`，由 `consult` 喂回 `S3` 让 AI 当场自纠换药；<br>2. 若开关关闭或余额不足，返回 `status="UNPAID"`（`consult` 停在 `S4_WAIT_PAY`）；<br>3. 超时/系统异常时 `consult` 不保存快照，重发时对同 `session_id` 已有有效单幂等返回防双扣 |
| **`billing -> pharmacy`** | `DispenseDrugs` | `1s` | 1 次（仅超时） | `order_no` | 1. 返回确定性拒绝（`40902` 缺货或 `40001` 停售）→ **立即按原支付构成退钱（预存秒退回钱包，三方调 `/mockpay/refund`）并置 `REFUNDED`**<br>2. 网络超时 / `50001` → **置单 `DISPENSE_PENDING`**，后续幂等补发，严禁直接退款 |
| **`billing -> pharmacy`** | `CancelDispense` | `1s` | 1 次（仅超时） | `order_no` | 仅未取药（`READY`）允许作废取药码并按 `drug_id ASC` 回加库存刷 Redis；已 `PICKED_UP` 返 `40001` 拒绝退单 |
| **`billing -> pharmacy`** | `ConfirmPickup` | `1s` | 1 次 | `order_no` | 模拟发药机校验 `pickup_code` 并将发药单置为 `PICKED_UP`（已退单返 `40001`） |

---

## 3. 冻结版 Thrift IDL（`idl/` 全量契约）

> 各服务生成命令统一为 `kitex -module github.com/neu-software-practice/unmanned-hospital -I idl idl/<name>.thrift`，生成产物放入 `kitex_gen/`，**业务组禁止私自修改已有字段编号与类型**。

### 3.1 `idl/base.thrift`
```thrift
namespace go base

struct BaseResp {
    1: required i32 code      // 0=成功，非0见第 6 节错误码表
    2: required string msg
}
```

### 3.2 `idl/pharmacy.thrift`
```thrift
include "base.thrift"
namespace go pharmacy

struct DrugSpecInfo {
    1: i64 drug_id
    2: string name                  // 标准通用名，如 "阿莫西林胶囊"
    3: string spec                  // 每盒规格，如 "0.25g*24粒/盒"
    4: i64 unit_price_cents         // 单盒价格（分）
    5: i32 stock                    // 当前可售盒数
    6: i32 status                   // 1=可售, 0=停售
}

struct QueryDrugSpecsReq {
    1: list<string> drug_names      // 最多 20 个标准通用名（由 consult Prompt 注入 pkg/drugcatalog 白名单对齐）
}

struct QueryDrugSpecsResp {
    1: base.BaseResp base           // Redis不可用/未预热必须返回 code=50301
    2: list<DrugSpecInfo> drugs     // 凡命中 name_idx 的记录（含 stock==0 或 status==0）均原样返回，供 consult 引导 LLM 换药或转仅医嘱
}

struct DispenseItem {
    1: i64 drug_id
    2: i32 boxes                    // 购买盒数，必须 >= 1
}

struct DispenseDrugsReq {
    1: string order_no              // 必填非空，幂等键（事务首句先 INSERT dispense_orders 抢唯一键锁防超时重试误返 40902）
    2: string prescription_id       // 必填非空（为空返 40001），关联处方号
    3: list<DispenseItem> items     // 非空且禁止重复 drug_id（违者返 40001）；抢单成功后按 drug_id ASC 排序扣减防死锁
}

struct DispenseDrugsResp {
    1: base.BaseResp base           // 库存不足返回 40902；药品停售/不存在/参数非法返回 40001
    2: string pickup_code           // 线下自动化取药码，如 "PICK-8A9K2M"（初始状态 READY）
}

struct CancelDispenseReq {
    1: string order_no              // 幂等键（已 CANCELLED 重入直接返 code=0）
}

struct CancelDispenseResp {
    1: base.BaseResp base           // 不存在返 40401；已取药 PICKED_UP 返 40001 禁退
}

struct ConfirmPickupReq {
    1: string order_no
    2: string pickup_code           // 校验与发药单一致（不匹配或已 CANCELLED 返 40001）
}

struct ConfirmPickupResp {
    1: base.BaseResp base           // 已 PICKED_UP 重入幂等返 code=0
    2: list<DispenseItem> items
}

struct UpdateDrugStockReq {
    1: i64 drug_id
    2: i32 stock                    // 目标绝对库存 >= 0
    3: i32 status                   // 1=可售, 0=停售
}

struct UpdateDrugStockResp {
    1: base.BaseResp base           // drug_id 不存在返回 40401
    2: i64 data_version             // 单调递增版本号
}

struct TriggerWarmupReq {}

struct TriggerWarmupResp {
    1: base.BaseResp base
    2: i32 loaded_count
}

service PharmacyService {
    // [架构组实现] 纯 Redis 读 + 熔断 Fail-Fast
    QueryDrugSpecsResp QueryDrugSpecs(1: QueryDrugSpecsReq req)
    // [业务模块2实现] DB 原子扣库存 + 幂等发取药码(READY) + 调 DrugCacheSyncer
    DispenseDrugsResp DispenseDrugs(1: DispenseDrugsReq req)
    // [业务模块2实现] 未取药订单退药回库(READY -> CANCELLED，按 drug_id ASC 回加库存 + 调 DrugCacheSyncer)
    CancelDispenseResp CancelDispense(1: CancelDispenseReq req)
    // [业务模块2实现] 模拟发药机刷取药码核销(READY -> PICKED_UP)
    ConfirmPickupResp ConfirmPickup(1: ConfirmPickupReq req)
    // [业务模块2实现] 管理端补货/上下架 + 调 DrugCacheSyncer
    UpdateDrugStockResp UpdateDrugStock(1: UpdateDrugStockReq req)
    // [架构组实现] 后台限流预热
    TriggerWarmupResp TriggerWarmup(1: TriggerWarmupReq req)
}
```

### 3.3 `idl/billing.thrift`
```thrift
include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct CreateAndSettleOrderReq {
    1: string prescription_id       // 处方号 RX_xxx（唯一约束）
    2: string session_id            // 会话号 SES_xxx（唯一约束，防 consult 超时重试生成新 RX_ 双扣）
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents       // 由 consult 按药房实时单价汇总传入；校验 > 0、items 非空无重
}

struct PayOrderReq {
    1: string order_no              // 幂等键
    2: string patient_id            // 校验归属权（不匹配返 40101）
    3: string channel               // 枚举: "mockpay" / "alipay" / "wxpay"
    4: bool use_balance             // true=优先抵扣可用预存余额，差额走三方渠道(差额为0则免调三方)；false=不动预存，直接全额走三方渠道
}

struct OrderResp {
    1: base.BaseResp base
    2: string order_no              // ORD_xxx
    3: string prescription_id
    4: string session_id
    5: i64 total_amount_cents       // 订单总价（已付态恒满足 balance_paid_cents + channel_paid_cents == total_amount_cents）
    6: i64 balance_paid_cents       // 预存钱包抵扣金额（分）
    7: i64 channel_paid_cents       // 三方渠道实付差额（分）
    8: i64 current_balance_cents    // 患者账户当前剩余可用预存余额（分）
    9: string status                // UNPAID / PAYING / PAID / PICKED_UP / DISPENSE_PENDING / REFUNDED / FAILED
    10: string channel
    11: string channel_trade_no     // 三方渠道流水号（纯预存扣款时为空）
    12: string pickup_code          // PAID 或 PICKED_UP 时非空
    13: i64 paid_at_ms              // 未支付时为 0
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id            // 校验归属权（不匹配返 40101）
}

struct RefundOrderReq {
    1: string order_no
    2: string patient_id            // 校验归属权
    3: string reason                // 如 "患者手动申请退药退钱"
}

struct PickupOrderReq {
    1: string order_no
    2: string patient_id            // 校验归属权
    3: string pickup_code
}

struct LedgerItem {
    1: string ledger_id             // LDG_xxx
    2: string change_type           // RECHARGE / ORDER_PAY / ORDER_PAY_ROLLBACK / ORDER_REFUND / BALANCE_WITHDRAW
    3: i64 delta_cents              // 正数入账，负数扣减
    4: i64 balance_after_cents      // 变动后账户余额快照
    5: string related_order_no      // 关联订单或充值/提现单号
    6: string remark
    7: i64 created_at_ms
}

struct GetAccountReq {
    1: string patient_id
    2: i32 ledger_limit             // 默认 20，上限 50
}

struct AccountResp {
    1: base.BaseResp base
    2: string patient_id
    3: i64 balance_cents
    4: bool auto_deduct             // 开方自动扣预存开关（默认 true）
    5: list<LedgerItem> recent_ledgers
}

struct RechargeAccountReq {
    1: string patient_id
    2: string request_id            // 幂等键（写入 account_ledgers.biz_no UNIQUE）
    3: i64 amount_cents             // 必须 > 0
    4: string channel               // "mockpay" / "alipay" / "wxpay"
}

struct WithdrawAccountReq {
    1: string patient_id
    2: string request_id            // 幂等键
    3: i64 amount_cents             // 0 表示一键全部退清剩余可用余额；> 0 表示退指定金额（超出余额返 40001）
}

struct UpdateAccountSettingsReq {
    1: string patient_id
    2: bool auto_deduct
}

service BillingService {
    // 开方建单并按(auto_deduct && balance>=total)自动扣预存发取药码；不满足则建 UNPAID 单返回
    OrderResp CreateAndSettleOrder(1: CreateAndSettleOrderReq req)
    // 待付单自由结算（支持纯余额、余额抵扣+三方补差价、或纯三方全额直付；含 12s PAYING 租约与 DISPENSE_PENDING 免重扣补发）
    OrderResp PayOrder(1: PayOrderReq req)
    OrderResp GetOrder(1: GetOrderReq req)
    // 前端手动退未取药订单：调 pharmacy.CancelDispense 回库 -> channel_paid 退三方 + balance_paid 退回预存钱包
    OrderResp RefundOrder(1: RefundOrderReq req)
    // 前端模拟发药机刷码取药：调 pharmacy.ConfirmPickup -> 置单 PICKED_UP（锁死退单）
    OrderResp PickupOrder(1: PickupOrderReq req)
    // 预存钱包查询、充值、手动退余额与自动扣款开关
    AccountResp GetAccount(1: GetAccountReq req)
    AccountResp RechargeAccount(1: RechargeAccountReq req)
    AccountResp WithdrawAccount(1: WithdrawAccountReq req)
    AccountResp UpdateAccountSettings(1: UpdateAccountSettingsReq req)
}
```

### 3.4 `idl/consult.thrift`
```thrift
include "base.thrift"
namespace go consult

struct ExamItemResult {
    1: string exam_name             // 如 "血常规" / "胸部CT"
    2: string summary               // 报告结论或异常指标摘要
    3: string reported_at           // YYYY-MM-DD
}

struct PrescriptionItemDTO {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage                // 每次用量，如 "0.5g"
    7: string frequency             // 频次，如 "每日3次"
    8: string duration              // 疗程，如 "5天"
}

struct PrescriptionDTO {
    1: string prescription_id       // RX_xxx
    2: string diagnosis             // 诊断结论
    3: string basis                 // 诊断依据
    4: list<PrescriptionItemDTO> items
    5: string advice                // 医嘱（无条件必填）
    6: string pay_order_no          // 联动 billing 生成的缴费单号 ORD_xxx
    7: i64 total_amount_cents
    8: string pay_status            // "PAID"（已自动扣预存结清） / "UNPAID"（待手动支付或补差价）
    9: i64 balance_paid_cents       // 自动扣款时已从预存抵扣的金额
    10: i64 current_balance_cents   // 患者账户当前剩余可用预存余额（供前端渲染补差价按钮）
    11: string pickup_code          // 仅 pay_status == "PAID" 时当轮直接返回 "PICK-xxxxxx"
}

struct ExamAdviceDTO {
    1: string preliminary_judgment  // 初步判断
    2: list<string> suggested_exams // 建议线下检查项目
    3: string advice                // 注意事项与复诊指引
}

struct StartSessionReq {
    1: string patient_id
    2: string chief_complaint       // 必填非空（<= 2000 字符），患者开诊首句主诉；为空返 40001
    3: list<ExamItemResult> initial_exams // 可选，患者开诊自带的外部检查报告
    4: list<string> media_ids       // 可选，随开诊上传的患处图/化验单图 ID 列表（IMG_xxx，最多 3 张）
}

struct ChatReq {
    1: string session_id
    2: string patient_id            // 校验会话归属权（不匹配返 40101）
    3: string message               // 患者回复文本（<= 2000 字符；与 media_ids 至少一项非空）；仅 S1_CONSULTING 允许调用
    4: list<string> media_ids       // 可选，本轮附带上传的图片 ID 列表（IMG_xxx，最多 3 张）
}

struct SubmitExamResultReq {
    1: string session_id
    2: string patient_id            // 校验会话归属权（不匹配返 40101）
    3: list<ExamItemResult> exam_results // 结构化指标列表（与 media_ids 至少一项非空：支持纯拍化验单照片免手敲文字！）
    4: list<string> media_ids       // 可选，化验单/检查报告照片 ID 列表（IMG_xxx，最多 3 张）
}

struct ConsultStepResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state             // 自动扣预存成功直达 "S5_PAID_DISPENSED"；待支付停在 "S4_WAIT_PAY"
    4: string action_kind           // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / BUSY / EMERGENCY
    5: string reply_text            // 展示给患者的自然语言文本
    6: optional PrescriptionDTO prescription // 仅 action_kind == "PRESCRIBE" 有值
    7: optional ExamAdviceDTO exam_advice    // 仅 action_kind == "ADVISE_EXAM" 有值
}

service ConsultService {
    ConsultStepResp StartSession(1: StartSessionReq req)
    ConsultStepResp Chat(1: ChatReq req)
    ConsultStepResp SubmitExamResult(1: SubmitExamResultReq req)
}
```

### 3.5 `idl/record.thrift`
```thrift
include "base.thrift"
include "consult.thrift"
namespace go record

struct MedicalRecordSummary {
    1: string patient_id
    2: i32 age
    3: string gender                // "M" / "F" / "UNKNOWN"
    4: list<string> allergies       // 过敏史列表
    5: list<string> chronic_diseases
    6: list<string> past_diagnoses  // 最近最多 5 条历史诊断
    7: list<consult.ExamItemResult> recent_exams // 最近最多 10 条已上传检查报告
}

struct GetPatientMedicalRecordReq {
    1: string patient_id
}

struct GetPatientMedicalRecordResp {
    1: base.BaseResp base
    2: MedicalRecordSummary record
}

struct PatientProfileDTO {
    1: string patient_id
    2: bool is_initialized          // false=从未保存过档案（前端首次进入时据此主动弹窗提醒 1 次）
    3: i32 age
    4: string gender
    5: list<string> allergies
    6: list<string> chronic_diseases
    7: i64 updated_at_ms
}

struct GetPatientProfileReq {
    1: string patient_id
}

struct GetPatientProfileResp {
    1: base.BaseResp base           // 新患者无记录必须返 code=0 且 profile.is_initialized=false
    2: PatientProfileDTO profile
}

struct UpsertPatientProfileReq {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
}

struct UpsertPatientProfileResp {
    1: base.BaseResp base
    2: PatientProfileDTO profile    // 保存后 is_initialized=true
}

struct MessageItem {
    1: i32 turn_no
    2: string role                  // "patient" / "assistant" / "tool" / "exam_upload"
    3: string fsm_state
    4: string content
    5: string tool_call_json        // 可为空
    6: i64 created_at_ms
    7: list<string> media_ids       // 关联图片 ID 列表（IMG_xxx），供前端回看放大原图
}

struct GetSessionDetailReq {
    1: string session_id
    2: string patient_id            // 校验归属权
}

struct GetSessionDetailResp {
    1: base.BaseResp base
    2: string session_id
    3: string final_state
    4: list<MessageItem> messages
    5: optional consult.PrescriptionDTO prescription
    6: optional consult.ExamAdviceDTO exam_advice
    7: optional string diagnosis    // 终态诊断结论（含 ADVICE_ONLY 与 PRESCRIBE 场景）
    8: optional string advice       // 终态医嘱建议
    9: optional string pickup_code  // 关联取药码
    10: optional string order_status // 处方订单最新状态（UNPAID / PAID / PICKED_UP / REFUNDED）
}

struct SessionBrief {
    1: string session_id
    2: string final_state
    3: string diagnosis_summary
    4: i64 created_at_ms
}

struct ListPatientRecordsReq {
    1: string patient_id
    2: i32 limit                    // 默认 20，上限 50
    3: i32 offset                   // 默认 0
}

struct ListPatientRecordsResp {
    1: base.BaseResp base
    2: list<SessionBrief> sessions
}

struct GetSessionSnapshotReq {
    1: string session_id
    2: string patient_id            // 校验归属权（不匹配返 40101）
}

struct GetSessionSnapshotResp {
    1: base.BaseResp base           // 不存在或无快照返回 40401
    2: string session_id
    3: string fsm_state             // 如 "S_WAIT_EXAM"
    4: string snapshot_json         // EXAM_ADVISED 持久化的完整 SessionSnapshot JSON
}

service RecordService {
    GetPatientMedicalRecordResp GetPatientMedicalRecord(1: GetPatientMedicalRecordReq req)
    GetPatientProfileResp GetPatientProfile(1: GetPatientProfileReq req)
    UpsertPatientProfileResp UpsertPatientProfile(1: UpsertPatientProfileReq req)
    GetSessionDetailResp GetSessionDetail(1: GetSessionDetailReq req)
    ListPatientRecordsResp ListPatientRecords(1: ListPatientRecordsReq req)
    GetSessionSnapshotResp GetSessionSnapshot(1: GetSessionSnapshotReq req)
}
```

---

## 4. 异步 Kafka 事件契约（Producer / Consumer 唯一协议）

### 4.1 Topic 列表

| Topic | Producer | Consumer | Partition Key | 用途 |
|---|---|---|---|---|
| `consult.events` | `consult`、`billing` | `record` | `session_id` | 异步归档图文问答、检查报告、检查建议、电子处方、缴费出码、取药核销与退单状态 |

*(注：药房写库后的 Redis 缓存最终一致补偿由 `pharmacy` 进程内后台协程每 `1s` 轮询同库 `outbox_events` 重放版本号 Lua 脚本完成，详见 [`infra/pharmacy-redis-cache.md`](./infra/pharmacy-redis-cache.md)。)*

### 4.2 `consult.events` 统一消息信封与幂等规则

```json
{
  "event_id": "EVT_191283719283712",
  "event_type": "SESSION_TURN",
  "session_id": "SES_191283719283700",
  "patient_id": "P10001",
  "occurred_at_ms": 1765972800123,
  "trace_id": "4bf92f3577b34da6a3ce929d0e0e4736",
  "payload": {}
}
```

> **消费幂等与乱序防护铁律**：
> 1. **入口表判重**：严禁在 `consult_messages.event_id` 上建单列唯一索引。`record` 消费时必须在同一 MySQL 事务首句写入 `processed_events (event_id PK, event_type, created_at)` 判重（`Duplicate entry` 直接跳过返回 `nil`）。
> 2. **全部使用 `UPSERT` + 终态单调不倒退**：`record` 处理**全部 6 类事件**写 `consult_sessions` 时一律采用 `INSERT INTO consult_sessions ... ON DUPLICATE KEY UPDATE`（禁建物理外键）；当 `fsm_state` 已处终态（`S5_PAID_DISPENSED` / `S4_COMPLETED` / `S_EMERGENCY`）时，后乱序到达的中间事件不得回退 `fsm_state`。
> 3. **成功后统一投递**：`consult` 单轮事件暂存在内存，**仅当本轮完整成功且 `SessionStore.Save`（或终态完结）成功后才统一发出**。

### 4.3 六类 `event_type` 落库语义

| `event_type` | 发送方 | `payload` 结构体（§4.4） | `record` 消费落库动作 |
|---|---|---|---|
| `SESSION_TURN` | `consult` | `SessionTurnPayload` | 按 3 步顺序拆行写入 `consult_messages`（含患者上传 `media_ids`）；`UPSERT consult_sessions`（离开 `S_WAIT_EXAM` 时清空 `snapshot_json`） |
| `EXAM_UPLOADED` | `consult` | `ExamUploadedPayload` | 写入 `exam_reports` 表（含 `media_ids`）+ 记 1 条 `role="exam_upload"` 消息 |
| `EXAM_ADVISED` | `consult` | `ExamAdvisedPayload` | `UPSERT consult_sessions`：非终态置 `fsm_state="S_WAIT_EXAM"`，写入 `exam_advice_json` 与 `snapshot_json` |
| `PRESCRIPTION_ISSUED` | `consult` | `PrescriptionIssuedPayload` | 写入 `prescriptions` 表；`UPSERT consult_sessions` 写入 `diagnosis`/`advice`/`order_status`（若开方当轮已自动扣预存结清，同步置 `fsm_state="S5_PAID_DISPENSED"` 与 `pickup_code`） |
| `SESSION_CLOSED` | `consult` 或 `billing` | `SessionClosedPayload` | `UPSERT consult_sessions` 置为终态并清空 `snapshot_json`（`billing` 手动支付完结时写入 `pickup_code` 与 `order_status="PAID"`） |
| `ORDER_STATUS_CHANGED` | `billing` | `OrderStatusChangedPayload` | 模拟发药机取药（`PICKED_UP`）或手动退单（`REFUNDED`）时触发：`UPSERT consult_sessions` 更新 `order_status`（保留原医疗诊断记录不删除） |

### 4.4 `consult.events` 强类型 Go Payload 定义（`pkg/contract/events.go`）

```go
package contract

// 1. SESSION_TURN (consult -> record)
type ToolCallAudit struct {
    ToolName      string `json:"tool_name"`
    ArgumentsJSON string `json:"arguments_json"`
    ResultJSON    string `json:"result_json,omitempty"`
}

type SessionTurnPayload struct {
    TurnNo         int32           `json:"turn_no"`            // StartSession 固定从 1 开始递增
    FSMState       string          `json:"fsm_state"`          // 本轮结束时的状态
    ActionKind     string          `json:"action_kind"`        // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / EMERGENCY
    UserMsg        string          `json:"user_msg"`           // 患者输入文本（纯传图时可为空）
    MediaIDs       []string        `json:"media_ids,omitempty"` // 本轮患者上传图片 ID 列表 (IMG_xxx)
    AssistantReply string          `json:"assistant_reply"`
    ToolCalls      []ToolCallAudit `json:"tool_calls,omitempty"`
}
// record 拆行写入 consult_messages 的固定顺序：
// ① (UserMsg != "" || len(MediaIDs) > 0) -> 记 1 行 role="patient", content=UserMsg, media_ids_json=MediaIDs
// ② 遍历 ToolCalls -> 每项记 1 行 role="tool", content=tc.ToolName, tool_call_json=marshal(tc)
// ③ AssistantReply != "" -> 记 1 行 role="assistant", content=AssistantReply

// 2. EXAM_UPLOADED (consult -> record)
type ExamItemPayload struct {
    ExamName   string `json:"exam_name"`
    Summary    string `json:"summary"`
    ReportedAt string `json:"reported_at"` // YYYY-MM-DD
}

type ExamUploadedPayload struct {
    TurnNo   int32             `json:"turn_no"`
    Exams    []ExamItemPayload `json:"exams,omitempty"`
    MediaIDs []string          `json:"media_ids,omitempty"` // 化验单照片 ID 列表 (IMG_xxx)
}

// 3. EXAM_ADVISED (consult -> record)
type ExamAdvicePayload struct {
    PreliminaryJudgment string   `json:"preliminary_judgment"`
    SuggestedExams      []string `json:"suggested_exams"`
    Advice              string   `json:"advice"`
}

type ExamAdvisedPayload struct {
    ExamAdvice   ExamAdvicePayload `json:"exam_advice"`
    SnapshotJSON string            `json:"snapshot_json"`
}

// 4. PRESCRIPTION_ISSUED (consult -> record)
type PrescriptionItemPayload struct {
    DrugID         int64  `json:"drug_id"`
    DrugName       string `json:"drug_name"`
    Spec           string `json:"spec"`
    Boxes          int32  `json:"boxes"`
    UnitPriceCents int64  `json:"unit_price_cents"`
    Dosage         string `json:"dosage"`
    Frequency      string `json:"frequency"`
    Duration       string `json:"duration"`
}

type PrescriptionPayload struct {
    PrescriptionID      string                    `json:"prescription_id"`
    Diagnosis           string                    `json:"diagnosis"`
    Basis               string                    `json:"basis"`
    Items               []PrescriptionItemPayload `json:"items"`
    Advice              string                    `json:"advice"`
    PayOrderNo          string                    `json:"pay_order_no"`
    TotalAmountCents    int64                     `json:"total_amount_cents"`
    PayStatus           string                    `json:"pay_status"`            // "PAID" / "UNPAID"
    BalancePaidCents    int64                     `json:"balance_paid_cents"`
    CurrentBalanceCents int64                     `json:"current_balance_cents"`
    PickupCode          string                    `json:"pickup_code,omitempty"` // 自动扣款成功时非空
}

type PrescriptionIssuedPayload struct {
    Prescription PrescriptionPayload `json:"prescription"`
}

// 5. SESSION_CLOSED (consult 或 billing -> record)
type SessionClosedPayload struct {
    FinalState     string `json:"final_state"`               // S4_COMPLETED / S_EMERGENCY / S5_PAID_DISPENSED
    Diagnosis      string `json:"diagnosis,omitempty"`       // consult 发送时必填
    Advice         string `json:"advice,omitempty"`          // consult 发送时必填
    OrderNo        string `json:"order_no,omitempty"`        // billing 发送时必填
    PrescriptionID string `json:"prescription_id,omitempty"` // billing 发送时必填
    PickupCode     string `json:"pickup_code,omitempty"`     // billing 发送时必填
}

// 6. ORDER_STATUS_CHANGED (billing -> record，取药核销或手动退单时触发)
type OrderStatusChangedPayload struct {
    OrderNo        string `json:"order_no"`
    PrescriptionID string `json:"prescription_id"`
    OrderStatus    string `json:"order_status"` // "PICKED_UP" / "REFUNDED"
    PickupCode     string `json:"pickup_code,omitempty"`
}
```

---

## 5. 架构组注入接口、同源药典与业务包构造边界

### 5.1 架构组注入给业务组的 Go 公共契约（`pkg/errno`、`pkg/idgen`、`pkg/contract`）

```go
// [pkg/errno] 统一错误码类型（实现 error 接口，并提供 BaseResp 一键转换）
type Errno struct {
    Code int32
    Msg  string
}
func (e Errno) Error() string
func (e Errno) WithMsg(msg string) Errno
func CodeOf(err error) int32              // nil -> 0；Errno -> e.Code；其他未知 error -> 50001
func ToBaseResp(err error) *base.BaseResp // nil -> &base.BaseResp{Code: 0, Msg: "ok"}
func OkBaseResp() *base.BaseResp          // &base.BaseResp{Code: 0, Msg: "ok"}

// [pkg/idgen] 统一带业务前缀 ID 生成器
func NewSessionID() string      // "SES_..."
func NewPrescriptionID() string // "RX_..."
func NewOrderNo() string        // "ORD_..."
func NewEventID() string        // "EVT_..."
func NewReportID() string       // "RPT_..."
func NewMediaID() string        // "IMG_..."
func NewLedgerID() string       // "LDG_..."
func NewWithdrawID() string     // "WDR_..."
func NewPickupCode() string     // "PICK-xxxxxx"（6 位大写字母数字）

// [pkg/contract] 公共领域模型与基础设施注入接口
var ErrSessionNotFound = errors.New("session not found in cache")

type SessionSnapshot struct {
    SessionID            string          `json:"session_id"`
    PatientID            string          `json:"patient_id"`
    FSMState             string          `json:"fsm_state"`
    TurnCount            int32           `json:"turn_count"`
    PatientRecordSummary json.RawMessage `json:"patient_record_summary"`
    ExamResults          json.RawMessage `json:"exam_results,omitempty"`
    VerifiedDrugs        json.RawMessage `json:"verified_drugs,omitempty"`
    Transcript           json.RawMessage `json:"transcript"`
    UpdatedAtMs          int64           `json:"updated_at_ms"`
}

type ConsultEventEnvelope struct {
    EventID      string          `json:"event_id"`
    EventType    string          `json:"event_type"`
    SessionID    string          `json:"session_id"`
    PatientID    string          `json:"patient_id"`
    OccurredAtMs int64           `json:"occurred_at_ms"`
    TraceID      string          `json:"trace_id"`
    Payload      json.RawMessage `json:"payload"`
}

// 注意：Lua 脚本会全量刷新 Redis Hash 全部 7 个字段，写库事务内必须查询完整行填充，严禁留空！
type DrugSnapshot struct {
    DrugID         int64  `json:"drug_id"`
    Name           string `json:"name"`
    Spec           string `json:"spec"`
    UnitPriceCents int64  `json:"unit_price_cents"`
    Stock          int32  `json:"stock"`
    Status         int32  `json:"status"`
    DataVersion    int64  `json:"data_version"`
}

// 1. 注入给业务模块 1 (service/consult)
type SessionStore interface {
    Load(ctx context.Context, sessionID string) (*SessionSnapshot, error) // 不存在返 ErrSessionNotFound；Redis故障返 50301
    Save(ctx context.Context, snap *SessionSnapshot) error                // Redis故障返 50301
}

type SessionLocker interface {
    // 非阻塞加锁（TTL >= 25s，严格大于网关 15s 超时）；抢锁失败返 40901；Redis故障返 50301
    TryLock(ctx context.Context, sessionID string) (unlock func(), err error)
}

type MediaReader interface {
    // 从只读共享卷 /data/hospital-media 读取图片供组装 Vision 请求（不存在返 40401；单测直接 Mock 字节流）
    LoadImage(ctx context.Context, mediaID string) (mimeType string, data []byte, err error)
}

// 2. 同时注入给业务模块 1 (consult) 与业务模块 3 (billing)
type EventPublisher interface {
    PublishConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}

// 3. 注入给业务模块 2 (service/pharmacy 写路径)
type DrugCacheSyncer interface {
    RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d DrugSnapshot) error
    SyncAfterCommit(ctx context.Context, d DrugSnapshot)
}

// 4. 业务模块 4 (service/record) 实现此接口，由架构组挂接至 Kafka Consumer
type ConsultEventHandler interface {
    HandleConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}
```

### 5.2 同源标准药名、过敏禁忌表（`pkg/drugcatalog`）与测试账号 Seed 约定

```go
package drugcatalog

type CatalogItem struct {
    DrugID                   int64
    Name                     string   // 标准通用名（包1注入Prompt白名单；包2写入drugs表与Redis name_idx）
    Spec                     string   // 每盒规格，如 "0.25g*24粒/盒"
    UnitPriceCents           int64    // 单盒价格（分）
    InitialStock             int32    // 初始库存盒数
    ContraindicatedAllergens []string // 禁忌过敏原标准词，如 ["青霉素"]、["头孢"]、["磺胺"]
}
```

- **全组固定联调测试患者画像**（`cmd/seed-records` 与 `cmd/seed-billing` 初始化）：
  - **`P10001`**：已建档老患者（`is_initialized=true`，`"青霉素"` 过敏 + `"2型糖尿病"` 慢病 + 历史血常规报告）；预存钱包余额 **`50000` 分（`¥500.00`）**，`auto_deduct=true`（开箱直接演示“开方免付直出取药码 → 模拟取药 / 手动退单”）；
  - **`P10002`**：已建档普通患者（`is_initialized=true`，无过敏无慢病）；预存钱包余额 **`1000` 分（`¥10.00`）**，`auto_deduct=true`（开箱直接演示“余额不足 → 自由选抵扣 `¥10` 补差价 / 直接全额付 / 充值 → 手动退钱包余额”）；
  - **任意未预设 ID（如 `P99999`）**：未建档新访客（`is_initialized=false`，预存余额 `0` 分，开箱直接演示“前端首次进入弹出 1 次过敏/慢病填写引导 + 手动保存才上传”）。

### 5.3 四个后端业务包“闭门开发”标准构造函数边界

- **业务模块 1（`service/consult/{openaicompat,engine,fsm,biz,handler}`）**：Handler 入口加 `14s` `context.WithTimeout`；注入 `RecordClient`、`PharmacyClient`、`BillingClient`、`contract.SessionStore`、`contract.SessionLocker`、`contract.MediaReader`、`contract.EventPublisher`、`LLMClient` → 交付 `ConsultService` 3 个 RPC。
- **业务模块 2（`service/pharmacy/{dal,biz}` 写侧）**：`000001_outbox.up.sql` 与 `handler/` 由架构组负责；模块 2 从 `000002` 建表，导出 `NewDrugWriter(db *sqlx.DB, syncer contract.DrugCacheSyncer) *DrugWriter`（实现 `DispenseDrugs`、`CancelDispense`、`ConfirmPickup`、`UpdateDrugStock` 4 个写方法）+ 独立进程 `cmd/seed-drugs`。
- **业务模块 3（`service/billing`）**：注入 `*sqlx.DB`、`PharmacyClient`（`DispenseDrugs`、`CancelDispense`、`ConfirmPickup`）、`payMockBaseURL`、`contract.EventPublisher` → 交付 `BillingService` 9 个 RPC + `cmd/pay-mock` + `cmd/seed-billing`。
- **业务模块 4（`service/record`）**：注入 `*sqlx.DB` → 交付 `RecordService` 6 个 RPC + `contract.ConsultEventHandler` + `cmd/seed-records`。

---

## 6. 统一错误码与跨服务传播规范（`pkg/errno`）

| 错误码 | 常量名 | 网关 HTTP 码 | 产生方 | 下游消费方处理规则 |
|---:|---|---:|---|---|
| `0` | `OK` | `200` | 全部 | 成功 |
| `40001` | `ErrInvalidParam` | `400` | 全部 | 参数非法、状态不允许（如已取药 `PICKED_UP` 申请退单、退余额超可用额）、图片超限 |
| `40101` | `ErrUnauthorized` | `401` | 全部 | `X-Patient-Id` / 管理 Token 缺失无效，或会话/订单/图片归属权不匹配 |
| `40401` | `ErrNotFound` | `404` | 全部 | 会话、药品、图片、订单或快照不存在（注：查新患者病历/档案/钱包均返 `code=0` 默认态，不报 404） |
| `40901` | `ErrSessionBusy` | `409` | `consult`/`billing` | 同一会话分布式锁冲突或同一订单/账户并发操作冲突 |
| `40902` | `ErrInsufficientStock` | `409` | `pharmacy` | `billing` 收到后**按原支付构成自动退钱**（三方退三方、预存退钱包），置 `REFUNDED` 后返回前端 |
| `42901` | `ErrRateLimited` | `429` | `gateway` | 令牌桶限流或慢接口舱壁打满，附带 `Retry-After` 头 |
| `50001` | `ErrInternal` | `500` | 全部 | 未预期内部错误，记录完整日志，前端只返回脱敏提示 |
| `50301` | `ErrCacheUnavailable` | `503` | `pharmacy`/`consult` | **Redis 崩溃熔断或未预热（Fail-Fast）**；`consult` 查药收到后返 `code=50301` + `S_BUSY`（不覆写原快照） |
| `50401` | `ErrUpstreamTimeout` | `504` | `consult`/`billing` | 大模型或三方支付渠道超时 |

---

## 7. 标准枚举值字典（全项目大小写严格一致）

- **`fsm_state`**：`S0_LOAD_RECORD`、`S1_CONSULTING`、`S_WAIT_EXAM`、`S2_QUERY_DRUG`、`S3_PRESCRIBE`、`S4_WAIT_PAY`、`S4_COMPLETED`、`S5_PAID_DISPENSED`、`S_BUSY`、`S_EMERGENCY`
- **`action_kind`**：`ASK`、`ADVISE_EXAM`、`PRESCRIBE`、`ADVICE_ONLY`、`BUSY`、`EMERGENCY`
- **`billing.status`**：`UNPAID`、`PAYING`、`PAID`、`PICKED_UP`、`DISPENSE_PENDING`、`REFUNDED`、`FAILED`
- **`billing.ledger_type`**：`RECHARGE`、`ORDER_PAY`、`ORDER_PAY_ROLLBACK`、`ORDER_REFUND`、`BALANCE_WITHDRAW`
- **`billing.channel`**：`mockpay`、`alipay`、`wxpay`
- **`pharmacy.dispense_status`**：`READY`、`PICKED_UP`、`CANCELLED`
- **`record.role`**：`patient`、`assistant`、`tool`、`exam_upload`

---

## 8. 外部 HTTP 契约（对外网关 & 模拟三方支付）

### 8.1 网关统一 JSON 包体与鉴权

```json
{
  "code": 0,
  "msg": "ok",
  "request_id": "req_7f8a9b0c1d2e",
  "data": {}
}
```

- **患者口鉴权头（`:8080`）**：固定为 `X-Patient-Id: P10001`（缺失返 `40101`；网关强制覆盖下游 RPC Req 中的 `patient_id` 字段）。
- **管理口鉴权头（`:8090`）**：固定为 `Authorization: Bearer <ADMIN_TOKEN>`。
- **`data` 序列化约定**：`snake_case` JSON 字段，剥离 Thrift `*Resp` 内部的 `base` 字段；`40902`（`OrderResp`）与 `50301`（`ConsultStepResp`）保留有效 `data`，其余纯错误 `data` 为 `null`。

### 8.2 网关对外 HTTP 端点全集

| 端口 | Method & Path | 核心 Request Body / 格式 | 成功 `data` 结构 / 下游动作 |
|---|---|---|---|
| `:8080` | `POST /v1/media/images` | `multipart/form-data` (`file`: jpg/png/webp <= 5MB) | `{"media_id":"IMG_xxx","url":"/v1/media/images/IMG_xxx","mime_type":"image/jpeg"}`（网关直接写共享卷） |
| `:8080` | `GET /v1/media/images/:media_id` | — | 返回图片二进制流（网关校验上传者 `patient_id`） |
| `:8080` | `GET /v1/records/profile` | — | `record.GetPatientProfileResp`（含 `is_initialized`） |
| `:8080` | `PUT /v1/records/profile` | `{"age":34,"gender":"M","allergies":["青霉素"],"chronic_diseases":["2型糖尿病"]}` | `record.UpsertPatientProfileResp`（**仅前端点击手动保存按钮时调用**） |
| `:8080` | `POST /v1/consult/sessions` | `{"chief_complaint":"发烧起红疹","initial_exams":[],"media_ids":["IMG_xxx"]}` | `consult.ConsultStepResp` |
| `:8080` | `POST /v1/consult/sessions/:id/chat` | `{"message":"图片是手臂上的红疹","media_ids":["IMG_yyy"]}` | `consult.ConsultStepResp` |
| `:8080` | `POST /v1/consult/sessions/:id/exam-results` | `{"exam_results":[],"media_ids":["IMG_zzz"]}`（支持纯化验单图片或文本指标） | `consult.ConsultStepResp` |
| `:8080` | `GET /v1/billing/account` | — | `billing.AccountResp`（余额、`auto_deduct` 开关与近期流水） |
| `:8080` | `PUT /v1/billing/account/settings` | `{"auto_deduct":true}` | `billing.AccountResp`（切换开方自动扣预存开关） |
| `:8080` | `POST /v1/billing/account/recharge` | `{"request_id":"REQ_1","amount_cents":20000,"channel":"mockpay"}` | `billing.AccountResp`（预存充值） |
| `:8080` | `POST /v1/billing/account/withdraw` | `{"request_id":"WDR_1","amount_cents":0}`（`0` 为全额退清，`>0` 退指定额） | `billing.AccountResp`（前端手动退预存余额） |
| `:8080` | `POST /v1/billing/orders/:order_no/pay` | `{"channel":"mockpay","use_balance":true}`（`true` 余额抵扣补差价，`false` 直接全额付） | `billing.OrderResp`（含 `pickup_code`） |
| `:8080` | `POST /v1/billing/orders/:order_no/pickup` | `{"pickup_code":"PICK-8A9K2M"}` | `billing.OrderResp`（模拟发药机取药，状态变 `PICKED_UP` 锁死退单） |
| `:8080` | `POST /v1/billing/orders/:order_no/refund` | `{"reason":"患者手动申请退药退钱"}` | `billing.OrderResp`（未取药退单回库，资金按原构成拆分退回） |
| `:8080` | `GET /v1/billing/orders/:order_no` | — | `billing.OrderResp` |
| `:8080` | `GET /v1/consult/sessions/:id` | — | `record.GetSessionDetailResp`（含图文对话与 `order_status`） |
| `:8080` | `GET /v1/records/me?limit=20&offset=0` | — | `record.ListPatientRecordsResp` |
| `:8090` | `PUT /admin/drugs/:drug_id/stock` | `{"stock":100,"status":1}` | `pharmacy.UpdateDrugStockResp` |
| `:8090` | `POST /admin/cache/warmup` | `{}` | `pharmacy.TriggerWarmupResp` |

### 8.3 `billing -> pay-mock` 三方模拟支付 HTTP 契约（独立进程 `:9080`）

> **部署与超时约定**：`cmd/pay-mock` 作为独立容器进程（`:9080`）运行。`billing` 调用 HTTP Client 超时统一设为 **`2s`（0 次重试）**，满足 `下游最坏6s < 网关8s < PAYING租约12s`。

1. **实时扣款**：`POST /mockpay/charge`
   - Request：`{"order_no": "ORD_xxx 或 REQ_xxx", "amount_cents": 2500, "subject": "无人医院处方缴费/预存充值"}`
   - Response：`{"status": "SUCCESS", "channel_trade_no": "MOCK_9928172", "fail_reason": ""}`（仅对已 `SUCCESS` 的单号幂等返回原成功流水；前次 `FAILED` 允许重试）
2. **原路退款 / 余额退还**：`POST /mockpay/refund`
   - Request：`{"order_no": "ORD_xxx 或 WDR_xxx", "channel_trade_no": "MOCK_9928172", "amount_cents": 2500, "reason": "退药退款/余额退还"}`
   - Response：`{"status": "REFUNDED", "refund_trade_no": "MOCK_RF_110293"}`（恒定高可用无状态幂等）
3. **压测与单测故障注入控制口**：`POST /admin/mockpay/mode`
   - Request：`{"mode": "SUCCESS", "delay_ms": 0}`（`mode` 支持 `"SUCCESS"` / `"FAIL"` / `"TIMEOUT"`；**仅作用于 `/mockpay/charge`，`/mockpay/refund` 始终立即返回 `REFUNDED`**）
   - Response：`{"ok": true, "mode": "SUCCESS", "delay_ms": 0}`
