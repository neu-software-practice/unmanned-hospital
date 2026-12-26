# 后端开发与接口书写规范

> 适用范围：本仓库全部后端模块，包括普通住院核心、现有文书 AI 和后续病历助手智能体实现。
> 本规范与 [仓库工程硬规则](../../AGENTS.md)、[接口契约总表](../cross-service-interface-spec.md) 同时生效；若有冲突，以更严格的一方为准。

## 1. 仓库交付边界

1. 本仓库是**纯后端仓库**，交付物是微服务、网关、数据库迁移、内部 RPC、异步事件、测试和 API 契约。
2. 正式患者端、医生端和管理端前端在**独立前端仓库**开发，通过 HTTP API 调用本仓库，不得依赖本仓库内部 RPC、数据库或进程内实现。
3. 根目录 `frontend/` 仅用于后端联调、接口冒烟和展示交互参考，不是正式前端交付物。后端成员原则上不修改 `frontend/`；需要修改时必须单独说明理由。
4. [frontend-user-flow.md](../frontend-user-flow.md) 和 [modules/client.md](../modules/client.md) 只描述推荐交互流程，是参考客户端行为，不构成后端仓库的前端开发任务。
5. API 契约先于实现：先修改契约，再实现服务端，最后补测试。禁止先写一套接口再反向补文档。

## 2. 文档与契约的唯一落点

| 内容 | 唯一位置 | 规则 |
|---|---|---|
| 对外 HTTP API 机器契约 | [docs/api/openapi.yaml](../api/openapi.yaml) | OpenAPI 3.1，正式前端和第三方联调的唯一 SSOT |
| 对外 API 通用接入指南与索引 | [docs/api/README.md](../api/README.md) | 登录、通用响应、错误码、测试账号和模块指南索引；不得另写一套冲突字段 |
| 独立模块的前端接入指南 | `docs/api/<module>-api.md` | 模块较多或独立交付时，分别说明能力范围、调用顺序、鉴权和限制；字段、枚举和 Schema 仍只引用 OpenAPI，不复制第二套定义 |
| 服务间同步 RPC、Kafka 事件、环境变量 | [docs/cross-service-interface-spec.md](../cross-service-interface-spec.md) | 内部契约 SSOT |
| 全局服务边界和架构 | [docs/architecture.md](../architecture.md) | 只描述真实存在的服务；规划内容必须标明“规划中” |
| 模块职责与开发手册 | `docs/modules/<module>.md` | 当前 `medicalrecordassistant` 的职责、接口和交付说明见 [普通住院交付手册](../inpatient-system-delivery.md)；智能体目标需求单独维护，不得混用实现与需求状态 |
| 代码与接口写作规范 | 本文件 | 后端成员共同遵守 |
| 测试和运行命令 | [README.md](../../README.md) | 命令必须可复制执行 |

不得把正式 API 文档放进模块职责目录（`docs/modules/`）、前端仓库或代码注释中，也不得在多个文件维护相互独立的字段表。

## 3. 微服务边界

系统对外只有一个统一业务入口 `gateway`。任何内部服务不得直接向正式前端开放。

| 服务 | 通信方式 | 数据归属 | 职责边界 |
|---|---|---|---|
| `gateway` | Hertz HTTP `/v1/*`、管理口 `/admin/*` | 仅共享媒体卷，不持有业务主数据 | JWT 鉴权、限流、请求体限制、聚合转发、身份注入；不得承载核心业务状态机 |
| `consult` | Kitex RPC | Redis 会话与队列；不持有 MySQL 主数据 | 在线 AI/真人问诊编排、FSM、工具调用与安全护栏 |
| `pharmacy` | Kitex RPC | `hospital_pharmacy`、Redis 药品镜像 | 库存、发药单、取药码、缓存一致性；读链路不访问 MySQL |
| `billing` | Kitex RPC | `hospital_billing` | 钱包、统一订单、支付、退款和总账资金状态机；不保存领域价格或费用明细 |
| `record` | Kitex RPC + Kafka 消费 | `hospital_record` | 认证、医生、健康档案、在线问诊归档与病历主数据 |
| `ai-triage` | 容器内 HTTP，仅由 gateway 调用 | `hospital_triage` | 门诊导诊、预约、门诊记录、排班、随访和微信绑定 |
| `medicalrecordassistant` | Kitex RPC，仅由 gateway 调用 | 独立 `hospital_medicalrecordassistant` | 当前过渡承载普通住院 P0 和既有文书 AI，包括病案、床位、医护组织、CPOE、护理、临床流程、文书、归档、权限、审计和工作量 |
| `medicalrecordagent` | Kitex RPC + HTTP，独立部署 | `hospital_medicalrecordagent` | 只保存任务、委托、持续授权、审核、审计和恢复状态，不直接持有住院权威业务数据；只通过签名能力入口调用住院核心，不承担分诊和门诊处方 |
| `pay-mock` | HTTP | 无业务数据库 | 仅用于支付联调模拟，不是正式支付系统 |

### 3.1 强制边界

- 每个服务只连接自己的数据库。禁止跨库 SQL、跨服务共用表或偷偷读取其他服务数据文件。
- 服务之间跨业务数据访问必须走已登记的 Kitex RPC、内部 HTTP 或 Kafka 事件。
- 禁止 `service/A` 直接 import `service/B` 的业务包；复用能力放 `pkg/`，跨服务调用走 `kitex_gen/`。
- 网关只做认证、校验、限流、协议转换和编排转发。复杂状态机、补偿和数据库事务必须留在所属服务。
- 正式身份只来自网关验签后的 `sub`。请求体中的 `patient_id`、`doctor_id` 等身份字段不得由客户端决定。

## 4. 普通住院核心与病历助手智能体边界

### 4.1 当前代码与目标边界

1. `medicalrecordassistant` 是当前已经存在的技术标识；截至 2026-12-25，该服务过渡承载普通住院核心 P0 和既有文书 AI，不能据此把两者定义成同一个产品领域。
2. 普通住院系统必须能够在关闭模型、智能体和自然语言能力时独立完成全部人工流程。其需求基线是[普通住院系统需求](../inpatient-system-requirements.md)。
3. 病历助手智能体是独立目标执行层，只负责普通住院系统和患者病历相关职能，不承担分诊、导诊和门诊处方。它没有固有岗位和权限，能力由三端使用者当次委托或管理员建立的持续授权决定；需求见[病历助手智能体需求](../medical-record-assistant-agent-requirements.md)。
4. 当前提交已经实现首期通用智能体运行时、权限代理、有限委托、持续授权、独立审核、停止接管和租约恢复。`medicalrecordagent` 使用独立数据库，只能通过签名能力入口访问 `medicalrecordassistant` 的权威事实；高风险动作仍必须按能力目录逐项开放，不能在文档中把“运行时已实现”解释成所有能力均已开放。

### 4.2 普通住院核心

1. 普通住院核心拥有患者级住院病案、住院周期、床位、医护组织、CPOE、护理、临床流程、文书、质控、归档和工作量等权威事实。
2. 患者账号、医生账号和基础健康档案主数据属于 `record`；药品及检查的价格与明细属于对应业务域，住院价格、费用明细、调整和结算快照属于 `medicalrecordassistant`；`billing` 仅作为钱包、统一订单、支付和原路退款的轻量总账；药品目录、库存和配发以 `pharmacy` 为权威。
3. `record` 是住院病案的可选导入来源，不是住院运行时依赖。导入必须形成候选快照和差异，不得静默覆盖住院端修改，不得把导入失败解释为“无病史”或“无过敏史”。
4. 一个患者可以绑定一个持续维护的患者级病案，每次实际住院必须使用新的唯一住院号。文书、护理任务、质控和归档只能关联准确的住院周期。
5. 跨服务调用必须使用正式接口，不得直连其他服务数据库或 import 其他服务业务包。网络调用必须在数据库事务外进行。
6. 当前真实护理任务使用业务状态、实际执行人和结果记录；`care-sources` 下的 `DISPATCHED/COMPLETED` 二态对象只作为历史模拟接口保留，不得表述为真实护理执行或设备接入。
7. 既有 AI 生成、确定性规则、AI 质控、医生签署和归档使用独立任务与权限。模型不能代签、推翻确定性硬规则、关闭医生裁决项或越过阻断缺陷。
8. LLM 调用属于网络调用，不得放在数据库事务中。外部模型默认关闭，部署明确允许后才能处理患者数据；模型不可用时不得默认通过。
9. 正式国家病案格式、电子签名和术语授权版本确认前，只使用带明确标识的 `DEMO_CASE_V1` 标准档，不得宣称生产合规。

### 4.3 后续智能体实现禁止的捷径

1. 禁止把当前用户的原始 JWT 交给模型；只能由权限代理根据任务标识签发短期、限定动作和方案哈希的执行凭证。
2. 禁止直接读取住院数据库、复用内部业务包、调用未登记接口或模拟界面点击来绕过普通住院核心。
3. 禁止建立具有永久全量权限的常驻智能体账号。持续授权必须有机构归属、责任人、范围、版本、短期凭证、暂停、停止和撤销路径。
4. 禁止由模型自行选择审核等级、审批自己或通过不同子实例编号伪造独立审核。高风险动作的审核要求由能力目录、参数和当前状态决定。
5. 禁止把智能体生成的“已审核”“已签署”“符合国家标准”或业务成功文本作为完成证据；必须以确定性规则、外部合规适配器和住院核心权威状态为准。

完整数据归属和当前实现见[普通住院交付手册](../inpatient-system-delivery.md)及[普通住院系统需求](../inpatient-system-requirements.md)。

## 5. 对外 HTTP API 规则

### 5.1 路径与语义

- 公共接口统一由 `gateway` 暴露，路径以 `/v1/` 开头。
- 资源使用小写复数名词和 kebab-case，例如 `/v1/medical-record-assistant/sessions`。
- 查询使用 `GET`，创建使用 `POST`，完整替换使用 `PUT`，局部修改使用 `PATCH`，删除使用 `DELETE`。
- 无法自然映射为 CRUD 的业务命令使用子路径动作，例如 `POST /sessions/{id}/confirm`，不得使用 `/doSomething` 这类含糊名称。
- 新模块禁止新增 `/v2/`，除非存在无法向后兼容的公开契约变更。

### 5.2 JSON、字段和响应

- JSON 字段统一 `snake_case`。
- ID 使用字符串；金额使用整数分并带 `_cents` 后缀；时间使用 Unix 毫秒整数并带 `_at_ms` 后缀；日期使用 `YYYY-MM-DD`。
- 失败不返回裸字符串或内部异常文本。
- 统一响应包体：

```json
{
  "code": 0,
  "msg": "ok",
  "request_id": "req_xxx",
  "data": {}
}
```

- 业务错误使用 `pkg/errno` 既有错误码；系统异常、超时和上游故障同样映射到稳定错误码。
- 列表接口必须使用 `limit` 与 `offset`，并设置最大 `limit`；不得返回无上限列表。
- 所有写接口都必须说明幂等键。客户端重试使用 `X-Request-ID` 或请求体中的 `request_id`，同一次重试必须复用原值。

### 5.3 OpenAPI 更新流程

每个新增或修改的对外接口必须在同一个 PR 中完成：

1. 更新 `docs/api/openapi.yaml`：路径、方法、鉴权、参数、请求体、响应、示例和错误码。
2. 更新 `docs/api/README.md`：只补充必要的人类读流程，不复制完整 Schema。
3. 更新对应 `docs/modules/*.md` 的职责和边界说明。
4. 实现 `gateway` 路由和下游服务。
5. 增加参数错误、未授权、幂等、正常路径和关键异常测试。
6. 确认正式前端可仅凭 OpenAPI 生成类型和调用客户端。

内部 RPC 名称、数据库列名、Kafka Topic 和内部 Token 不得泄露到公开 API。

## 6. 内部 RPC 与事件规则

### 6.1 Thrift/Kitex

- Go 服务间同步调用统一使用 Kitex TTHeader + Thrift IDL。
- 每个业务服务在 `idl/<service>.thrift` 定义契约，在 `kitex_gen/` 提交生成结果。
- 字段编号一旦发布不得复用、修改类型或改变语义；新增字段必须可选并保持旧客户端兼容。
- 业务失败通过 `BaseResp.code/msg` 返回，网络、序列化、超时等基础设施错误才通过 RPC `error` 返回。
- 修改 `idl/` 后必须同步 `docs/cross-service-interface-spec.md` 并执行 `make generate`。

### 6.2 Kafka

- 新增事件必须先登记 Topic、生产者、消费者、强类型 Payload、事件 ID 和幂等键。
- 消费端必须按事件 ID 幂等；不可恢复消息进入约定的 DLQ，不得阻塞分区。
- 数据库状态改变后需要可靠发布事件时，使用本地事务 Outbox，不得只在事务提交后 best-effort 发送。

### 6.3 超时、重试与故障

- 每个下游调用必须设置明确超时；读请求可按幂等性有限重试，写请求默认不自动重试。
- 调用方不得无限等待，不得把第三方模型或上游原始错误直接暴露给前端。
- 慢 LLM、慢支付与本地快接口必须隔离；新模块不得取消网关既有慢请求舱壁。

## 7. Go 代码组织与书写规范

### 7.1 目录职责

```text
cmd/<service>/                 仅负责配置、依赖组装、启动和优雅关闭
service/<service>/handler/     传输层：参数校验、错误映射、RPC/HTTP 适配
service/<service>/biz/         业务编排、状态机、权限和事务边界
service/<service>/dal/         本服务 MySQL 读写
service/<service>/cache/       本服务缓存与缓存一致性
service/<service>/store/       会话或外部状态适配器
internal/bootstrap/            服务启动、探针、统一 RPC 配置
internal/consultevents/        既有事件传输实现
pkg/                           无业务状态的公共基础库
```

- 业务服务不要直接依赖 `cmd/`。
- 接口定义在消费方，便于离线 Mock；不要让测试穿透真实网络或数据库。
- 函数第一参数需要取消或追踪时使用 `context.Context`。
- 错误使用 `%w` 保留因果链；不要吞错或只打印后继续执行写操作。
- 全局变量只允许不可变配置、指标注册等受控场景，禁止保存请求态业务数据。
- 导出标识符写英文注释且以标识符开头；内部注释解释“为什么”，不要复述代码。
- 日志使用 `pkg/logx`，指标使用 `pkg/obs`；禁止打印密钥、完整病历、手机号或图片 Base64。

### 7.2 数据库

- 每服务独立数据库和账号。
- 迁移文件放 `migrations/<service>/`，递增编号，成对提供 `up/down`；不得修改已合入的迁移。
- SQL 全部传 `ctx`；不得使用 `SELECT *` 返回不稳定的大对象。
- 事务只包含本地短 SQL。网络调用、Redis、Kafka、LLM 和 HTTP 必须在事务外。
- 先锁账户或资源行，再验证，再写入；多资源按固定顺序加锁以避免死锁。
- 写操作必须幂等；唯一键冲突要映射成明确结果，不能当成未知 500。

## 8. Java/Spring Boot 规范

修改 `service/ai-triage/` 时继续遵循现有 Spring Boot 体系：

- 使用 Java 17、Spring Boot 3.x、构造函数注入和 `record` DTO。
- Controller 只处理协议和参数；业务校验放 Service；SQL 使用 `JdbcClient`。
- `@Transactional` 只覆盖本地数据库逻辑，模型、微信和下游 HTTP 调用放在事务外。
- 对外字段遵循 `snake_case`，错误遵循统一 `Body(code,msg,request_id,data)`。
- 测试使用 JUnit 5；涉及数据库和并发的逻辑必须有集成式测试。
- 不允许为了病历助手模块把业务塞进现有 `ai-triage` Controller；病历助手使用自己的边界。

## 9. 测试与提交门禁

Go 改动至少覆盖：

- 参数校验和所有权校验；
- 正常、重复请求、并发竞争和下游失败；
- 短事务及无网络 I/O 门禁；
- `go test -race -count=1 ./...`；
- `golangci-lint`；
- 修改契约时运行 `make generate`，并让 `test/idl_test.go` 通过；
- 修改 Compose 或环境变量时同步 `deploy/`、`test/compose_test.go` 和 `.env.example`。

新增公开接口时，PR 中必须能指出对应 OpenAPI operation；新增 RPC 时必须能指出 IDL 方法及 `kitex_gen/` 生成结果。

## 10. 分支、提交与评审

- 源码、SQL、IDL 和 Markdown 统一使用 UTF-8 无 BOM、LF 换行；不要用编辑器批量改成 CRLF，根目录 `.gitattributes` 负责统一。
- 从最新 `main` 创建短期分支；病历助手分支为 `feature/medical-record-assistant-module`。
- 提交格式：

```text
<type>(<scope>): <中文主题>
```

常用类型：`feat`、`fix`、`docs`、`test`、`refactor`、`chore`、`ci`、`perf`。  
病历助手 scope 统一为 `medical-record-assistant`，示例：`feat(medical-record-assistant): 增加病历摘要请求契约`。

- 一个提交只解决一件事；接口契约与实现可以拆成连续提交，但必须处于同一个 PR。
- 完成前主动同步 `origin/main`；自己的未共享分支可使用 rebase，已共享分支使用 merge。
- 只通过 PR 合入 `main`；合并前 CI、契约、测试和文档必须通过。

