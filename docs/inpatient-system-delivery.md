# 普通住院系统后端交付说明

> 状态日期：2026-12-26
>
> 对应实现：`medicalrecordassistant`。本文面向患者端、医生端、院内工作人员端和管理端的正式前端开发。
>
> 字段、必填项、长度、枚举和完整响应结构以 [OpenAPI](./api/openapi.yaml) 为准；业务范围与验收要求见 [普通住院系统需求](./inpatient-system-requirements.md)。本文不维护第二套字段定义。

## 1. 本次后端交付范围

普通住院系统是独立的权威业务执行层，不依赖模型或病历助手智能体即可完成人工住院流程。

当前后端已提供：

- 患者级住院病案、`record` 基础资料导入候选和字段差异确认；
- 预入院、床位等待、床位预留、正式入院、转床、出院、终末流程和床位清洁；
- 病区、护士站、医护团队、排班、职责授权、护理等级和病区标准；
- CPOE 医嘱、药品安全校验、药师审核、配发、真实护理任务和给药确认；
- 观察记录、风险量表、约束与管路、检查检验结果、危急值；
- 会诊、手术与麻醉、输血、多学科讨论、抢救和安全事件；
- 住院文书模板、版本、提交、签署、修订和服务器权威时限；
- 既有 AI 文书草稿和独立 AI 质控任务；
- 病案首页、标准术语、ICD-10 映射、质控、归档、检索、导出和统计；
- 住院价格、自动计费、人工调整、结算快照、支付与退款衔接；
- 高值耗材追溯与召回、通知、工作量、纠错和审计；
- 患者本人住院门户和已归档病案的只读查询。

当前交付仍不包含：

- 检验、影像、手术麻醉、血库、院感公卫、营养和供应链的正式院内系统连接；
- 合格电子签名、正式国家病案版式和生产合规认证；
- 自动模型不可用时的伪造成功结果。

未接入真实供应商协议时，外部适配器必须保持 `NOT_CONNECTED`。使用 `DEMO_ADAPTER` 成功返回的数据必须在界面明确标注为演示数据。

## 2. 服务入口与身份

### 2.1 网关地址

本地 Compose 默认网关为：

```text
http://127.0.0.1:8090
```

部署环境由网关对外域名替换，不在前端写死本机地址。

### 2.2 前缀和角色

| 调用方 | 路径前缀 | 身份 |
| --- | --- | --- |
| 医生端 | `/v1/medical-record-assistant`、`/v1/inpatient/doctor` | `DOCTOR` JWT |
| 院内工作人员端 | `/v1/inpatient/staff` | `STAFF` JWT |
| 管理端 | `/v1/inpatient/admin`、`/admin/medical-record-assistant` | 受控管理员凭据 |
| 患者端 | `/v1/patient/inpatient`、`/v1/patient/medical-record-assistant` | `PATIENT` JWT |

医生登录：

```http
POST /v1/auth/doctor/login
Content-Type: application/json
```

成功返回 `doctor_token`，后续请求携带：

```http
Authorization: Bearer <doctor_token>
```

患者注册和登录：

```http
POST /v1/auth/patient/register
POST /v1/auth/patient/login
```

成功返回 `patient_token`，后续请求携带：

```http
Authorization: Bearer <patient_token>
```

本仓库没有独立的院内工作人员登录接口。`STAFF` 令牌由医院统一身份系统签发，JWT 至少包含：

```json
{
  "sub": "真实员工编号",
  "role": "STAFF"
}
```

网关只证明令牌身份。住院核心会继续校验员工岗位、护理能级、病区范围、有效期和操作资格。

管理端使用部署配置的 `AdminToken`：

```http
Authorization: Bearer <admin_token>
```

部分智能体治理接口还要求：

```http
X-Admin-ID: <可审计管理员编号>
```

正式患者端和医生端不得保存或发送 `AdminToken`。管理操作应放在受控管理端或运维工具中。

### 2.3 可信身份

网关从 JWT 写入真实的 `doctor_id`、`staff_id` 或 `patient_id`。前端不得通过请求体、查询参数或自定义头冒充其他执行者。即使客户端提交其他患者编号，服务端仍须以令牌主体为准。

## 3. 通用调用规则

### 3.1 数据格式

- JSON 字段统一使用 `snake_case`；
- 时间为 Unix 毫秒；
- 费用金额使用整数分；
- 业务编号是不透明字符串，前端不得解析、截断或自行拼造；
- 列表默认 `limit=20`，最大 `limit=100`；
- 列表数据通常位于资源命名的数组中，例如 `cases`、`documents`、`defects`，不一定叫 `items`，也不保证存在 `total`。

### 3.2 响应信封

成功响应：

```json
{
  "code": 0,
  "msg": "ok",
  "request_id": "请求编号",
  "data": {}
}
```

失败响应仍可能使用 HTTP 200，前端必须先判断业务 `code`：

```json
{
  "code": 40901,
  "msg": "session busy",
  "request_id": "请求编号",
  "data": null
}
```

常见错误：

| `code` | 含义 | 前端处理 |
| --- | --- | --- |
| `40001` | 参数无效 | 展示具体字段问题，不自动重试 |
| `40101` | 未认证或无权限 | 重新认证；仍失败时进入无权限页 |
| `40401` | 对象不存在或当前主体不可见 | 刷新列表 |
| `40901` | 版本、会话或状态冲突 | 刷新对象及最新版本，请用户重新确认 |
| `42901` | 被限流 | 退避后有限重试 |
| `50001` | 内部错误 | 可提示重试，但不保证业务未受理 |
| `50301` / `50401` | 依赖不可用或超时 | 先查询权威状态，再决定是否重试 |

### 3.3 请求编号与幂等

每个新的写请求生成一个 `X-Request-ID`：

```http
X-Request-ID: 7f65d2b3-8b83-4cc3-a783-f6d74b3b0c41
```

格式为 `^[A-Za-z0-9_.:-]{1,128}$`。网络超时后的同一业务操作必须复用原值；用户重新发起的新操作必须使用新值。

### 3.4 乐观并发

更新请求通常要求 `expected_version`。收到 `40901` 后不能覆盖重试，应重新读取对象，向用户展示最新内容和变化后再决定是否提交。

### 3.5 异步任务

普通文书生成、导出和智能体任务都是异步受理，但两套状态不能混用：

- 普通 AI 文书或导出任务：`PENDING`、`PROCESSING`、`READY`、`FAILED`；
- 智能体任务：`CREATED`、`RUNNING`、`WAITING_REVIEW`、`WAITING_HUMAN`、`COMPLETED`、`FAILED`、`CANCELLED`、`HUMAN_TAKEOVER`。

创建成功只代表已受理。前端应按接口返回的任务编号轮询，并把失败、等待审核和人工接管显示为独立状态。

## 4. 前端功能与接口

以下是正式前端可以直接接入的主要功能组。每组中的路径均来自网关已注册路由，完整方法和 Schema 以 OpenAPI 为准。

### 4.1 患者病案与基础资料导入

前缀：`/v1/medical-record-assistant`

| 功能 | 接口 |
| --- | --- |
| 查询、创建患者住院病案 | `GET /cases`、`POST /cases` |
| 读取、按版本修改病案 | `GET /cases/{case_no}`、`PUT /cases/{case_no}` |
| 从 `record` 创建导入候选 | `POST /case-imports` |
| 查看来源值、当前值和字段差异 | `GET /case-imports/{candidate_id}` |
| 接受选定字段或放弃候选 | `POST /case-imports/{candidate_id}/accept`、`POST /case-imports/{candidate_id}/discard` |

导入不得静默覆盖病案，也不得自动回写 `record`。`NOT_PROVIDED` 和 `IMPORT_FAILED` 不能显示成“无过敏”或“无既往史”。

### 4.2 病区、床位与住院周期

前缀：`/v1/medical-record-assistant`

| 功能 | 接口 |
| --- | --- |
| 病区、床位查询与创建 | `GET/POST /wards`、`GET/POST /beds` |
| 空闲床位状态维护 | `PATCH /beds/{bed_id}/status` |
| 预入院查询、创建与详情 | `GET/POST /pre-admissions`、`GET /pre-admissions/{pre_admission_no}` |
| 预留、取消和确认入院 | `POST /pre-admissions/{pre_admission_no}/reserve-bed`、`/cancel`、`/admit` |
| 等待队列、清洁任务和占用历史 | `GET /bed-waitlist`、`GET /bed-cleaning-tasks`、`GET /bed-occupancy-history` |
| 完成床位清洁 | `POST /bed-cleaning-tasks/{task_id}/complete` |
| 入院、住院列表和详情 | `POST/GET /encounters`、`GET /encounters/{encounter_no}` |
| 更新住院周期 | `PATCH /encounters/{encounter_no}` |
| 转床、出院和事件时间线 | `POST /encounters/{encounter_no}/transfer-bed`、`/discharge`、`GET .../events` |

入院、转床和出院由服务端原子维护床位与占用关系。前端不能直接把占用床位改为空闲，也不能绕过出院门禁。

### 4.3 医嘱、护理和临床工作流

通用住院工作流使用：

```text
/v1/inpatient/doctor
/v1/inpatient/staff
/v1/patient/inpatient
```

主要能力：

- 医生或工作人员通过 `records` 创建和查询临床对象，通过 `records/{record_id}/transitions` 执行服务端定义的状态转换；
- 观察记录使用 `observations`，批量录入使用 `POST /observations/batch`，一批 1–100 条，全部成功或全部回滚；
- 医生端真实护理任务使用 `/v1/inpatient/doctor/nursing-tasks`；
- 工作人员端使用 `/v1/inpatient/staff/nursing-tasks` 查询、分派、改派和完成护理任务；
- 临床结果由工作人员通过 `POST /v1/inpatient/staff/clinical-results` 发布，医生通过 `/v1/inpatient/doctor/clinical-results` 查询；
- 会诊、手术与麻醉、输血、抢救和多学科讨论有专用接口，不能只靠客户端提交“已完成”布尔值绕过安全核查；
- 风险量表、约束与管路、知情同意、安全事件、耗材使用与召回、通知、工作量均有对应住院记录接口或专用接口。

专用入口示例：

```text
POST /v1/inpatient/doctor/consultations
POST /v1/inpatient/doctor/consultations/{record_id}/transitions
POST /v1/inpatient/doctor/surgeries
POST /v1/inpatient/doctor/transfusions
POST /v1/inpatient/doctor/rescues
POST /v1/inpatient/staff/safety-incidents
POST /v1/inpatient/staff/clinical-results
POST /v1/inpatient/staff/consumable-usages
POST /v1/inpatient/staff/consumable-batches/{batch_no}/recall
```

接口涉及的 `resource_type`、合法状态和 `data_json` 必须严格按 OpenAPI 及服务端返回的状态机实现，前端不得自行扩展状态值。

### 4.4 住院文书、AI 草稿与质控

前缀：`/v1/medical-record-assistant`

| 功能 | 接口 |
| --- | --- |
| 查询已发布文书模板 | `GET /document-templates` |
| 创建、查询文书草稿 | `POST/GET /documents` |
| 读取文书和执行修订 | `GET /documents/{document_id}`、`POST /documents/{document_id}/revise` |
| 查询版本、保存新版本 | `GET/PUT /documents/{document_id}/versions` |
| 提交、签署 | `POST /documents/{document_id}/submit`、`POST /documents/{document_id}/sign` |
| 查询服务器权威时限 | `GET /document-deadlines` |
| 创建、查询 AI 文书生成任务 | `POST /document-generation-tasks`、`GET /document-generation-tasks/{task_id}` |
| 创建、查询质控运行 | `POST /quality-runs`、`GET /quality-runs/{run_id}` |
| 查询缺陷、提交整改、医生裁决 | `GET /quality-defects`、`POST /quality-defects/{defect_id}/remediation`、`/adjudicate` |

支持的 `doc_type`：

```text
ADMISSION_RECORD
FIRST_PROGRESS_NOTE
DAILY_PROGRESS_NOTE
DISCHARGE_SUMMARY
NURSING_RECORD
HANDOVER_RECORD
RESCUE_RECORD
```

AI `READY` 只表示生成了可供医生编辑的候选内容。模型关闭、超时、限流、输出结构错误或引用校验失败都返回失败，不能显示为“质控通过”或“文书已完成”。

### 4.5 病案首页、标准词和 ICD-10

前缀：`/v1/medical-record-assistant`

```text
GET  /encounters/{encounter_no}/homepage
PUT  /encounters/{encounter_no}/homepage
POST /encounters/{encounter_no}/homepage/refresh
POST /encounters/{encounter_no}/homepage/confirm
GET  /standard-packages
POST /terminology-suggestions
POST /encounters/{encounter_no}/icd-suggestions
POST /icd-mappings/{mapping_id}/confirm
```

未接入的数据必须保持 `NOT_CONNECTED`，人工数据明确标记 `MANUAL_IMPORT`。ICD-10 映射必须由医生确认。

### 4.6 归档、检索、导出和统计

前缀：`/v1/medical-record-assistant`

```text
POST /encounters/{encounter_no}/archive
GET  /encounters/{encounter_no}/archive
GET  /archives/search
POST /export-tasks
GET  /export-tasks/{task_id}
GET  /export-tasks/{task_id}/content
GET  /statistics
GET  /statistics.csv
```

归档失败必须展示未通过的业务门禁。导出内容位于 `data.content`，是 Base64 字符串；界面结合 `content_type`、`file_name` 和 `content_hash` 生成下载并校验。

`REAL` 与 `DEMO` 必须分开显示，不得合并统计。

### 4.7 护士站、组织与授权管理

管理端使用：

```text
/v1/inpatient/admin
```

主要能力包括组织主数据、院区、科室、病区、护士站、床位归属、人员资质、临时覆盖、排班、病区标准、价格规则和住院适配器状态。

管理员为住院核心配置医生可见范围：

```text
POST /admin/medical-record-assistant/doctor-ward-assignments
POST /admin/medical-record-assistant/doctor-patient-grants
```

工作人员端使用 `/v1/inpatient/staff` 查看护士站看板、执行护理任务、记录观察和临床结果。`TECH_ADMIN` 只能用于系统配置，不能作为临床执行人员。

### 4.8 费用、结算、支付与退款

住院价格、费用明细、人工调整、结算快照由 `medicalrecordassistant` 维护；钱包、总账订单、支付和原路退款由 `billing` 维护。

主要调用：

```text
POST /v1/inpatient/admin/prices
POST /v1/inpatient/staff/approval-requests
POST /v1/inpatient/staff/approval-requests/{approval_id}/decide
POST /v1/inpatient/staff/charges/{charge_id}/adjustments
POST /v1/medical-record-assistant/encounters/{encounter_no}/settlements
POST /v1/billing/orders/{order_no}/pay
POST /v1/billing/orders/{order_no}/refund
GET  /v1/patient/inpatient/billing
```

价格发布、人工调整和退款需要两名不同且当前有效的人员完成双人审批。前端不能提交自定义的第二执行者编号代替第二人的真实认证。

### 4.9 患者端

患者住院门户：

```text
GET  /v1/patient/inpatient/portal
GET  /v1/patient/inpatient/records
POST /v1/patient/inpatient/records/{record_id}/respond
POST /v1/patient/inpatient/requests
GET  /v1/patient/inpatient/billing
```

患者归档病案：

```text
GET /v1/patient/medical-record-assistant/archives
```

患者只能查看本人已发布或已归档数据。患者响应、补充资料和请求提交应保存服务器时间、选择和原因。

## 5. 推荐调用流程

### 5.1 首次建档与入院

1. `POST /v1/medical-record-assistant/cases` 创建或取得患者住院病案。
2. 需要基础健康资料时创建导入候选，展示字段差异，只接受用户选中的字段。
3. 查询病区和空闲床位。
4. 创建预入院并按需要预留床位。
5. 调用预入院确认入院或直接办理入院，保存返回的 `encounter_no`。

示例：

```json
{
  "case_no": "CASE_20261226_0001",
  "ward_id": "WARD_001",
  "bed_id": "BED_001",
  "attending_doctor_id": "D001",
  "nursing_level": "二级护理",
  "condition_level": "稳定",
  "chief_complaint": "发热 2 天",
  "admission_diagnosis": "发热待查",
  "reason": "首次入院"
}
```

请求同时携带 `X-Request-ID`。成功结果中的 `encounter_no` 是后续住院业务的主键。

### 5.2 创建、生成、质控和签署文书

1. 查询已发布模板。
2. 人工创建草稿；或创建 AI 生成任务并轮询。
3. 医生读取候选内容并保存版本。
4. 对指定文书或整个住院周期执行质控。
5. 修正确定性缺陷，由医生裁决需要人工判断的 AI 缺陷。
6. 提交并签署当前版本。

保存新版本后，旧版本上的质控结论立即失效，前端必须重新查询。

### 5.3 出院、归档和导出

1. 完成必需文书、病案首页、诊断确认、费用结算和未完成临床事项。
2. 调用出院接口，门禁不通过时展示服务端返回的具体阻断项。
3. 调用归档接口，保存 `archive_id`、`snapshot_version` 和 `snapshot_hash`。
4. 创建导出任务并轮询；`READY` 后再下载内容。

### 5.4 真实护理任务与观察

1. 从有效医嘱生成或由医生创建真实护理任务。
2. 医生或具有授权的工作人员分派任务。
3. 实际执行人员读取任务并记录身份核对、实际结果和双人复核。
4. 服务端确认任务完成并保留来源记录。
5. 高风险观察自动生成紧急待办和医生通知。

模型或智能体关闭不影响以上人工流程。

## 6. 前端联调验收清单

- 医生、患者、工作人员和管理员身份不混用；
- 所有写请求携带独立 `X-Request-ID`，网络重试复用原值；
- 更新使用最新 `expected_version`，冲突后刷新确认；
- 列表使用命名数组并按实际返回条数判断是否结束；
- `NOT_CONNECTED`、`DEMO_ADAPTER`、`REAL` 和模型失败均有明确界面状态；
- 异步任务进入终态后再继续后续流程；
- 质控绑定文书版本，新版本不会沿用旧质控结论；
- 转床、出院和归档由服务端门禁控制，前端不使用本地状态绕过；
- 患者端不接收医生端或管理端凭据；
- 正式环境不包含默认开发密钥、演示适配器伪装或浏览器中的 `AdminToken`。

## 7. 后端启动与验证入口

本地完整环境：

```text
make build
make up
make smoke
```

迁移目录：

```text
migrations/medicalrecordassistant
migrations/billing
```

后端契约测试、普通 Go 测试、竞态检查、lint 和构建是重新发布前的必跑项。正式环境验收还必须使用真实 MySQL、Kafka 和部署网络重新执行迁移、启动、备份恢复与端到端流程。
