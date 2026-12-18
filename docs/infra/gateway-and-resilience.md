# 单体网关、流量治理与公共底座规范（`service/gateway` & `pkg/`）

> **归属角色**：架构组（队长全权负责，业务组无需修改）
> **关联文档**：[全局架构总纲](../architecture.md) · [跨服务接口契约（SSOT）](../cross-service-interface-spec.md)

---

## 1. 职责边界与端口隔离

沿用 `pay-system` 的双引擎端口物理隔离模型，所有外部流量统一经由 `gateway` 收口：

| 监听端口 | 面向调用方 | 鉴权方式 | 下游路由范围 |
|---:|---|---|---|
| `:8080` | 患者端 / Web 前端 / `consultcli` | `X-Patient-Id: <patient_id>`（缺失或空直接返 `40101`） | 媒体上传读图（2 个）+ `consult`（3 个）+ `billing` 钱包与订单（8 个）+ `record` 档案与病历（4 个），共 17 个患者侧接口 |
| `:8090` | 药房运维管理端 | `Authorization: Bearer <ADMIN_TOKEN>`（不符返 `40101`） | `pharmacy` 补货/上下架与缓存全量预热 2 个管理接口 |
| `:6060` | Prometheus / K8s / Docker | 内网探针免鉴权 | `/livez`、`/readyz`、`/metrics`（各微服务统一暴露 `:6060~:6064`） |

> **防越权硬约束**：`:8080` 网关解析 `X-Patient-Id` 后，一方面写入 Kitex `metainfo`（`x-patient-id`），另一方面**强制覆盖下游 RPC Request 结构体中的 `patient_id` 字段**，严禁信任客户端 JSON Body 自带的 `patient_id`。

---

## 2. 患者口中间件链与快慢舱壁隔离（Bulkhead）

### 2.1 中间件执行顺序与媒体共享卷隔离（`:8080`）
- **常规 JSON 路由组**：`bodyLimit(64KB)` → `recovery` → `requestID` → `trace` → `accessLog` → `patientAuth` → `rateLimit` → `bulkhead` → `handler`
- **多模态图片路由组（`/v1/media/images*`）**：独立 `bodyLimit(6MB)`，校验 MIME 白名单（`image/jpeg`、`image/png`、`image/webp`，单张 `<= 5MB`），生成 `idgen.NewMediaID()`（`IMG_xxx`）落盘至 Docker 共享卷 `/data/hospital-media`（`gateway` 读写挂载，`consult` 只读挂载），并记录上传者 `patient_id` 防越权访问；业务 RPC 链路仅流转 `IMG_xxx` ID。

### 2.2 双层限流与快慢连接池物理隔离
1. **单患者 / IP 令牌桶限流**：
   - 复用 `golang.org/x/time/rate` + `sync.Map`，默认限制单患者 `5 req/s, burst 10`，超限直接返回 HTTP `429`（`code = 42901`）并附带 `Retry-After` 响应头。
2. **慢接口独立信号量舱壁（`consult` 专属慢池）**：
   - `consult` 的 3 个 RPC 涉及外部多模态大模型推理（常规耗时 `1~8s`），配置独立在途并发信号量（如单实例 `maxInFlight = 200`）与 **`15s` Kitex 超时（0 次重试）**。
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
   - 分布式会话锁 `lock:session:{session_id}`（`pkg/redislock`）采用 `SET NX PX 25000`（`TTL = 25s`）+ Lua 校验 Token 释放；配合 `consult` 服务端入口 `14s` 硬 `context.WithTimeout`，确保 **`consult` 业务超时（14s）< 网关超时（15s）< 会话锁租约（25s）**，彻底杜绝锁过期后旧协程覆写会话快照。

---

## 4. `pay-system` 公共底座复用与新增模块清单

| 分类 | 包路径 | 职责与改造点 |
|---|---|---|
| **整包迁移复用** | `pkg/server`、`pkg/obs`、`pkg/logx`、`pkg/dbx`、`pkg/mq`、`pkg/outbox`、`pkg/idgen`、`pkg/clock`、`pkg/errno`、`pkg/fault`、`pkg/config` | 替换 Go Module 路径为 `github.com/neu-software-practice/unmanned-hospital`；在 `pkg/errno` 与 `pkg/idgen` 补齐医院业务错误码与 `SES_/RX_/ORD_/EVT_/RPT_/PICK-` 前缀生成函数 |
| **网关改造复用** | `service/gateway` | 移除原支付系统的商户 HMAC 验签、Nonce 防重放与异步渠道回调路由；新增 `patientAuth`、快慢舱壁信号量与 9 条医院业务路由 |
| **本期新增底座** | `pkg/breaker` | 进程内轻量三态熔断器（`Closed / Open / Half-Open`），保护 Redis 读链路 |
| **本期新增底座** | `pkg/redislock` | 非阻塞会话级分布式锁（`TryLock`），支撑 `SessionLocker` 注入接口 |
| **本期新增契约** | `pkg/contract`、`pkg/drugcatalog` | 跨服务强类型 Kafka 事件 Payload、基础设施注入接口与院内 30~50 种同源标准药品/过敏原静态表 |
