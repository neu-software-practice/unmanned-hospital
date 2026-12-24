# 业务模块 4：双端独立认证、医生信息库与图文病历归档中心（`service/record`）

> **一句话职责**：统一承载**患者与医生的双套独立账号密码认证**、**医生信息与主攻领域库（`doctors`）**、**个人过敏/慢病档案（首次提醒 + 纯手动保存）**、**开诊前历史档案与过往就诊记录（`past_visits`）聚合预读**、跨小时快照恢复，以及 Kafka 事件幂等归档闭环。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4~§3.5 record.thrift`、`§4`、`§5`）

---

## 1. 职责边界

- **代码领地**：`service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/`。
- **零下游 RPC 依赖**：纯数据与认证基座服务，不调用任何其他微服务；Kafka 消费连接由架构组封装后回调你的 `HandleConsultEvent(ctx, evt)`。

---

## 2. 交付产物 A：`RecordService` 14 个内聚数据 RPC（`idl/record.thrift`）

### (1) 双端独立账号认证与医生信息库（5 个方法）
1. **`RegisterPatient(username, password)`**：校验用户名非空未重复（重复返 `40001`），`bcrypt` 哈希密码，用 `idgen.NewPatientID()` 生成 `P...` 插入 `patient_profiles`（初始 `is_profile_initialized = 0`），返回 `is_initialized = false`（触发前端首次登录弹窗提示填写过敏/慢病！）。
2. **`AuthPatient(username, password)`**：校验患者账号与 `bcrypt` 密码（失败返 `40101`），返回 `patient_id` 与 `is_initialized`。
3. **`AuthDoctor(username, password)`**：查询 `doctors` 表独立校验医生账号与 `bcrypt` 密码（失败返 `40101`），返回 `DoctorInfoDTO`。
4. **`ListDoctors(online_only)`**：查询医生列表（含科室 `department`、主攻领域数组 `specialties`、`max_concurrent`、`online_status`），供 AI 分诊匹配与患者端展示。
5. **`UpdateDoctorStatus(doctor_id, online_status)`**：医生工作台切换 `[🟢 在线接诊(1) / ⚪ 暂停接诊(0)]`。

### (1.1) 管理端医生档案与主攻标签 CRUD（v3.7）

- 仅注册在运维管理口 `:8090`、校验 `ADMIN_TOKEN`：`POST /admin/doctors` → `CreateDoctor`，`PUT /admin/doctors/{doctor_id}` → `UpdateDoctor`。不要与 `:8080 /v1/admin/doctors`（排班管理员只读目录）混淆。
- `CreateDoctor`：必填 `username/password/name/department/title`，可选 `specialties/bio/max_concurrent/online_status`；默认最大并发 `5`、在线 `1`。用户名校验去首尾空白且全局唯一，密码非空且不超过 bcrypt 72 字节上限，服务端只存 bcrypt 哈希；医生编号由 `idgen.NewDoctorID()` 生成。标签去空白、去重、最多 20 个且每个最多 64 字符。重复 `username` 映射 `40001`，响应不包含账号或密码。
- `UpdateDoctor`：`doctor_id` 只取路径；请求体只传一个或多个可选字段 `name/department/title/specialties/bio/max_concurrent/online_status`，缺省字段保留原值，显式 `specialties: []` 清空标签。至少一个可编辑字段，不得用此接口改用户名、密码或医生编号；非法值 `40001`、医生不存在 `40401`。重复提交同一内容幂等，短事务内只做本地 UPDATE+回读。
- 管理端新增/编辑不改变 `UpdateDoctorStatus`、`ListDoctors`、`AuthDoctor` 的既有契约和返回字段语义，`DoctorInfoDTO` 永不包含 password_hash/username。

### (2) 个人健康档案与过往就诊记录预读（6 个方法）
6. **`GetPatientProfile(patient_id)`**：返回 `is_initialized = (is_profile_initialized == 1)` 及过敏史/慢病（未查到返 `code=0, is_initialized=false`）。
7. **`UpsertPatientProfile(req)`**：仅在前端用户显式点击“保存档案”按钮时调用，更新年龄/性别/过敏史/慢病并将 `is_profile_initialized` 置为 `1`。
8. **`GetPatientMedicalRecord(patient_id)`（开诊 `S0` 核心预读，AI 与真人工作台共用）**：
   - 聚合 `patient_profiles` + `exam_reports`（近 10 条）+ `past_diagnoses`（近 5 条非空诊断）；
   - **关键新增 `past_visits`（最近 10 次过往就诊记录）**：查询 `consult_sessions WHERE patient_id = ? ORDER BY created_at DESC LIMIT 10`，返回每次就诊的 `session_id, consult_mode, doctor_name, chief_complaint, fsm_state, diagnosis, advice, created_at_ms`（包含刚才开启尚未完结会话已提交的主诉！患者另开新会话时自动注入 AI 上下文或供新接诊医生完整浏览）。
9. **`GetSessionDetail(session_id, patient_id, by_doctor)`**：返回完整图文对话（每条消息含 `media_ids`）、处方、检查建议、取药码、`order_status`、接诊模式与医生名。
10. **`ListPatientRecords`** & **`GetSessionSnapshot`**：分页查询就诊历史；恢复 `S_WAIT_EXAM` 跨小时快照。

---

## 3. 交付产物 B：Kafka 事件幂等消费 `HandleConsultEvent(ctx, evt)`

单事务内执行：
1. **首句写 `processed_events(event_id PK)` 判重**（`1062` 冲突直接回滚返回 `nil`）。
2. **全事件 `INSERT INTO consult_sessions ... ON DUPLICATE KEY UPDATE`**（禁建物理外键，`CASE WHEN` 保证终态 `S5_PAID_DISPENSED / S4_COMPLETED / S_EMERGENCY` 单调不倒退）：
   - `SESSION_TURN`（`turn_no == 1` 时同步写入 `consult_mode, doctor_id, doctor_name, chief_complaint`）按 3 步顺序拆行写入 `consult_messages`（保存 `media_ids_json`）；
   - `EXAM_UPLOADED`、`EXAM_ADVISED`、`PRESCRIPTION_ISSUED`、`SESSION_CLOSED`、`ORDER_STATUS_CHANGED` 按 [SSOT §4.2](../cross-service-interface-spec.md) 强类型结构体落库。

---

## 4. 数据库表与测试患者/医生 Seed（`hospital_record` 库）

### 4.1 7 张表结构概览（禁建物理外键）
1. **`doctors`（新增 · 医生信息与主攻领域库）**：`doctor_id VARCHAR(64) PK`, `username VARCHAR(64) UNIQUE`, `password_hash VARCHAR(255)`, `name VARCHAR(64)`, `department VARCHAR(64)`, `title VARCHAR(64)`, `specialties JSON`, `bio VARCHAR(255)`, `max_concurrent INT DEFAULT 5`, `online_status TINYINT DEFAULT 1`, `updated_at_ms BIGINT`
2. **`patient_profiles`**：`patient_id VARCHAR(64) PK`, `username VARCHAR(64) UNIQUE`, `password_hash VARCHAR(255)`, `is_profile_initialized TINYINT DEFAULT 0`, `age INT DEFAULT 0`, `gender VARCHAR(16) DEFAULT 'UNKNOWN'`, `allergies JSON`, `chronic_diseases JSON`, `updated_at_ms BIGINT`
3. **`consult_sessions`**：`session_id VARCHAR(64) PK`, `patient_id VARCHAR(64) INDEX`, `consult_mode VARCHAR(16) DEFAULT 'AI'`, `doctor_id VARCHAR(64) DEFAULT ''`, `doctor_name VARCHAR(64) DEFAULT ''`, `chief_complaint VARCHAR(500) DEFAULT ''`, `fsm_state VARCHAR(32)`, `snapshot_json MEDIUMTEXT NULL`, `diagnosis VARCHAR(255) DEFAULT ''`, `advice TEXT NULL`, `exam_advice_json JSON NULL`, `pickup_code VARCHAR(32) DEFAULT ''`, `order_status VARCHAR(32) DEFAULT ''`, `created_at TIMESTAMP`, `updated_at TIMESTAMP`
4. **`processed_events`**、**`consult_messages`**（`event_id` 仅建普通索引，含 `media_ids_json`）、**`exam_reports`**（含 `media_ids_json`）、**`prescriptions`**（含 `total_amount_cents`）。

### 4.2 `cmd/seed-records` 固定预置账号（默认密码统一 `123456`）
- **2 位患者**：
  - `patient_zhang`（`P10001`，`is_profile_initialized=1`，青霉素过敏 + 2型糖尿病 + 历史血常规报告）；
  - `patient_li`（`P10002`，`is_profile_initialized=1`，无过敏普通患者）。
- **4 位坐诊医生（含同科室双医生供答辩现场演示“专业匹配 + 空闲分流”）**：
  - `doc_zhang`（`DOC_001` 张文远 · 全科/呼吸内科 · 主攻发热/咳嗽/咽痛/慢病管理 · 默认在线）
  - `doc_li`（`DOC_002` 李舒雅 · **皮肤科** · 主攻皮疹/湿疹/荨麻疹/过敏性皮炎 · 默认在线）
  - `doc_zhao`（`DOC_003` 赵明哲 · **皮肤科** · 主攻皮疹/皮肤感染/接触性皮炎/湿疹 · 默认在线）
  - `doc_wang`（`DOC_004` 王建国 · 消化内科 · 主攻腹痛/腹泻/胃炎/消化不良 · 默认在线）

## 5. 管理端医生 CRUD 验收（v3.7）

1. Admin 令牌可在 `:8090 POST /admin/doctors` 创建可登录的医生，入库的是 bcrypt 哈希而非明文，响应与公开医生目录均不含 `password_hash`/`username`；重复用户名返 `40001`。
2. `PUT /admin/doctors/{doctor_id}` 仅更新给定字段、保留未给字段，能清空或修改 `specialties`，重复请求结果一致；路径编号覆盖请求体，未知编号返 `40401`，空更新/非法值返 `40001`。
3. 患者/医生 JWT 不能调用管理端接口，`ADMIN_TOKEN` 也不能访问 `:8080` 的公开路由；既有登录、目录和上下线流程回归通过。
