# 业务模块 5：患者全链路交互前端 / 演示终端（Web 前端 / `cmd/consultcli`）

> **一句话职责**：面向最终用户的无人医院自助就诊界面——完整呈现“首次过敏/慢病引导与纯手动保存 → 图文问诊与拍化验单续诊 → 钱包自动扣款直出取药码 / 补差价自由结算 → 模拟发药机刷码领药 → 未取药退单 & 钱包余额手动退钱 → 病历沉淀回看”全流程。
> **必读交互动线设计**：**[frontend-user-flow.md](../frontend-user-flow.md)**（页面布局、流程图、AI 状态机 ↔ UI 控件 1:1 对照表）
> **必读接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§5.2 测试账号` 与 `§6 ~ §8 HTTP 端点全集`）

---

## 1. 职责边界与核心交互铁律

- **代码目录**：独立前端目录（或 `cmd/consultcli/`），仅通过网关 `:8080` 通信，完全不碰后端 RPC 与数据库。
- **三条前端硬性交互规则**：
  1. **过敏史/慢病首次仅提醒 1 次 + 纯手动保存**：切入某 `patient_id` 时调 `GET /v1/records/profile`，仅当 `is_initialized == false` 且本地 `localStorage` 未标记过该 ID 时主动弹窗提示 1 次（之后绝不主动弹窗）；表单编辑只改本地草稿，**必须显式点击 `[保存档案]` 按钮才调 `PUT /v1/records/profile` 上传服务器**，未点保存绝不发请求。
  2. **图片先上传拿 `IMG_xxx` 再随消息发**：选图（`jpg/png/webp <= 5MB`，单轮最多 3 张）先调 `POST /v1/media/images` 拿到 `media_id`，再把 `media_ids: ["IMG_xxx"]` 放入开诊/聊天/传检查单 JSON。
  3. **模拟取药与手动退单按钮严格互斥**：订单 `status == "PAID"` 时并排可点 `[🤖 模拟发药机取药]` 与 `[↩ 申请退药退钱]`；一旦点过模拟取药变成 `"PICKED_UP"`，立即将 `[申请退药退钱]` 置灰禁用。

---

## 2. 对接网关 `:8080` 的 17 个患者侧 HTTP 接口速查

所有请求统一带请求头 `X-Patient-Id: <patient_id>`（顶栏可一键切换 `P10001` / `P10002` / 自定义新 ID 如 `P99999`）：

### (1) 多模态图片与个人档案（4 个）
- `POST /v1/media/images`（`multipart/form-data` 上传患处图/化验单图 → 返回 `media_id`）
- `GET /v1/media/images/:media_id`（聊天记录与档案回放加载原图）
- `GET /v1/records/profile`（获取过敏史/慢病及 `is_initialized` 标记）
- `PUT /v1/records/profile`（点击 `[保存档案]` 按钮时提交 `{age, gender, allergies, chronic_diseases}`）

### (2) AI 图文问诊与检查续诊（3 个）
- `POST /v1/consult/sessions`（`{chief_complaint, initial_exams, media_ids}` 开诊）
- `POST /v1/consult/sessions/:id/chat`（`{message, media_ids}` 多轮图文问答）
- `POST /v1/consult/sessions/:id/exam-results`（`{exam_results, media_ids}` 传检查结果唤醒 `S_WAIT_EXAM`，支持纯传化验单照片免手敲文字）

### (3) 预存钱包、自动扣款开关、自由支付、模拟取药与双退（8 个）
- `GET /v1/billing/account`（查实时预存余额、`auto_deduct` 开关与资金流水）
- `PUT /v1/billing/account/settings`（`{"auto_deduct": true/false}` 顶栏切换 `⚡自动扣款` 开关）
- `POST /v1/billing/account/recharge`（`{request_id, amount_cents, channel}` 预存充值）
- `POST /v1/billing/account/withdraw`（`{request_id, amount_cents}` **前端手动退预存余额**，`0` 为一键全退）
- `POST /v1/billing/orders/:order_no/pay`（`{channel, use_balance: true/false}`：`true` 为**余额抵扣+补差价**，`false` 为**不动预存直接全额付款**）
- `POST /v1/billing/orders/:order_no/pickup`（`{pickup_code}` **前端模拟发药机刷码取药** → 状态变 `PICKED_UP`）
- `POST /v1/billing/orders/:order_no/refund`（`{reason}` **前端手动退未取药订单** → 回库并按原支付构成退钱）
- `GET /v1/billing/orders/:order_no`（查订单详情与取药码）

### (4) 历史病历沉淀回看（2 个）
- `GET /v1/consult/sessions/:id`（查单次完整图文聊天、处方、取药码与最新 `order_status`）
- `GET /v1/records/me?limit=20&offset=0`（查历史就诊时间轴列表）

---

## 3. 答辩黄金演示三幕剧（开箱即用）

1. **第一幕（新客首次引导 + 图文看诊）**：输入新 ID `P99999` → 自动弹出 1 次健康档案提示框 → 勾选 `青霉素` 过敏并点 **`[保存档案]`**（再刷新不再弹窗）→ 传一张红疹照片 + 主诉开诊。
2. **第二幕（老病号无感自动扣款 + 模拟取药锁死退单）**：切 `P10001`（预存 `¥500`，`⚡自动扣款=开`）→ 看病/传化验单图续诊 → AI 避开青霉素开方，卡片**零点击直接亮出 `✅ 已自动扣预存 + 🎫 取药码 PICK-xxxxxx`** → 点 **`[🤖 模拟发药机取药]`** 弹出出药清单，`[退药退钱]` 按钮当场置灰锁定。
3. **第三幕（余额不足补差价 + 双重手动退钱）**：切 `P10002`（预存仅 `¥10`）→ 开出 `¥35` 处方 → 点 **`[预存抵扣 ¥10 + 补差价 ¥25]`** 拿码 → 未取药点 **`[↩ 申请退药退钱]`**（验证 `¥25` 退三方、`¥10` 回到钱包）→ 再去钱包页点 **`[手动退还余额]`** 把 `¥10` 一键退清归零，流水表全程分毫不差。
