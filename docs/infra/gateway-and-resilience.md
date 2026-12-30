# 单体网关、流量治理与公共底座规范（`service/gateway` & `pkg/`）

> **归属角色**：架构组（队长全权负责，业务组无需修改）
> **关联文档**：[全局架构总纲](../architecture.md) · [跨服务接口契约（SSOT）](../cross-service-interface-spec.md)

---

## 1. 职责边界与端口隔离

沿用 `pay-system` 的双引擎端口物理隔离模型，所有外部流量统一经由 `gateway` 收口：

| 监听端口 / 路由域 | 面向调用方 | 鉴权方式（高并发无状态，网关 0 查库） | 下游路由范围 |
|---|---|---|---|
| `:8080 /v1/auth/*` | 患者端 / 医生端登录页 | 免 Token（登录/注册成功后由网关签发对应角色 HMAC-JWT） | `record` 账号注册与患者/医生独立密码校验（3 个接口） |
| `:8080` 患者域 | `/patient` 患者端 | `Authorization: Bearer <patient_jwt>`（强校验 `role == "PATIENT"`） | 媒体上传读图、智能分诊与问诊、预存钱包与订单、档案病历（19 个接口） |
| `:8080 /v1/doctor/*` | `/doctor` 医生工作台 | `Authorization: Bearer <doctor_jwt>`（强校验 `role == "DOCTOR"`） | 在线状态、1 对 N 多病人列表、历史病历穿透浏览、纯 Redis 查药、4 按钮诊疗决策（7 个接口） |
| `:8090 /admin/*` | 药房运维管理端 | `Authorization: Bearer <ADMIN_TOKEN>`（不符返 `40101`） | `pharmacy` 补货/上下架与缓存全量预热（2 个管理接口） |
| `:6060` | Prometheus / Docker | 内网探针免鉴权 | `/livez`、`/readyz`、`/metrics`（各微服务统一暴露 `:6060~:6064`） |

> **双角色物理防越权硬约束**：`patientAuth` 与 `doctorAuth` 严格校验 JWT `role` 声明（禁止医生 Token 调患者口，禁止患者 Token 调医生口），并将验签提取的 `sub`（`patient_id` 或 `doctor_id`）写入 `metainfo` 并**强制覆盖下游 RPC Request 结构体中的身份字段**。

---

## 2. 患者口中间件链与快慢舱壁隔离（Bulkhead）

### 2.1 中间件执行顺序与媒体共享卷隔离（`:8080`）
- **常规 JSON 路由组**：`bodyLimit(64KB)` → `recovery` → `requestID` → `trace` → `accessLog` → `patientAuth` → `rateLimit` → `bulkhead` → `handler`
- **多模态图片路由组（`/v1/media/images*`）**：独立 `bodyLimit(6MB)`，校验 MIME 白名单（`image/jpeg`、`image/png`、`image/webp`，单张 `<= 5MB`），生成 `idgen.NewMediaID()`（`IMG_xxx`）落盘至 Docker 共享卷 `/data/hospital-media`（`gateway` 读写挂载，`consult` 只读挂载），并记录上传者 `patient_id` 防越权访问；业务 RPC 链路仅流转 `IMG_xxx` ID。

### 2.2 双层限流与快慢连接池物理隔离
1. **单患者 / IP 令牌桶限流**：
   - 复用 `golang.org/x/time/rate` + `sync.Map`，默认限制单患者 `5 req/s, burst 10`，超限直接返回 HTTP `429`（`code = 42901`）并附带 `Retry-After` 响应头。
2. **慢接口独立信号量舱壁（`consult` 专属慢池）**：
   - `consult` 的 4 个 RPC（含自动匹配医生）涉及外部多模态大模型推理（常规耗时 `1~8s`），配置独立在途并发信号量（如单实例 `maxInFlight = 200`）与 **`40s` Kitex 超时（0 次重试）**。模型单次请求最长 30 秒，同一轮多次调用共享截止时间，给结算和会话提交预留 5 秒。
   - AI 导诊、健康问答、诊前建议、用药问答、医生助手及排班草案共享 Java 请求内的 40 秒模型预算。单次连接最长 2 秒，开始读取时按剩余预算设置最多 33 秒的读取超时。普通模型路由网关限时 45 秒，联合排班保留 50 秒。患者端和医生助手等待 55 秒，排班端等待 60 秒。模型超时使用 50401，服务不可用使用 50301，不自动重放写操作。
   - 流式病历补全的模型空闲上限为 20 秒，总上限为 26 秒，网关与页面分别为 32、38 秒。语音识别的网关与页面分别为 30、38 秒。
   - 当外部 LLM 响应变慢打满 `200` 并发配额时，后续诊疗请求在网关内存微秒级拒绝返回 `42901`，**绝不占用 Goroutine/连接池拖垮缴费、钱包、取药、查病历等快接口**（对应混沌验收 `C-05`）。
3. **快接口独立连接池与分级超时**：
   - `billing.GetOrder / GetAccount`、`record.GetSessionDetail / ListPatientRecords / GetPatientProfile`：独立连接池，超时 **`500ms`（重试 1 次）**；
   - `billing.PickupOrder / UpdateAccountSettings`、`record.UpsertPatientProfile`：超时 **`1~2s`**；
   - `billing.PayOrder / RechargeAccount / WithdrawAccount / RefundOrder`：独立超时 **`8s`（0 次重试）**，严格覆盖下游最坏串行耗时 `6s`；
   - `:8090` 管理口：`pharmacy.UpdateDrugStock` 超时 **`2s`（0 次重试）**，`pharmacy.TriggerWarmup` 超时 **`30s`（0 次重试）**。

---

## 3. 统一响应包体组装与全链路 Deadline 透传

1. **JSON 包体剥离 `BaseResp` 规则**：
   - 网关统一输出 `{"code": <i32>, "msg": "<string>", "request_id": "<req_id>", "data": <object|null>}`（字段统一 `snake_case`）。
   - 序列化 `data` 时**剥离 Thrift `*Resp` 结构体内部的 `base` 字段**；当 `code != 0` 且下游携带有效业务状态（如 `40902` 自动退款后的 `OrderResp`、`50301` 药房熔断时的 `ConsultStepResp{fsm_state:"S_BUSY"}`）时保留 `data`，其余纯错误场景 `data` 置为 `null`。
2. **全链路 `TTHeader` 与会话锁防倒挂**：
   - 所有 Kitex Client 与 Server 统一配置 `transport.TTHeader`，自动跨进程传播 `traceparent`、`x-request-id`、`x-patient-id` 与 `ctx` Deadline。
   - 分布式会话锁 `lock:session:{session_id}`（`service/consult/store`）采用 `SET NX PX 50000`，由 Lua 校验令牌后释放。患者问诊的业务超时（39s）< 网关超时（40s）< 会话锁租约（50s）。

---

## 4. `pay-system` 公共底座复用与新增模块清单

| 分类 | 包路径 | 职责与改造点 |
|---|---|---|
| **整包迁移复用** | `pkg/server`、`pkg/obs`、`pkg/logx`、`pkg/dbx`、`pkg/mq`、`pkg/outbox`、`pkg/idgen`、`pkg/clock`、`pkg/errno`、`pkg/fault`、`pkg/config` | 替换 Go Module 路径为 `github.com/neu-software-practice/unmanned-hospital`；在 `pkg/errno` 与 `pkg/idgen` 补齐医院业务错误码与 `SES_/RX_/ORD_/EVT_/RPT_/PICK-` 前缀生成函数 |
| **网关改造复用** | `service/gateway` | 移除原支付系统商户验签与回调路由；新增无状态双角色 JWT 签发/验签（`patientAuth` / `doctorAuth`）、媒体共享卷读写、快慢舱壁信号量与全量业务路由 |
| **本期新增底座** | `pkg/breaker` | 进程内轻量三态熔断器（`Closed / Open / Half-Open`），保护 Redis 读链路 |
| **本期新增底座** | `pkg/redislock`、`service/consult/store` | 非阻塞会话级分布式锁（`TryLock`）、Redis 会话快照读写与医生活跃并发队列（`DoctorQueueStore` ZSet O(1) 实时负载统计） |
| **本期新增契约** | `pkg/contract`、`pkg/drugcatalog` | 跨服务强类型 Kafka 事件 Payload、基础设施注入接口与院内 30~50 种同源标准药品/过敏原静态表 |
