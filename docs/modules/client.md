# 业务模块 5：双路由独立登录前端（`/patient` 患者端 + `/doctor` 医生多会话工作台）

> **一句话职责**：在**同一个前端 Web 工程**中通过两个独立路由视图交付完整的医患双端闭环——**`/patient` 患者端**（独立注册登录、首次过敏/慢病提醒与手动保存、先输症状 AI 智能分诊推荐医生、图文问诊、预存钱包自动扣款/补差价、模拟取药与双重手动退钱）与 **`/doctor` 医生三栏并发工作台**（独立医生账号登录、1 对 N 多病人实时切换聊天、穿透查阅患者过往就诊记录、4 大功能按钮直替 AI 引擎开方/医嘱）。
> **必读完整交互设计**：**[frontend-user-flow.md](../frontend-user-flow.md)**
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§5.2 预置账号密码` 与 `§8 HTTP 端点全集`）

---

## 1. 双路由与双套独立登录鉴权铁律

1. **路由与 Token 物理隔离（支持同浏览器左右分屏双开联调，绝不串号）**：
   - **患者端（`/patient/login` -> `/patient`）**：支持新患者注册与密码登录，JWT 存入 `localStorage["patient_token"]`，调用患者侧接口带 `Authorization: Bearer <patient_token>`；
   - **医生工作台（`/doctor/login` -> `/doctor`）**：仅内部医生账号密码登录（无公开注册），JWT 存入 `localStorage["doctor_token"]`，调用 `/v1/doctor/*` 接口带 `Authorization: Bearer <doctor_token>`。
2. **五条核心交互硬约束**：
   - **首次档案提醒仅 1 次 + 纯手动保存**：新注册患者首次进入 `/patient`（`is_initialized == false`）主动弹窗提示 1 次（之后永不主动弹窗）；编辑过敏史/慢病纯走前端草稿，**必须显式点击 `[保存档案]` 才调 `PUT /v1/records/profile` 上传服务器**；
   - **先输哪里不舒服再分诊**：患者输入初步主诉（可附患处图）后，可点 `[🤖 AI 极速无人诊]` 或点 `[👨‍⚕️ 智能匹配真人医生]`（调 `POST /v1/consult/triage` 展示按“主攻领域 × 空闲度”排序的推荐医生卡，确认接入时原主诉与图片免重输直接带入会话）；
   - **真人会话不中途转 AI，随时可开新会话**：真人医生接手后不提供转 AI 按钮；患者若不想等可直接点 `[+ 开启新问诊会话]`（过往已提主诉与历史记录自动带入新会话）；
   - **单医生 1 对 N 多病人并发聊天**：`/doctor` 左栏列出所有在诊病人，将 🔴`待我回复 (S_WAIT_DOCTOR)` 置顶、💬`等病人回复 (S1_CONSULTING)` 次席，医生可随时切换不同病人窗口并发处理；
   - **模拟取药与手动退单互斥**：点过 `[🤖 模拟发药机取药]`（变 `PICKED_UP`）后，`[↩ 申请退药退钱]` 立即永久置灰禁用。

---

## 2. 双端对接网关 `:8080` 接口清单

### A. 双端独立认证（3 个，免 Token）
- `POST /v1/auth/patient/register`、`POST /v1/auth/patient/login`（预置 `patient_zhang / 123456`、`patient_li / 123456`）
- `POST /v1/auth/doctor/login`（预置 `doc_zhang`、`doc_li`、`doc_zhao`、`doc_wang`，密码统一 `123456`）

### B. `/patient` 患者端接口（需 `patient_token`）
- **媒体与个人档案**：`POST /v1/media/images`、`GET /v1/media/images/:id`、`GET /v1/records/profile`、`PUT /v1/records/profile`
- **智能分诊与问诊会话**：`GET /v1/doctors`、`POST /v1/consult/triage`、`POST /v1/consult/sessions`、`GET /v1/consult/sessions/:id/live`（`S_WAIT_DOCTOR` 时每 `2~3s` 轮询）、`POST /v1/consult/sessions/:id/chat`、`POST /v1/consult/sessions/:id/exam-results`
- **预存钱包、补差价、取药与双退**：`GET /v1/billing/account`、`PUT /v1/billing/account/settings`、`POST /v1/billing/account/recharge`、`POST /v1/billing/account/withdraw`、`POST /v1/billing/orders/:no/pay`、`POST /v1/billing/orders/:no/pickup`、`POST /v1/billing/orders/:no/refund`、`GET /v1/billing/orders/:no`
- **历史病历回放**：`GET /v1/consult/sessions/:id`、`GET /v1/records/me`

### C. `/doctor` 医生三栏并发工作台接口（需 `doctor_token`）
- `GET /v1/doctor/me` & `PUT /v1/doctor/me/status`（展示当前同时在诊人数，切换 `🟢在线接诊 / ⚪暂停接诊`）
- `GET /v1/doctor/sessions`（拉取本医生多病人并发列表，每 `2~3s` 轮询刷新红点）
- `GET /v1/doctor/sessions/:id`（点开某病人窗口：实时图文 + 顶部红底过敏史/慢病 + `past_visits` 过往就诊时间轴）
- `GET /v1/doctor/patients/:pid/sessions/:sid`（医生点击过往记录穿透查阅该患者历史完整图文与化验单原图）
- `GET /v1/doctor/drugs/specs?names=...`（开处方选药时实时查纯 Redis 规格、单价与剩余盒数）
- `POST /v1/doctor/sessions/:id/decide`（右栏 4 大按钮提交 `ASK` / `ADVISE_EXAM` / `PRESCRIBE` / `ADVICE_ONLY`）

---

## 3. 答辩左右分屏王牌演示剧本

1. **左屏打开 `/patient` 登录 `patient_zhang`（青霉素过敏 + `¥500` 预存），右屏打开 `/doctor` 登录皮肤科 `doc_li`**：
   - 左屏输入“手背起红疹瘙痒”并传一张红疹照片 → 点 **`[👨‍⚕️ 智能匹配真人医生]`** → AI 分诊识别皮肤科，首推空闲的李舒雅医生（`🟢 在诊 0 人`）→ 点确认接入；
   - 右屏李医生工作台左栏秒亮红点 🔴，点开直接看到患者**红底 `⚠️ 青霉素过敏`**、过往病历及高清红疹图 → 右栏点 **`[💊 选药签发处方]`**（故意试选阿莫西林被过敏防线当场拦下，改选氯雷他定片签发）；
   - 左屏患者端自动刷出处方卡：**零点击已自动扣预存并亮出 `🎫 取药码 PICK-xxxxxx`** → 点 **`[🤖 模拟发药机取药]`** 完成核销并锁死退单。
2. **演示多病人并发与空闲分流**：当李医生同时挂着 2~3 个在聊病人时，新窗口皮疹病人再次点智能分诊，AI 自动将首选推荐切换为同属皮肤科但当前 `0` 人在诊的赵明哲医生（`doc_zhao`）！
