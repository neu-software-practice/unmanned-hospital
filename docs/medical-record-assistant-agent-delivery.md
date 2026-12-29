# 病历助手智能体后端交付说明

> 状态日期：2026-12-26
>
> 对应实现：`medicalrecordagent`。本文面向患者端、医生端和受控管理端的前端开发。
>
> 字段和完整 Schema 以 [OpenAPI](./api/openapi.yaml) 为准；长期产品边界与验收要求见 [病历助手智能体需求](./medical-record-assistant-agent-requirements.md)。

## 1. 本次后端交付范围

病历助手智能体是独立的受治理执行层。它不拥有权威医疗数据，只能通过普通住院系统的能力接口读取资料或执行动作。

当前已交付：

- 独立任务、一次性委托、持续授权、能力版本、固定方案和方案哈希；
- 患者已发布住院资料读取、医生授权临床资料读取；
- 患者住院摘要、医生住院摘要、医生未确认文书草稿；
- 患者响应待确认记录、提交补充资料或白名单请求、医生保存未确认草稿；
- 护理任务自动分派、改派、取消、优先级调整和整护士站重排；
- 床位候选查询、预留、正式转床和同护士站多患者重排；
- L1/L2/L3 风险分流、独立审核、方案变更后审核失效；
- 医院、能力、持续授权和任务四级紧急停止；
- 能力目录、医院治理、影子预检、人工结果对照、抽样审计导出；
- 独立 `control`、`worker`、`reviewer` 运行模式；
- 租约接管、幂等、有限重试、死信、Token 与成本配额；
- 外部模型、权威身份和合规依赖缺失时的失败关闭；
- 外部院内适配器状态查询，默认全部为 `NOT_CONNECTED`。

当前边界：

- 模型默认关闭；关闭时使用确定性的证据约束模板，不调用外部模型；
- R6 高危能力目录项默认保持 `DISABLED`；
- CPOE、药品配发协调、给药、出院、终末、权限修改、患者合并和跨机构协调没有批量开放；
- 单个 R6 能力只有在医院治理、版本绑定、影子试点、外部合规适配器和必要人工确认全部成立后才可能执行；
- 智能体不能代替医生签署、提交或归档文书，也不能代替真实护士声明护理已经执行；
- 前端不得把 “任务已创建”“等待审核”“人工接管”或 `READY` 结果显示成权威业务已经完成。

## 2. 身份与授权

### 2.1 患者端

患者使用本人 `PATIENT` JWT：

```http
Authorization: Bearer <patient_token>
```

患者任务只能读取本人已发布资料或响应本人的待确认记录。网关会用 JWT 的 `sub` 覆盖请求体中的患者身份。

### 2.2 医生端

医生使用 `DOCTOR` JWT：

```http
Authorization: Bearer <doctor_token>
```

医生任务绑定当前医生和具体授权住院周期。住院核心会在每次能力调用前重新校验医生当前权限。

### 2.3 受控管理端

管理端接口使用：

```http
Authorization: Bearer <admin_token>
X-Admin-ID: <可审计管理员编号>
```

`X-Admin-ID` 格式为 `^[A-Za-z0-9_.:-]{1,64}$`。正式患者端和医生端不得包含管理凭据。

持续授权的责任人由 `X-Admin-ID` 指定，并在创建授权和每次动作前通过正式机构账号接口实时核验。接口缺失、超时、人员停用或无法验证时必须失败关闭。

### 2.4 业务网关与管理网关

本地 Compose 默认地址：

```text
业务网关：http://127.0.0.1:8080
管理网关：http://127.0.0.1:8090
```

患者和医生接口、能力目录和公共任务接口位于业务网关 `8080`。以下运行控制接口位于管理网关 `8090`：

```text
/admin/medical-record-assistant/capabilities
/admin/medical-record-assistant/continuous-authorizations*
/admin/medical-record-assistant/tasks*
/admin/medical-record-assistant/authorized-actions
/admin/medical-record-assistant/emergency-stops
/admin/medical-record-assistant/pilot-audit-exports
/admin/medical-record-assistant/shadow-comparisons
```

医院治理记录和院内适配器状态接口仍随普通住院核心注册在业务网关 `8080`，但同样要求管理员令牌：

```text
/admin/medical-record-assistant/agent-governance*
/admin/medical-record-assistant/inpatient-adapters
```

仓库本地端口避让配置会把业务网关映射为 `28080`，管理网关仍为 `8090`。

## 3. 通用调用规则

- JSON 使用 `snake_case`；
- 时间为 Unix 毫秒；
- 新写操作生成新的 `X-Request-ID`；同一操作重试复用原值；
- `input_json`、`result_json`、`steps_json` 是 JSON 字符串。前端先序列化再提交，读取后需要二次解析；
- 修改状态时传最新 `expected_version`；版本冲突后刷新任务或授权，不覆盖重试；
- 列表使用 `limit`、`offset`，数据位于命名数组；
- 所有业务响应先检查 `code`，再读取 `data`；
- 对象、能力版本、计划哈希和凭证均由服务端返回，前端不得自行构造；
- 患者端与医生端只展示当前身份可见的任务。

常用状态码与普通住院系统一致：`40001` 参数错误、`40101` 未认证或无权限、`40401` 不存在、`40901` 版本或状态冲突、`42901` 限流、`5xxxx` 服务错误。

## 4. 公共前端接口

公共接口允许患者和医生调用，但具体 `task_kind` 仍按角色限制。

### 4.1 能力目录

```http
GET /v1/medical-record-assistant/capabilities
Authorization: Bearer <patient_or_doctor_token>
```

返回当前角色可见的能力定义，包括：

- `capability_id`、`capability_version`；
- `display_name`、`description`；
- `actor_roles`、`risk_level`；
- `enabled`、`unavailable_reason`；
- `input_schema_json`、`output_schema_json`；
- `preconditions_json`、`risk_rules_json`。

前端应根据 `enabled` 和角色决定是否展示动作。能力已存在但 `enabled=false` 时不得尝试通过组合其他能力绕过。

### 4.2 创建一次性任务

```http
POST /v1/medical-record-assistant/tasks
Authorization: Bearer <patient_or_doctor_token>
X-Request-ID: <uuid>
Content-Type: application/json
```

支持的 `task_kind`：

| `task_kind` | 角色 | 当前用途 | `input_json` 主要字段 |
| --- | --- | --- | --- |
| `PATIENT_INPATIENT_SUMMARY` | 患者 | 汇总本人已发布住院资料 | 可选 `encounter_no`、`limit` |
| `DOCTOR_INPATIENT_SUMMARY` | 医生 | 汇总当前医生可访问的临床资料 | `patient_id`、`encounter_no`、可选 `limit` |
| `DOCTOR_DOCUMENT_DRAFT` | 医生 | 生成带来源引用的未确认文书草稿 | `document_id` 或 `doc_type`、来源范围 |
| `PATIENT_RECORD_RESPONSE` | 患者 | 确认或拒绝本人待确认记录 | `record_id`、`expected_version`、`action`、`reason` |
| `PATIENT_SERVICE_REQUEST_SUBMIT` | 患者 | 提交补充资料或白名单服务请求 | `request_type`、`content` |
| `DOCTOR_DOCUMENT_DRAFT_SAVE` | 医生 | 保存带明确来源的未确认草稿 | `encounter_no`、`expected_version`、`doc_type`、`title`、`sections`、`narrative`、`citations_json`、`reason`、可选 `occurred_at_ms` |
| `DOCTOR_TREATMENT_RECORD_WORKFLOW` | 医生 | 按医生意图或预置规则读取患者、处方和临床资料，通过 Tool Calling 生成、质控并按门禁归档 | `mode`、`rule_id`、`doc_type`、`title`、`reason` |

医生文书草稿示例：

```json
{
  "task_kind": "DOCTOR_DOCUMENT_DRAFT",
  "patient_id": "P0001",
  "encounter_no": "ENC_20261226_0001",
  "goal": "根据当前授权资料生成今日病程候选草稿",
  "input_json": "{\"doc_type\":\"DAILY_PROGRESS_NOTE\",\"limit\":50}"
}
```

保存带来源引用的未确认文书草稿示例：

```json
{
  "task_kind": "DOCTOR_DOCUMENT_DRAFT_SAVE",
  "encounter_no": "ENC_20261226_0001",
  "goal": "保存今日病程草稿",
  "input_json": "{\"encounter_no\":\"ENC_20261226_0001\",\"expected_version\":4,\"doc_type\":\"DAILY_PROGRESS_NOTE\",\"title\":\"今日病程\",\"sections\":{\"condition_summary\":\"病情平稳\"},\"narrative\":\"病情平稳\",\"citations_json\":\"[{\\\"evidence_id\\\":\\\"EV-1\\\",\\\"field\\\":\\\"summary\\\",\\\"quote\\\":\\\"平稳\\\"}]\",\"reason\":\"生成未确认草稿\",\"occurred_at_ms\":1798243200000}"
}
```

`expected_version` 必须为当前住院周期的正整数版本；`encounter_no` 与顶层字段/住院周期一致；`sections` 至少包含一个段落；`citations_json` 必须是包含明确来源引用的非空 JSON 数组字符串。正文不需要提交可信 `actor`。网关会写入当前 JWT 身份。`X-Request-ID` 同时作为任务幂等键。

### 4.3 查询任务

列表：

```http
GET /v1/medical-record-assistant/tasks?state=&limit=20&offset=0
```

详情：

```http
GET /v1/medical-record-assistant/tasks/{task_id}
```

任务对象包括：

```text
task_id
task_kind
state
goal
actor_id
actor_role
patient_id
encounter_no
authorization_id
authorization_version
plan_hash
result_json
result_status
error_code
stop_requested
created_at_ms
updated_at_ms
version
steps_json
```

### 4.4 任务状态

| 状态 | 含义 | 前端行为 |
| --- | --- | --- |
| `CREATED` | 已受理，尚未执行 | 轮询查询 |
| `RUNNING` | worker 正在调用能力 | 展示执行中，可提供停止或接管 |
| `WAITING_REVIEW` | 等待独立 L2/L3 审核或合规检查 | 展示等待原因，禁止重复创建 |
| `WAITING_HUMAN` | 等待必须的真人确认 | 仅具有确认资格的人可操作 |
| `COMPLETED` | 住院核心已返回权威成功事实 | 展示结果和来源 |
| `FAILED` | 已失败关闭 | 展示 `error_code`，不要自动复用同一幂等键伪装成功 |
| `CANCELLED` | 尚未开始的动作为取消 | 如需继续，由用户重新发起 |
| `HUMAN_TAKEOVER` | 已由人工接管 | 展示清单，后续转入人工系统流程 |

### 4.5 停止与人工接管

```http
POST /v1/medical-record-assistant/tasks/{task_id}/control
```

请求：

```json
{
  "action": "STOP",
  "reason": "医生决定改用人工流程"
}
```

`action` 只允许：

- `STOP`：阻止新的动作；尚未开始时取消，已经开始的权威调用允许完成并保留事实；
- `TAKE_OVER`：转为人工接管并释放执行租约。

停止或接管不会删除已经写入住院核心的数据。

### 4.6 L3 真人确认

只有医生角色可以通过公共接口确认需要医生本人确认的 L3 方案：

```http
POST /v1/medical-record-assistant/tasks/{task_id}/l3-confirmation
```

```json
{
  "expected_version": 3,
  "plan_hash": "服务端当前方案哈希",
  "decision": "CONFIRMED",
  "reason": "已核对当前患者、版本和处置内容",
  "evidence_hash": "服务端要求的证据哈希"
}
```

`decision` 只允许 `CONFIRMED` 或 `REJECTED`。确认只对当前 `task_id`、`plan_hash` 和版本有效；方案或证据变化后必须重新审核和确认。

### 4.7 自动诊疗记录工作流

医生调用现有任务接口创建：

```json
{
  "task_kind": "DOCTOR_TREATMENT_RECORD_WORKFLOW",
  "patient_id": "P0001",
  "encounter_no": "ENC_20261226_0001",
  "goal": "根据今日病情和当前处方生成病程记录，门禁满足时完成归档",
  "input_json": "{\"rule_id\":\"INPATIENT_PROGRESS_ARCHIVE_V1\",\"mode\":\"GENERATE_AND_ARCHIVE\"}"
}
```

当前 `input_json` 支持：

| 字段 | 说明 |
| --- | --- |
| `mode` | `GENERATE_ONLY`、`GENERATE_AND_ARCHIVE`、`ARCHIVE_ONLY` |
| `rule_id` | 可选预置规则；未提供时由模型根据医生意图选择记录类型和工具顺序 |
| `doc_type` | 可选，限定 7 类住院文书之一 |
| `title` | 可选文书标题 |
| `reason` | 可选生成或归档原因 |

预置规则：

| `rule_id` | 默认模式 | 默认文书 |
| --- | --- | --- |
| `INPATIENT_PROGRESS_V1` | `GENERATE_ONLY` | `DAILY_PROGRESS_NOTE` |
| `INPATIENT_PROGRESS_ARCHIVE_V1` | `GENERATE_AND_ARCHIVE` | `DAILY_PROGRESS_NOTE` |
| `DISCHARGE_SUMMARY_V1` | `GENERATE_ONLY` | `DISCHARGE_SUMMARY` |
| `DISCHARGE_SUMMARY_ARCHIVE_V1` | `GENERATE_AND_ARCHIVE` | `DISCHARGE_SUMMARY` |
| `ARCHIVE_SIGNED_RECORD_V1` | `ARCHIVE_ONLY` | 不生成新文书 |

工作流步骤：

1. 智能体读取当前医生授权住院周期内的病案、住院周期、文书、文书模板、当前处方/药品医嘱、其他临床记录、观察和临床检验结果。
2. 配置真实模型时，模型通过 OpenAI-compatible `tools` 和 `tool_calls` 选择并调用工具；模型默认关闭时使用确定性规则生成同样的工具调用结构。
3. `generate_treatment_record` 只创建 `DRAFT` 未确认文书版本，并立即运行确定性质控。模型必须提交来源证据编号，未出现在授权上下文中的引用会被拒绝。
4. `archive_inpatient_record` 只能调用普通住院系统的正式归档接口。归档仍会重新检查出院状态、必需文书签署、病案首页、质控、费用结算和安全门禁。
5. 新建草稿尚未签署时，归档工具必然被门禁阻断，任务进入 `WAITING_HUMAN` 和 `ARCHIVE_GATE_BLOCKED`，不会自动签署或伪造成功。医生签署并通过全部门禁后，可创建 `ARCHIVE_SIGNED_RECORD_V1` / `ARCHIVE_ONLY` 任务完成 Tool Calling 归档。
6. `mode=GENERATE_ONLY` 时模型即使返回归档工具调用也会被拒绝，任务失败并记录 `TOOL_PLAN_REJECTED`，不会调用归档能力。

最终 `result_json` 的 `tool_results` 包含各工具返回的文书、质控运行或归档快照；`steps_json` 记录每次工具调用的能力、状态和权威回读结果。

`DOCTOR_TREATMENT_RECORD_WORKFLOW` 已由 Gateway 和智能体接受，并已同步到 OpenAPI 的任务类型枚举。

## 5. 持续授权与受权动作

持续授权只供管理员调用，不代表前端可以任意触发智能体执行。

### 5.1 功能类型

| `function_kind` | 可关联能力 |
| --- | --- |
| `NURSING_TASK_DISPATCH` | 查询可自动处理医嘱、由有效医嘱创建护理任务 |
| `NURSING_TASK_COORDINATION` | 护理任务改派、取消、优先级调整、整护士站重排 |
| `BED_COORDINATION` | 床位预留、正式转床、同护士站多患者重排 |
| `HIGH_RISK_CLINICAL` | 经过单独治理批准的 R6 能力 |

默认只覆盖主护士站。需要同病区跨护士站协调时，管理员必须把目标护士站显式写入 `allowed_nurse_station_ids`。跨病区始终不允许通过一条授权绕过。

### 5.2 持续授权接口

```text
POST /admin/medical-record-assistant/continuous-authorizations
GET  /admin/medical-record-assistant/continuous-authorizations
GET  /admin/medical-record-assistant/continuous-authorizations/{id}
POST /admin/medical-record-assistant/continuous-authorizations/{id}/state
```

创建授权：

```json
{
  "function_kind": "NURSING_TASK_COORDINATION",
  "hospital_id": "HOSPITAL_001",
  "department_id": "DEPT_NURSING",
  "ward_id": "WARD_001",
  "nurse_station_id": "STATION_A",
  "allowed_nurse_station_ids": [],
  "assigned_staff_id": "STATION_A_PRIMARY",
  "responsible_department": "NURSING_DEPARTMENT",
  "max_actions_per_batch": 20,
  "valid_from_ms": 1798243200000,
  "valid_until_ms": 0
}
```

新建授权状态为 `DRAFT`。状态转换：

```text
DRAFT --ACTIVATE--> ACTIVE
ACTIVE --PAUSE--> PAUSED
PAUSED --ACTIVATE--> ACTIVE
ACTIVE/PAUSED/DRAFT --STOP--> STOPPED
ACTIVE/PAUSED/DRAFT --REVOKE--> REVOKED
```

状态请求需要最新 `expected_version`、`action` 和 `reason`。停止或撤销会取消尚未开始的授权任务，但不会删除已经提交的护理或住院事实。

### 5.3 创建受权动作

```http
POST /admin/medical-record-assistant/authorized-actions
X-Request-ID: <uuid>
```

```json
{
  "authorization_id": "AUTH_...",
  "expected_authorization_version": 1,
  "capability_id": "inpatient.care_task.reassign",
  "target_type": "nursing_task",
  "target_id": "NURSING_TASK_001",
  "expected_version": 4,
  "goal": "将同护士站普通护理任务改派给当前有资质的空闲人员",
  "input_json": "{\"task_id\":\"NURSING_TASK_001\",\"expected_version\":4,\"assigned_staff_id\":\"STAFF_002\",\"ward_id\":\"WARD_001\",\"nurse_station_id\":\"STATION_A\"}",
  "model_name": "deployment-approved-model",
  "prompt_version": "deployment-approved-prompt",
  "policy_version": "AGENT_L3_POLICY_V1"
}
```

服务端会再次检查：

- 当前授权是否有效且版本匹配；
- 责任人是否仍然有效；
- 能力、功能类型、目标对象、业务范围和对象版本是否匹配；
- 配额、治理、能力目录和外部依赖是否满足。

任一条件不成立时不会调用住院核心。

### 5.4 当前主要能力

只读与一次性任务：

```text
patient.inpatient_records.read
doctor.inpatient_clinical.read
doctor.treatment_context.read
doctor.treatment_record.generate
doctor.inpatient.archive
patient.record.response
patient.service_request.submit
doctor.document.unconfirmed_draft.save
```

护理协调：

```text
inpatient.care_order.list_eligible
inpatient.care_task.create_from_order
inpatient.care_task.reassign
inpatient.care_task.cancel
inpatient.care_task.priority.update
inpatient.care_task.station.reschedule
```

床位协调：

```text
inpatient.bed.candidates.read
inpatient.bed.reserve
inpatient.bed.transfer
inpatient.bed.rearrange
```

运行协调只读：

```text
inpatient.nursing_staff.availability.read
inpatient.nursing_task.load.read
inpatient.workload.aggregate.read
inpatient.nursing_task.get
```

默认关闭的 R6 目录：

```text
inpatient.cpoe.order.create
inpatient.medication.dispense.coordinate
inpatient.medication.administer
inpatient.discharge.complete
inpatient.terminal.process.complete
inpatient.permission.change
inpatient.patient.merge
inpatient.cross_institution.coordinate
```

## 6. 管理与治理接口

### 6.1 任务和运行态势

```text
GET  /admin/medical-record-assistant/capabilities
GET  /admin/medical-record-assistant/tasks
GET  /admin/medical-record-assistant/tasks/{id}
POST /admin/medical-record-assistant/tasks/{id}/control
POST /admin/medical-record-assistant/tasks
```

管理员创建任务只能使用 `ADMIN_WARD_RUNTIME_BRIEF`。该任务固定读取：

- 授权病区床位候选；
- 护理人员可用性；
- 护理任务负荷；
- 指定时间范围的真实工作量聚合。

它只生成运行简报，不预留床位、不修改任务、不执行临床动作。

### 6.2 医院治理

以下接口由普通住院核心维护，管理端配置，智能体只能读取解析结果：

```text
POST /admin/medical-record-assistant/agent-governance
GET  /admin/medical-record-assistant/agent-governance
GET  /admin/medical-record-assistant/agent-governance/{id}
POST /admin/medical-record-assistant/agent-governance/{id}/approval
POST /admin/medical-record-assistant/agent-governance/{id}/state
```

治理记录必须绑定医院/范围、能力版本、模型、Prompt、目录、政策、有效期和责任人。高危能力不会因前端调用或持续授权而自动开放。

### 6.3 紧急停止

```http
POST /admin/medical-record-assistant/emergency-stops
```

```json
{
  "scope_type": "HOSPITAL",
  "scope_id": "HOSPITAL_001",
  "hospital_id": "HOSPITAL_001",
  "capability_id": "",
  "authorization_id": "",
  "task_id": "",
  "action": "SET",
  "reason": "院级临床安全事件"
}
```

支持医院、能力、持续授权和任务四级范围。响应同时返回当前停止记录和受影响的未完成任务。清除停止只恢复可重新受理的能力，不会自动恢复已经取消的任务。

### 6.4 影子对照与试点审计

```text
POST /admin/medical-record-assistant/shadow-comparisons
POST /admin/medical-record-assistant/pilot-audit-exports
```

影子任务返回阻断项和 `writes_authorized=false`。人工对照记录真人是否可执行、真人事实哈希和差异，但不会写回住院核心。

审计导出按时间、医院、病区、能力、治理记录和抽样数量生成 JSON。导出只用于审计，不代表能力获批。

### 6.5 外部适配器状态

```http
GET /admin/medical-record-assistant/inpatient-adapters
```

默认 11 个院内领域均为 `NOT_CONNECTED`。只有部署注入真实供应商协议，并满足供应商请求号、权威查询、明确终态、最终事实号和正式证据边界时才显示 `CONNECTED`。

## 7. 典型调用流程

### 7.1 患者生成本人摘要

1. 患者调用 `GET /v1/medical-record-assistant/capabilities`，确认 `PATIENT_INPATIENT_SUMMARY` 可用。
2. 创建 `PATIENT_INPATIENT_SUMMARY` 任务。
3. 按 `task_id` 轮询，直到到达终态。
4. `COMPLETED` 后解析 `result_json`，展示引用来源和生成时间。
5. 结果只作为摘要，不写入或修改正式住院资料。

### 7.2 医生生成未确认文书草稿

1. 创建 `DOCTOR_DOCUMENT_DRAFT` 任务。
2. `WAITING_HUMAN` 时展示需要医生确认的来源、范围和方案。
3. 如属于 L3，医生核对当前 `plan_hash` 后调用 `l3-confirmation`。
4. `COMPLETED` 后从普通住院文书接口读取服务端最终创建或保存的草稿版本。
5. 医生在普通住院界面继续编辑、质控、提交和签署。

### 7.3 管理员配置持续授权并创建动作

1. 创建 `DRAFT` 授权。
2. 使用最新 `expected_version` 和 `action=ACTIVATE` 启用。
3. 读取管理员能力目录，选择当前 `enabled=true` 的能力。
4. 创建 `authorized-actions` 任务。
5. 轮询任务；L2/L3 时等待独立审核，L3 再等待规定的人工确认。
6. `COMPLETED` 后只把住院核心回读事实作为最终成功结果。

### 7.4 停止当前任务

1. 读取任务当前版本和状态。
2. 调用 `tasks/{id}/control`，选择 `STOP` 或 `TAKE_OVER` 并填写原因。
3. 重新查询任务及 `steps_json`。
4. 对已经完成的步骤，以住院核心权威记录为准；对未开始步骤，展示取消或人工处理清单。

## 8. 前端验收清单

- 患者只能看到 `PATIENT` 任务，医生只能看到自己发起的任务；
- 不提交、不信任客户端声明的 `actor_id`；
- 展示能力版本、风险级别、来源引用和当前状态；
- JSON 字符串字段正确序列化和二次解析；
- 每个写请求使用幂等请求号，版本冲突后刷新；
- 对 `WAITING_REVIEW`、`WAITING_HUMAN`、`FAILED`、`CANCELLED` 和 `HUMAN_TAKEOVER` 分别设计界面；
- L3 页面展示当前方案哈希、版本和确认对象，不自动确认；
- 停止和接管后重新读取权威事实，不把客户端状态当作已回滚；
- `enabled=false` 的 R6 能力保持不可操作，并展示后端 `unavailable_reason`；
- `NOT_CONNECTED`、模型关闭、依赖超时和治理未批准都有明确提示；
- 最终业务完成状态由普通住院系统权威记录决定，不能只依据模型文本或任务自述。

## 9. 后端启动与验证入口

本地完整环境：

```text
make build
make up
make smoke
```

运行模式由 `MEDICALRECORDAGENT_RUN_MODE` 控制：

```text
all
control
worker
reviewer
```

模型默认关闭：

```text
MEDICALRECORDAGENT_MODEL_ENABLED=false
```

迁移目录：

```text
migrations/medicalrecordagent
migrations/medicalrecordassistant
```

智能体相关代码、契约、迁移、治理和故障测试、全量 Go 测试、竞态检查、lint 与构建是重新发布前的必跑项。正式试点还必须注入真实医院身份、合规和院内适配器，并在真实 MySQL、Kafka 和多进程部署拓扑上完成故障演练。

## 10. 前端自助接入索引

### 10.1 OpenAPI 和类型生成

请求和响应的准确字段以 [OpenAPI](./api/openapi.yaml) 为准。下面每个接口都给出 `operationId`，在 OpenAPI 中搜索该值即可定位权限、请求 Schema 和响应 Schema。

```bash
npx openapi-typescript docs/api/openapi.yaml -o src/api/generated.ts
```

`input_json`、`result_json` 和 `steps_json` 在传输层都是字符串。前端典型处理方式：

```ts
function parseJsonObject<T>(value: string | undefined, fallback: T): T {
  if (!value) return fallback;
  return JSON.parse(value) as T;
}
```

解析失败时按接口数据异常处理，不要把所有字符串直接 `JSON.parse`。普通文本结果和结构化结果先查看 `result_status`、对应能力输出 Schema 以及服务端返回的 `error_code`。

### 10.2 智能体任务字段

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `task_id` | string | 任务主键，后续查询和控制必须原样使用 |
| `task_kind` | string | 一次性任务或管理/受权动作类型 |
| `state` | string | `CREATED`、`RUNNING`、`WAITING_REVIEW`、`WAITING_HUMAN`、`COMPLETED`、`FAILED`、`CANCELLED`、`HUMAN_TAKEOVER` |
| `goal` | string | 创建任务时提交的目标，不得超过 OpenAPI 长度限制 |
| `actor_id` / `actor_role` | string | 网关确认的任务发起者，不可由请求体覆盖 |
| `patient_id` / `encounter_no` | string | 任务绑定的患者和住院周期，可为空但不可跨授权范围 |
| `authorization_id` | string | 来自持续授权的任务才有 |
| `authorization_version` | int64 | 创建动作时绑定的授权版本 |
| `plan_hash` | string | 固定执行方案哈希；L3 确认必须原样提交 |
| `result_json` | JSON string | 服务端权威结果或候选结果，读取前二次解析 |
| `result_status` | string | 结果语义状态，不等同于任务 `state` |
| `error_code` | string | 失败关闭原因；前端可映射本地化文案，但不能改写原始值 |
| `stop_requested` | boolean | 当前运行步骤结束后不再继续 |
| `created_at_ms` / `updated_at_ms` | int64 | Unix 毫秒 |
| `version` | int64 | 下次控制、确认或更新时使用的当前版本 |
| `steps_json` | JSON string | 已执行和待执行步骤、能力版本及证据摘要 |

轮询建议只依据接口可用性和产品体验配置间隔，并在页面隐藏或终态后停止。后端没有承诺固定完成时间，前端不应无限并发创建相同任务。

### 10.3 持续授权字段

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `function_kind` | 是 | `NURSING_TASK_DISPATCH`、`NURSING_TASK_COORDINATION`、`BED_COORDINATION`、`HIGH_RISK_CLINICAL` |
| `hospital_id`、`department_id`、`ward_id` | 是 | 机构、科室、病区范围 |
| `nurse_station_id` | 是 | 主护士站 |
| `allowed_nurse_station_ids` | 否 | 同病区额外授权护士站，最多 20 个；最终范围包含主护士站 |
| `assigned_staff_id` | 是 | 该职责默认关联的工作人员 |
| `responsible_department` | 是 | 当前责任人所属部门，用于实时权威核验 |
| `max_actions_per_batch` | 是 | 单次授权任务容量，必须大于 0 |
| `valid_from_ms` / `valid_until_ms` | 否 | 生效和失效时间；`valid_until_ms=0` 表示未设固定结束时间 |
| `request_id` | 是 | 创建授权操作的幂等号 |
| `state` | 响应 | `DRAFT`、`ACTIVE`、`PAUSED`、`STOPPED`、`REVOKED` |
| `responsible_actor_id` | 响应 | 服务端确认的当前责任人 |
| `version` | 响应 | 激活、暂停、停止和撤销时提交 `expected_version` |

持续授权的责任人由管理端 `X-Admin-ID` 决定，不能由普通浏览器随意提交其他责任人。范围、版本和责任人无效时服务端拒绝创建动作。

### 10.4 能力目录字段

前端先读取能力目录，再决定是否展示入口：

```ts
type Capability = {
  capability_id: string;
  capability_version: number;
  display_name: string;
  description: string;
  actor_roles: string[];
  risk_level: "L0" | "L1" | "L2" | "L3" | "L1/L2";
  enabled: boolean;
  input_schema_json: string;
  output_schema_json: string;
  preconditions_json: string;
  risk_rules_json: string;
  unavailable_reason: string;
  governance_id?: string;
  governance_version?: number;
};
```

`enabled=false` 时按钮禁用并显示 `unavailable_reason`。前端不得因为 Schema 已存在就允许调用，也不得根据 `capability_id` 猜测风险等级。

### 10.5 完整接口索引

以下 26 个操作覆盖当前智能体公共入口和管理入口。

| 方法 | 路径 | 用途 | `operationId` |
| --- | --- | --- | --- |
| POST | `/v1/medical-record-assistant/tasks` | 创建一次性病历助手任务 | `createMedicalRecordAgentTask` |
| GET | `/v1/medical-record-assistant/tasks` | 列出本人任务 | `listMedicalRecordAgentTasks` |
| GET | `/v1/medical-record-assistant/capabilities` | 查看当前角色能力目录 | `listMedicalRecordAssistantCapabilities` |
| GET | `/v1/medical-record-assistant/tasks/{task_id}` | 查看任务 | `getMedicalRecordAgentTask` |
| POST | `/v1/medical-record-assistant/tasks/{task_id}/control` | 停止或接管任务 | `controlMedicalRecordAgentTask` |
| POST | `/v1/medical-record-assistant/tasks/{task_id}/l3-confirmation` | 医生确认固定 L3 方案 | `confirmMedicalRecordAgentCPOEDoctorPlan` |
| POST | `/admin/medical-record-assistant/continuous-authorizations` | 创建持续授权草稿 | `createMedicalRecordAgentAuthorization` |
| GET | `/admin/medical-record-assistant/continuous-authorizations` | 列出持续授权 | `listMedicalRecordAgentAuthorizations` |
| GET | `/admin/medical-record-assistant/continuous-authorizations/{authorization_id}` | 查看持续授权 | `getMedicalRecordAgentAuthorization` |
| POST | `/admin/medical-record-assistant/continuous-authorizations/{authorization_id}/state` | 激活、暂停、停止或撤销 | `setMedicalRecordAgentAuthorizationState` |
| POST | `/admin/medical-record-assistant/tasks` | 创建病区运行建议任务 | `createAdminMedicalRecordAgentRuntimeBrief` |
| GET | `/admin/medical-record-assistant/tasks` | 管理员查询任务 | `listAdminMedicalRecordAgentTasks` |
| GET | `/admin/medical-record-assistant/capabilities` | 管理员查看能力目录 | `listAdminMedicalRecordAssistantCapabilities` |
| GET | `/admin/medical-record-assistant/tasks/{task_id}` | 管理员查看任务 | `getAdminMedicalRecordAgentTask` |
| POST | `/admin/medical-record-assistant/tasks/{task_id}/control` | 管理员停止或接管任务 | `controlAdminMedicalRecordAgentTask` |
| POST | `/admin/medical-record-assistant/authorized-actions` | 创建受权动作 | `createAdminMedicalRecordAgentAuthorizedAction` |
| POST | `/admin/medical-record-assistant/tasks/{task_id}/l3-confirmation` | 机构负责人确认 L3 方案 | `confirmAdminMedicalRecordAgentL3Action` |
| POST | `/admin/medical-record-assistant/emergency-stops` | 设置或清除紧急停止 | `setMedicalRecordAgentEmergencyStop` |
| POST | `/admin/medical-record-assistant/pilot-audit-exports` | 导出试点审计证据 | `exportMedicalRecordAgentPilotAudit` |
| POST | `/admin/medical-record-assistant/shadow-comparisons` | 记录影子对照 | `compareMedicalRecordAgentShadow` |
| GET | `/admin/medical-record-assistant/agent-governance` | 查询治理记录 | `listMedicalRecordAgentGovernance` |
| POST | `/admin/medical-record-assistant/agent-governance` | 创建治理草稿 | `createMedicalRecordAgentGovernance` |
| GET | `/admin/medical-record-assistant/agent-governance/{governance_id}` | 查看治理记录 | `getMedicalRecordAgentGovernance` |
| POST | `/admin/medical-record-assistant/agent-governance/{governance_id}/approval` | 提交领域独立批准 | `approveMedicalRecordAgentGovernance` |
| POST | `/admin/medical-record-assistant/agent-governance/{governance_id}/state` | 变更治理状态 | `setMedicalRecordAgentGovernanceState` |
| GET | `/admin/medical-record-assistant/inpatient-adapters` | 查看正式适配器状态 | `listMedicalRecordAssistantInpatientAdapters` |

### 10.6 演示身份和种子数据

种子脚本会创建以下可登录账户，开发环境初始密码均为 `123456`：

| 角色 | 用户名 | 主体编号 |
| --- | --- | --- |
| 患者 | `patient_zhang` | `P10001` |
| 患者 | `patient_li` | `P10002` |
| 医生 | `doc_zhang` | `DOC_001` |
| 医生 | `demo_doc_001` | `DOC_DEMO_001` |

住院演示数据还包括：

```text
WARD_DEMO_01
BED_DEMO_01
CASE_DEMO_01
P_DEMO_CASE_01
ENC_DEMO_01
```

当前 `ENC_DEMO_01` 的接诊医生字段是种子数据中的 `DOC_DEMO_01`，与可通过登录创建的 `DOC_DEMO_001` 不是同一个编号。演示前应由管理员把准备登录演示的医生授权到目标病区和患者，并优先使用该医生重新办理一条演示住院，不要依赖不存在的 `DOC_DEMO_01` 登录账号。

管理员授权时必须显式设置 `active=true`，否则接口可能成功创建一条停用授权，医生仍无法读取演示住院：

```json
{
  "target_doctor_id": "DOC_001",
  "ward_id": "WARD_DEMO_01",
  "assignment_role": "ATTENDING",
  "active": true,
  "valid_from_ms": 0,
  "valid_until_ms": 0,
  "reason": "演示授权"
}
```
