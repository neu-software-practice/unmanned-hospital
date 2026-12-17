# unmanned-hospital · 无人医院 AI 诊疗高并发微服务系统

基于 Go 生态（CloudWeGo Hertz / Kitex + Thrift + MySQL + Redis + Kafka）构建的**全程无人工介入 AI 诊疗高并发微服务系统**：预读历史病历 → AI 多轮沟通诊断（FSM 强约束 Tool Call）→ 可读外部检查报告 / 给出线下检查建议挂起续诊（不执行实体检查）→ 查真实药房规格开具电子处方 → 实时三方支付当场结算 → 数据库防超卖原子扣库存生成自动化取药码 → 病历异步归档闭环。

---

## 文档体系导航（按架构结构分册）

### 1. 全局总纲与跨服务唯一契约（SSOT）
- **[全局架构与分工总纲](./docs/architecture.md)**：3 分钟全局速览、微服务拓扑、架构红线、Monorepo 目录树与 **组员/Coding Agent 认领索引表**。
- **[跨业务接口规范（SSOT 唯一契约）](./docs/cross-service-interface-spec.md)**：RPC 调用矩阵、5 份冻结版 Thrift IDL、Kafka `consult.events` 强类型 Payload、公共 `pkg` Go 签名、统一错误码与对外 HTTP 契约。

### 2. 高并发架构底座分册（`docs/infra/` · 架构组核心域）
- **[单体网关、流量治理与公共底座规范](./docs/infra/gateway-and-resilience.md)**：`:8080`/`:8090` 双端口隔离、双层限流、快慢 RPC 舱壁隔离（Bulkhead）与全链路 Deadline/分布式锁防倒挂。
- **[药房 Redis 缓存与高并发一致性堡垒设计](./docs/infra/pharmacy-redis-cache.md)**：`volatile-lru` 防误淘汰、单调版本号 Lua CAS 覆盖、同事务 Outbox 快慢双通道同步、4 层 Fail-Fast 零回源 DB 与冷启动限流预热。
- **[高并发压测与混沌演练验收规范](./docs/infra/loadtest-and-chaos.md)**：`C-01 ~ C-05` 压测与 Redis 强杀/空库冷启动/百人抢购防超卖量化验收标准。

### 3. 业务模块独立开发手册（`docs/modules/` · 组员一人一册闭门开发）
- **[业务模块 1：AI 无人诊疗大脑与 FSM 引擎（`consult`）](./docs/modules/consult.md)**
- **[业务模块 2：无人药房写侧、防超卖扣库存与取药码（`pharmacy`）](./docs/modules/pharmacy.md)**
- **[业务模块 3：轻量实时缴费与模拟支付渠道（`billing` + `pay-mock`）](./docs/modules/billing.md)**
- **[业务模块 4：电子病历预读、跨小时快照与归档中心（`record`）](./docs/modules/record.md)**
- **[业务模块 5：患者全链路交互演示端（`consultcli` / 前端）](./docs/modules/client.md)**

---

## 参考底座

- 微服务高并发骨架与单体网关：[pay-system](https://github.com/yym108/pay-system)
- AI 决策与工具循环底座：[medAgent](https://github.com/neu-software-practice/medAgent)
