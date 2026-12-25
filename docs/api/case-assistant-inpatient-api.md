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
| 查询、办理入院 | `GET /encounters`、`POST /encounters` |
| 读取、更新住院周期 | `GET /encounters/{encounter_no}`、`PATCH /encounters/{encounter_no}` |
| 转床、出院 | `POST /encounters/{encounter_no}/transfer-bed`、`POST /encounters/{encounter_no}/discharge` |
| 查询住院事件时间线 | `GET /encounters/{encounter_no}/events` |

入院、转床和出院分别由服务端原子更新床位及占用关系。床位忙时用户应刷新可用床位；前端不能通过床位状态接口手工设置 `OCCUPIED` 或释放已占用床位。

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
