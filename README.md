# unmanned-hospital · 无人医院 AI 诊疗微服务系统

基于 Go 生态（CloudWeGo Hertz / Kitex + Thrift + MySQL + Redis + Kafka）构建的**彻底无人化 AI 诊疗高并发微服务系统**：预读历史病历 → AI 多轮沟通诊断（FSM 强约束 Tool Call）→ 可读外部检查报告 / 给出检查建议（不执行检查）→ 直接开具电子处方 → 实时三方支付当场结算 → 数据库原子扣库存生成自动化取药码 → 病历异步归档闭环。

## 核心文档导航

- **架构与分工总稿（新人先花 3 分钟看第 0 节）**：[`docs/architecture.md`](./docs/architecture.md)
  - `§0`：3 分钟快速看懂全局 + **Coding Agent 喂稿索引表**
  - `§3`：高并发微服务底座设计（单体网关、Redis 缓存与崩溃绝不回源 DB 的 Fail-Fast 闭环）
  - `§5`：业务组独立任务包拆解与分工建议
- **跨业务接口规范（SSOT 唯一契约）**：[`docs/cross-service-interface-spec.md`](./docs/cross-service-interface-spec.md)
  - 全量 Kitex RPC 调用矩阵、冻结版 Thrift IDL、Kafka 异步事件协议、架构组注入业务组的 Go 内部接口、统一错误码与 HTTP API 契约。

## 参考底座

- 微服务高并发骨架与单体网关：[pay-system](https://github.com/yym108/pay-system)
- AI 决策与工具循环底座：[medAgent](https://github.com/neu-software-practice/medAgent)
