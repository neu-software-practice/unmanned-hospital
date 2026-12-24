# 正式前端 API 接入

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
| 发送导诊消息 | `POST /v1/ai-triage/messages` | 发送 `{"text":"症状及持续时间"}`。继续对话时带上响应中的 `session_id`。当前首版依次进行 3 轮症状细节追问，再询问就诊日期或“最近有号即可”，收到日期偏好后查询号源。 |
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

## 医生预约候诊与患者检查队列

### 医生预约及候诊名单

医生使用联合医生令牌访问 `GET /v1/ai-triage/doctor/appointments`。接口只返回当前医生的预约。支持 `date`（默认北京时间当天）、`time_slot`（`AM` 或 `PM`）、`waiting_only`（默认 `false`）、`limit`、`offset`。

`waiting_only=true` 只列出已报到且待接诊的预约。按上下午分组，候诊患者按报到时间排序，返回数组中的顺序就是候诊顺序。患者通过 `POST /v1/ai-triage/appointments/{id}/check-in` 报到。

### 检查队列

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 查询本人检查任务及队列地点 | `GET /v1/ai-triage/exam-queue` | 使用患者令牌，只返回当前患者的检查任务和队列状态。 |
| 加入检查室队列 | `POST /v1/ai-triage/exam-queue/{task_id}/join` | 仅待检查任务可入队，可传 `location_id`。省略时选择支持该检查项目的第一间开放房间。重复调用复用已有有效队列项。 |

检查任务由上游检查业务通过约定接口同步到 `hospital_triage`，不直接连接旧 PostgreSQL。来源系统、检查明细 ID、患者 ID 和项目 ID 通过字段映射标识。患者可按返回的 `queue.location_id` 查询院内导航。

### 院内导航

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 查询门诊场所目录 | `GET /v1/ai-triage/navigation/clinic-locations` | 返回场所编号、名称、楼层及节点坐标。 |
| 查询通行成本矩阵 | `GET /v1/ai-triage/navigation/cost-matrix` | 返回场所顺序和距离/时间矩阵，`null` 表示不可达。 |
| 查询场所对的预计算成本 | `POST /v1/ai-triage/navigation/travel-cost` | 传 `from_location_id` 和 `to_location_id`。 |
| 计算单条路线 | `POST /v1/ai-triage/navigation/path` | 可选 `objective: "TIME"` 或 `"DISTANCE"`，单次结果的距离和时间对应同一路线。 |

导航种子属于虚构演示地图。启用检查行程服务后，`GET /v1/ai-triage/navigation/locations` 返回该服务的版本化地点目录。仅启动门诊服务时，该路径继续返回门诊场所目录。检查队列已提供虚构待检 CT 任务和 CT 房间映射，患者 `P10001` 可加入 CT 队列。运行配置和数据来源说明见[检查行程](../exam-journey-api.md)、[检查调度](../modules/exam-scheduling.md)及[院内导航](../modules/navigation.md)。

## 门诊周排班

排班管理员使用 `POST /v1/auth/schedule-admin/login`，传 `username` 和 `password`，取得 `admin_id` 和 `admin_token`。业务请求通过联合网关发送 `Authorization: Bearer <admin_token>`。该令牌角色为 `SCHEDULE_ADMIN`，用于本组门诊排班与医院知识库管理接口。

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 选择医生 | `GET /v1/admin/doctors` | 从联合目录选择同一科室中的医生，提交 `doctor_id`。 |
| 查询排班 | `GET /v1/admin/schedules` | 必传 `week_start`（北京时间周一）。总览返回 `data.schedules`，传入 `department` 时返回 `data.schedule`。数据尚未生成时为空数组或 `null`。 |
| 生成草稿 | `POST /v1/admin/schedules/draft` | 传 `week_start`、`department`、`candidate_doctor_ids`、`rule_text`。规则支持科室默认号源数及指定医生覆盖值，未单独指定的医生沿用默认号数。重新生成已有草稿时还需当前 `revision`。 |
| 锁定班次再生成 | `POST /v1/admin/schedules/draft` | 可带 `locked_assignments`。这些班次必须属于候选医生和所选周，求解器须原样保留。 |
| 保存修改 | `PUT /v1/admin/schedules/draft` | 传 `week_start`、`department`、`revision` 和全部 `slots`。每班包含 `doctor_id`、`date`、`time_slot` 和 `capacity`。 |
| 查看版本和差异 | `GET /v1/admin/schedules/revisions`、`GET /v1/admin/schedules/revisions/{revision}`、`GET /v1/admin/schedules/diff` | 查询修订摘要、读取完整快照，或按 `from_revision`、`to_revision` 比较新增、移除和变更班次。 |
| 恢复旧版为新草稿 | `POST /v1/admin/schedules/restore` | 传 `source_revision` 和当前 `revision`。恢复会创建新版本，保留历史快照且不会发布。 |
| 发布 | `POST /v1/admin/schedules/publish` | 传 `week_start`、`department`、`revision`。发布后可通过患者查号接口验证。 |

全院统一排班可用一条规则为所选科室生成联合草稿。规则支持各科室默认号源数及指定医生覆盖值。管理员可以把草稿拆分成各科室的独立草稿，再使用单科室编辑接口逐科室处理。`GET /v1/admin/schedules/combined?week_start=...`、`POST /v1/admin/schedules/combined/draft`、`POST /v1/admin/schedules/combined/split` 和 `POST /v1/admin/schedules/combined/publish` 支持该流程。生成请求按科室提交医生目录候选，支持 `rest_constraints.max_consecutive_work_days`、`rest_constraints.min_rest_days_per_week`，以及 `BALANCE_WORKLOAD` 和 `AVOID_CONSECUTIVE_DAYS` 软偏好。锁定班次带 `department` 字段。重生成传 `plan_revision`。拆分会在同一数据库事务中写入各科室草稿和排班历史，不发布号源。拆分后联合计划状态为 `SPLIT`，应通过单科室接口分别编辑。保留的整批发布接口仍会在一个 `hospital_triage` 本地事务中更新所有计划科室，任一科室版本或预约容量冲突时整体失败。

成功写入会返回最新 `data.schedule`。遇到规则冲突、过期班次或不符合要求的修改时，响应可为 `code: 0` 且 `data.schedule: null`，具体原因见 `data.issues`。`40901` 表示版本冲突、已发布限制或有预约的时段受影响，刷新数据后再核对。报错字段、鉴权与完整结构见 [OpenAPI](openapi.yaml)。启动配置、演示路径及联合评审事项见[门诊周排班](../modules/weekly-scheduling.md)。
