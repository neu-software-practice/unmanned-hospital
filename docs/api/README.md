# 正式前端 API 接入

本目录是后端仓库对外 HTTP API 的唯一文档位置：`openapi.yaml` 是机器契约与 SSOT；本文件维护通用接入规则和模块指南索引，业务模块较多时可在本目录按模块单独提供人类阅读指南。模块指南只说明能力范围、调用顺序和限制，不得复制或另建一套字段表。正式前端在独立仓库开发，只能通过这里的网关 API 调用后端，不得依赖内部 RPC、数据库与 Kafka Topic。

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
- 金额用整数分，时间戳用毫秒。开诊、回复、医生决策用 `X-Request-ID`，充值和提现可在请求体传 `request_id`，省略时必须传 `X-Request-ID`。每笔生成独立 UUID，重试复用原值。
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

`ASKING` 时继续回答，`SELECT_SLOT` 时展示返回的可选号源，`NO_SLOTS` 时提示换日期，`URGENT` 时展示急诊提醒，`BOOKED` 时读取 `booking` 展示预约结果。如果确认时原号源不可用，接口可能返回新的 `SELECT_SLOT` 或 `NO_SLOTS`。前端应按状态展示结果。会话长时间未使用或服务重启后，收到会话失效的 `40401` 时，清除原会话编号并开始新导诊。预约详情和取消仅对预约本人开放。

## 线下门诊接诊与签署

用患者账号为当天有号的医生预约并报到，再用该医生的 `doctor_token` 访问以下相对于 `/v1/ai-triage/doctor` 的路径。手动挂号至签署全程无需模型，也无需创建在线问诊会话。请求示例见 [OpenAPI](openapi.yaml)。

1. **选择患者。** `GET /appointments?scope=today` 列出当天未取消的预约。选择已报到的 `BOOKED` 预约，向 `POST /appointments/{id}/start` 发送空请求体，取得本次就诊编号和病历。重复接诊可恢复同一份草稿。
2. **核对病史。** `GET /encounters/{id}` 恢复病历，此处起使用就诊编号。导诊摘要由医生核实，手动挂号时可为空。仅在诊期间可用 `GET /encounters/{id}/chart` 读取关联患者档案。读取失败时提示重试，不能显示为无过敏史。
3. **保存草稿。** `PUT /encounters/{id}/draft` 替换整份病历文本，未提交的文本视为空值。草稿不保存选药结果。保存和签署都带最新返回的版本号，初始版本为 0。超时重试保持版本、正文和请求编号不变。收到 `40901` 时先保留本地输入，重新读取病历并核对差异。
4. **核对处方并签署。** `POST /encounters/{id}/sign` 提交完整病历并结束接诊，须填写主诉、诊断、处理意见。无处方时省略 `rx_items`。如需开药，用医生令牌调用 `GET /v1/doctor/drugs/specs?names=药品通用名`，核对规格、盒数、用法和金额后提交 `rx_items`。服务端复核价格、过敏史和库存。客户端不传 `prescription` 或订单号。
5. **跨日继续或回看。** `GET /appointments?scope=active` 查本人所有未结就诊，`scope=history` 查已完成预约。医生可查已签病历，不能再改写。旧版 `PUT /appointments/{id}/visit-status` 的 `IN_PROGRESS` 与开始接诊规则一致，`COMPLETED` 仅可确认已签结果。
6. **患者验证。** 用原患者账号刷新预约详情，状态为 `COMPLETED` 且有 `encounter_id` 时，使用该编号请求 `GET /v1/ai-triage/outpatient-records/{id}`。确认返回的预约编号和签署内容与本次就诊一致。列表也应出现同一条记录。没有关联病历的历史预约不显示详情链接。

## 处方建单、缴费与取药

**先确认订单号。** 门诊病历签署后即可查阅，开药时异步建单。医生重新读取就诊详情，患者重新读取已签门诊病历。两端都查看 `prescription.status`。无处方时不显示药费操作。

| 建单进度 | 客户端处理 |
| --- | --- |
| `PENDING` | 处方已签发，稍后刷新原记录。不要重复签署或提示患者再次付款。 |
| `ORDERED` | 取 `prescription.order_no`，由患者查询实时订单。此状态仅表示已有订单。 |
| `FAILED` | 展示 `prescription.error_message`，提示联系接诊医生核实。不要自行替换药品。 |

在线问诊仍从 `prescription.pay_order_no` 进入订单。新签署的门诊处方随门诊病历返回，不能依赖演示处方列表查找。以下接口均使用患者令牌，路径相对于 `/v1/billing`。

1. **查单。** `GET /orders?limit=20&offset=0` 分页查询本人全部药费订单。按单次就诊筛选可附加 `session_id`，线上传会话编号，门诊传就诊编号。历史订单可能缺药品名称和单价，展示时以订单总额为准。
2. **核对钱包。** `GET /account` 读取余额及流水，`PUT /account/settings` 设置自动扣款。已开启且金额充足时，建单可能直接扣款并生成取药码。充值用 `POST /account/recharge`，提现用 `POST /account/withdraw`，提现金额 0 表示退清。金额以分为单位，同一笔重试复用请求编号。
3. **支付。** 先查 `GET /orders/{no}`。对 `UNPAID` 或 `FAILED` 订单，向 `POST /orders/{no}/pay` 发送 `{"channel":"mockpay","use_balance":true}`，余额不足时走模拟渠道支付差额。传 `false` 表示全额走渠道。遇到超时或 `PAYING`、`REFUNDING` 时先刷新原订单。对 `DISPENSE_PENDING` 重试支付接口只会重试发药。
4. **取药或退单。** 仅在 `PAID` 时显示取药码。向 `POST /orders/{no}/pickup` 提交该单的 `pickup_code`，成功后状态为 `PICKED_UP`。取药前可改用 `POST /orders/{no}/refund` 申请退款。已取药或已退款的订单不再显示支付和取药按钮。

## 患者资料和就医记录

下表中的相对路径均以 `/v1/ai-triage` 开头，使用联合患者令牌。对 `{id}` 使用接口返回的字符串编号。检查、处方、门诊病历、危急值和随访列表用 `limit`、`offset` 分页，返回 `items` 和 `total`。

| 操作 | HTTP 接口 | 说明 |
| --- | --- | --- |
| 联系资料 | `GET /profile`、`PUT /profile` | 保存整份 `display_name`、`phone`、`avatar_media_id`。上传头像用 `/v1/media/images`。基础健康档案仍用 `/v1/records/profile`。 |
| 微信绑定 | `GET /profile/wechat`、`POST /profile/wechat` | 先用账号登录，查询 `enabled` 和 `linked`，再传小程序返回的 `{ "code": "…" }` 绑定。之后用 `POST /v1/auth/patient/wechat` 和新授权码登录。 |
| 门诊病历 | `GET /outpatient-records`、`GET /outpatient-records/{id}` | 本人已签门诊病历与标记样例共用列表，按 `demo` 区分，不展示草稿。在线问诊历史使用 `/v1/records/me`。 |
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

## 病例助手与住院模块

该模块单独维护正式前端接入文档，不与问诊、排班、药房等业务模块混写：

- [病例助手与住院模块正式前端接入](case-assistant-inpatient-api.md)
- [病例助手 OpenAPI 操作](openapi.yaml)（机器契约的唯一来源）

工具、运维与数据保护要求见[病例助手运维、备份与数据保护](../modules/case-assistant-operations.md)。
