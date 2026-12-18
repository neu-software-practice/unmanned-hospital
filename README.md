# unmanned-hospital · 无人医院 AI 诊疗高并发微服务系统

基于 Go 生态（CloudWeGo Hertz / Kitex + Thrift + MySQL + Redis + Kafka）构建的**全程无人工介入 AI 诊疗高并发微服务系统**：首次过敏/慢病引导与开诊自动预读病历 → AI 多轮**多模态图文问诊**（FSM 强约束 Tool Call，支持患处图与纸质化验单拍照直传）→ 查真实药房规格开具电子处方 → **预存钱包无感自动扣款直出取药码（或自由选择余额抵扣补差价 / 直接全额付款）** → 模拟发药机核销取药 / 未取药退单回库与钱包余额手动退钱 → 图文病历异步归档闭环。

---

## 文档体系导航（按架构结构分册 · v3.5）

### 1. 全局总纲、唯一接口契约（SSOT）与前端全流程
- **[全局架构与分工总纲](./docs/architecture.md)**：3 分钟全局速览、微服务拓扑、架构红线、Monorepo 目录树与 **组员/Coding Agent 认领索引表**。
- **[跨业务接口规范（SSOT 唯一契约）](./docs/cross-service-interface-spec.md)**：RPC 调用矩阵、5 份冻结版 Thrift IDL、Kafka `consult.events` 6 类强类型 Payload、公共 `pkg` Go 签名、统一错误码与 19 个对外 HTTP 契约。
- **[前端视角全功能使用流程与 AI 状态机映射](./docs/frontend-user-flow.md)**：前端页面骨架、完整用户动线图、以及 **AI 决策状态机 ↔ 前端界面控件 1:1 对照表**。

### 2. 高并发架构底座分册（`docs/infra/` · 架构组核心域）
- **[单体网关、流量治理与公共底座规范](./docs/infra/gateway-and-resilience.md)**：`:8080`/`:8090` 隔离、Docker 共享媒体卷隔离、双层限流、快慢 RPC 舱壁隔离（Bulkhead）与全链路 Deadline/锁租约层级。
- **[药房 Redis 缓存与高并发一致性堡垒设计](./docs/infra/pharmacy-redis-cache.md)**：`volatile-lru` 防误淘汰、单调版本号 Lua CAS 覆盖、同事务 Outbox 快慢双通道同步、4 层 Fail-Fast 零回源 DB 与冷启动限流预热。
- **[高并发压测与混沌演练验收规范](./docs/infra/loadtest-and-chaos.md)**：`C-01 ~ C-05` 压测与 Redis 强杀/空库冷启动/百人抢购防超卖量化验收标准。

### 3. 业务模块独立开发手册（`docs/modules/` · 组员一人一册闭门开发）
- **[业务模块 1：AI 无人诊疗大脑与多模态 FSM 引擎（`consult`）](./docs/modules/consult.md)**
- **[业务模块 2：无人药房写侧、防超卖扣库存、退药回库与核销（`pharmacy`）](./docs/modules/pharmacy.md)**
- **[业务模块 3：预存钱包账目、自动扣款、补差价结算与模拟支付（`billing` + `pay-mock`）](./docs/modules/billing.md)**
- **[业务模块 4：电子病历预读、个人档案手动保存与图文归档中心（`record`）](./docs/modules/record.md)**
- **[业务模块 5：患者全链路交互前端 / 演示终端（Web 前端 / `consultcli`）](./docs/modules/client.md)**

---

## 参考底座

- 微服务高并发骨架与单体网关：[pay-system](https://github.com/yym108/pay-system)
- AI 决策与工具循环底座：[medAgent](https://github.com/neu-software-practice/medAgent)
