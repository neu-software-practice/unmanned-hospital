# 业务模块 4：电子病历预读、个人档案手动保存与图文归档中心（`service/record`）

> **一句话职责**：维护患者**个人基础健康档案（支撑前端首次提醒 1 次 + 显式手动保存）**；开诊前向 AI 提供过敏史/慢病/历史诊断/检查报告预读，以及诊中实时过敏史同步；提供跨小时检查挂起快照恢复；后台消费 Kafka 事件幂等归档**图文对话（含 `media_ids`）**、检查单、处方与取药/退单终态。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4~§3.5`、`§4`、`§5~§7`）

---

## 1. 职责边界（你管什么 vs 不用管什么）

- **你的代码领地（仅修改以下目录）**：
  - `service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/`
- **你完全不用操心的部分**：
  - **零下游微服务调用**：不调任何其他服务的 RPC；
  - **不存原始图片字节、不写 Kafka 连接管理**：图片本身在网关共享卷，你只存轻量 `media_ids_json` 字符串数组；Kafka Consumer 由架构组挂接你的 `HandleConsultEvent(ctx, evt)` 函数。

---

## 2. 交付产物 A：`RecordService` 6 个 RPC（`idl/record.thrift`）

1. **`GetPatientProfile(ctx, req)`（前端首次建档判断 + `consult` S3 实时过敏史同步）**：
   - 查询 `patient_profiles`：
     - **若存在记录**：返回 `code = 0` 且 **`is_initialized = true`** 及保存的 `age, gender, allergies, chronic_diseases`；
     - **若不存在记录（从未保存过的新患者，如 `P99999`）**：**必须返回 `code = 0` 且 `is_initialized = false`**（其余为空/默认值，严禁返 `40401`），供前端判断是否触发首次填写提醒。
2. **`UpsertPatientProfile(ctx, req)`（前端点击“保存档案”按钮时调用）**：
   - 参数基础校验（`age >= 0 && age <= 150`，`gender` 为 `"M"|"F"|"UNKNOWN"`）；
   - `INSERT INTO patient_profiles ... ON DUPLICATE KEY UPDATE`，返回 `is_initialized = true` 的最新 `PatientProfileDTO`。
3. **`GetPatientMedicalRecord(ctx, req)`（开诊 `S0` 聚合预读）**：
   - 聚合 `patient_profiles` + `consult_sessions`（`WHERE patient_id=? AND diagnosis != '' ORDER BY created_at DESC LIMIT 5` 作为 `past_diagnoses`）+ `exam_reports`（最近 10 条）；新患者无记录返 `code=0` 空结构。
4. **`GetSessionDetail(ctx, req)`（单次图文就诊归档详情）**：
   - 查 `consult_sessions`（不存在返 `40401`；`patient_id` 不符返 `40101`）；
   - 查 `consult_messages`（按 `id ASC` 组装 `messages`，反序列化每行的 `media_ids_json` 为 `media_ids` 供前端展示原图）；
   - 组装可选的 `prescription`、`exam_advice` 以及 `diagnosis`、`advice`、`pickup_code`、`order_status`（`UNPAID/PAID/PICKED_UP/REFUNDED`）。
5. **`ListPatientRecords(ctx, req)`**：分页返回 `consult_sessions` 摘要（默认 `limit=20`，上限 `50`）。
6. **`GetSessionSnapshot(ctx, req)`**：校验归属权；不存在或 `snapshot_json` 为空返 `40401`，否则返回 `fsm_state` 与 `snapshot_json`。

---

## 3. 交付产物 B：Kafka 事件幂等消费 `HandleConsultEvent(ctx, evt)`

实现 `contract.ConsultEventHandler`，**单条事件必须在单个 MySQL 事务内完成**：

1. **事务首句入口判重**：`INSERT INTO processed_events (event_id, event_type, created_at) VALUES (...)`；若捕获 MySQL `1062 Duplicate entry` 直接回滚并返回 **`nil`**。
2. **反序列化 `pkg/contract` 6 类强类型 Payload 落库**（写 `consult_sessions` 一律用 `INSERT ... ON DUPLICATE KEY UPDATE`，且用 `CASE WHEN` 保证终态 `S5_PAID_DISPENSED / S4_COMPLETED / S_EMERGENCY` **单调不倒退**）：
   - **`SESSION_TURN`**：
     - 严格 3 步拆行插入 `consult_messages`：① `UserMsg != "" || len(MediaIDs) > 0` → 记 1 行 `role="patient"`, `media_ids_json=marshal(MediaIDs)`；② 遍历 `ToolCalls` → 记 `role="tool"`；③ `AssistantReply != ""` → 记 `role="assistant"`；
     - `UPSERT consult_sessions`（若状态离开 `S_WAIT_EXAM` 则置 `snapshot_json = NULL`）。
   - **`EXAM_UPLOADED`**：写入 `exam_reports`（若有文字项逐条写；纯化验单图片则记 1 条 `exam_name="图片化验单"`, 附 `media_ids_json`）+ 记 1 行 `role="exam_upload"` 消息（含 `media_ids_json`）。
   - **`EXAM_ADVISED`**：`UPSERT consult_sessions` 存 `exam_advice_json` 与 `snapshot_json`，非终态置 `fsm_state="S_WAIT_EXAM"`。
   - **`PRESCRIPTION_ISSUED`**：`UPSERT prescriptions`（含 `total_amount_cents`）；`UPSERT consult_sessions` 写 `diagnosis/advice/order_status=p.PayStatus`、清空 `snapshot_json`（若 `PayStatus == "PAID"` 预存已自动结清，同步置 `fsm_state="S5_PAID_DISPENSED"` 与 `pickup_code`；否则非终态置 `"S4_WAIT_PAY"`）。
   - **`SESSION_CLOSED`**：`UPSERT consult_sessions` 置为终态并清空 `snapshot_json`（`S5_PAID_DISPENSED` 时写 `pickup_code` 与 `order_status="PAID"`）。
   - **`ORDER_STATUS_CHANGED`**：当患者模拟取药（`PICKED_UP`）或手动退单（`REFUNDED`）时，`UPSERT consult_sessions` 更新 `order_status = p.OrderStatus`（保留医疗诊断不删）。

---

## 4. 数据库表与测试患者 Seed（`hospital_record` 库，禁建物理外键）

- **`processed_events`**：`event_id VARCHAR(64) PK`, `event_type VARCHAR(32)`, `created_at TIMESTAMP`
- **`patient_profiles`**：`patient_id VARCHAR(64) PK`, `age INT`, `gender VARCHAR(16)`, `allergies JSON`, `chronic_diseases JSON`, `updated_at_ms BIGINT`
- **`consult_sessions`**：`session_id VARCHAR(64) PK`, `patient_id VARCHAR(64) INDEX`, `fsm_state VARCHAR(32)`, `snapshot_json MEDIUMTEXT NULL`, `diagnosis VARCHAR(255) DEFAULT ''`, `advice TEXT NULL`, `exam_advice_json JSON NULL`, `pickup_code VARCHAR(32) DEFAULT ''`, `order_status VARCHAR(32) DEFAULT ''`, `created_at TIMESTAMP`, `updated_at TIMESTAMP`
- **`consult_messages`**：`id BIGINT AUTO_INCREMENT PK`, `event_id VARCHAR(64) INDEX`（**普通索引，禁建 UNIQUE**）, `session_id VARCHAR(64) INDEX`, `turn_no INT`, `role VARCHAR(32)`, `fsm_state VARCHAR(32)`, `content TEXT`, `media_ids_json JSON NULL`, `tool_call_json JSON NULL`, `created_at_ms BIGINT`
- **`exam_reports`**：`report_id VARCHAR(64) PK`, `patient_id VARCHAR(64) INDEX`, `session_id VARCHAR(64) INDEX`, `exam_name VARCHAR(128)`, `summary TEXT`, `media_ids_json JSON NULL`, `reported_at VARCHAR(16)`, `created_at TIMESTAMP`
- **`prescriptions`**：`prescription_id VARCHAR(64) PK`, `session_id VARCHAR(64) UNIQUE`, `patient_id VARCHAR(64) INDEX`, `diagnosis VARCHAR(255)`, `basis TEXT`, `items_json JSON`, `total_amount_cents BIGINT`, `advice TEXT`, `pay_order_no VARCHAR(64)`, `created_at TIMESTAMP`
- **`cmd/seed-records`**：预置 `P10001`（`age=34, gender="M", allergies=["青霉素"], chronic_diseases=["2型糖尿病"]` + 1 份历史血常规报告）与 `P10002`（`age=26, gender="F", allergies=[], chronic_diseases=[]`）；不预置 `P99999` 供前端演示首次建档弹窗。

---

## 5. 自测验收标准（`go test ./service/record/... -race`）

1. 未建档 `P99999` 调 `GetPatientProfile` 返 `is_initialized=false`，调 `UpsertPatientProfile` 保存后返 `is_initialized=true`；
2. 含 `media_ids` 的 `SESSION_TURN` 与 `EXAM_UPLOADED` 落库后，`GetSessionDetail` 准确还原每条消息的 `media_ids`；
3. 跨进程乱序投递 `ORDER_STATUS_CHANGED(PICKED_UP)`、`SESSION_CLOSED`、`PRESCRIPTION_ISSUED` 后，终态稳定为 `S5_PAID_DISPENSED` 且 `order_status="PICKED_UP"`、`diagnosis` 完整可读。
