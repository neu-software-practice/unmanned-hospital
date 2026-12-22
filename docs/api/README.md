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
| 查号源 | `GET /v1/ai-triage/slots` | 可按医生、科室、日期筛选，只返回可预约时段。 |
| 发送导诊消息 | `POST /v1/ai-triage/messages` | 发送 `{"text":"演示主诉"}`。继续对话时带上响应中的 `session_id`。配置模型后可演示追问及查号。 |
| 确认导诊预约 | `POST /v1/ai-triage/confirm` | 患者确认后，发送该会话的 `session_id` 和选中的 `slot_id`。 |
| 手动预约 | `POST /v1/ai-triage/appointments` | 发送 `{"slot_id":"实际返回的号源编号"}` 并提供 `X-Request-ID`，同一次提交重试时复用原值。无需配置模型。 |
| 列表、详情和取消 | `GET /v1/ai-triage/appointments`、`GET /v1/ai-triage/appointments/{id}`、`POST /v1/ai-triage/appointments/{id}/cancel` | 使用挂号结果的 `appointment_id` 打开详情或取消。列表使用 `limit` 和 `offset`。 |

`ASKING` 时继续回答，`SELECT_SLOT` 时展示返回的可选号源，`NO_SLOTS` 时提示换日期，`URGENT` 时展示急诊提醒，`BOOKED` 时读取 `booking` 展示预约结果。如果确认时原号源不可用，接口可能返回新的 `SELECT_SLOT` 或 `NO_SLOTS`。前端应按状态展示结果。会话长时间未使用或服务重启后，收到会话失效的 `40401` 时，清除原会话编号并开始新导诊。预约详情和取消仅对预约本人开放。

原 `/v1/consult/triage` 继续用于在线问诊医生推荐。门诊导诊、号源和预约的字段以 [OpenAPI](openapi.yaml) 为准。开发配置和旧患者端的迁移范围见[门诊导诊与预约模块](../modules/ai-triage.md)。
