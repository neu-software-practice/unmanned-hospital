# 业务模块 6：病例助手（`caseassistant`）

> 状态：边界已确认，功能接口待需求设计后写入 OpenAPI。  
> 负责人开发分支：`feature/case-assistant-module`。  
> 必读：[后端开发与接口书写规范](../standards/backend-development.md)、[跨业务接口规范](../cross-service-interface-spec.md)、[OpenAPI](../api/openapi.yaml)。

## 1. 模块定位

“病例助手”是一个纯后端业务模块，面向医生或后续正式前端提供病例辅助能力。它可以把数据所属服务提供的原始病例组织成辅助会话、摘要或派生结果，但不复制、替代或覆盖原始病例。

本模块的固定标识如下：

| 项目 | 固定值 |
|---|---|
| 对外中文名 | 病例助手 |
| 技术标识 | `caseassistant` |
| Go 服务目录 | `service/caseassistant/` |
| Go 启动入口 | `cmd/caseassistant/` |
| Thrift IDL | `idl/caseassistant.thrift` |
| 生成代码 | `kitex_gen/caseassistant/` |
| 数据库（若需要） | `hospital_caseassistant` |
| 迁移目录 | `migrations/caseassistant/` |
| 对外 HTTP 前缀 | `/v1/case-assistant` |
| 内部 RPC 业务端口 | `:8885` |
| 运维探针/Metrics 端口 | `:6065` |
| Kafka Topic | 需求确定并登记后才允许申请，不预占通用 Topic |

端口和目录为模块预分配值；当前 `main` 尚未部署该服务，架构图中必须继续标为“规划中”，直到代码真正合入。

## 2. 数据与权限边界

### 2.1 本模块可以拥有

- 病例助手会话元数据和消息；
- 摘要、引用列表、生成任务和审计记录；
- 明确的版本、过期时间和生成状态；
- 用户显式保存的派生草稿。

### 2.2 本模块不拥有

- 患者账号、医生账号和健康档案；
- 过敏史、慢病史、检查报告主数据；
- 在线问诊原始对话、诊断、处方、订单和取药码；
- 门诊预约、门诊病历和排班主数据；
- 图片原文件。

病例助手不得直接连接 `hospital_record`、`hospital_triage`、`hospital_billing` 或 `hospital_pharmacy`。

## 3. 上游数据来源

病例助手通过正式接口读取数据：

- 在线问诊、患者档案和已有归档详情：调用 `record` 已登记的 Kitex RPC。
- 门诊导诊、预约或门诊病历：如果病例助手确实需要这些数据，由 `ai-triage` 先新增并登记内部读取契约，再由病例助手调用；不得直接查 `hospital_triage`。
- 图片：只处理网关媒体契约中的 `media_id` 或正式媒体读取接口，不扫描共享卷目录。
- LLM：外部网络能力，不视为数据库；模型输入输出必须可审计并可降级。

如果现有 RPC 无法支撑需求，先完成以下变更，再开始业务实现：

1. 更新 `docs/cross-service-interface-spec.md` 的数据来源与调用矩阵；
2. 更新所属服务的 IDL/内部 HTTP 文档；
3. 增加超时、重试、幂等和降级规则；
4. 生成并提交 `kitex_gen/`；
5. 为病例助手增加离线 Stub/Mock。

## 4. 正式对外 API

- 所有正式接口由 `gateway` 暴露在 `/v1/case-assistant/*`。
- 字段、鉴权、响应和示例只写入 `docs/api/openapi.yaml`；本文件不复制会漂移的完整 Schema。
- `docs/api/README.md` 只增加面向联调方的简短流程说明。
- 公开接口不得暴露 `record`、`ai-triage`、LLM Provider 或数据库的内部结构。
- 医生与患者身份由 JWT 角色和网关 `sub` 决定，请求体不接收可信的调用者身份。
- 所有会话写入和生成请求必须支持 `X-Request-ID` 幂等重试。

第一批接口确定后再补 OpenAPI，禁止现在创建空路径、占位字段或未实现 operation。

## 5. 推荐代码布局

```text
cmd/
  caseassistant/
    main.go

service/
  caseassistant/
    handler/        Kitex RPC 适配与参数校验
    biz/            会话推进、权限、生成编排和事务边界
    dal/            本模块 MySQL
    store/          会话快照、引用和任务存储
    engine/         Prompt、模型适配、输出校验（需要时创建）

idl/
  caseassistant.thrift

kitex_gen/
  caseassistant/

migrations/
  caseassistant/
    000001_*.up.sql
    000001_*.down.sql
```

- 只在本模块目录写业务实现。
- 网关只增加路径注册和轻量转发，不在 gateway 编写病例逻辑。
- 不 import `service/record`、`service/consult` 或 `service/ai-triage` 的业务代码。
- 如需复用 OpenAI 兼容客户端，应把公共部分审慎提取到 `pkg/`；未评审前不得直接依赖 `service/consult/openaicompat`。

## 6. 一致性与模型安全

- 先短事务锁定本地任务或会话状态，再在事务外调用上游或模型，最后用短事务提交结果。
- 模型输出必须经过结构校验、长度限制和引用核验；无法确认来源的内容不得伪装成原始病历事实。
- 模型超时、限流或不可用时返回既有稳定错误码；不得阻塞其他快接口。
- 摘要必须记录来源病例 ID、生成时间、模型/规则版本和是否过期。
- 日志不得包含完整病历文本、图片 Base64、Token 或模型密钥。

## 7. 开发顺序

1. 明确病例助手需求、调用者和数据流，先完成模块 ADR。
2. 在 OpenAPI 和内部契约中登记第一批接口。
3. 创建 `caseassistant` 服务骨架、探针、Metrics、配置和环境变量。
4. 实现离线 Mock 测试和最短闭环。
5. 接入网关、Compose、迁移、CI 和集成冒烟。
6. 更新 `docs/architecture.md`，把“规划中”改为“已实现”。

## 8. 完成定义

病例助手功能只有在以下项目全部满足时才算完成：

- 对外接口存在于 `docs/api/openapi.yaml`；
- 内部依赖已登记在 `docs/cross-service-interface-spec.md`；
- 没有跨库访问和跨服务业务 import；
- 所有写接口具备幂等测试；
- 数据库事务内没有网络调用；
- `go test -race`、lint、IDL 生成校验和 Compose 冒烟通过；
- 正式前端只通过网关 HTTP API 即可完成调用；
- `docs/api/README.md` 和本模块手册与实现一致。

