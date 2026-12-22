# 正式前端 API 接入

本目录是后端仓库对外 HTTP API 的唯一文档位置：`openapi.yaml` 是机器契约与 SSOT，本文件负责人类阅读和联调说明。正式前端在独立仓库开发，只能通过这里的网关 API 调用后端；不得新增第二套字段表或依赖内部 RPC、数据库与 Kafka Topic。

**仓库根目录的 `/frontend` 仅供冒烟测试，不是正式前端。** 新前端独立开发，无需阅读或复用该目录。

HTTP 契约以 [openapi.yaml](openapi.yaml) 为准，可直接导入 Apifox 或 Swagger Editor。按路径查操作，再跟随 `$ref` 查所需字段。页面状态见[双端流程 §3](../frontend-user-flow.md)。改接口时先改契约，再同步实现。

从仓库根目录生成 TypeScript 类型（输出路径可改）

```sh
npx openapi-typescript@7 docs/api/openapi.yaml -o api.d.ts
```

## 本机联调

`make up` 启动后端。开发服务器将 `/v1` 原样代理到 `http://127.0.0.1:8080`（可由 `GATEWAY_PORT` 覆盖）。`:8090/admin` 仅供运维，管理令牌不得放入浏览器。

```http
POST /v1/auth/patient/login
Content-Type: application/json

{"username":"patient_zhang","password":"123456"}
```

```json
{"code":0,"msg":"ok","request_id":"req1","data":{"patient_id":"P10001","username":"patient_zhang","is_initialized":true,"patient_token":"<JWT>"}}
```

- 医生登录用 `POST /v1/auth/doctor/login`，测试账号 `doc_li`，同上密码。两端分别保存 `patient_token`、`doctor_token`，按角色发送 `Authorization: Bearer <JWT>`（24 小时）。当前身份由网关注入。
- 成功读取 `data`。图片上传用 FormData 的 `file`（JPEG、PNG、WebP），读图带令牌取 Blob。仅本人或当前接诊医生可读。
- 金额用整数分，时间戳用毫秒。开诊、回复、医生决策用 `X-Request-ID`，充值和提现在请求体传 `request_id`。每笔生成独立 UUID，重试复用原值。
- 失败按 `code` 处理，例如 `{"code":40902,"msg":"insufficient stock","request_id":"req2","data":null}`。40001 参数错误，40101 登录或权限失败，40401 未找到，40901 会话忙，40902 缺货，42901 限流，50001 内部错误，50301 暂不可用，50401 超时。支付超时先查单。

## 最短真人问诊流程（无需 LLM）

1. 患者 `POST /v1/consult/sessions`，发送 `{"consult_mode":"HUMAN","doctor_id":"DOC_002","chief_complaint":"演示主诉"}`。AI 问诊、智能分诊和未指定医生的自动分配需要配置模型。
2. 医生 `GET /v1/doctor/sessions`，选择会话，向 `/v1/doctor/sessions/{id}/decide` POST `{"action_kind":"ASK","question":"持续多久了？"}`。其余动作见 `Decision`。
3. 患者在 `S_WAIT_DOCTOR` 每 2–3 秒查 `/v1/consult/sessions/{id}/live`。进入 `S1_CONSULTING` 后发 `/chat`，进入 `S_WAIT_EXAM` 后发 `/exam-results`。病历异步归档，订单以 `GET /v1/billing/orders/{no}` 为准，单号取 `prescription.pay_order_no`。

## 门诊导诊和预约

使用联合患者账号登录，向网关发送 `Authorization: Bearer <patient_token>`。演示号源使用联合医生目录中的医生编号并按北京时间生成。患者通过手动预约或导诊确认预约，两个入口都使用同一套号源和预约记录。

| 操作 | HTTP 接口 | 使用方式 |
| --- | --- | --- |
| 查号源 | `GET /v1/ai-triage/slots` | 可按医生、科室、日期筛选，只返回已发布且有余号的时段。省略日期时查询北京时间当天起 14 天。 |
| 发送导诊消息 | `POST /v1/ai-triage/messages` | 发送 `{"text":"演示主诉"}`。继续对话时带上响应中的 `session_id`。配置模型后可演示追问及查号。 |
| 确认导诊预约 | `POST /v1/ai-triage/confirm` | 患者确认后，发送该会话的 `session_id` 和选中的 `slot_id`。 |
| 手动预约 | `POST /v1/ai-triage/appointments` | 发送 `{"slot_id":"实际返回的号源编号"}` 并提供 `X-Request-ID`，同一次提交重试时复用原值。无需配置模型。 |
| 列表、详情和取消 | `GET /v1/ai-triage/appointments`、`GET /v1/ai-triage/appointments/{id}`、`POST /v1/ai-triage/appointments/{id}/cancel` | 列表支持 `status`、`limit` 和 `offset`。取消适用于未报到的待就诊预约。 |
| 报到 | `POST /v1/ai-triage/appointments/{id}/check-in` | 患者在北京时间就诊当天报到。成功后记录 `checked_in_at_ms`，预约仍处于 `BOOKED`，可以等待接诊。 |
| 医生更新就诊状态 | `PUT /v1/ai-triage/doctor/appointments/{id}/visit-status` | 使用接诊医生的 `doctor_token`。已报到的预约可以依次提交 `{"status":"IN_PROGRESS"}` 和 `{"status":"COMPLETED"}`。 |

`ASKING` 时继续回答，`SELECT_SLOT` 时展示返回的可选号源，`NO_SLOTS` 时提示换日期，`URGENT` 时展示急诊提醒，`BOOKED` 时读取 `booking` 展示预约结果。如果确认时原号源不可用，接口可能返回新的 `SELECT_SLOT` 或 `NO_SLOTS`。前端应按状态展示结果。会话长时间未使用或服务重启后，收到会话失效的 `40401` 时，清除原会话编号并开始新导诊。预约详情和取消仅对预约本人开放。

门诊报到更新预约记录。在线问诊入口通过 `/v1/consult/triage` 推荐医生，并使用 `/v1/consult/sessions` 另行建立问诊会话。 [OpenAPI](openapi.yaml)

## 患者资料和就医记录

下表中的相对路径均以 `/v1/ai-triage` 开头，使用联合患者令牌。对 `{id}` 使用接口返回的字符串编号。检查、处方、门诊病历、危急值和随访列表用 `limit`、`offset` 分页，返回 `items` 和 `total`。

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 联系资料 | `GET /profile`、`PUT /profile` | 保存整份 `display_name`、`phone`、`avatar_media_id`。上传头像用 `/v1/media/images`。基础健康档案仍用 `/v1/records/profile`。 |
| 微信绑定 | `GET /profile/wechat`、`POST /profile/wechat` | 先用账号登录，查询 `enabled` 和 `linked`，再传小程序返回的 `{ "code": "…" }` 绑定。之后用 `POST /v1/auth/patient/wechat` 和新授权码登录。 |
| 门诊病历 | `GET /outpatient-records`、`GET /outpatient-records/{id}` | 展示门诊的主诉、病史、查体、诊断和处理。在线问诊历史使用 `/v1/records/me`。 |
| 检查报告与危急值 | `GET /examinations`、`GET /examinations/{id}`、`GET /examinations/{id}/interpretation`、`GET /critical-values` | 已完成报告可以读取随附解读。危急值支持 `active_only` 筛选。 |
| 处方与用药说明 | `GET /prescriptions`、`GET /prescriptions/{id}`、`GET` 或 `POST /prescriptions/{id}/medication-guide`、`POST /prescriptions/{id}/medication-guide/print` | 已发药处方可读取用药说明并生成打印单。打印接口返回最新的 `print_count`。 |
| 随访 | `GET /follow-ups/plans`、`GET /follow-ups/pending`、`GET /follow-ups/{id}`、`POST /follow-ups/{id}/submit` | 在 `answers` 中提交问卷。`abnormal_flag` 为 `1` 时展示风险提示，重复提交同一答卷返回原结果。 |
| 健康咨询 | `GET` 或 `POST /health-chat`、`POST /health-chat/{id}/feedback` | 提问传 `question`，继续对话附上 `session_id`。用 `{ "value": "GOOD" }` 或 `{ "value": "BAD" }` 评价回复。 |

联合演示账号 `patient_zhang` 对应 `P10001`，可查看本模块的标记样例和演示号源。模型和微信凭据配置、资料来源及待对接的正式数据见[患者门诊服务](../modules/ai-triage.md)。

## 门诊周排班

排班管理员使用 `POST /v1/auth/schedule-admin/login`，传 `username` 和 `password`，取得 `admin_id` 和 `admin_token`。业务请求通过联合网关发送 `Authorization: Bearer <admin_token>`。该令牌角色为 `SCHEDULE_ADMIN`，只适用于排班业务接口。

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 选择医生 | `GET /v1/admin/doctors` | 从联合目录选择同一科室中的医生，提交 `doctor_id`。 |
| 查询排班 | `GET /v1/admin/schedules` | 必传 `week_start`（北京时间周一）。总览返回 `data.schedules`，传入 `department` 时返回 `data.schedule`。数据尚未生成时为空数组或 `null`。 |
| 生成草稿 | `POST /v1/admin/schedules/draft` | 传 `week_start`、`department`、`candidate_doctor_ids`、`rule_text`。重新生成已有草稿时还需当前 `revision`。 |
| 保存修改 | `PUT /v1/admin/schedules/draft` | 传 `week_start`、`department`、`revision` 和全部 `slots`。每班包含 `doctor_id`、`date`、`time_slot` 和 `capacity`。 |
| 发布 | `POST /v1/admin/schedules/publish` | 传 `week_start`、`department`、`revision`。发布后可通过患者查号接口验证。 |

成功写入会返回最新 `data.schedule`。遇到规则冲突、过期班次或不符合要求的修改时，响应可为 `code: 0` 且 `data.schedule: null`，具体原因见 `data.issues`。`40901` 表示版本冲突、已发布限制或有预约的时段受影响，刷新数据后再核对。报错字段、鉴权与完整结构见 [OpenAPI](openapi.yaml)。启动配置、演示路径及联合评审事项见[门诊周排班](../modules/weekly-scheduling.md)。

## 病例助手 M1/M2

病例助手 M1/M2 使用医生令牌，公开前缀为 `/v1/case-assistant`。医生身份由网关从 JWT 的 `sub` 注入，请求体不能指定可信操作者。

最短导入闭环：

1. `POST /v1/case-assistant/cases` 创建患者级病案。列表类型字段为空时，只有 `field_states` 为 `KNOWN_NONE` 才表示“明确为无”，`NOT_PROVIDED` 表示未知。
2. `POST /v1/case-assistant/case-imports` 传 `patient_id`，从 `record` 生成候选和字段差异，不直接覆盖住院病案。
3. `POST /v1/case-assistant/case-imports/{candidate_id}/accept` 只接受 `selected_fields` 中的字段；`GET .../case-imports/{candidate_id}` 可查看来源值、住院当前值和差异。

住院和模拟护理闭环：

1. 使用 `/wards`、`/beds` 创建病区和床位；非占用床位可通过 `PATCH /beds/{bed_id}/status` 进入清洁、停用、维修或恢复可用；
2. `POST /encounters` 原子办理入院并占用床位；
3. 使用 `PATCH /encounters/{encounter_no}`、`POST .../transfer-bed` 和 `POST .../discharge` 推进住院周期；
4. `GET /encounters/{encounter_no}/events` 查询统一时间线；
5. `/care-sources` 创建、查询或通过 `PATCH /care-sources/{source_id}` 调整名称、任务类别和启停状态；
6. `POST /care-tasks` 创建任务后业务状态直接为 `DISPATCHED`，`POST /care-tasks/{task_id}/confirm` 重复调用会把同一任务保持为 `COMPLETED`。

写操作使用 `X-Request-ID` 幂等重试。模拟来源和任务带 `demo` 标识，不代表真实人员或设备已经执行。字段和 Schema 以 [OpenAPI](openapi.yaml) 为准。

## 病例助手 M3/M4：文书与 AI 草稿

M3 的文书流程：

1. `GET /v1/case-assistant/document-templates` 获取模板版本；
2. `POST /v1/case-assistant/documents` 创建草稿，系统自动在住院周期生成入院记录 24h、首次病程 8h 两条服务器权威时限；
3. `PUT /v1/case-assistant/documents/{document_id}/versions` 保存为新的不可变版本；
4. `POST .../submit` 提交当前版本并完成对应时限；
5. `POST .../sign` 由当前医生签署确定版本和内容哈希；
6. `POST .../revise` 从已签署版本创建下一修订草稿，旧版本及签署永久保留；
7. `GET /v1/case-assistant/document-deadlines` 查看 `PENDING`、`OVERDUE` 或 `COMPLETED`。

M4 的 AI 草稿流程：

1. `POST /v1/case-assistant/document-generation-tasks` 创建异步任务，可传 `document_id` 或让系统按住院号和文书类型选择目标；
2. `GET /v1/case-assistant/document-generation-tasks/{task_id}` 查询 `PENDING / PROCESSING / READY / FAILED`；
3. `READY` 表示已生成可为空的医生候选草稿；它仍需医生编辑、提交和签署，不等于质控或审批通过；
4. 模型关闭、限流、超时、版本冲突、JSON Schema 错误、未知证据引用或无引用事实都会使任务 `FAILED`，不会创建文书版本。

病例助手模型默认关闭，使用独立 `CASEASSISTANT_LLM_*` 配置；不要复用咨询模型开关。Prompt 版本、证据白名单、引用校验和 Prompt Injection 规则见[病例助手 AI Prompt 规范](../modules/case-assistant-ai-prompts.md)。
