# 业务模块 4：电子病历预读、跨小时快照与归档中心（`service/record`）

> **一句话职责**：开诊前向看病大脑提供患者过敏史/慢病/历史诊断/检查报告聚合预读；线下检查跨小时回来时提供挂起记忆恢复；后台消费 Kafka 事件幂等归档对话、检查单与处方，形成“下次看病自动读到上次诊断”的完整数据闭环。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4~§3.5`、`§4`、`§5~§7`）
> **工作量建议**：零下游 RPC 依赖的纯数据服务，边界最干净独立，**工作量中偏轻**。

---

## 1. 职责边界（你管什么 vs 不用管什么）

- **你的代码领地（仅修改以下目录）**：
  - `service/record/`、`cmd/record/`
  - `migrations/record/`
  - `cmd/seed-records/`（独立二进制，初始化测试患者病历）
- **你完全不用操心的部分**：
  - **零下游微服务调用**：不调任何其他服务的 RPC；
  - **不写 Redis / Kafka 底层连接**：Kafka Consumer Group 循环由架构组封装好后直接回调你实现的 `HandleConsultEvent(ctx, evt)` 方法，你只需专注写好 MySQL 读写与单测。

---

## 2. 交付产物 A：`RecordService` 4 个读 RPC（`idl/record.thrift`）

1. **`GetPatientMedicalRecord(ctx, req)`（开诊 `S0` 必调预读）**：
   - 查询 `patient_profiles`（基础信息、过敏史 `allergies`、慢病 `chronic_diseases`）；
   - 查询历史诊断 `past_diagnoses`：固定按 `SELECT diagnosis FROM consult_sessions WHERE patient_id = ? AND diagnosis != '' ORDER BY created_at DESC LIMIT 5`；
   - 查询近期检查报告 `recent_exams`：`SELECT exam_name, summary, reported_at FROM exam_reports WHERE patient_id = ? ORDER BY id DESC LIMIT 10`；
   - **首诊红线**：若该 `patient_id` 在库中没有任何档案记录（如新患者 `P99999`），**必须返回 `BaseResp{Code: 0}` + 空列表（`Age: 0, Gender: "UNKNOWN"`），严禁返回 `40401`**！
2. **`GetSessionDetail(ctx, req)`（单次就诊归档详情）**：
   - 查 `consult_sessions`（不存在返 `40401`；`req.PatientId != row.PatientID` 返 **`40101`**）；
   - 查 `consult_messages`（`WHERE session_id = ? ORDER BY id ASC`）组装 `messages`；
   - 若 `prescriptions` 存在该 `session_id` 记录则填充 `prescription`；若 `exam_advice_json` 非空则反序列化填充 `exam_advice`；同时填充 `consult_sessions` 上的 `diagnosis`、`advice`、`pickup_code` 可选字段。
3. **`ListPatientRecords(ctx, req)`（患者历史就诊列表）**：
   - `limit` 默认 `20`（`<=0` 取 `20`，`>50` 截断为 `50`），`offset >= 0`；按 `created_at DESC` 查询该患者的 `consult_sessions` 摘要列表（`diagnosis_summary` 取 `diagnosis` 列）。
4. **`GetSessionSnapshot(ctx, req)`（`S_WAIT_EXAM` 跨小时恢复）**：
   - 查 `consult_sessions`（不存在返 `40401`；`patient_id` 不匹配返 **`40101`**）；
   - 若 `snapshot_json` 为 `NULL` 或空字符串，返回 **`40401`**；否则返回 `fsm_state` 与 `snapshot_json`。

---

## 3. 交付产物 B：Kafka 事件幂等消费实现 `HandleConsultEvent(ctx, evt)`

实现 `contract.ConsultEventHandler` 接口，**所有事件处理必须在单个 MySQL 事务内完成**：

### 3.1 事务第 1 步：统一入口判重（防重投重复落库）
- 执行 `INSERT INTO processed_events (event_id, event_type, created_at) VALUES (?, ?, ...)`；
- 若捕获 MySQL `1062 Duplicate entry`：说明该事件已消费过，直接回滚事务并返回 **`nil`**（消费成功跳过）。

### 3.2 事务第 2 步：按 `evt.EventType` 强类型反序列化落库
统一使用 `pkg/contract` 中的强类型 Payload 结构体（详见 [SSOT §4.4](../cross-service-interface-spec.md#44-consultevents-强类型-go-payload-定义pkgcontracteventsgo)）。
> **跨进程防乱序铁律**：由于 `consult` 与 `billing` 为两个独立进程发消息，`billing` 的 `SESSION_CLOSED` 可能先于 `consult` 的事件到达！因此**全部 5 类事件写 `consult_sessions` 一律使用 `INSERT INTO consult_sessions ... ON DUPLICATE KEY UPDATE`**，并在更新 `fsm_state` 时使用 `CASE WHEN fsm_state IN ('S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY') THEN fsm_state ELSE VALUES(fsm_state) END` **严防终态倒退**！

1. **`SESSION_TURN`（`contract.SessionTurnPayload`）**：
   - 严格按固定 3 步顺序拆行插入 `consult_messages`：
     ① 若 `UserMsg != ""` → 插入 1 行 `role="patient", content=UserMsg`；
     ② 遍历 `ToolCalls` → 每项插入 1 行 `role="tool", content=tc.ToolName, tool_call_json=marshal(tc)`；
     ③ 若 `AssistantReply != ""` → 插入 1 行 `role="assistant", content=AssistantReply`。
   - `UPSERT consult_sessions` 更新 `fsm_state`（若 `FSMState != "S_WAIT_EXAM"`，同步置 `snapshot_json = NULL` 防旧快照复活）。
2. **`EXAM_UPLOADED`（`contract.ExamUploadedPayload`）**：
   - 遍历 `Exams` 逐行插入 `exam_reports`（`report_id` 用 `idgen.NewReportID()`）；
   - 插入 1 行 `consult_messages`（`role="exam_upload"`, `turn_no=p.TurnNo`, `content=marshal(p.Exams)`）；
   - `UPSERT consult_sessions` 确保会话主行存在。
3. **`EXAM_ADVISED`（`contract.ExamAdvisedPayload`）**：
   - `UPSERT consult_sessions`：非终态时置 `fsm_state = "S_WAIT_EXAM"`，写入 `exam_advice_json = marshal(p.ExamAdvice)` 与 `snapshot_json = p.SnapshotJSON`。
4. **`PRESCRIPTION_ISSUED`（`contract.PrescriptionIssuedPayload`）**：
   - `INSERT INTO prescriptions ... ON DUPLICATE KEY UPDATE`（含 `total_amount_cents`）；
   - `UPSERT consult_sessions`：写入 `diagnosis = p.Prescription.Diagnosis`、`advice = p.Prescription.Advice`、置 `snapshot_json = NULL`，非终态时置 `fsm_state = "S4_WAIT_PAY"`。
5. **`SESSION_CLOSED`（`contract.SessionClosedPayload`）**：
   - 若 `FinalState` 为 `"S4_COMPLETED"` 或 `"S_EMERGENCY"`：`UPSERT consult_sessions` 强制置 `fsm_state = p.FinalState`、写入 `diagnosis` 与 `advice`、置 `snapshot_json = NULL`；
   - 若 `FinalState` 为 `"S5_PAID_DISPENSED"`：先尝试查 `SELECT diagnosis, advice FROM prescriptions WHERE session_id = ?`（若 `PRESCRIPTION_ISSUED` 尚未到达查不到也没关系，后到的 `PRESCRIPTION_ISSUED` 会补写 `diagnosis`/`advice` 且不会回退终态），`UPSERT consult_sessions` 强制置 `fsm_state = "S5_PAID_DISPENSED"`、写入 `pickup_code = p.PickupCode`、置 `snapshot_json = NULL`。

---

## 4. 数据库表与测试患者 Seed 规范（`hospital_record` 库）

### 4.1 6 张核心表（`migrations/record/`，**严禁建立任何物理外键 `FOREIGN KEY`**）
- **`processed_events`**：`event_id VARCHAR(64) PK`, `event_type VARCHAR(32) NOT NULL`, `created_at TIMESTAMP`
- **`patient_profiles`**：`patient_id VARCHAR(64) PK`, `age INT NOT NULL`, `gender VARCHAR(16) NOT NULL`, `allergies JSON NOT NULL`, `chronic_diseases JSON NOT NULL`, `updated_at TIMESTAMP`
- **`consult_sessions`**：`session_id VARCHAR(64) PK`, `patient_id VARCHAR(64) NOT NULL INDEX`, `fsm_state VARCHAR(32) NOT NULL`, `snapshot_json MEDIUMTEXT NULL`, `diagnosis VARCHAR(255) NOT NULL DEFAULT ''`, `advice TEXT NULL`, `exam_advice_json JSON NULL`, `pickup_code VARCHAR(32) NOT NULL DEFAULT ''`, `created_at TIMESTAMP`, `updated_at TIMESTAMP`
- **`consult_messages`**：`id BIGINT AUTO_INCREMENT PK`, `event_id VARCHAR(64) NOT NULL INDEX`（**普通索引，严禁建单列 UNIQUE！**）, `session_id VARCHAR(64) NOT NULL INDEX`, `turn_no INT NOT NULL`, `role VARCHAR(32) NOT NULL`, `fsm_state VARCHAR(32) NOT NULL`, `content TEXT NOT NULL`, `tool_call_json JSON NULL`, `created_at_ms BIGINT NOT NULL`
- **`exam_reports`**：`report_id VARCHAR(64) PK`, `patient_id VARCHAR(64) NOT NULL INDEX`, `session_id VARCHAR(64) NOT NULL INDEX`, `exam_name VARCHAR(128) NOT NULL`, `summary TEXT NOT NULL`, `reported_at VARCHAR(16) NOT NULL`, `created_at TIMESTAMP`
- **`prescriptions`**：`prescription_id VARCHAR(64) PK`, `session_id VARCHAR(64) NOT NULL UNIQUE`, `patient_id VARCHAR(64) NOT NULL INDEX`, `diagnosis VARCHAR(255) NOT NULL`, `basis TEXT NOT NULL`, `items_json JSON NOT NULL`, `total_amount_cents BIGINT NOT NULL`, `advice TEXT NOT NULL`, `pay_order_no VARCHAR(64) NOT NULL`, `created_at TIMESTAMP`

### 4.2 固定测试患者初始化（`cmd/seed-records`）
幂等写入以下固定测试患者（供全组联调与 `consultcli` 直接使用，过敏词与 `pkg/drugcatalog` 严格对齐）：
- **`P10001`**：`age=34, gender="M", allergies=["青霉素"], chronic_diseases=["2型糖尿病"]`，并预置 1 条历史诊断与 1 份历史血常规报告；
- **`P10002`**：`age=26, gender="F", allergies=[], chronic_diseases=[]`（无过敏普通患者）。

---

## 5. 自测验收标准（`go test ./service/record/... -race`）

1. 查询未注册患者 `P99999` 返回 `code=0` 及空切片；查询 `P10001` 准确返回 `"青霉素"` 过敏史；
2. 单条含 `UserMsg + ToolCalls + AssistantReply` 的 `SESSION_TURN` 投递后完整落库 3 行消息，重复投递同一 `event_id` 不会多插任何行；
3. **乱序测试**：对全新 `session_id` 先投递 `billing` 的 `SESSION_CLOSED (S5_PAID_DISPENSED)`，再投递 `consult` 的 `PRESCRIPTION_ISSUED` 与 `SESSION_TURN`——最终 `fsm_state` 稳定为 `S5_PAID_DISPENSED`，`pickup_code` 与 `diagnosis` 均非空，随后调 `GetPatientMedicalRecord` 的 `past_diagnoses` 第一条即为该新诊断。
