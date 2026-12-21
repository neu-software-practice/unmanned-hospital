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
