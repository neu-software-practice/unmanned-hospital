# 病例助手与住院模块正式前端接入

本文只说明病例助手（`caseassistant`）及住院业务对正式前端的接入方式。字段、枚举、必填项、长度限制和响应信封以 [OpenAPI 的 `case-assistant` 操作](openapi.yaml) 为准；本文不维护第二套字段表。

## 1. 接入范围与身份

正式医生端调用下列公开前缀：

```text
/v1/case-assistant
```

医生先调用 `POST /v1/auth/doctor/login` 取得 `doctor_token`，后续请求发送：

```http
Authorization: Bearer <doctor_token>
```

医生身份由网关从 JWT 注入，前端不得在请求体中声明可信操作者。病例助手会继续校验医生在病区、患者和住院周期上的授权范围；未授权对象的读取或写入应按接口错误处理，前端不要根据对象是否存在绕过权限。

患者端只有一个只读入口：

```http
GET /v1/patient/case-assistant/archives
Authorization: Bearer <patient_token>
```

该接口只返回当前患者本人已经归档的病案。患者不能通过本模块修改病案、确认缺陷、签署或导出医生侧数据。

以下维护接口仅限运维/技术管理员，使用部署配置的独立 `AdminToken`，不是医生登录令牌：

- `POST /v1/case-assistant/document-templates`
- `POST /v1/case-assistant/standard-packages`
- `/admin/case-assistant/*`

正式浏览器不得保存或发送 `AdminToken`。标准包导入、医生授权、模板发布/回滚和检索索引重建应由受控管理端或运维工具完成。

## 2. 通用调用规则

- 所有 JSON 字段使用 `snake_case`；业务编号按接口返回的不透明字符串原样传递，不要解析或自行拼造。
- 时间使用 Unix 毫秒；超时、期限和归档判断均以服务器时间及返回值 `*_at_ms` 为准。
- 成功响应的业务数据位于 `data`。失败以 `code` 分支处理，不能只看 HTTP 200。
- 所有写请求必须携带 `X-Request-ID`，格式为 `^[A-Za-z0-9_.:-]{1,128}$`。每次新操作生成独立 UUID；同一次操作因网络失败重试时复用原值。缺省或格式错误返回 `40001`。
- 带 `expected_version` 的修改请求必须传当前对象最新版本。收到 `40901` 时刷新对象供用户重新确认，不要覆盖重试。
- 列表接口使用 `limit`、`offset`，默认 `limit=20`，上限 `100`。响应位于该资源的命名数组，例如 `cases`、`encounters`、`documents`、`defects`、`results`；不要假定固定叫 `items` 或一定返回 `total`。
- 异步任务创建成功只代表已受理。按返回的 `task_id` 查询，分别处理 `PENDING`、`PROCESSING`、`READY` 和 `FAILED`。`FAILED` 不是通过，也不应通过连续轮询自动恢复。
- `demo=true` 的对象用于演示，界面必须显式标注；统计接口已经按 `dataset=REAL|DEMO` 分行，前端不得合并。

以下路径均使用 `/v1/case-assistant` 前缀，除非另行写明完整路径。

## 3. 后端已提供的能力

### 3.1 患者病案与外部资料导入

| 能力 | 接口 |
| --- | --- |
| 查询、创建患者级住院病案 | `GET /cases`、`POST /cases` |
| 读取、按版本维护病案 | `GET /cases/{case_no}`、`PUT /cases/{case_no}` |
| 从 `record` 生成导入候选 | `POST /case-imports` |
| 查看来源值、住院当前值和字段差异 | `GET /case-imports/{candidate_id}` |
| 只接受选定字段，或放弃候选 | `POST /case-imports/{candidate_id}/accept`、`POST /case-imports/{candidate_id}/discard` |

导入不会静默覆盖住院病案，也不会自动回写 `record`。空列表只有在对应 `field_states` 为 `KNOWN_NONE` 时才表示“明确没有”；`NOT_PROVIDED` 是来源未提供，`IMPORT_FAILED` 是读取失败，均不能显示为“无过敏”或“无既往史”。

### 3.2 病区、床位与住院周期

| 能力 | 接口 |
| --- | --- |
| 查询、创建病区 | `GET /wards`、`POST /wards` |
| 查询、创建床位 | `GET /beds`、`POST /beds` |
| 更新空闲床位状态 | `PATCH /beds/{bed_id}/status` |
| 创建、查询预入院 | `POST /pre-admissions`、`GET /pre-admissions`、`GET /pre-admissions/{pre_admission_no}` |
| 预留、取消、确认预入院 | `POST /pre-admissions/{pre_admission_no}/reserve-bed`、`.../cancel`、`.../admit` |
| 查询床位等待队列 | `GET /bed-waitlist` |
| 查询、完成床位清洁任务 | `GET /bed-cleaning-tasks`、`POST /bed-cleaning-tasks/{task_id}/complete` |
| 查询床位占用历史 | `GET /bed-occupancy-history?bed_id=...` |
| 查询、办理入院 | `GET /encounters`、`POST /encounters` |
| 读取、更新住院周期 | `GET /encounters/{encounter_no}`、`PATCH /encounters/{encounter_no}` |
| 转床、出院 | `POST /encounters/{encounter_no}/transfer-bed`、`POST /encounters/{encounter_no}/discharge` |
| 查询住院事件时间线 | `GET /encounters/{encounter_no}/events` |

入院、转床和出院分别由服务端原子更新床位及占用关系。床位保存独立 `bed_class` 用于收费档次匹配，隔离属性仍由 `isolation_kind` 表达。床位忙时用户应刷新可用床位；前端不能通过床位状态接口手工设置 `OCCUPIED` 或释放已占用床位。

预入院未指定床位时直接进入目标病区等待队列，状态为 `WAITING`；提供床位时服务端在同一短事务中完成预留，状态为 `RESERVED`。预留过期后，后台任务释放床位并把原预入院重新放回等待队列。`.../admit` 只能使用当前有效的本人预留；成功后预入院变为 `ADMITTED`，床位变为 `OCCUPIED`。已入院记录不能调用取消预入院接口撤销。转床和出院会把旧床转为 `CLEANING` 并创建任务，只有清洁完成接口能将旧床恢复为 `AVAILABLE`。

### 3.3 护理来源与任务

| 能力 | 接口 |
| --- | --- |
| 查询、创建模拟护理执行来源 | `GET /care-sources`、`POST /care-sources` |
| 调整来源名称、任务类别或启停 | `PATCH /care-sources/{source_id}` |
| 查询、创建护理任务 | `GET /care-tasks`、`POST /care-tasks` |
| 确认护理任务完成 | `POST /care-tasks/{task_id}/confirm` |

任务创建后直接为 `DISPATCHED`，确认后为 `COMPLETED`，没有接单和执行中的中间状态。重复确认返回原完成结果。来源、任务上的 `demo` 必须展示，不能表述为真实人员或设备已经执行。

### 3.4 住院文书

系统支持 7 类文书：

| `doc_type` | 含义 |
| --- | --- |
| `ADMISSION_RECORD` | 入院记录 |
| `FIRST_PROGRESS_NOTE` | 首次病程 |
| `DAILY_PROGRESS_NOTE` | 日常病程记录 |
| `DISCHARGE_SUMMARY` | 出院小结 |
| `NURSING_RECORD` | 护理记录 |
| `HANDOVER_RECORD` | 交接班记录 |
| `RESCUE_RECORD` | 抢救记录 |

| 能力 | 接口 |
| --- | --- |
| 查询已发布模板版本 | `GET /document-templates` |
| 查询、创建文书草稿 | `GET /documents`、`POST /documents` |
| 读取文书当前版本 | `GET /documents/{document_id}` |
| 查询不可变版本，保存新草稿版本 | `GET /documents/{document_id}/versions`、`PUT /documents/{document_id}/versions` |
| 提交、签署、发起修订 | `POST /documents/{document_id}/submit`、`POST /documents/{document_id}/sign`、`POST /documents/{document_id}/revise` |
| 查询服务器权威时限 | `GET /document-deadlines?encounter_no=...` |

每次保存都会生成新版本，旧版本和签署不会覆盖。只有已签署的当前版本可以通过 `revise` 创建下一修订草稿。入院后系统会生成服务器权威时限；前端展示 `remaining_seconds`、`PENDING`、`OVERDUE` 和 `COMPLETED`，不要用浏览器时间倒推是否逾期。

住院周期已出院但尚未归档（`DISCHARGED`）时，具有该住院周期访问权限的医生仍可通过 `POST /documents` 补建缺失的 `DISCHARGE_SUMMARY` 人工草稿。只有当前不存在出院小结时允许补建，其他文书类型继续拒绝。并发补建只会生成一份出院小结，相同 `request_id` 的重试返回原文书。归档（`ARCHIVED`）后不再允许新建任何文书。该补建不改变 AI 生成、质控、时限或签署规则。

### 3.5 AI 文书草稿

| 能力 | 接口 |
| --- | --- |
| 创建异步生成任务 | `POST /document-generation-tasks` |
| 查询生成任务 | `GET /document-generation-tasks/{task_id}` |

AI 生成使用与上文相同的 7 类 `doc_type`。请求可以指定已有草稿的 `document_id`，也可以省略，由服务端查找该住院周期的同类文书。

`READY` 只表示已生成可供医生编辑的候选内容，不表示质控、提交、签署或归档已通过。模型关闭、限流、超时、版本冲突、输出结构错误或证据引用校验失败时，任务进入 `FAILED`，不会创建文书版本。

### 3.6 质控、整改与医生裁决

| 能力 | 接口 |
| --- | --- |
| 创建质控运行，查询运行结果 | `POST /quality-runs`、`GET /quality-runs/{run_id}` |
| 查询缺陷、位置、严重度与状态 | `GET /quality-defects` |
| 提交整改证据 | `POST /quality-defects/{defect_id}/remediation` |
| 裁决 AI 不确定性缺陷 | `POST /quality-defects/{defect_id}/adjudicate` |

传 `document_id` 时对指定文书当前版本做质控；省略时执行住院级出院完整性、时限、签署和病案首页规则。创建运行会同步返回确定性规则结果，并另行排入独立 `AI_QC` 任务，前端应轮询运行记录观察 `ai_status`。

确定性阻断缺陷必须修正文书并重新质控；整改接口只提交证据，不直接关闭规则。AI 语义缺陷必须由医生裁决并记录理由。`ai_status=FAILED`、模型关闭或任务超时都不能显示为 AI 通过。

### 3.7 病案首页、标准词和 ICD-10

| 能力 | 接口 |
| --- | --- |
| 读取、修订病案首页 | `GET /encounters/{encounter_no}/homepage`、`PUT /encounters/{encounter_no}/homepage` |
| 从已确认数据刷新首页 | `POST /encounters/{encounter_no}/homepage/refresh` |
| 医生确认首页诊断 | `POST /encounters/{encounter_no}/homepage/confirm` |
| 查询已导入的标准包版本 | `GET /standard-packages` |
| 获取标准术语候选项 | `POST /terminology-suggestions` |
| 生成、确认 ICD-10 映射 | `POST /encounters/{encounter_no}/icd-suggestions`、`POST /icd-mappings/{mapping_id}/confirm` |

未接入的手术、操作、处方和费用保持 `NOT_CONNECTED`，人工导入需明确使用 `MANUAL_IMPORT`。ICD 和术语只从已成功导入的版本化词表返回候选；未命中保持 `UNMAPPED`，前端不能补造编码。ICD 映射必须由医生确认。

### 3.8 归档、检索、导出和统计

| 能力 | 接口 |
| --- | --- |
| 执行、查询受控归档 | `POST /encounters/{encounter_no}/archive`、`GET /encounters/{encounter_no}/archive` |
| 在授权范围内全文检索归档 | `GET /archives/search` |
| 创建、查询 PDF/打印/数据包/清单导出任务 | `POST /export-tasks`、`GET /export-tasks/{task_id}` |
| 获取已完成导出内容 | `GET /export-tasks/{task_id}/content` |
| 查询、导出统计 | `GET /statistics`、`GET /statistics.csv` |

归档会重新检查出院状态、必需文书签署、时限、病案首页确认、当前版本质控和阻断缺陷。任一门禁未通过时不得显示“已归档”。重复归档请求返回同一不可变归档及哈希。

导出内容位于 JSON 的 `data.content`，是 Base64 字符串；前端结合 `content_type`、`file_name` 和 `content_hash` 生成下载文件并校验。统计只覆盖当前医生授权范围，`REAL` 与 `DEMO` 必须分开显示。

### 3.9 护士站、医护职责与病区标准

该组能力使用独立住院路径：

- `/v1/inpatient/admin/*`：组织管理员配置护士站、床位归属、人员资质、临时覆盖、病区标准、排班和病区适用规则；
- `/v1/inpatient/doctor/*`：医生设置患者护理等级、创建和调整护理任务、发起或确认主管医生交接；
- `/v1/inpatient/staff/*`：院内工作人员读取护士站看板、调整或执行护理任务、创建和确认交接。

工作人员令牌必须带 `STAFF` 角色和员工 `sub`。网关只证明身份；服务端进一步校验人员岗位、职称/护理能级、操作权限、病区范围和有效期。`TECH_ADMIN` 只用于受控组织配置，不能作为临床执行主体。任务双人核对要求执行人与复核人为两个不同且当前有效的人员；交接只能由指定接班人员确认。

### 3.10 住院工作流与观察记录

医生和院内工作人员分别使用 `/v1/inpatient/doctor` 与 `/v1/inpatient/staff` 下的 `records`、`records/{record_id}/transitions` 和 `observations`：

- `resource_type` 决定业务对象、合法状态和 `data_json` 语义；同一业务对象不得用不同编号拼接流程；
- 所有创建和转换要求请求编号、版本和对象范围授权，重复请求返回原结果；
- 病人身份核对、血袋核对、手术安全核查、独立双人核对和关闭处置依据由服务端校验，不能只显示在客户端；
- 异常或高风险观察会自动生成紧急护理待办；测量时间不能明显晚于服务器时间；
- `POST /observations/batch` 在同一次短事务内录入 1–100 条观察；任何一条测量时间、类别、风险或写入失败都会整批回滚，`request_id` 重试只返回原批次；
- 费用金额使用整数分并绑定来源；创建或冲销费用会立即使旧预结算失效；
- 出院申请确认会重新执行完整门禁，未结算费用、未完成临床流程、未关闭安全事件、阻断质控、未签出院小结或未确认病案首页都会拒绝正式出院。

药品医嘱创建会在事务外调用药房目录服务，并在本地事务前完成过敏、重复用药、相互作用、剂量/途径/频次、药品状态和库存校验。命中安全阻断时请求失败；库存不足和目录缺失不可通过普通医嘱覆盖。授权医生的覆盖原因与核验快照保存在医嘱 `data_json.medication_safety` 中。

患者端统一使用 `/v1/patient/inpatient`：

- `GET /portal`：本人住院门户；
- `GET /records`：只返回费用、已发布确认/服务、随访、已确认出院和本人投诉；
- `POST /records/{record_id}/respond`：确认或拒绝本人的已发布确认项；
- `POST /requests`：补充入院资料、提交满意度或投诉建议。

患者编号不从查询参数或请求体读取。即使客户端提交其他患者编号，网关和后端仍只使用 JWT `sub`，且服务端再次校验业务对象所属住院周期。

临床结果通过工作人员接口 `POST /v1/inpatient/staff/clinical-results` 发布。首次发布可省略 `result_no`；同一 `result_no` 再次发布会生成新版本，旧版本自动 `SUPERSEDED`，不会覆盖。危急结果返回的 `critical_record_id` 对应可确认和关闭的 `CRITICAL_VALUE` 工作流。医生在授权住院周期内通过 `GET /v1/inpatient/doctor/clinical-results` 查询当前或全部历史版本；患者门户只包含本人当前已发布结果。

知情同意使用 `INFORMED_CONSENT` 住院记录：医生创建包含类型、术式/操作、说明、风险、替代方案和版本内容的草稿，再执行 `PRESENT` 向患者展示；患者只能通过本人 JWT 调用 `/v1/patient/inpatient/records/{record_id}/respond` 确认或拒绝，服务端同时记录患者、选择、原因和服务器时间。手术安全核查必须引用同一住院周期、同一术式且状态为 `CONFIRMED` 的同意记录，客户端布尔值不能绕过。

手术和输血高风险动作不接受客户端直接声明“核查已完成”。必须先创建并完成绑定同一申请和关键业务编号的独立安全核查记录，再执行申请 `START`。药品配发使用 `POST /v1/inpatient/staff/medication-orders/{record_id}/dispense`，调用幂等药房接口并保存结果；护士完成给药时服务端再次要求已配发、身份核对和独立复核。

自费费用使用管理员与工作人员专用接口：

- 管理员 `POST /v1/inpatient/admin/prices`：在 `billing` 发布版本化住院价格规则，按项目、触发方式、院区/科室/病区、床位档次、护理等级和医生职称匹配；
- 价格发布、人工费用调整和退款必须先走双人控制：发起人调用 `POST /v1/inpatient/staff/approval-requests`，另一名具备相应权限的人员使用自己的 JWT 调用 `.../{approval_id}/decide`，执行时提交 `approval_id`；服务端校验审批状态、人员和规范化载荷哈希，不能再用客户端提供的 `secondary_actor_id` 代替第二人认证；
- 价格规则显式配置 `included_item_codes`、`admission_day_charge`、`discharge_day_charge`、`transfer_day_charge`、`partial_day_mode` 和 `auto_bill`。套餐已包含项目不能再次单独收费；自动计费按 `Asia/Shanghai` 自然日生成幂等任务，入院日/转床日/出院日是否收费及不足一天是否收费由规则决定；
- `POST /prices/resolve`：返回命中的价格记录、版本、分值和完整解释；
- `POST /charges/automatic`：按来源和价格解析结果生成唯一费用；
- `POST /v1/inpatient/staff/charges/{charge_id}/adjustments`：凭独立审批生成不可覆盖的固定金额、百分比或最终金额调整记录；原费用和历史金额不变，新增结算会汇总有效调整；
- `POST /encounters/{encounter_no}/settlements`：由 `billing` 汇总当前有效费用，返回结算快照和 `billing_order_no`；
- 患者通过既有统一支付入口 `POST /v1/billing/orders/{order_no}/pay` 支付该结算订单；
- 授权收费人员通过 `POST /billing/orders/{order_no}/refund` 发起退款，必须由第二个收费人员确认；
- `POST /financial-transactions` 和 `.../complete` 仅为迁移期错误提示入口，不再写入本地收费账本。

价格规则、费用明细、结算快照、支付和退款全部由 `billing` 持久化。`caseassistant` 只提供住院就诊上下文和计费来源，不再保存新的收费事实。通用 `/records` 入口同时拒绝直接创建 `PRICE_ITEM / CHARGE / SETTLEMENT / PAYMENT / REFUND`。患者通过 `GET /v1/patient/inpatient/billing` 查看本人费用、结算和统一订单。

高值耗材使用通过通用 `CONSUMABLE_USAGE` / `IMPLANT_USAGE` 类型创建，必须提供 `product_code`、`batch_no`、`barcode`；植入物还必须提供 `serial_no` 和 `sterile_batch_no`。工作人员可通过 `GET /v1/inpatient/staff/consumable-usages` 按患者、批次或序列号反查，通过 `POST /v1/inpatient/staff/consumable-batches/{batch_no}/recall` 执行批次召回。召回不会删除或回滚原使用记录，而是转为 `RECALLED` 并为受影响住院患者生成随访计划。

存在未关闭隔离医嘱时，转床事务会校验目标床隔离属性；目标床不满足接触、飞沫、空气或保护性隔离要求时转床失败并保持原床占用。隔离解除需要处置依据和独立第二人员关闭。

工作量使用 `/v1/inpatient/staff/workload`、`/workload/snapshots` 和 `/workload.csv`。查询从实际业务事实重新聚合，`source_ids` 只用于回到原对象做二次权限校验；快照保存规则版本和哈希，重新计算或修正必须新建快照，不能覆盖历史结果。

住院 Outbox 发布到登记的 `inpatient.events` Topic。领取、发布确认和失败处理分别使用短事务与事务外网络调用；连续失败进入死信并触发 `ALERT [CASEASSISTANT_DLQ]`，本地未确认事件保持 `PENDING`。

安全事件使用 `/v1/inpatient/staff/safety-incidents` 报告，使用 `/{record_id}/investigation` 提报调查和整改。报告必须区分发生时间和发现时间；调查要求根因和具体整改项；高风险及所有不良事件/职业暴露关闭需要独立第二人员。整改事项生成独立随访记录，调查和关闭不会覆盖初始经过与即时处置。

医生和工作人员分别在 `/{doctor|staff}/notifications` 查询本人异常观察、危急结果等通知，并通过 `/notifications/{notification_id}/acknowledge` 带版本确认。通知查询只按网关可信主体过滤，不能通过参数查看其他人员收件箱。

会诊、手术和输血使用专用接口：

- `/v1/inpatient/doctor/consultations` 和 `.../{record_id}/transitions`；
- `/v1/inpatient/doctor/surgeries`，医生或授权协调岗位使用 surgery transitions；
- `/v1/inpatient/doctor/transfusions`，医生或授权血库/输血协调岗位使用 transfusion transitions。

专用接口不能跳过安全核查。输血 `REACTION` 会在响应前的本地短事务中生成 `ADVERSE_EVENT`，其编号写入申请的 `reaction_event_record_id`；后续可查询本人通知并按高风险安全事件完成调查和独立复核关闭。

护理风险量表通过医生或工作人员 `/risk-scales` 提交分项，服务端返回计算总分、风险等级和自动生成的复评/预防任务。约束与管路使用 `/care-devices` 放置和查询，`/{device_id}/review` 完成每日复核，`/{device_id}/remove` 带版本移除。设备移除不会删除原记录；仍有活动设备时出院申请必须写明设备处置确认。

风险量表版本由工作人员通过 `/v1/inpatient/staff/scale-rules` 发布、查询和停用。发布后配置不可原地修改；每次计算必须命中指定量表类型的已发布版本或明确的 `DEMO_CASE_V1` 基准，并保存规则编号、版本和配置哈希。`DEMO_CASE_V1` 之外的未发布版本会被拒绝。

多学科讨论使用医生端 `/mdts` 创建团队，`/mdts/{record_id}/opinions` 由每个成员按版本提交独立意见，`/mdts/{record_id}/close` 汇总共同意见。至少两名不同成员提交意见后才能关闭；重复作者或试图覆盖已有意见会被拒绝。

手术流转在原有排期、准备和完成基础上支持 `ADD_ON`、`EMERGENCY_INSERT`、`TO_RECOVERY`、`RETURN_WARD` 和最终 `CLOSE`。加台和急诊插台必须给出手术室时段及授权人；完成时要求手术摘要、术后评估和包含方法、麻醉人员、起止时间的麻醉摘要；进入恢复室和返回病房分别要求填写独立接收人、地点/病区和交接评估。手术 `START` 的双人核对通过 `secondary_actor_id` 提交，两个主体不能相同。

输血进入 `TRANSFUSING` 后，医生或工作人员通过 `/transfusions/{record_id}/process` 记录滴速、过程生命体征和剩余血量；时间必须严格递增、剩余血量不能增加。发血后未使用可走 `RETURN`，已开始输注的废弃/退回使用 `DISCARD`，必须填写处置和数量并通过 `secondary_actor_id` 完成独立核对。

院内检查、手术、输血等系统正式接入前，可使用工作人员 `/v1/inpatient/staff/demo-adapter/events` 模拟回传。接口只接收明确标记的模拟交付号，持久化数据、响应和 Outbox 事件都带 `demo=true`、`adapter=DEMO_ADAPTER` 和 `evidence_boundary=SIMULATION_ONLY`；这些记录不能作为真实院内系统已经接入的证明。普通临床结果若声明 `DEMO` 来源，也必须携带同一组标记。

死亡、转院和自动离院统一调用医生端 `POST /v1/inpatient/doctor/encounters/{encounter_no}/terminate`。`summary_json` 保存终末摘要，`notification_evidence_json` 保存通知或风险告知证据；转院填写 `receiver_confirmation`，死亡和自动离院填写独立 `secondary_actor_id`。该接口一次性完成住院终末、床位释放和未执行事项停止，不能用于普通出院。

纠错使用 `POST /v1/inpatient/staff/corrections`，必须提交 `correction_type`、原因、前后快照、证据和独立第二人员。`WRONG_ADMISSION` 涉及活动费用时必须先完成费用处理并在 `after_json` 声明 `finance_handled=true`；接口不会删除原住院、医嘱、费用或文书，而是生成不可覆盖的纠错记录和对应更正状态。

抢救流程使用 `POST /v1/inpatient/doctor/rescues` 启动，`/rescues/{record_id}/entries` 按版本追加事件，`/rescues/{record_id}/complete` 填写结局、摘要和参与医生复核。每条补录同时保存 `occurred_at_ms` 与服务器 `recorded_at_ms`，不能覆盖此前记录。

组织主数据使用管理员端 `/campuses`、`/departments` 和 `/departments/{department_id}/status`；创建病区时可以绑定 `campus_id` 与 `department_id`，科室停用前必须处理仍启用的病区。疑似重复患者通过 `/patient-merge-candidates` 进入审批队列，合并决定要求两个不同主体，已批准来源建立稳定患者别名；来源仍有活动住院时不得批准。

CPOE 补充了口头/代录医嘱本人确认、入院/转科等场景用药重整、药师审核退回、药品退回登记、医嘱套餐模板和单事务套餐展开；药品配发只接受当前医嘱版本的药师通过记录，退回后的医嘱修订必须重新执行过敏、重复用药、相互作用、药品状态和库存校验。标本记录支持采集、运输、接收、拒收、报告、补采和关闭，每一步保存实际操作人及发生时间。住院观察还支持完整分页汇总的出入量区间与早期预警组合评分；早期预警达到高风险时写入异常观察并生成护理升级任务和医生通知。

管理员可查询住院审计和病案修订历史，可预览病区标准对在院患者、护理任务和费用明细的影响，并将在院患者显式迁移到新的已发布病区标准；未迁移患者继续使用入院时绑定的标准版本。价格发布与退款都必须引用已完成的双人审批 `approval_id`，并写入独立持久化审计；按频次生成的护理任务返回来源记录及版本。

## 4. 推荐调用流程

### 4.1 首次建档与入院

1. `POST /cases` 传入 `patient_id`。同一患者重复创建会返回已有病案。
2. 需要读取既有健康资料时，调用 `POST /case-imports`，再用 `GET /case-imports/{candidate_id}` 展示差异；只把用户选定的字段传给 `.../accept`。
3. 通过 `GET /wards`、`GET /beds?status=AVAILABLE` 选择病区和空床。
4. `POST /encounters` 办理入院。服务端原子占用床位、生成住院周期和初始文书时限。

入院请求的最小业务字段如下，完整约束以 `AdmitEncounter` Schema 为准：

```json
{
  "case_no": "服务端返回的病案号",
  "ward_id": "服务端返回的病区编号",
  "bed_id": "服务端返回的床位编号",
  "attending_doctor_id": "接诊医生编号",
  "nursing_level": "二级护理",
  "condition_level": "稳定",
  "chief_complaint": "发热 2 天",
  "admission_diagnosis": "发热待查",
  "reason": "首次入院"
}
```

请求还必须带 `X-Request-ID`。办理成功后保存返回的 `encounter_no`，后续住院接口均使用它。

### 4.2 创建、生成和签署文书

1. 调用 `GET /document-templates?doc_type=<文书类型>` 展示当前已发布模板和 `sections`。
2. 人工建档使用 `POST /documents`，例如：

   ```json
   {
     "encounter_no": "服务端返回的住院号",
     "doc_type": "DAILY_PROGRESS_NOTE",
     "title": "今日病程",
     "reason": "完成今日查房记录",
     "occurred_at_ms": 1797984000000
   }
   ```

3. 编辑内容后调用 `PUT /documents/{document_id}/versions`，传最新 `expected_version`、完整 `sections`、可选 `narrative` 和 `reason`。
4. 需要使用 AI 时调用 `POST /document-generation-tasks`，轮询对应任务。任务 `READY` 后重新读取文书并让医生审核、修改。
5. 调用 `POST /quality-runs` 并传当前 `encounter_no`、`document_id`。处理确定性缺陷；医生确认或裁决需要人工判断的 AI 缺陷。
6. 提交当前版本使用 `POST /documents/{document_id}/submit`，签署使用 `POST /documents/{document_id}/sign`。两者都传最新 `expected_version`；签署还传明确声明 `statement`。
7. 已签署内容需要更正时使用 `POST /documents/{document_id}/revise`，保存新草稿并重新完成需要的人工审核、质控和签署。

质控结果绑定文书版本。保存或 AI 生成产生新版本后，前端不得继续沿用旧版本的质控通过状态。

### 4.3 出院、归档和导出

1. 完成出院小结、病案首页、诊断确认和其他必需文书；处理全部阻断缺陷并再次质控。
2. 调用 `POST /encounters/{encounter_no}/discharge`，传当前 `expected_version`、`reason` 和可选的服务器业务生效时间。
3. 若出院时缺少出院小结，可在 `DISCHARGED` 状态下补建一份人工草稿，再完成编辑、质控和签署。
4. 调用 `POST /encounters/{encounter_no}/archive`。失败时根据接口错误补齐门禁；成功时保存 `archive_id`、`snapshot_version` 和 `snapshot_hash`。
5. 导出时调用 `POST /export-tasks`，传 `archive_id` 和 `export_kind`；轮询 `GET /export-tasks/{task_id}`，仅在 `READY` 后调用 `GET /export-tasks/{task_id}/content`。

## 5. 联调验收清单

- 医生令牌、患者令牌和管理员令牌不混用；管理员接口不出现在正式浏览器中。
- 每个新写操作使用新 `X-Request-ID`，网络重试复用原值。
- 更新前读取最新 `expected_version`，遇到 `40901` 刷新确认。
- 列表使用命名数组，并以返回条数小于 `limit` 判断是否结束；不要依赖未约定的 `total`。
- 演示数据、模型失败、异步处理中和质控失败分别展示，不显示为真实执行或审核通过。
- 归档前完成所有门禁；归档后只通过修订流程更正，不能覆盖历史版本和哈希。

接口契约变更时先更新 [OpenAPI](openapi.yaml)，再同步本文、模块手册与测试。
