# 无人医院 AI 诊疗系统 — 跨业务接口规范（SSOT 契约）

> **文档定位**：全项目**唯一跨服务接口真相源（Single Source of Truth）**，供各业务组及各自 Coding Agent 直接对照实现与 Mock 联调。
> **适用范围**：`gateway`、`consult`、`pharmacy`、`billing`、`record` 之间的同步 Kitex RPC、异步 Kafka 事件、Go 内部注入接口、对外 HTTP API 与模拟三方支付接口。
> **关联总纲**：[全局架构与分工总纲](./architecture.md) · **架构底座分册**：[网关治理](./infra/gateway-and-resilience.md) / [药房 Redis 缓存一致性](./infra/pharmacy-redis-cache.md) / [压测混沌](./infra/loadtest-and-chaos.md)
> **业务模块手册**：[1. consult](./modules/consult.md) · [2. pharmacy](./modules/pharmacy.md) · [3. billing](./modules/billing.md) · [4. record](./modules/record.md) · [5. client](./modules/client.md)

---

## 1. 跨服务通信总则（全员必守 5 条铁律）

1. **业务错误走 `BaseResp`，系统故障走 `error`**：
   - 业务可预期失败（参数错、库存不足、会话并发冲突、Redis 熔断 `50301`）一律**正常返回 Response 并在 `BaseResp{Code, Msg}` 中填错误码，RPC 函数返回 `err = nil`**。
   - 仅网络断连、序列化失败、未捕获异常或超时才由 Kitex 返回 `err != nil`。
2. **数据口径硬统一**：
   - **金额**：一律用人民币**分**（`i64`），字段名必须带 `_cents` 后缀，**严禁 `double`/`float`**。
   - **时间**：RPC 与 Kafka 统一用 **Unix 毫秒时间戳（`i64`，后缀 `_at_ms`）**；外部检查报告日期字符串统一 `YYYY-MM-DD`。
   - **ID 前缀规范**（由 `pkg/idgen` 生成）：会话 `SES_`、处方 `RX_`、缴费单 `ORD_`、事件 `EVT_`、检查报告 `RPT_`、取药码 `PICK-`（6 位大写字母数字，如 `PICK-8A9K2M`）。
3. **Trace、Deadline 与公共上下文透传**：
   - 所有 Kitex Client/Server 必须统一启用 `transport.TTHeader` 并挂载 `pkg/obs` 中间件，通过 `metainfo` 透传 `traceparent`、`x-request-id`、`x-patient-id` 及 RPC 超时 Deadline。
4. **幂等性要求**：所有**写类 RPC** 与 **Kafka 消费**必须天然幂等（见下表幂等键），重复调用不得产生重复扣款、重复扣库存或重复落库。
5. **严禁跨库直连**：任何服务禁止连接其他服务的 MySQL 数据库；跨业务数据获取一律走本规范定义的 RPC 或 Kafka 事件。

---

## 2. 同步 RPC 跨服务调用矩阵（超时 / 重试 / 幂等 / 降级）

| 调用链路 | RPC 方法 | 超时 | 重试策略 | 幂等键 | 关键错误码与调用方必做处理 |
|---|---|---:|---|---|---|
| `gateway -> consult` | `StartSession` / `Chat` / `SubmitExamResult` | `15s` | **0 次**（禁重试） | `session_id`（会话锁防重） | `40901` 提示请勿重复点击；`42901` 限流拒绝；`50301` 提示服务繁忙 |
| `gateway -> billing` | `PayOrder` | `8s` | **0 次** | `order_no` | `40902` 提示缺货已自动退款；`50401` 提示重新点击支付确认（底层按 `order_no` 幂等不重复扣款） |
| `gateway -> billing` | `GetOrder` | `500ms` | 1 次 | 天然幂等 | 常规透传 |
| `gateway -> record` | `GetSessionDetail` / `ListPatientRecords` | `500ms` | 1 次 | 天然幂等 | 常规透传 |
| `gateway(:8090) -> pharmacy` | `UpdateDrugStock` / `TriggerWarmup` | `2s` / `30s` | 0 次 | — | 管理口需校验 `Authorization: Bearer <ADMIN_TOKEN>` |
| **`consult -> record`** | `GetPatientMedicalRecord` | `500ms` | 1 次 | 天然幂等 | 仅在 `StartSession` (`S0_LOAD_RECORD`) 调用；新患者无档案返回空 `MedicalRecordSummary` + `code=0`（**不报错**） |
| **`consult -> record`** | `GetSessionSnapshot` | `500ms` | 1 次 | 天然幂等 | **仅 `SubmitExamResult` 在 `SessionStore.Load` 返回 `ErrSessionNotFound`（Redis 正常但 30m TTL 已过期）时调用**（`Chat` 遇 `ErrSessionNotFound` 直接返 `40401` 防穿透），且必须校验返回 `fsm_state == "S_WAIT_EXAM"`（否则返 `40001`）；**若 Redis 故障返回 `50301`，严禁调用本接口回源 DB** |
| **`consult -> pharmacy`** | `QueryDrugSpecs` | `200ms` | **0 次** | 天然幂等 | **红线：收到 `50301`（Redis 熔断/未预热）必须立刻中断，返回 `code=50301` + `ConsultStepResp{fsm_state:"S_BUSY", action_kind:"BUSY"}`，且不调用 `SessionStore.Save` 覆盖原 `S1_CONSULTING` 快照（恢复后患者可无缝重试），严禁让 LLM 编造药品规格** |
| **`consult -> billing`** | `CreateOrder` | `1s` | 1 次 | `prescription_id` | 同一处方重复调用返回已建 `order_no`；失败时**不保存本轮会话快照**（保留在 `S1_CONSULTING` Checkpoint）并透传错误码，患者重发上一句即可重试 |
| **`billing -> pharmacy`** | `DispenseDrugs` | `1s` | 1 次（仅超时） | `order_no` | 1. 返回确定性业务拒绝（`40902` 库存不足，或 `40001` 药品停售/不存在）→ **立即调 `pay-mock /refund` 退款并置 `REFUNDED`**（若极端退款调用异常则记错误日志返 `50001`，不引入后台退款补偿状态）<br>2. 网络超时 / `50001` 等结果未知 → **置单 `DISPENSE_PENDING`**，后续按同 `order_no` 幂等补发，严禁直接退款 |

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
    1: list<string> drug_names      // 最多 20 个标准通用名（由 consult System Prompt 注入院内标准药名白名单对齐，药房仅做精确 O(1) 匹配）
}

struct QueryDrugSpecsResp {
    1: base.BaseResp base           // Redis不可用/未预热必须返回 code=50301
    2: list<DrugSpecInfo> drugs     // 凡命中 name_idx 的记录（含 stock==0 缺货或 status==0 停售）均原样返回，供 consult 引导 LLM 换药或转仅医嘱；仅药名完全不存在时不包含在列表中
}

struct DispenseItem {
    1: i64 drug_id
    2: i32 boxes                    // 购买盒数，必须 >= 1
}

struct DispenseDrugsReq {
    1: string order_no              // 必填非空，幂等键（事务内首句先 INSERT dispense_orders 抢唯一键锁防超时重试误返 40902）
    2: string prescription_id       // 必填非空（为空返 40001），关联处方号
    3: list<DispenseItem> items     // 非空且禁止重复 drug_id（违者返 40001）；抢单成功后按 drug_id ASC 排序扣减防死锁
}

struct DispenseDrugsResp {
    1: base.BaseResp base           // 库存不足返回 40902；药品停售/不存在/参数非法返回 40001
    2: string pickup_code           // 线下自动化取药码，如 "PICK-8A9K2M"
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
    // [业务包2实现] DB 原子扣库存 + 幂等发取药码 + 调架构组缓存同步钩子
    DispenseDrugsResp DispenseDrugs(1: DispenseDrugsReq req)
    // [业务包2实现] 管理端补货/上下架 + 调架构组缓存同步钩子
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

struct CreateOrderReq {
    1: string prescription_id       // 幂等键（唯一约束）
    2: string session_id
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents       // 由 consult 按药房实时单价汇总传入；billing 校验 > 0、items 非空且无重复 drug_id
}

struct CreateOrderResp {
    1: base.BaseResp base
    2: string order_no              // ORD_xxx
    3: i64 total_amount_cents
    4: string status                // UNPAID / PAYING / PAID / DISPENSE_PENDING / REFUNDED / FAILED
}

struct PayOrderReq {
    1: string order_no              // 幂等键
    2: string patient_id            // 校验归属权，防越权支付他人订单（不匹配返 40101）
    3: string channel               // 枚举: "mockpay" / "alipay" / "wxpay"
}

struct OrderResp {
    1: base.BaseResp base
    2: string order_no
    3: string prescription_id
    4: i64 total_amount_cents
    5: string status                // UNPAID / PAYING / PAID / DISPENSE_PENDING / REFUNDED / FAILED
    6: string channel
    7: string channel_trade_no      // 三方渠道流水号
    8: string pickup_code           // 仅 status == "PAID" 时非空
    9: i64 paid_at_ms               // 未支付时为 0
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id            // 校验归属权（不匹配返 40101）
}

service BillingService {
    CreateOrderResp CreateOrder(1: CreateOrderReq req)
    // 状态机重入约定（满足 下游最坏6s < 网关超时8s < PAYING租约12s）：
    // - UNPAID / FAILED（或 status=="PAYING" 且 updated_at_ms 距今 > 12000ms 的超时残留单）：
    //   先在 DB 原子条件更新为 PAYING（并发抢占失败返 40901），再调三方扣款；
    //   若调 /mockpay/charge 超时或返回 FAILED（尚未进入发药环节），立即将状态置回 FAILED（因 /charge 对 SUCCESS 按 order_no 幂等，重试安全）；
    //   若扣款成功但调 DispenseDrugs 超时/50001，置为 DISPENSE_PENDING 并同步落库 channel、channel_trade_no、paid_at_ms；
    //   若药房返回 40902/40001 触发退款成功，置为 REFUNDED 并落库 fail_code（40902 或 40001）；
    // - PAID：直接幂等返回 code=0 与已有 pickup_code；
    // - DISPENSE_PENDING：跳过三方扣款，直接按同 order_no 幂等重调 pharmacy.DispenseDrugs 补发取药码；
    // - REFUNDED：幂等返回落库的 fail_code（40902 或 40001）及 status="REFUNDED"。
    OrderResp PayOrder(1: PayOrderReq req)
    OrderResp GetOrder(1: GetOrderReq req)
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
}

struct ExamAdviceDTO {
    1: string preliminary_judgment  // 初步判断
    2: list<string> suggested_exams // 建议线下检查项目
    3: string advice                // 注意事项与复诊指引
}

struct StartSessionReq {
    1: string patient_id
    2: string chief_complaint       // 必填非空（<= 2000 字符），患者开诊首句主诉；为空直接返回 40001
    3: list<ExamItemResult> initial_exams // 可选，患者开诊自带的外部检查报告
}

struct ChatReq {
    1: string session_id
    2: string patient_id            // 校验会话归属权（不匹配返 40101）
    3: string message               // 患者回复文本（非空，<= 2000 字符）；仅允许当前处于 S1_CONSULTING 的会话调用，其余状态返 40001
}

struct SubmitExamResultReq {
    1: string session_id
    2: string patient_id            // 校验会话归属权（不匹配返 40101）
    3: list<ExamItemResult> exam_results // 非空；仅允许当前处于 S1_CONSULTING 或 S_WAIT_EXAM 的会话调用，其余状态返 40001
}

struct ConsultStepResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state             // 枚举见第 7 节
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

struct MessageItem {
    1: i32 turn_no
    2: string role                  // "patient" / "assistant" / "tool" / "exam_upload"
    3: string fsm_state
    4: string content
    5: string tool_call_json        // 可为空
    6: i64 created_at_ms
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
    9: optional string pickup_code  // 仅 S5_PAID_DISPENSED 时非空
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
| `consult.events` | `consult`、`billing` | `record` | `session_id` | 异步归档问答轮次、检查报告、检查建议、电子处方、缴费取药完成态 |

*(注：药房写库后的 Redis 缓存最终一致补偿由 `pharmacy` 进程内后台协程直接每 `1s` 轮询同库 `outbox_events` 重放版本号 Lua 脚本完成，无需额外绕行 Kafka Topic，详见 [`infra/pharmacy-redis-cache.md`](./infra/pharmacy-redis-cache.md)。)*

### 4.2 `consult.events` 统一消息信封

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

> **消费幂等硬规则**：由于单条 `SESSION_TURN` 或 `EXAM_UPLOADED` 事件包含多行明细，**严禁在 `consult_messages.event_id` 上建单列唯一索引**（会导致同轮 AI 回复/工具调用在 `INSERT IGNORE` 时被静默丢弃）。`record` 服务消费 `consult.events` 时，必须在同一 MySQL 事务入口写入幂等表 `processed_events (event_id PK, event_type, created_at)` 判重（若 `Duplicate entry` 直接跳过并返回 `nil`），同事务落库业务明细表。

### 4.3 五类 `event_type` 的 `payload` 定义

> **跨进程乱序防护与投递时机铁律**：
> 1. **全部使用 `UPSERT` + 终态单调不倒退**：由于 `consult` 与 `billing` 为两个独立 Producer 进程，`record` 消费**全部 5 类事件**写 `consult_sessions` 时，一律采用 `INSERT INTO consult_sessions ... ON DUPLICATE KEY UPDATE`（各明细表禁建物理外键）；当已有 `fsm_state` 处于终态（`S5_PAID_DISPENSED` / `S4_COMPLETED` / `S_EMERGENCY`）时，`CASE WHEN` **不得将 `fsm_state` 倒退回写为非终态**，仅补齐明细表与 `diagnosis`/`advice`/`pickup_code` 字段。
> 2. **成功后统一投递**：`consult` 在单轮执行期间暂存待发事件（含 `EXAM_UPLOADED`），**仅当本轮完整执行成功且 `SessionStore.Save`（或终态完结）成功后才统一调 `PublishConsultEvent`**；半途因 `50301` 或 `CreateOrder` 失败中断的轮次禁止发出任何事件，防止患者重试产生重复检查报告。

| `event_type` | 发送方 | `payload` 结构体（见 §4.4） | `record` 消费落库动作 |
|---|---|---|---|
| `SESSION_TURN` | `consult` | `SessionTurnPayload`（`StartSession` 首轮固定 `turn_no=1`） | 按固定顺序拆行写入 `consult_messages`；`UPSERT consult_sessions`（若新状态离开 `S_WAIT_EXAM` 则同步置 `snapshot_json = NULL`） |
| `EXAM_UPLOADED` | `consult` | `ExamUploadedPayload`（`StartSession` 带 `initial_exams` 时在本轮成功后一并发送） | 写入 `exam_reports` 表（供以后就诊自动预读）+ 记 1 条 `role="exam_upload"` 消息（`content` 存 `Exams` JSON 字符串） |
| `EXAM_ADVISED` | `consult` | `ExamAdvisedPayload` | `UPSERT consult_sessions`：若非终态则置 `fsm_state = "S_WAIT_EXAM"`，写入 `exam_advice_json` 与 `snapshot_json`（供挂起后跨小时调 `GetSessionSnapshot` 恢复） |
| `PRESCRIPTION_ISSUED` | `consult` | `PrescriptionIssuedPayload` | 写入 `prescriptions` 表（`session_id UNIQUE`，含 `total_amount_cents`）；`UPSERT consult_sessions` 写入 `diagnosis`/`advice` 并置 `snapshot_json = NULL`，若非终态则置 `fsm_state = "S4_WAIT_PAY"` |
| `SESSION_CLOSED` | `consult` 或 `billing` | `SessionClosedPayload`（区分 `S4_COMPLETED` / `S_EMERGENCY` 与 `S5_PAID_DISPENSED`） | `UPSERT consult_sessions` 置为终态并置 `snapshot_json = NULL`（`S4_COMPLETED`/`S_EMERGENCY` 写入 `diagnosis`/`advice`；`S5_PAID_DISPENSED` 写入 `pickup_code`，若 `prescriptions` 已到则同步关联 `diagnosis`） |

### 4.4 `consult.events` 强类型 Go Payload 定义（`pkg/contract/events.go`）

> **强类型序列化铁律**：`consult`、`billing` 生产事件与 `record` 消费事件必须直接引用 `pkg/contract` 中的以下结构体进行 JSON 编解码，**严禁各组手写 `map[string]any` 拼装导致字段名漂移**。

```go
package contract

// 1. SESSION_TURN (consult -> record)
type ToolCallAudit struct {
    ToolName      string `json:"tool_name"`
    ArgumentsJSON string `json:"arguments_json"`
    ResultJSON    string `json:"result_json,omitempty"`
}

type SessionTurnPayload struct {
    TurnNo         int32           `json:"turn_no"`         // StartSession 固定从 1 开始递增
    FSMState       string          `json:"fsm_state"`       // 本轮结束时的状态
    ActionKind     string          `json:"action_kind"`     // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / EMERGENCY
    UserMsg        string          `json:"user_msg"`        // 患者输入文本（纯传报告触发时可为空）
    AssistantReply string          `json:"assistant_reply"` // 展示给患者的自然语言回复
    ToolCalls      []ToolCallAudit `json:"tool_calls,omitempty"`
}
// record 拆行写入 consult_messages 的固定顺序：
// ① UserMsg != "" -> 记 1 行 role="patient", content=UserMsg
// ② 遍历 ToolCalls -> 每项记 1 行 role="tool", content=tc.ToolName, tool_call_json=marshal(tc)
// ③ AssistantReply != "" -> 记 1 行 role="assistant", content=AssistantReply

// 2. EXAM_UPLOADED (consult -> record)
type ExamItemPayload struct {
    ExamName   string `json:"exam_name"`
    Summary    string `json:"summary"`
    ReportedAt string `json:"reported_at"` // YYYY-MM-DD
}

type ExamUploadedPayload struct {
    TurnNo int32             `json:"turn_no"`
    Exams  []ExamItemPayload `json:"exams"`
}

// 3. EXAM_ADVISED (consult -> record，字段名与 consult.thrift ExamAdviceDTO 严格一致)
type ExamAdvicePayload struct {
    PreliminaryJudgment string   `json:"preliminary_judgment"`
    SuggestedExams      []string `json:"suggested_exams"`
    Advice              string   `json:"advice"`
}

type ExamAdvisedPayload struct {
    ExamAdvice   ExamAdvicePayload `json:"exam_advice"`
    SnapshotJSON string            `json:"snapshot_json"` // SessionSnapshot JSON，供 GetSessionSnapshot 原样返回
}

// 4. PRESCRIPTION_ISSUED (consult -> record，字段名与 consult.thrift PrescriptionDTO 严格一致)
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
    PrescriptionID   string                    `json:"prescription_id"`
    Diagnosis        string                    `json:"diagnosis"`
    Basis            string                    `json:"basis"`
    Items            []PrescriptionItemPayload `json:"items"`
    Advice           string                    `json:"advice"`
    PayOrderNo       string                    `json:"pay_order_no"`
    TotalAmountCents int64                     `json:"total_amount_cents"`
}

type PrescriptionIssuedPayload struct {
    Prescription PrescriptionPayload `json:"prescription"`
}

// 5. SESSION_CLOSED (consult 或 billing -> record 共用)
type SessionClosedPayload struct {
    FinalState     string `json:"final_state"`               // S4_COMPLETED / S_EMERGENCY / S5_PAID_DISPENSED
    Diagnosis      string `json:"diagnosis,omitempty"`       // consult 发送时必填
    Advice         string `json:"advice,omitempty"`          // consult 发送时必填
    OrderNo        string `json:"order_no,omitempty"`        // billing 发送时必填
    PrescriptionID string `json:"prescription_id,omitempty"` // billing 发送时必填
    PickupCode     string `json:"pickup_code,omitempty"`     // billing 发送时必填
}
```

---

## 5. 架构组注入接口、同源药典与业务包构造边界

### 5.1 架构组注入给业务组的 Go 公共契约（`pkg/errno`、`pkg/idgen`、`pkg/contract`）

业务组**禁止直接操作 `go-redis` 或 `franz-go`**，统一依赖以下冻结签名的公共包（单测直接注入内存 Mock）：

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
// 预定义导出哨兵变量（均为 Errno 类型，详见 §6）：
// OK, ErrInvalidParam, ErrUnauthorized, ErrNotFound, ErrSessionBusy,
// ErrInsufficientStock, ErrRateLimited, ErrInternal, ErrCacheUnavailable, ErrUpstreamTimeout

// [pkg/idgen] 统一带业务前缀 ID 生成器
func NewSessionID() string      // "SES_..."
func NewPrescriptionID() string // "RX_..."
func NewOrderNo() string        // "ORD_..."
func NewEventID() string        // "EVT_..."
func NewReportID() string       // "RPT_..."
func NewPickupCode() string     // "PICK-xxxxxx"（6 位大写字母数字）

// [pkg/contract] 公共领域模型与错误哨兵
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

// 注意：Lua 脚本会全量刷新 Redis Hash 的 7 个字段，因此写库事务内必须查询完整药品行填充全部字段，严禁留空！
type DrugSnapshot struct {
    DrugID         int64  `json:"drug_id"`
    Name           string `json:"name"`
    Spec           string `json:"spec"`
    UnitPriceCents int64  `json:"unit_price_cents"`
    Stock          int32  `json:"stock"`
    Status         int32  `json:"status"`
    DataVersion    int64  `json:"data_version"`
}

// 1. 注入给业务包 1 (service/consult) —— 屏蔽 Redis 序列化、TTL、熔断与分布式锁
type SessionStore interface {
    Load(ctx context.Context, sessionID string) (*SessionSnapshot, error) // Redis中不存在返回 ErrSessionNotFound；Redis故障熔断返回 ErrCacheUnavailable(50301)
    Save(ctx context.Context, snap *SessionSnapshot) error                // Redis故障返回 50301
}

type SessionLocker interface {
    // 非阻塞加锁（TTL >= 25s，严格大于网关 15s 超时）；抢锁失败返回 ErrSessionBusy(40901)；Redis故障返回 50301
    TryLock(ctx context.Context, sessionID string) (unlock func(), err error)
}

// 2. 同时注入给业务包 1 (service/consult) 与业务包 3 (service/billing) —— 异步投递归档事件
// 注：发送失败由底层记录错误日志/补偿，业务层不应因归档事件投递抖动回滚患者主流程响应。
type EventPublisher interface {
    PublishConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}

// 3. 注入给业务包 2 (service/pharmacy 写路径) —— 屏蔽 Redis Lua 与 Outbox 细节
type DrugCacheSyncer interface {
    // 事务内调用：在同一个 sqlx.Tx 中以 biz_key = "{drug_id}:{data_version}" 写入 outbox_events 保证最终一致
    RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d DrugSnapshot) error
    // 事务提交后调用：立即尝试执行 Lua 版本号同步（失败仅记日志，由 Outbox 后台兜底，不阻断主响应）
    SyncAfterCommit(ctx context.Context, d DrugSnapshot)
}

// 4. 业务包 4 (service/record) 只需实现此接口，由架构组挂接到 Kafka Consumer
type ConsultEventHandler interface {
    HandleConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}
```

### 5.2 同源标准药名与过敏禁忌静态表（`pkg/drugcatalog`）

为保证 **业务包 1（Prompt 药名白名单 + 处方过敏史拦截）**、**业务包 2（药房 MySQL 种子数据）** 与 **业务包 4（测试患者过敏史种子数据）** 零沟通严格对齐，在 `pkg/drugcatalog` 中维护唯一静态药品清单：

```go
package drugcatalog

type CatalogItem struct {
    DrugID                   int64
    Name                     string   // 标准通用名（包1注入Prompt白名单；包2写入drugs表与Redis name_idx）
    Spec                     string   // 每盒规格，如 "0.25g*24粒/盒"
    UnitPriceCents           int64    // 单盒价格（分）
    InitialStock             int32    // 初始库存盒数
    ContraindicatedAllergens []string // 禁忌过敏原标准词，如 ["青霉素"]、["头孢"]、["磺胺"]（解决如“青霉素过敏禁开阿莫西林胶囊”的确定性拦截）
}
```

- **固定联调测试患者 ID 约定**（供包 4 `cmd/seed-records` 与包 5 `consultcli` 零沟通对齐）：
  - `P10001`：典型高危档案患者（含 `"青霉素"` 过敏史、高血压/糖尿病慢病史、近期历史诊断及已有血常规检查报告）；
  - `P10002`：无过敏史、无慢病的普通成年患者；
  - 新患者（任意未预设 ID，如 `P99999`）：用于验证 `GetPatientMedicalRecord` 无档案返回 `code=0` 空档案首诊。
- **`past_diagnoses` 聚合口径**：`record.GetPatientMedicalRecord` 固定按 `SELECT diagnosis FROM consult_sessions WHERE patient_id = ? AND diagnosis != '' ORDER BY created_at DESC LIMIT 5` 查询（处方开出 `PRESCRIPTION_ISSUED` 或仅医嘱完结 `SESSION_CLOSED` 落库后立即可读）。

### 5.3 四个后端业务包“闭门开发”标准构造函数边界

各业务组员仅需实现本包 Handler/Biz，所有跨服务依赖均通过构造函数注入接口（本地 `go test` 直接传 Mock，无需启动外部微服务或中间件容器）：

- **业务包 1（`service/consult/{openaicompat,engine,fsm,biz,handler}`，不含架构组的 `store/`）**：Handler 入口强制加 `context.WithTimeout(ctx, 14*time.Second)` 硬超时兜底（严防慢 LLM 超过 `25s` 锁 TTL 后覆写快照）；注入 `RecordClient`（`GetPatientMedicalRecord`、`GetSessionSnapshot`）、`PharmacyClient`（`QueryDrugSpecs`）、`BillingClient`（`CreateOrder`）、`contract.SessionStore`、`contract.SessionLocker`、`contract.EventPublisher`、`LLMClient` → 交付 `ConsultService` 3 个 RPC。
- **业务包 2（`service/pharmacy/{dal,biz}` 写侧）**：`service/pharmacy/handler` 由架构组统一组装，`migrations/pharmacy/000001_outbox.up.sql` 由架构组 M0 预置；包 2 从 `000002` 起建 `drugs`/`dispense_orders` 表，并在 `service/pharmacy/biz` 导出固定签名 `NewDrugWriter(db *sqlx.DB, syncer contract.DrugCacheSyncer) *DrugWriter`（实现与 Kitex 同签名的 `DispenseDrugs`、`UpdateDrugStock` 方法）+ 独立进程 `cmd/seed-drugs`。
- **业务包 3（`service/billing`）**：注入 `*sqlx.DB`、`PharmacyClient`（`DispenseDrugs`）、`payMockBaseURL`、`contract.EventPublisher` → 交付 `BillingService` 3 个 RPC + 独立进程 `cmd/pay-mock`。
- **业务包 4（`service/record`）**：注入 `*sqlx.DB` → 交付 `RecordService` 4 个读 RPC + `contract.ConsultEventHandler` 落库实现 + 独立进程 `cmd/seed-records`。

---

## 6. 统一错误码与跨服务传播规范（`pkg/errno`）

| 错误码 | 常量名 | 网关 HTTP 码 | 产生方 | 下游消费方处理规则 |
|---:|---|---:|---|---|
| `0` | `OK` | `200` | 全部 | 成功 |
| `40001` | `ErrInvalidParam` | `400` | 全部 | 参数缺失/越界/状态不允许操作，直接透传前端 |
| `40101` | `ErrUnauthorized` | `401` | `gateway`/`consult`/`billing`/`record` | Token 无效，或下游校验会话/订单 `patient_id` 归属权不匹配 |
| `40401` | `ErrNotFound` | `404` | `consult`/`pharmacy`/`billing`/`record` | 会话、药品、订单或记录不存在（注：查新患者病历不报 404，返回空病历） |
| `40901` | `ErrSessionBusy` | `409` | `consult`/`billing` | 同一会话分布式锁冲突或同一订单并发支付冲突，直接透传前端提示“请勿重复提交” |
| `40902` | `ErrInsufficientStock` | `409` | `pharmacy` | `billing` 收到 `40902`（或 `40001` 药品停售）后**必须自动触发三方退款**，并将订单改为 `REFUNDED` 后连同错误码与 `OrderResp` 返回给前端 |
| `42901` | `ErrRateLimited` | `429` | `gateway` | 令牌桶限流或慢接口舱壁打满，附带 `Retry-After` 头 |
| `50001` | `ErrInternal` | `500` | 全部 | 未预期内部错误，记录完整日志，前端只返回脱敏提示 |
| `50301` | `ErrCacheUnavailable` | `503` | `pharmacy`/`consult` | **Redis 崩溃熔断或重启未预热（Fail-Fast）**；`consult` 查药收到后立即返回 `code=50301` + `ConsultStepResp{fsm_state:"S_BUSY", action_kind:"BUSY"}`（**不覆写 Redis 原快照**），**严禁回源 DB 或让 LLM 编造结果** |
| `50401` | `ErrUpstreamTimeout` | `504` | `consult`/`billing` | 大模型或三方支付渠道超时 |

---

## 7. 标准枚举值字典（全项目大小写严格一致）

- **`fsm_state`**：`S0_LOAD_RECORD`、`S1_CONSULTING`、`S_WAIT_EXAM`、`S2_QUERY_DRUG`、`S3_PRESCRIBE`、`S4_WAIT_PAY`、`S4_COMPLETED`、`S5_PAID_DISPENSED`、`S_BUSY`、`S_EMERGENCY`
- **`action_kind`**：`ASK`、`ADVISE_EXAM`、`PRESCRIBE`、`ADVICE_ONLY`、`BUSY`、`EMERGENCY`
- **`billing.status`**：`UNPAID`、`PAYING`、`PAID`、`DISPENSE_PENDING`、`REFUNDED`、`FAILED`
- **`billing.channel`**：`mockpay`、`alipay`、`wxpay`
- **`record.role`**：`patient`、`assistant`、`tool`、`exam_upload`

---

## 8. 外部 HTTP 契约（对外网关 & 模拟三方支付）

### 8.1 网关统一 JSON 包体（沿用 `pay-system` 风格）

```json
{
  "code": 0,
  "msg": "ok",
  "request_id": "req_7f8a9b0c1d2e",
  "data": {}
}
```

- **患者口鉴权头（`:8080`）**：首版统一固定为 `X-Patient-Id: P10001`（缺失或为空直接由网关返回 `40101`；由网关解析后统一通过 `metainfo` 透传 `x-patient-id` 给下游 RPC，并**强制覆盖下游 RPC Req 中的 `patient_id` 字段**，严禁信任客户端 JSON Body 传入的 `patient_id`）。
- **管理口鉴权头（`:8090`）**：统一固定为 `Authorization: Bearer <ADMIN_TOKEN>`（缺失或不匹配返回 `40101`）。
- **`data` 序列化约定**：统一使用 `snake_case` JSON 字段，网关组装响应时**剥离 Thrift `*Resp` 内部的 `base` 字段**（避免与顶层 `code`/`msg` 重复）；当 `code != 0` 且下游返回了有效业务状态（如 `40902` 自动退款后的 `OrderResp`、`50301` 药房熔断时的 `ConsultStepResp{fsm_state:"S_BUSY"}`）时 `data` 原样保留，其余纯错误场景 `data` 为 `null`。

### 8.2 网关对外 HTTP 端点清单

| 端口 | Method & Path | 核心 Request Body（JSON） | 成功 `data` 对应 Thrift Struct |
|---|---|---|---|
| `:8080` | `POST /v1/consult/sessions` | `{"chief_complaint":"发烧两天","initial_exams":[]}` | `consult.ConsultStepResp` |
| `:8080` | `POST /v1/consult/sessions/:id/chat` | `{"message":"最高38.5度，嗓子疼"}` | `consult.ConsultStepResp` |
| `:8080` | `POST /v1/consult/sessions/:id/exam-results` | `{"exam_results":[{"exam_name":"血常规","summary":"WBC 13.5","reported_at":"2026-12-17"}]}` | `consult.ConsultStepResp` |
| `:8080` | `POST /v1/billing/orders/:order_no/pay` | `{"channel":"mockpay"}` | `billing.OrderResp`（含 `pickup_code`） |
| `:8080` | `GET /v1/billing/orders/:order_no` | — | `billing.OrderResp` |
| `:8080` | `GET /v1/consult/sessions/:id` | — | `record.GetSessionDetailResp`（异步归档最终一致） |
| `:8080` | `GET /v1/records/me?limit=20&offset=0` | — | `record.ListPatientRecordsResp` |
| `:8090` | `PUT /admin/drugs/:drug_id/stock` | `{"stock":100,"status":1}` | `pharmacy.UpdateDrugStockResp` |
| `:8090` | `POST /admin/cache/warmup` | `{}` | `pharmacy.TriggerWarmupResp` |

### 8.3 `billing -> pay-mock` 三方模拟支付 HTTP 契约（独立进程 `:9080`）

> **部署与超时约定**：`cmd/pay-mock` 在 `deploy/docker-compose.yml` 中作为**独立容器进程（`:9080`）**运行（支持通过环境变量或管理接口切换正常成功 / 扣款失败 / 慢响应超时，服务压测与超时演练）。`billing` 调用 `pay-mock` 的 HTTP Client 超时统一设为 **`2s`（0 次重试）**，确保叠加 `pharmacy.DispenseDrugs`（`1s` × 最多 2 次）及缺货退款（`2s`）后最坏串行耗时 `6s` 严格处于网关 `PayOrder` 的 **`8s`** 超时与 **`12s`** `PAYING` 租约预算内；`/mockpay/refund` 为无状态幂等高可用接口（不额外引入后台退款补偿任务）。

1. **实时扣款**：`POST /mockpay/charge`
   - Request：`{"order_no": "ORD_xxx", "amount_cents": 3500, "subject": "无人医院处方缴费"}`
   - Response：`{"status": "SUCCESS", "channel_trade_no": "MOCK_9928172", "fail_reason": ""}`（`status` 为 `SUCCESS` / `FAILED`；**仅对已 `SUCCESS` 的 `order_no` 幂等返回原成功流水**，前次为 `FAILED` 时允许患者重试支付重新扣款）
2. **缺货/停售原路退款**：`POST /mockpay/refund`
   - Request：`{"order_no": "ORD_xxx", "channel_trade_no": "MOCK_9928172", "amount_cents": 3500, "reason": "药房库存不足"}`
   - Response：`{"status": "REFUNDED", "refund_trade_no": "MOCK_RF_110293"}`（按 `order_no` 幂等）
3. **压测与单测故障注入控制口**（供架构组 M2 压测切换渠道表现，不侵入业务参数）：`POST /admin/mockpay/mode`
   - Request：`{"mode": "SUCCESS", "delay_ms": 0}`（`mode` 支持 `"SUCCESS"` 正常成功 / `"FAIL"` 模拟余额不足失败 / `"TIMEOUT"` 模拟超慢响应；默认 `"SUCCESS", 0`；**注意：故障模式与延迟仅作用于 `/mockpay/charge`，`/mockpay/refund` 始终立即返回 `REFUNDED`**）
   - Response：`{"ok": true, "mode": "SUCCESS", "delay_ms": 0}`
