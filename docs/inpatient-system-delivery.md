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

本地 Compose 默认监听两个网关端口：

```text
业务接口：http://127.0.0.1:8080
管理接口：http://127.0.0.1:8090
```

正式患者端、医生端和院内工作人员端使用业务接口。受控管理端使用管理接口。仓库本地端口避让配置会把业务端口映射为 `28080`，部署环境由网关对外域名替换，不在前端写死本机地址。

### 2.2 前缀和角色

| 调用方 | 路径前缀 | 身份 |
| --- | --- | --- |
| 医生端 | `/v1/medical-record-assistant`、`/v1/inpatient/doctor` | `DOCTOR` JWT |
| 院内工作人员端 | `/v1/inpatient/staff` | `STAFF` JWT |
| 管理端 | `/v1/inpatient/admin`、智能体管理接口 | 管理网关的受控管理员凭据 |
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

### 2.3 管理接口所在网关

以下管理接口位于管理网关 `8090`：

```text
/v1/inpatient/admin/*
/admin/medical-record-assistant/continuous-authorizations*
/admin/medical-record-assistant/tasks*
/admin/medical-record-assistant/authorized-actions
/admin/medical-record-assistant/emergency-stops
/admin/medical-record-assistant/pilot-audit-exports
/admin/medical-record-assistant/shadow-comparisons
```

普通住院模块中随业务服务注册、但要求管理员令牌的接口仍位于业务网关 `8080`：

```text
/v1/medical-record-assistant/standard-packages
/v1/medical-record-assistant/document-templates
/admin/medical-record-assistant/doctor-ward-assignments
/admin/medical-record-assistant/doctor-patient-grants
/admin/medical-record-assistant/document-templates/*
/admin/medical-record-assistant/archive-search-index/rebuild
/admin/medical-record-assistant/agent-governance*
/admin/medical-record-assistant/inpatient-adapters
```

### 2.4 可信身份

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
| 正式入院、住院列表和详情 | 通过预入院 `POST /pre-admissions/{pre_admission_no}/admit` 完成正式入院；查询使用 `GET /encounters`、`GET /encounters/{encounter_no}` |
| 更新住院周期 | `PATCH /encounters/{encounter_no}` |
| 转床和事件时间线 | `POST /encounters/{encounter_no}/transfer-bed`、`GET /encounters/{encounter_no}/events` |

`POST /encounters` 和 `POST /encounters/{encounter_no}/discharge` 已停用。正式入院必须经过预入院和有效床位预留；正式出院使用医生临床工作流中的 `DISCHARGE_APPLICATION`，由服务端重新执行全部出院门禁。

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

病案存在且医生有访问权、但首页尚未生成时，`GET homepage` 返回成功且省略 `homepage` 字段，前端按“尚未生成”处理并提供刷新入口。病案不存在或无访问权仍返回 `40401`。`GET` 不会隐式生成草稿；只有显式调用 `POST .../homepage/refresh` 后才创建草稿。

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

归档检索的 `q` 匹配患者姓名、科室、病区编号/名称、病案号、住院号、患者编号、诊断文本和文书文本；科室、文书类型、时间范围筛选与 `q` 使用 `AND`。结果返回归档时保存的患者姓名、科室及病区快照，并通过 `match_location` 标识 `patient`、`department`、`ward`、`diagnosis`、`document` 或 `identifier`。其中 `diagnosis` 与 `document` 保持既有小写值兼容。修改已归档快照不会改变历史检索内容；新增字段上线后由管理员调用 `POST /admin/medical-record-assistant/archive-search-index/rebuild` 补齐历史数据。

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
POST /v1/inpatient/staff/encounters/{encounter_no}/settlements
POST /v1/billing/orders/{order_no}/pay
POST /v1/inpatient/staff/billing/orders/{order_no}/refund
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

首次联调不能直接从创建病案开始。管理员必须先完成以下初始化；管理接口使用管理网关 `8090`。本地执行 `make up` 时，演示病区 `WARD_DEMO_01` 的标准、护士站与床位归属已由 seed 幂等补齐。

1. 创建并启用病区、科室和床位。医生如果不是病区常驻人员，先调用 `POST /admin/medical-record-assistant/doctor-ward-assignments` 授予有效病区访问权；未获得病区权限的医生不能在该病区创建或维护床位。
2. 调用 `POST /v1/inpatient/admin/ward-standards` 为病区创建服务标准草稿，至少把本次要使用的护理等级写入 `supported_care_levels`；再调用 `POST /v1/inpatient/admin/ward-standards/{standard_id}/publish`，携带创建结果中的 `expected_version` 发布。入院只接受生效中的已发布标准。
3. 调用 `POST /v1/inpatient/admin/nurse-stations` 创建启用中的护士站，再调用 `PATCH /v1/inpatient/admin/beds/{bed_id}/nurse-station`，用床位当前版本绑定默认护士站。
4. 通过 `PUT /v1/inpatient/admin/staff-credentials/{staff_id}` 为医生、护士、收费员等执行人员配置当前有效的人员资质和所需权限；需要临时跨病区或换班覆盖时，再通过 `POST /v1/inpatient/admin/coverage-assignments` 创建覆盖授权。没有人员资质的医生仍可凭有效就诊访问权读写普通观察记录，但其他受人员授权保护的动作仍需对应资质。复用现有检验工作台时，网关固定身份 `LAB_001` 需要 `CLINICAL_REQUEST_EXECUTE`、`CLINICAL_RESULT_PUBLISH` 和 `INPATIENT_RECORD_VIEW`，并覆盖其处理病区；入院登记员需要 `REGISTRAR` 资质、病区覆盖和 `ADMISSION_MANAGE`。
5. 医生创建病案前，管理员调用 `POST /admin/medical-record-assistant/doctor-patient-grants` 授予医生-患者访问权。具备病区访问权不会自动替代该患者授权；未授权时 `POST /v1/medical-record-assistant/cases` 返回 `404`。

所有写请求必须携带独立的 `X-Request-ID`；网络重试复用原值。创建、发布和绑定结果中的版本号应传给下一步或保存，不能凭本地状态推测。

门诊转住院不再要求先手工创建病案和患者授权。医生对已签门诊就诊调用创建预入院接口时，传 `source=OUTPATIENT` 和 `source_encounter_id`，`case_no` 可省略；网关向 `ai-triage` 核对就诊归属及 `COMPLETED` 状态，随后通过住院管理能力建立或取得病案，并把原门诊就诊编号保存在预入院记录中。门诊医生仍须具备目标病区访问权。具备 `REGISTRAR` 资质、有效病区覆盖和 `ADMISSION_MANAGE` 权限的 `STAFF` 用户可以调用同一组预入院、床位预留、取消和正式入院入口。

完成上述前置条件后执行：

1. 普通来源先调用 `POST /v1/medical-record-assistant/cases` 创建或取得患者住院病案；门诊转住院由预入院入口按 `source_encounter_id` 自动完成这一步。
2. 需要基础健康资料时创建导入候选，展示字段差异，只接受用户选中的字段。候选同时读取 `record` 基础资料和 `ai-triage` 已签正式门诊记录；已签记录写入既往就诊字段，重复导入不新增同一门诊就诊。
3. 查询病区和空闲床位。
4. 调用 `POST /v1/medical-record-assistant/pre-admissions` 创建预入院。没有可用床位时进入等待队列；指定空闲床位时服务端完成预留。
5. 需要单独锁定时调用 `POST .../pre-admissions/{pre_admission_no}/reserve-bed`。
6. 调用 `POST .../pre-admissions/{pre_admission_no}/admit` 正式入院，保存返回的 `encounter_no`。

不要再使用 `POST /v1/medical-record-assistant/encounters`。该接口仅为兼容旧客户端保留停用响应，不会绕过预入院和床位流程。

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
2. 医生调用 `POST /v1/inpatient/doctor/records` 创建 `resource_type=DISCHARGE_APPLICATION`，服务端初始状态为 `REQUESTED`。
3. 取消申请时调用 `POST /v1/inpatient/doctor/records/{record_id}/transitions`，传 `action=CANCEL`、最新 `expected_version` 和原因。
4. 正式出院时传 `action=CONFIRM`、最新 `expected_version`、原因和独立第二执行者编号 `secondary_actor_id`。服务端会重新检查临床、文书、质控、费用结算等全部门禁，不通过时不会结束住院。
5. 调用归档接口，保存 `archive_id`、`snapshot_version` 和 `snapshot_hash`。
6. 创建导出任务并轮询；`READY` 后再下载内容。

不要再调用 `POST /v1/medical-record-assistant/encounters/{encounter_no}/discharge`。该接口已停用，不能绕过出院申请与双人确认。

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

`make up` 只启动核心服务，不会拉取 Prometheus 和 Jaeger。需要指标和链路观测时，在核心服务启动后额外执行：

```text
make observability-up
```

宿主机 `9080` 被占用时，在 `deploy/.env` 或启动环境中设置 `PAY_MOCK_PORT=19080`；容器内服务仍通过 `pay-mock:9080` 调用，不需要修改 `PAY_MOCK_BASE_URL`。离线环境可跳过 `make observability-up`，核心住院流程不依赖观测镜像。

迁移目录：

```text
migrations/medicalrecordassistant
migrations/billing
```

后端契约测试、普通 Go 测试、竞态检查、lint 和构建是重新发布前的必跑项。正式环境验收还必须使用真实 MySQL、Kafka 和部署网络重新执行迁移、启动、备份恢复与端到端流程。

从旧版 `caseassistant` 部署升级时，`make migrate` 会在目标库为空时把 `hospital_caseassistant` 的基础表迁移到 `hospital_medicalrecordassistant`；两个库都非空时会拒绝自动合并，要求先人工核对。迁移后必须使用 `MEDICALRECORDASSISTANT_MYSQL_DSN` 指向新库，并同步更新新的数据库备份/恢复账号；旧的 `CASEASSISTANT_MYSQL_DSN`、`CASEASSISTANT_DB_USER`、`CASEASSISTANT_DB_PASSWORD`、`CASEASSISTANT_RESTORE_USER` 和 `CASEASSISTANT_RESTORE_PASSWORD` 不再用于数据库连接。非数据库应用配置和备份加密密钥仍可使用旧的 `CASEASSISTANT_*` 变量。网关保留 `/v1/case-assistant`、`/v1/patient/case-assistant` 和 `/admin/case-assistant` 过渡别名，待所有客户端完成更名后再移除。

## 8. 前端自助接入索引

### 8.1 如何使用 OpenAPI

本手册说明功能范围、调用顺序和业务语义；[OpenAPI](./api/openapi.yaml) 是请求字段、必填项、枚举、长度、响应结构和权限的唯一机器契约。下面每个接口都列出 `operationId`，在 OpenAPI 中搜索该值即可定位完整定义。

建议前端直接生成类型和调用骨架，不要手工抄写 DTO：

```bash
npx openapi-typescript docs/api/openapi.yaml -o src/api/generated.ts
```

也可以导入 Swagger UI、Postman 或 Insomnia：

```bash
npx @redocly/cli build-docs docs/api/openapi.yaml --output openapi.html
```

生成类型后，以 `paths` 中的路径和 HTTP 方法调用，不要只依赖类型名称。复杂 JSON 字符串字段必须先解析为对象，再按业务类型使用。

### 8.2 通用对象和字段

所有成功响应使用以下外形：

```ts
type Response<T> = {
  code: number;
  msg: string;
  request_id?: string;
  data: T;
};
```

业务成功必须同时满足 HTTP 成功和 `code === 0`。失败以 `code` 分支处理。

常见对象和定位方式：

| 对象 | OpenAPI Schema 或响应 | 前端用途 |
| --- | --- | --- |
| 患者住院病案 | `CaseEnvelope` / `CaseListEnvelope` | 病案列表、详情、版本修改 |
| 住院周期 | `EncounterEnvelope` / `EncounterListEnvelope` | 在院状态、床位、医护分工和生命周期 |
| 床位与病区 | `BedEnvelope`、`WardEnvelope`及相关列表 | 选择空床、等待队列、转床 |
| 住院文书 | `DocumentEnvelope`、`DocumentVersionEnvelope` | 编辑、提交、签署、修订 |
| 通用临床记录 | `InpatientRecordEnvelope`、`InpatientRecordListEnvelope` | 医嘱、申请、护理、安全、出院申请等 |
| 观察记录 | `InpatientObservationEnvelope`及列表 | 生命体征、出入量、风险评分 |
| 质控运行和缺陷 | 对应 Quality 响应 | 确定性缺陷、AI 缺陷、整改和裁决 |
| 归档与导出 | Archive / Export 响应 | 归档门禁、快照、Base64 导出 |
| 费用与结算 | Inpatient Billing / Settlement 响应 | 费用、调整、结算和统一订单 |

通用住院记录请求中的 `data_json` 必须是 JSON 对象序列化后的字符串。例如：

```json
{
  "resource_type": "DISCHARGE_APPLICATION",
  "business_no": "DISCHARGE_20261226_001",
  "encounter_no": "ENC_20261226_0001",
  "priority": "NORMAL",
  "data_json": "{\"discharge_diagnosis\":\"肺炎好转\",\"follow_up\":\"一周后复诊\"}"
}
```

前端不能自行修改 `data_json` 的业务字段名称或状态。不同 `resource_type` 的字段语义、合法动作和双人核对要求由 OpenAPI 描述与服务端状态机决定。

### 8.3 页面按钮与状态

| 对象 | 状态与按钮规则 |
| --- | --- |
| 预入院 | `WAITING` 可预留或取消；`RESERVED` 可确认入院、取消或等待过期；`ADMITTED` 只读；`CANCELLED` 和 `EXPIRED` 只读 |
| 住院周期 | `IN_HOSPITAL` 可执行在院流程；存在出院申请时可显示待出院；`DISCHARGED` 只允许补建允许的出院小结和归档；`ARCHIVED` 只读并支持修订流程之外的导出 |
| 床位 | `AVAILABLE` 仅可按业务规则停用/维修；`RESERVED`、`OCCUPIED`、`CLEANING` 不能由通用床位按钮手工释放或设为占用 |
| 文书 | `DRAFT` 可编辑并提交；`SUBMITTED` 可签署或发起允许的动作；`SIGNED` 只能通过 `revise` 发起修订；`ARCHIVED` 只读 |
| 出院申请 | `REQUESTED` 可 `CANCEL` 或 `CONFIRM`；`CONFIRMED` 表示正式出院；`CANCELLED` 只读并保留历史 |
| AI/导出任务 | 仅在 `READY` 后展示候选或下载；`PENDING/PROCESSING` 禁用完成按钮；`FAILED` 明确展示失败，不显示为通过 |
| 质控 | 新文书版本会生成新的质控状态；旧版本已通过结论不能沿用到新版本 |

所有状态按钮都要同时检查：当前主体权限、对象版本、状态转换、必需证据和毒理/双人/结算门禁。服务端仍是最终裁决者，`40901` 表示用户看到的对象已经过期。

### 8.4 普通住院与文书 AI 接口索引

以下操作属于普通住院核心的 `medicalrecordassistant` 服务。`POST /encounters` 和直接 `discharge` 仅用于兼容旧客户端，前端不得作为正式流程调用。

| 方法 | 路径 | 用途 | `operationId` |
| --- | --- | --- | --- |
| GET | `/v1/medical-record-assistant/cases` | 分页查询住院病案 | `listMedicalRecordAssistantCases` |
| POST | `/v1/medical-record-assistant/cases` | 创建患者级住院病案 | `createMedicalRecordAssistantCase` |
| GET | `/v1/medical-record-assistant/cases/{case_no}` | 读取住院病案 | `getMedicalRecordAssistantCase` |
| PUT | `/v1/medical-record-assistant/cases/{case_no}` | 按版本修改住院病案字段 | `updateMedicalRecordAssistantCase` |
| POST | `/v1/medical-record-assistant/case-imports` | 从 `record` 生成病案导入候选 | `createMedicalRecordAssistantImport` |
| GET | `/v1/medical-record-assistant/case-imports/{candidate_id}` | 读取导入候选和字段差异 | `getMedicalRecordAssistantImport` |
| POST | `/v1/medical-record-assistant/case-imports/{candidate_id}/accept` | 接受导入候选中的选定字段 | `acceptMedicalRecordAssistantImport` |
| POST | `/v1/medical-record-assistant/case-imports/{candidate_id}/discard` | 放弃导入候选 | `discardMedicalRecordAssistantImport` |
| GET | `/v1/medical-record-assistant/wards` | 查询病区 | `listMedicalRecordAssistantWards` |
| POST | `/v1/medical-record-assistant/wards` | 创建病区 | `createMedicalRecordAssistantWard` |
| GET | `/v1/medical-record-assistant/beds` | 查询床位 | `listMedicalRecordAssistantBeds` |
| POST | `/v1/medical-record-assistant/beds` | 创建床位 | `createMedicalRecordAssistantBed` |
| PATCH | `/v1/medical-record-assistant/beds/{bed_id}/status` | 更新空闲床位状态 | `updateMedicalRecordAssistantBedStatus` |
| GET | `/v1/medical-record-assistant/encounters` | 查询住院周期 | `listMedicalRecordAssistantEncounters` |
| POST | `/v1/medical-record-assistant/encounters` | **已停用**，正式入院走预入院流程 | `admitMedicalRecordAssistantPatient` |
| GET | `/v1/medical-record-assistant/encounters/{encounter_no}` | 读取住院周期 | `getMedicalRecordAssistantEncounter` |
| PATCH | `/v1/medical-record-assistant/encounters/{encounter_no}` | 更新医护分工、护理级别和病情 | `updateMedicalRecordAssistantEncounter` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/transfer-bed` | 原子转床 | `transferMedicalRecordAssistantBed` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/discharge` | **已停用**，正式出院走 `DISCHARGE_APPLICATION` | `dischargeMedicalRecordAssistantEncounter` |
| GET | `/v1/medical-record-assistant/encounters/{encounter_no}/events` | 查询住院事件时间线 | `listMedicalRecordAssistantEncounterEvents` |
| GET | `/v1/medical-record-assistant/care-sources` | 查询模拟护理执行来源 | `listMedicalRecordAssistantCareSources` |
| POST | `/v1/medical-record-assistant/care-sources` | 创建模拟护理执行来源 | `createMedicalRecordAssistantCareSource` |
| PATCH | `/v1/medical-record-assistant/care-sources/{source_id}` | 更新模拟护理执行来源 | `updateMedicalRecordAssistantCareSource` |
| GET | `/v1/medical-record-assistant/care-tasks` | 分页查询护理任务 | `listMedicalRecordAssistantCareTasks` |
| POST | `/v1/medical-record-assistant/care-tasks` | 创建护理任务并立即派遣 | `createMedicalRecordAssistantCareTask` |
| POST | `/v1/medical-record-assistant/care-tasks/{task_id}/confirm` | 确认护理任务完成 | `confirmMedicalRecordAssistantCareTask` |
| GET | `/v1/medical-record-assistant/document-templates` | 查询版本化文书模板 | `listMedicalRecordAssistantDocumentTemplates` |
| POST | `/v1/medical-record-assistant/document-templates` | 创建不可变文书模板版本 | `createMedicalRecordAssistantDocumentTemplate` |
| GET | `/v1/medical-record-assistant/documents` | 查询住院文书 | `listMedicalRecordAssistantDocuments` |
| POST | `/v1/medical-record-assistant/documents` | 创建人工文书草稿 | `createMedicalRecordAssistantDocumentDraft` |
| GET | `/v1/medical-record-assistant/documents/{document_id}` | 读取文书当前版本 | `getMedicalRecordAssistantDocument` |
| GET | `/v1/medical-record-assistant/documents/{document_id}/versions` | 查询不可变文书版本 | `listMedicalRecordAssistantDocumentVersions` |
| PUT | `/v1/medical-record-assistant/documents/{document_id}/versions` | 保存新的草稿版本 | `updateMedicalRecordAssistantDocumentVersion` |
| POST | `/v1/medical-record-assistant/documents/{document_id}/submit` | 提交当前文书版本 | `submitMedicalRecordAssistantDocument` |
| POST | `/v1/medical-record-assistant/documents/{document_id}/sign` | 医生签署文书版本 | `signMedicalRecordAssistantDocument` |
| POST | `/v1/medical-record-assistant/documents/{document_id}/revise` | 从已签署版本创建修订草稿 | `reviseMedicalRecordAssistantDocument` |
| GET | `/v1/medical-record-assistant/document-deadlines` | 查询服务器权威文书时限 | `listMedicalRecordAssistantDocumentDeadlines` |
| POST | `/v1/medical-record-assistant/document-generation-tasks` | 创建 AI 文书草稿生成任务 | `createMedicalRecordAssistantDocumentGenerationTask` |
| GET | `/v1/medical-record-assistant/document-generation-tasks/{task_id}` | 查询 AI 文书生成任务 | `getMedicalRecordAssistantDocumentGenerationTask` |
| POST | `/v1/medical-record-assistant/quality-runs` | 创建质控运行 | `createMedicalRecordAssistantQualityRun` |
| GET | `/v1/medical-record-assistant/quality-runs/{run_id}` | 查询质控运行 | `getMedicalRecordAssistantQualityRun` |
| GET | `/v1/medical-record-assistant/quality-defects` | 查询授权住院的质控缺陷 | `listMedicalRecordAssistantQualityDefects` |
| POST | `/v1/medical-record-assistant/quality-defects/{defect_id}/remediation` | 提交缺陷整改证据 | `submitMedicalRecordAssistantDefectRemediation` |
| POST | `/v1/medical-record-assistant/quality-defects/{defect_id}/adjudicate` | 医生裁决 AI 不确定性缺陷 | `adjudicateMedicalRecordAssistantQualityDefect` |
| GET | `/v1/medical-record-assistant/encounters/{encounter_no}/homepage` | 查询病案首页 | `getMedicalRecordAssistantHomepage` |
| PUT | `/v1/medical-record-assistant/encounters/{encounter_no}/homepage` | 修订病案首页字段 | `updateMedicalRecordAssistantHomepage` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/homepage/refresh` | 从已确认住院数据刷新首页 | `refreshMedicalRecordAssistantHomepage` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/homepage/confirm` | 医生确认病案首页诊断 | `confirmMedicalRecordAssistantHomepage` |
| POST | `/v1/medical-record-assistant/standard-packages` | 导入版本化标准数据包 | `importMedicalRecordAssistantStandardPackage` |
| GET | `/v1/medical-record-assistant/standard-packages` | 查询标准数据包版本 | `listMedicalRecordAssistantStandardPackages` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/icd-suggestions` | 建议 ICD-10 编码 | `suggestMedicalRecordAssistantIcdMappings` |
| POST | `/v1/medical-record-assistant/icd-mappings/{mapping_id}/confirm` | 人工确认 ICD-10 映射 | `confirmMedicalRecordAssistantIcdMapping` |
| POST | `/v1/medical-record-assistant/encounters/{encounter_no}/archive` | 执行受控归档 | `createMedicalRecordAssistantArchive` |
| GET | `/v1/medical-record-assistant/encounters/{encounter_no}/archive` | 查询住院归档 | `getMedicalRecordAssistantArchive` |
| GET | `/v1/medical-record-assistant/archives/search` | 全文检索本人授权归档 | `searchMedicalRecordAssistantArchives` |
| POST | `/v1/medical-record-assistant/export-tasks` | 创建导出任务 | `createMedicalRecordAssistantExportTask` |
| GET | `/v1/medical-record-assistant/export-tasks/{task_id}` | 查询导出任务 | `getMedicalRecordAssistantExportTask` |
| GET | `/v1/medical-record-assistant/export-tasks/{task_id}/content` | 下载已完成导出内容 | `getMedicalRecordAssistantExportContent` |
| GET | `/v1/medical-record-assistant/statistics` | 查询授权范围统计 | `getMedicalRecordAssistantStatistics` |
| GET | `/v1/medical-record-assistant/statistics.csv` | 导出授权范围 CSV | `getMedicalRecordAssistantStatisticsCsv` |
| POST | `/v1/medical-record-assistant/terminology-suggestions` | 提供标准术语建议 | `suggestMedicalRecordAssistantTerminology` |
| GET | `/v1/patient/medical-record-assistant/archives` | 患者查看本人归档病案 | `listPatientMedicalRecordAssistantArchives` |
| GET | `/v1/medical-record-assistant/pre-admissions` | 查询预入院 | `listMedicalRecordAssistantPreAdmissions` |
| POST | `/v1/medical-record-assistant/pre-admissions` | 创建预入院或等待队列项 | `createMedicalRecordAssistantPreAdmission` |
| GET | `/v1/medical-record-assistant/pre-admissions/{pre_admission_no}` | 读取预入院 | `getMedicalRecordAssistantPreAdmission` |
| POST | `/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/reserve-bed` | 为预入院预留床位 | `reserveMedicalRecordAssistantPreAdmissionBed` |
| POST | `/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/cancel` | 取消预入院并释放床位 | `cancelMedicalRecordAssistantPreAdmission` |
| POST | `/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/admit` | 转为正式入院 | `admitMedicalRecordAssistantPreAdmission` |
| GET | `/v1/medical-record-assistant/bed-waitlist` | 查询床位等待队列 | `listMedicalRecordAssistantBedWaitlist` |
| GET | `/v1/medical-record-assistant/bed-cleaning-tasks` | 查询床位清洁任务 | `listMedicalRecordAssistantBedCleaningTasks` |
| POST | `/v1/medical-record-assistant/bed-cleaning-tasks/{task_id}/complete` | 完成清洁并恢复可用 | `completeMedicalRecordAssistantBedCleaning` |
| GET | `/v1/medical-record-assistant/bed-occupancy-history` | 查询床位占用历史 | `listMedicalRecordAssistantBedOccupancyHistory` |

管理员配置与权限接口：

| 方法 | 路径 | 用途 | `operationId` |
| --- | --- | --- | --- |
| POST | `/admin/medical-record-assistant/doctor-ward-assignments` | 授权医生访问病区 | `upsertMedicalRecordAssistantDoctorWardAssignment` |
| POST | `/admin/medical-record-assistant/doctor-patient-grants` | 授权医生处理指定患者 | `upsertMedicalRecordAssistantDoctorPatientGrant` |
| PATCH | `/admin/medical-record-assistant/document-templates/{template_id}/publish` | 发布或停用文书模板版本 | `setMedicalRecordAssistantTemplatePublished` |
| POST | `/admin/medical-record-assistant/document-templates/rollback` | 回滚文书模板发布版本 | `rollbackMedicalRecordAssistantTemplate` |
| POST | `/admin/medical-record-assistant/archive-search-index/rebuild` | 重建归档检索索引 | `rebuildMedicalRecordAssistantArchiveSearchIndex` |

### 8.5 住院临床、护理、安全、财务和患者端接口索引

以下 126 个操作属于 `/v1/inpatient/*` 和 `/v1/patient/inpatient/*`。`/v1/inpatient/admin/*` 使用管理网关 `8090`；医生、工作人员和患者接口使用业务网关 `8080`。

| 方法 | 路径 | 用途 | `operationId` |
| --- | --- | --- | --- |
| GET | `/v1/inpatient/admin/nurse-stations` | 查询护士站 | `listInpatientNurseStations` |
| POST | `/v1/inpatient/admin/nurse-stations` | 创建护士站 | `createInpatientNurseStation` |
| PATCH | `/v1/inpatient/admin/beds/{bed_id}/nurse-station` | 设置床位默认护士站 | `assignInpatientBedNurseStation` |
| PUT | `/v1/inpatient/admin/staff-credentials/{staff_id}` | 更新医护岗位、职称、能级和权限 | `upsertInpatientStaffCredential` |
| GET | `/v1/inpatient/admin/staff-credentials/{staff_id}/authorization` | 检查指定病区和时间的操作授权 | `getInpatientStaffAuthorization` |
| GET | `/v1/inpatient/admin/coverage-assignments` | 查询临时覆盖授权 | `listInpatientCoverageAssignments` |
| POST | `/v1/inpatient/admin/coverage-assignments` | 创建临时覆盖授权 | `createInpatientCoverageAssignment` |
| POST | `/v1/inpatient/admin/coverage-assignments/{coverage_id}/cancel` | 取消临时覆盖授权 | `cancelInpatientCoverageAssignment` |
| GET | `/v1/inpatient/admin/ward-standards` | 查询病区服务标准 | `listInpatientWardStandards` |
| POST | `/v1/inpatient/admin/ward-standards` | 创建病区标准草稿 | `createInpatientWardStandard` |
| POST | `/v1/inpatient/admin/ward-standards/{standard_id}/publish` | 发布病区标准 | `publishInpatientWardStandard` |
| GET | `/v1/inpatient/admin/ward-shifts` | 查询病房排班与值班 | `listInpatientWardShifts` |
| POST | `/v1/inpatient/admin/ward-shifts` | 创建排班草稿 | `createInpatientWardShift` |
| POST | `/v1/inpatient/admin/ward-shifts/{shift_id}/publish` | 发布或撤回排班 | `setInpatientWardShiftPublished` |
| POST | `/v1/inpatient/doctor/encounters/{encounter_no}/nursing-level` | 切换护理等级 | `setInpatientPatientNursingLevel` |
| GET | `/v1/inpatient/doctor/encounters/{encounter_no}/nursing-levels` | 查询护理等级历史 | `listInpatientPatientNursingLevels` |
| POST | `/v1/inpatient/doctor/encounters/{encounter_no}/attending-doctor-change` | 发起主管医生交接 | `changeInpatientAttendingDoctor` |
| POST | `/v1/inpatient/doctor/encounters/{encounter_no}/terminate` | 办理死亡、转院或自动离院 | `terminateInpatientStay` |
| POST | `/v1/inpatient/doctor/attending-doctor-changes/{change_id}/accept` | 目标医生确认主管关系 | `acceptInpatientAttendingDoctorChange` |
| GET | `/v1/inpatient/doctor/nursing-tasks` | 医生查询护理任务 | `listInpatientDoctorNursingTasks` |
| POST | `/v1/inpatient/doctor/nursing-tasks` | 医生创建真实护理任务 | `createInpatientNursingTask` |
| POST | `/v1/inpatient/doctor/nursing-tasks/{task_id}/assign` | 医生调整护理任务负责人 | `assignInpatientDoctorNursingTask` |
| GET | `/v1/inpatient/staff/nursing-tasks` | 护士站查询护理任务 | `listInpatientStaffNursingTasks` |
| POST | `/v1/inpatient/staff/nursing-tasks/{task_id}/assign` | 调整护理任务负责人 | `assignInpatientStaffNursingTask` |
| POST | `/v1/inpatient/staff/nursing-tasks/{task_id}/complete` | 记录护理任务实际结果 | `completeInpatientNursingTask` |
| GET | `/v1/inpatient/staff/nurse-stations/{nurse_station_id}/board` | 查询护士站看板 | `getInpatientNurseStationBoard` |
| GET | `/v1/inpatient/staff/handovers` | 查询护理交接 | `listInpatientHandovers` |
| POST | `/v1/inpatient/staff/handovers` | 创建护理交接快照 | `createInpatientHandover` |
| POST | `/v1/inpatient/staff/handovers/{handover_id}/acknowledge` | 接班人员确认交接 | `acknowledgeInpatientHandover` |
| GET | `/v1/inpatient/doctor/records` | 医生查询工作流记录 | `listInpatientDoctorRecords` |
| POST | `/v1/inpatient/doctor/records` | 医生创建医嘱、申请、出院申请等 | `createInpatientDoctorRecord` |
| POST | `/v1/inpatient/doctor/consultations` | 发起院内会诊 | `createInpatientConsultation` |
| POST | `/v1/inpatient/doctor/consultations/{record_id}/transitions` | 执行会诊状态转换 | `transitionInpatientConsultation` |
| POST | `/v1/inpatient/doctor/mdts` | 创建多学科团队 | `createInpatientMDT` |
| POST | `/v1/inpatient/doctor/mdts/{record_id}/opinions` | MDT 成员提交独立意见 | `appendInpatientMDTOpinion` |
| POST | `/v1/inpatient/doctor/mdts/{record_id}/close` | 汇总意见并关闭 MDT | `closeInpatientMDT` |
| POST | `/v1/inpatient/doctor/surgeries` | 创建手术申请 | `createInpatientSurgery` |
| POST | `/v1/inpatient/doctor/surgeries/{record_id}/transitions` | 医生执行手术状态转换 | `transitionInpatientDoctorSurgery` |
| POST | `/v1/inpatient/staff/surgeries/{record_id}/transitions` | 协调岗位执行手术状态转换 | `transitionInpatientStaffSurgery` |
| POST | `/v1/inpatient/doctor/transfusions` | 创建输血申请 | `createInpatientTransfusion` |
| POST | `/v1/inpatient/doctor/transfusions/{record_id}/transitions` | 医生执行输血状态转换 | `transitionInpatientDoctorTransfusion` |
| POST | `/v1/inpatient/doctor/transfusions/{record_id}/process` | 记录输血过程 | `appendInpatientDoctorTransfusionProcess` |
| POST | `/v1/inpatient/doctor/rescues` | 启动抢救 | `createInpatientRescue` |
| POST | `/v1/inpatient/doctor/rescues/{record_id}/entries` | 补录抢救事件 | `appendInpatientRescueEntry` |
| POST | `/v1/inpatient/doctor/rescues/{record_id}/complete` | 结束并复核抢救 | `completeInpatientRescue` |
| POST | `/v1/inpatient/staff/transfusions/{record_id}/transitions` | 血库/输血协调岗位执行状态转换 | `transitionInpatientStaffTransfusion` |
| POST | `/v1/inpatient/staff/transfusions/{record_id}/process` | 护士站记录输血过程 | `appendInpatientStaffTransfusionProcess` |
| POST | `/v1/inpatient/staff/demo-adapter/events` | 写入显式 DEMO 适配事件 | `emitInpatientDemoAdapterEvent` |
| POST | `/v1/inpatient/doctor/risk-scales` | 医生计算风险量表 | `calculateInpatientDoctorRiskScale` |
| POST | `/v1/inpatient/staff/risk-scales` | 护理人员计算风险量表 | `calculateInpatientStaffRiskScale` |
| GET | `/v1/inpatient/staff/scale-rules` | 查询量表规则版本 | `listInpatientScaleRules` |
| POST | `/v1/inpatient/staff/scale-rules` | 发布量表规则版本 | `createInpatientScaleRule` |
| POST | `/v1/inpatient/staff/scale-rules/{rule_id}/retire` | 停用量表规则 | `retireInpatientScaleRule` |
| GET | `/v1/inpatient/doctor/care-devices` | 医生查询约束和管路 | `listInpatientDoctorCareDevices` |
| POST | `/v1/inpatient/doctor/care-devices` | 医生登记护理设备 | `placeInpatientDoctorCareDevice` |
| GET | `/v1/inpatient/staff/care-devices` | 护理人员查询约束和管路 | `listInpatientStaffCareDevices` |
| POST | `/v1/inpatient/staff/care-devices` | 护理人员登记设备 | `placeInpatientStaffCareDevice` |
| POST | `/v1/inpatient/doctor/care-devices/{device_id}/review` | 医生复核设备 | `reviewInpatientDoctorCareDevice` |
| POST | `/v1/inpatient/staff/care-devices/{device_id}/review` | 护理人员复核设备 | `reviewInpatientStaffCareDevice` |
| POST | `/v1/inpatient/doctor/care-devices/{device_id}/remove` | 医生移除设备 | `removeInpatientDoctorCareDevice` |
| POST | `/v1/inpatient/staff/care-devices/{device_id}/remove` | 护理人员移除设备 | `removeInpatientStaffCareDevice` |
| POST | `/v1/inpatient/doctor/records/{record_id}/transitions` | 执行医生工作流转换 | `transitionInpatientDoctorRecord` |
| GET | `/v1/inpatient/doctor/observations` | 医生查询观察记录 | `listInpatientDoctorObservations` |
| POST | `/v1/inpatient/doctor/observations` | 医生记录观察 | `recordInpatientDoctorObservation` |
| POST | `/v1/inpatient/doctor/observations/batch` | 批量记录生命体征 | `recordInpatientDoctorObservationBatch` |
| GET | `/v1/inpatient/staff/records` | 工作人员查询工作区记录 | `listInpatientStaffRecords` |
| POST | `/v1/inpatient/staff/records` | 工作人员创建工作流记录 | `createInpatientStaffRecord` |
| POST | `/v1/inpatient/staff/records/{record_id}/transitions` | 工作人员执行工作流转换 | `transitionInpatientStaffRecord` |
| GET | `/v1/inpatient/staff/observations` | 护士站查询观察记录 | `listInpatientStaffObservations` |
| POST | `/v1/inpatient/staff/observations` | 护士记录观察 | `recordInpatientStaffObservation` |
| POST | `/v1/inpatient/staff/observations/batch` | 护士批量记录生命体征 | `recordInpatientStaffObservationBatch` |
| POST | `/v1/inpatient/staff/clinical-results` | 发布临床结果及修正版本 | `publishInpatientClinicalResult` |
| GET | `/v1/inpatient/doctor/clinical-results` | 医生查询临床结果版本 | `listInpatientClinicalResults` |
| POST | `/v1/inpatient/staff/medication-orders/{record_id}/dispense` | 药房配发药品医嘱 | `dispenseInpatientMedication` |
| POST | `/v1/inpatient/staff/prices/resolve` | 解析收费项目和价格版本 | `resolveInpatientPrice` |
| POST | `/v1/inpatient/staff/charges/automatic` | 生成自动费用 | `createAutomaticInpatientCharge` |
| POST | `/v1/inpatient/staff/encounters/{encounter_no}/settlements` | 生成自费结算单 | `createInpatientSettlement` |
| POST | `/v1/inpatient/staff/financial-transactions` | 旧财务迁移入口，新前端不调用 | `createInpatientFinancialTransaction` |
| POST | `/v1/inpatient/staff/financial-transactions/{record_id}/complete` | 旧财务迁移入口，新前端不调用 | `completeInpatientFinancialTransaction` |
| GET | `/v1/inpatient/staff/consumable-usages` | 反查高值耗材和植入物 | `listInpatientConsumableUsages` |
| POST | `/v1/inpatient/staff/consumable-batches/{batch_no}/recall` | 召回耗材批次 | `recallInpatientConsumableBatch` |
| GET | `/v1/inpatient/staff/workload` | 查询医护工作量 | `queryInpatientWorkload` |
| GET | `/v1/inpatient/staff/workload/snapshots` | 查询工作量快照 | `listInpatientWorkloadSnapshots` |
| POST | `/v1/inpatient/staff/workload/snapshots` | 生成工作量快照 | `createInpatientWorkloadSnapshot` |
| GET | `/v1/inpatient/staff/workload.csv` | 导出工作量 CSV | `exportInpatientWorkloadCsv` |
| POST | `/v1/inpatient/staff/safety-incidents` | 报告不良事件或职业暴露 | `reportInpatientSafetyIncident` |
| POST | `/v1/inpatient/staff/safety-incidents/{record_id}/investigation` | 提报安全事件调查 | `investigateInpatientSafetyIncident` |
| POST | `/v1/inpatient/staff/corrections` | 创建双人纠错记录 | `createInpatientCorrection` |
| GET | `/v1/inpatient/doctor/notifications` | 医生查询通知 | `listInpatientDoctorNotifications` |
| POST | `/v1/inpatient/doctor/notifications/{notification_id}/acknowledge` | 医生确认通知 | `acknowledgeInpatientDoctorNotification` |
| GET | `/v1/inpatient/staff/notifications` | 工作人员查询通知 | `listInpatientStaffNotifications` |
| POST | `/v1/inpatient/staff/notifications/{notification_id}/acknowledge` | 工作人员确认通知 | `acknowledgeInpatientStaffNotification` |
| GET | `/v1/patient/inpatient/portal` | 患者住院门户 | `getPatientInpatientPortal` |
| GET | `/v1/patient/inpatient/records` | 患者可见记录 | `listPatientInpatientRecords` |
| POST | `/v1/patient/inpatient/records/{record_id}/respond` | 患者确认或拒绝 | `respondPatientInpatientRecord` |
| POST | `/v1/patient/inpatient/requests` | 患者提交请求 | `submitPatientInpatientRequest` |
| GET | `/v1/inpatient/admin/campuses` | 查询院区 | `listHospitalCampuses` |
| POST | `/v1/inpatient/admin/campuses` | 创建院区 | `createHospitalCampus` |
| GET | `/v1/inpatient/admin/departments` | 查询科室 | `listHospitalDepartments` |
| POST | `/v1/inpatient/admin/departments` | 创建科室 | `createHospitalDepartment` |
| PATCH | `/v1/inpatient/admin/departments/{department_id}/status` | 启停科室 | `setHospitalDepartmentDisabled` |
| GET | `/v1/inpatient/admin/patient-merge-candidates` | 查询患者合并队列 | `listPatientMergeCandidates` |
| POST | `/v1/inpatient/admin/patient-merge-candidates` | 加入患者合并队列 | `createPatientMergeCandidate` |
| POST | `/v1/inpatient/admin/patient-merge-candidates/{candidate_id}/decision` | 双人审批患者合并 | `decidePatientMergeCandidate` |
| GET | `/v1/inpatient/admin/audit` | 查询住院审计 | `listInpatientAudit` |
| GET | `/v1/inpatient/admin/cases/{case_no}/revisions` | 查询病案修订历史 | `listInpatientCaseRevisions` |
| GET | `/v1/inpatient/admin/ward-standards/{standard_id}/impact` | 预览标准迁移影响 | `previewWardStandardImpact` |
| POST | `/v1/inpatient/admin/encounters/{encounter_no}/ward-standard-migration` | 迁移患者到标准版本 | `migrateInpatientWardStandard` |
| GET | `/v1/inpatient/doctor/observations/fluid-balance` | 医生查询出入量 | `getInpatientDoctorFluidBalance` |
| GET | `/v1/inpatient/staff/observations/fluid-balance` | 护理人员查询出入量 | `getInpatientStaffFluidBalance` |
| POST | `/v1/inpatient/doctor/observations/early-warning-score` | 医生计算早期预警评分 | `calculateInpatientDoctorEarlyWarningScore` |
| POST | `/v1/inpatient/staff/observations/early-warning-score` | 护理人员计算早期预警评分 | `calculateInpatientStaffEarlyWarningScore` |
| POST | `/v1/inpatient/doctor/verbal-orders` | 录入口头或代录医嘱 | `createInpatientVerbalOrder` |
| POST | `/v1/inpatient/doctor/verbal-orders/{record_id}/confirm` | 下达医生确认口头医嘱 | `confirmInpatientVerbalOrder` |
| POST | `/v1/inpatient/doctor/medication-reconciliations` | 创建用药重整草稿 | `createInpatientMedicationReconciliation` |
| POST | `/v1/inpatient/doctor/medication-reconciliations/{record_id}/confirm` | 确认用药重整 | `confirmInpatientMedicationReconciliation` |
| POST | `/v1/inpatient/doctor/order-set-templates` | 发布医嘱套餐模板 | `createInpatientOrderSetTemplate` |
| POST | `/v1/inpatient/doctor/order-sets/apply` | 单事务展开医嘱套餐 | `applyInpatientOrderSet` |
| POST | `/v1/inpatient/staff/medication-reviews` | 药师审核药品医嘱 | `reviewInpatientMedicationOrder` |
| POST | `/v1/inpatient/staff/medication-returns` | 登记药品退药 | `returnInpatientMedication` |
| POST | `/v1/inpatient/admin/prices` | 发布住院价格规则 | `createInpatientPriceRule` |
| POST | `/v1/inpatient/staff/approval-requests` | 发起双人审批 | `createInpatientDualControlApproval` |
| POST | `/v1/inpatient/staff/approval-requests/{approval_id}/decide` | 第二人审批 | `decideInpatientDualControlApproval` |
| POST | `/v1/inpatient/staff/charges/{charge_id}/adjustments` | 创建不可覆盖费用调整 | `createInpatientChargeAdjustment` |
| POST | `/v1/inpatient/staff/billing/orders/{order_no}/refund` | 双人确认后原路退款 | `refundInpatientBillingOrder` |
| GET | `/v1/patient/inpatient/billing` | 患者查询住院费用和订单 | `getPatientInpatientBilling` |

### 8.6 钱包和统一订单入口

| 方法 | 路径 | 用途 | `operationId` |
| --- | --- | --- | --- |
| GET | `/v1/billing/account` | 查询余额及最近流水 | `getAccount` |
| PUT | `/v1/billing/account/settings` | 设置自动扣款 | `setAutoDeduct` |
| POST | `/v1/billing/account/recharge` | 充值 | `recharge` |
| POST | `/v1/billing/account/withdraw` | 提现或退清余额 | `withdraw` |
| GET | `/v1/billing/orders` | 查询本人统一订单 | `listOrders` |
| GET | `/v1/billing/orders/{no}` | 查询订单实时状态 | `getOrder` |
| POST | `/v1/billing/orders/{no}/cancel` | 取消尚未付款的订单 | `cancelOrder` |
| POST | `/v1/billing/orders/{no}/pay` | 患者支付或补差价 | `payOrder` |
| POST | `/v1/billing/orders/{no}/refund` | 普通患者订单退款入口，不等同于住院工作人员双人退款 | `refundOrder` |
| POST | `/v1/billing/orders/{no}/pickup` | 凭码取药 | `pickupOrder` |
| GET | `/v1/patient/inpatient/billing` | 患者查询本人住院费用 | `getPatientInpatientBilling` |

### 8.7 演示账户、种子数据和身份准备

`make up` 会写入以下开发账户，初始密码均为 `123456`：

| 角色 | 用户名 | 主体编号 |
| --- | --- | --- |
| 患者 | `patient_zhang` | `P10001` |
| 患者 | `patient_li` | `P10002` |
| 医生 | `doc_zhang` | `DOC_001` |
| 医生 | `demo_doc_001` | `DOC_DEMO_001` |

住院演示种子：

```text
WARD_DEMO_01
BED_DEMO_01
CASE_DEMO_01
P_DEMO_CASE_01
ENC_DEMO_01
CARE_DEMO_NURSE
CARE_DEMO_ROBOT
CARE_DEMO_DEVICE
TASK_DEMO_01 ... TASK_DEMO_06
```

注意事项：

- `P_DEMO_CASE_01` 带有演示住院数据，但没有对应的种子登录账户；
- `ENC_DEMO_01` 的接诊医生字段为 `DOC_DEMO_01`，当前种子登录医生编号为 `DOC_DEMO_001`；
- 演示医生端时，管理员应先通过病区职责或患者授权接口把登录医生授权到目标病区和患者，再使用该医生重新办理一条演示住院；
- 演示患者端时，使用 `patient_zhang` 登录，再由医生为 `P10001` 创建病案和住院周期；
- `STAFF` 身份需要由环境签发包含 `sub` 和 `role=STAFF` 的 JWT，仓库没有工作人员账号登录表单；
- 管理令牌来自部署环境，不能进入患者端或医生端构建产物。

### 8.8 已注册但尚未收录到 OpenAPI 的护理计划与健康教育接口

Gateway 当前已经注册以下 10 个操作，但现有 [OpenAPI](./api/openapi.yaml) 尚未收录。由于 OpenAPI 属于其他维护范围，这里给出临时完整接入契约；OpenAPI 收录后应继续使用相同路径和字段。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/v1/inpatient/doctor/care-plans` | 医生查询护理计划 |
| POST | `/v1/inpatient/doctor/care-plans` | 医生创建护理计划 |
| POST | `/v1/inpatient/doctor/care-plans/{care_plan_id}/complete` | 医生完成或取消护理计划 |
| GET | `/v1/inpatient/staff/care-plans` | 工作人员查询护理计划 |
| POST | `/v1/inpatient/staff/care-plans` | 工作人员创建护理计划 |
| POST | `/v1/inpatient/staff/care-plans/{care_plan_id}/complete` | 工作人员完成或取消护理计划 |
| GET | `/v1/inpatient/doctor/education` | 医生查询健康教育记录 |
| POST | `/v1/inpatient/doctor/education` | 医生记录健康教育 |
| GET | `/v1/inpatient/staff/education` | 工作人员查询健康教育记录 |
| POST | `/v1/inpatient/staff/education` | 工作人员记录健康教育 |

所有写请求都需要业务网关 `8080` 和 `X-Request-ID`。医生使用 `DOCTOR` JWT；工作人员接口接受当前配置允许的医生或 `STAFF` 身份，具体临床权限仍由服务端校验。

创建护理计划请求：

```json
{
  "encounter_no": "ENC_20261226_0001",
  "nursing_diagnosis": "有跌倒风险",
  "goals_json": "[{\"goal\":\"住院期间不发生跌倒\"}]",
  "interventions_json": "[{\"action\":\"每班评估跌倒风险\"}]",
  "effective_from_ms": 1798243200000
}
```

| 字段 | 必填 | 规则 |
| --- | --- | --- |
| `encounter_no` | 是 | 当前主体有权访问的住院周期 |
| `nursing_diagnosis` | 是 | 最长 1000 字符 |
| `goals_json` | 是 | 合法 JSON 字符串 |
| `interventions_json` | 是 | 合法 JSON 字符串 |
| `effective_from_ms` | 否 | Unix 毫秒；省略或为 0 时使用服务器当前时间 |

创建成功后计划状态为 `ACTIVE`。查询参数：

```text
encounter_no=ENC_...
include_ended=false
limit=20
offset=0
```

完成或取消请求：

```json
{
  "status": "COMPLETED",
  "expected_version": 1,
  "reason": "护理目标已完成"
}
```

`status` 只允许 `COMPLETED` 或 `CANCELLED`。计划对象包含 `care_plan_id`、`encounter_no`、`patient_id`、`ward_id`、`nursing_diagnosis`、`goals_json`、`interventions_json`、`status`、生效时间、`version`、创建人和审计时间；`goals_json` 与 `interventions_json` 返回时仍是 JSON 字符串。

记录健康教育请求：

```json
{
  "encounter_no": "ENC_20261226_0001",
  "topic": "防跌倒健康教育",
  "content_json": "{\"points\":[\"起床先坐片刻\",\"呼叫护理人员协助\"]}",
  "delivered_at_ms": 1798243200000,
  "understanding_level": "UNDERSTOOD",
  "patient_response_json": "{\"response\":\"已理解并复述\"}",
  "next_review_at_ms": 1798329600000
}
```

| 字段 | 必填 | 规则 |
| --- | --- | --- |
| `encounter_no` | 是 | 有权访问的住院周期 |
| `topic` | 是 | 最长 256 字符 |
| `content_json` | 是 | 合法 JSON 字符串 |
| `delivered_at_ms` | 是 | 大于 0，且不能晚于服务器时间 5 分钟以上 |
| `understanding_level` | 是 | `NOT_ASSESSED`、`NOT_UNDERSTOOD`、`PARTIAL`、`UNDERSTOOD` |
| `patient_response_json` | 是 | 合法 JSON 字符串 |
| `next_review_at_ms` | 否 | 大于等于 0；0 表示未设置下次复评时间 |

查询使用必填参数 `encounter_no` 和可选 `limit`、`offset`。单条记录包含 `education_id`、患者和住院编号、病区、主题、内容 JSON 字符串、实施人员、实施时间、理解程度、患者反馈 JSON 字符串、下次复评时间及创建时间。
