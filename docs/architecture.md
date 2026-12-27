# 无人医院 AI 诊疗与智能协同系统 — 全局架构与分工总纲

> **文档状态**：当前架构说明 v3.9（2026-12-26，门诊双擎 + 普通住院 P0 功能基线 + 病历助手首期执行层）
>
> **当前验证状态**：普通住院 P0、既有文书 AI 和病历助手首期执行层已通过全量测试、竞态、lint、构建和 YAML/Compose 检查；智能体迁移通过一次性 MySQL 8.4 up/down/up 验证。统一文书扩展、创作辅助和临床质量自动统计列为增强项。总体事实见[普通住院系统需求](./inpatient-system-requirements.md)。
> **技术生态**：Go 1.27 + CloudWeGo（Hertz / Kitex + Thrift）+ MySQL 8.4（`sqlx` + `golang-migrate`）+ Redis 8（`go-redis/v9`）+ Kafka 4.3（KRaft / `franz-go`）+ OpenTelemetry / Jaeger + Prometheus
> **双底座参考**：高并发微服务与单体网关参考 [pay-system](https://github.com/yym108/pay-system)；AI 决策与工具循环参考 [medAgent](https://github.com/neu-software-practice/medAgent)

---

## 0. 3 分钟看懂全局与一人一册导航

### 0.1 一句话说清我们在做什么
构建一个**兼具“AI 极速无人诊疗”与“AI 智能分诊 + 真人医生多会话并发坐诊”的双擎医疗高并发微服务系统**：
1. **双端独立登录与首次建档预读**：患者端（`/patient`）与医生工作台（`/doctor`）拥有各自独立的登录鉴权系统；新客首次进入仅提示 1 次完善过敏/慢病（手动点保存才上传）；开诊必自动拉取过敏史、慢病与**全部过往就诊记录（自动注入 AI 上下文或供医生穿透浏览）**；
2. **先说症状 → AI 按“主攻领域 × 实时空闲度”分诊或极速自诊**：患者先说明哪里不舒服（支持上传患处图/化验单图），可直接选 **AI 极速无人诊**，或由 AI 结合在线医生的**主攻领域与当前在诊并发人数（空闲状况）**智能推荐对口空闲真人医生（单医生支持 1 对 N 同时与多名病人交替聊天；真人接手后锁定模式不转 AI，患者可随时另开新会话）；
3. **同一推进内核 `ApplyDecision` 驱动处置与预存账目**：真人医生点击工作台 4 大功能按钮直替 AI 决策引擎，100% 共用同一套药房纯 Redis 查药、过敏原/库存硬校验、**预存钱包无感自动扣款直出取药码（或余额抵扣补差价/直接全额付）**、模拟发药机取药以及双重手动退钱闭环；
4. **图文病历自动沉淀闭环**：全过程图文对话与最终诊断通过 Kafka 异步归档回病历库，下次开诊自动带入。
5. **普通住院与智能体分层**：普通住院 P0 已形成独立的人工全流程代码基线；病历助手智能体是使用住院与患者病历能力的独立执行层，当前已实现任务、有限委托、持续授权、权限代理、独立审核、停止接管和租约恢复，高风险能力仍按能力目录逐项开放。目标边界见[病历助手智能体需求](./medical-record-assistant-agent-requirements.md)。

### 0.2 门诊双擎核心链路速览

下图突出既有门诊和缴费取药主链路；截至 2026-12-25，实际部署逻辑还包含 `ai-triage`、检查调度与导航，以及承载普通住院 P0 和既有文书 AI 的 `medicalrecordassistant`。完整当前拓扑见第 2.1 节，状态事实见[普通住院系统需求](./inpatient-system-requirements.md)。

```text
         [ /patient 患者端 (独立登录) ]         [ /doctor 医生多会话工作台 (独立登录) ]
                       │                                       │
                       └───────────────────┬───────────────────┘
                                           ▼
                           ┌───────────────────────────────┐
                           │   1. gateway (统一大门/网关)   │  ← 双角色无状态JWT / 限流 / 快慢舱壁
                           └───────┬───────┬───────┬───────┘
                   ┌───────────────┘       │       │       └───────────────┐
                   ▼                       ▼       ▼                       ▼
         ┌───────────────────┐ ┌──────────────────┐ ┌──────────────────┐ ┌───────────────────┐
         │  2. consult       │ │  3. pharmacy     │ │  4. billing      │ │  5. record        │
         │  诊疗与分诊大脑   │ │  无人药房与取药   │ │  预存钱包与结算   │ │  认证/医生/病历库  │
         │  · AI分诊(领域+闲)│ │  · 读:纯Redis缓存 │ │  · 预存自动扣款   │ │  · 医患双独立认证  │
         │  · AI引擎 / 真人4键│ │  · 写:扣库/退库   │ │  · 补差价/直付   │ │  · 医生主攻领域库  │
         │    共用校验内核   │ │    发码/取药核销  │ │  · 退余额/退订单 │ │  · 预读与异步归档  │
         └───────────────────┘ └──────────────────┘ └──────────────────┘ └───────────────────┘
```

### 0.3 组员与 Coding Agent 认领索引表（每人只读 2 份文档即可闭门开工）

| 角色 / 认领模块 | 你的专属独立开发手册 | 必读公共接口契约（SSOT） | 你的严格代码目录边界 |
|---|---|---|---|
| **架构组（队长）** | [`infra/gateway-and-resilience.md`](./infra/gateway-and-resilience.md)<br>[`infra/pharmacy-redis-cache.md`](./infra/pharmacy-redis-cache.md)<br>[`infra/loadtest-and-chaos.md`](./infra/loadtest-and-chaos.md) | [`cross-service-interface-spec.md`](./cross-service-interface-spec.md) 全文 | `cmd/{gateway,pharmacy}/`、`service/gateway/`、`service/pharmacy/{cache,biz/reader.go,handler}/`、`service/consult/store/`、`migrations/pharmacy/000001_*`、`pkg/`、`idl/`、`deploy/`、`test/` |
| **业务模块 1：AI 诊疗大脑** | **[`modules/consult.md`](./modules/consult.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.4`、`§4.3~§7`） | `service/consult/{openaicompat,engine,fsm,biz,handler}/`、`cmd/consult/` |
| **业务模块 2：无人药房写侧** | **[`modules/pharmacy.md`](./modules/pharmacy.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.2`、`§5~§7`） | `service/pharmacy/{dal/write.go,biz/writer.go}`、`migrations/pharmacy/000002_*`、`cmd/seed-drugs/` |
| **业务模块 3：预存账目与缴费** | **[`modules/billing.md`](./modules/billing.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.3`、`§4.3~§7`、`§8.2~§8.3`） | `service/billing/`、`cmd/billing/`、`cmd/pay-mock/`、`cmd/seed-billing/`、`migrations/billing/` |
| **业务模块 4：电子病历归档** | **[`modules/record.md`](./modules/record.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.4~§3.5`、`§4~§7`） | `service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/` |
| **参考客户端交互（非正式前端交付物）** | **[`modules/client.md`](./modules/client.md)**<br>[`frontend-user-flow.md`](./frontend-user-flow.md) | `cross-service-interface-spec.md`（`§5.2`、`§6~§8`） | 正式前端位于独立仓库；本仓库仅保留参考/冒烟页面 |
| **普通住院核心与既有文书 AI（当前为 `medicalrecordassistant`）** | **[住院交付手册](./inpatient-system-delivery.md)**<br>[住院需求](./inpatient-system-requirements.md)<br>[智能体目标需求](./medical-record-assistant-agent-requirements.md) | `cross-service-interface-spec.md`、`api/openapi.yaml` | `cmd/medicalrecordassistant/`、`service/medicalrecordassistant/`、`idl/medicalrecordassistant.thrift`、`kitex_gen/medicalrecordassistant/`、`migrations/medicalrecordassistant/` |

---

## 1. 五条架构红线

1. **普通业务闭环决定架构**：人工操作必须能够独立完成门诊、住院和异常恢复；智能能力只能作为受控调用方，不得成为普通业务流程的前置依赖。
2. **FSM 锁死大模型工具调用**：高看大模型医学推理能力，工程侧聚焦**确定性预读病历 + 按状态裁剪可用 Tools + 处方库存/过敏史强校验**。
3. **高频读缓存绝不回源 DB（Fail-Fast）**：药房规格/余量读链路与会话状态依托 Redis 维护；**Redis 宕机、超时或重启未预热完成时直接快速失败返回 `50301`，绝不退回查 MySQL**（读库 QPS 恒为 `0`）。
4. **轻量实时缴费，拒绝重型记账**：仅做“幂等建单 → 实时三方扣款 → 药房原子扣库存出取药码 / 缺货自动原路退款”，不引入复式记账、分账与 T+1 对账。
5. **一包一库 + 接口注入零耦合**：严禁跨服务直连他人 MySQL 库；高并发底层中间件全部由架构组封装为纯 Go 接口注入，业务组单测 100% 离线 Mock。
6. **严格短事务，严禁事务内网络调用**：任何数据库事务（`*sql.Tx` / `*sqlx.Tx`）内**禁止**发起 RPC、HTTP、Redis 或 Kafka 网络调用；跨服务多步状态流转一律采用“短事务抢租约/中间态 → 事务外幂等调用下游 → 短事务围栏提交”或“事务内写 Outbox + 提交后异步同步”，由 `test/short_tx_test.go` 在测试期硬门禁强制校验。

---

## 2. 微服务拓扑、端口与目录结构

### 2.1 全链路架构拓扑图

```mermaid
flowchart LR
    Patient["/patient 患者端"] -->|"HTTP :8080 (Patient JWT)"| GW["gateway (:8080/:8090/:6060) 双角色JWT · 限流 · 快慢舱壁"]
    Doctor["/doctor 医生多会话工作台"] -->|"HTTP :8080 (Doctor JWT)"| GW
    Staff["医生/工作人员/管理员端"] -->|"HTTP :8080 / :8090"| GW

    GW -->|"Kitex RPC (慢池 15s)"| CON["consult (:8881/:6061) AI无人诊疗 · FSM强约束"]
    GW -->|"Kitex RPC (管理 2s/30s)"| PHA["pharmacy (:8882/:6062) 无人药房 · 读纯Redis / 写DB扣库存"]
    GW -->|"Kitex RPC"| BIL["billing (:8883/:6063) 钱包 · 门诊/住院支付 · 结算退款"]
    GW -->|"Kitex RPC (快池 500ms)"| REC["record (:8884/:6064) 电子病历 · 跨小时快照 · 异步归档"]
    GW -->|"Kitex RPC + HTTP"| CASE["medicalrecordassistant (:8885/:6065) 当前住院核心 + 既有文书 AI"]
    GW -->|"HTTP"| TRIAGE["ai-triage / 检查调度与导航"]

    CON -->|"1. 预读病历 / 恢复挂起快照"| REC
    CON -->|"2. 查药品规格与库存 (纯Redis)"| PHA
    CON -->|"3. 开处方建待缴账单"| BIL
    CON <-->|"HTTPS Function Calling"| LLM["外部大模型 API"]
    CON -->|"无状态会话快照 / 并发防重锁"| REDIS[("Redis 8 (volatile-lru) 药品镜像 + Ready哨兵 + 会话")]
    CON -->|"诊疗与处方归档事件"| KAFKA[("Kafka 4.3 (consult.events)")] --> REC

    BIL -->|"实时扣款 / 缺货退款 (:9080)"| PAYCH["pay-mock 独立模拟渠道"]
    BIL -->|"扣款成功: 幂等扣库存出取药码"| PHA
    BIL -->|"缴费出码完结事件"| KAFKA

    PHA -->|"读纯Redis / 写后与Outbox调Lua同步"| REDIS
    PHA -->|"写路径扣库存 + Outbox + 限流预热"| DB_PHA[("MySQL: hospital_pharmacy")]
    BIL --> DB_BIL[("MySQL: hospital_billing")]
    REC --> DB_REC[("MySQL: hospital_record")]
    CASE --> REC
    CASE --> PHA
    CASE --> BIL
    CASE --> DB_CASE[("MySQL: hospital_medicalrecordassistant")]
    TRIAGE --> DB_TRIAGE[("MySQL: hospital_triage")]
```

### 2.2 服务端口规划

| 服务 / 进程 | 业务端口 | 运维探针/Metrics 端口 | 说明 |
|---|---:|---:|---|
| `gateway` | `:8080`（患者口）/ `:8090`（管理口） | `:6060` | 统一 HTTP JSON 入口、双层限流、快慢连接池隔离 |
| `consult` | `:8881`（Kitex TTHeader） | `:6061` | AI 无人诊疗大脑，无本地 DB |
| `pharmacy` | `:8882`（Kitex TTHeader） | `:6062` | 读侧纯 Redis 熔断防击穿；写侧 MySQL 扣库存 + Outbox Lua 同步 |
| `billing` | `:8883`（Kitex TTHeader） | `:6063` | 钱包、统一订单、支付与原路退款；仅作为药品/检查/住院结算的总账收银台 |
| `record` | `:8884`（Kitex TTHeader） | `:6064` | 电子病历预读、跨小时快照恢复、消费 `consult.events` 归档 |
| `medicalrecordassistant` | `:8885`（Kitex TTHeader） | `:6065` | 过渡承载普通住院 P0 和既有文书 AI：病案、床位、CPOE、护理、临床流程、住院计价与本地结算、文书、归档、权限和工作量 |
| `ai-triage` | `:8890`（容器内 HTTP） | 同端口 `/livez`、`/readyz`、`/metrics` | 门诊导诊、号源、预约、报到、门诊接诊与签署，由统一网关接入 |
| `medicalrecordagent` | `:8886`（Kitex TTHeader） | `:6066` | 独立智能执行层；首期实现任务、持续授权、权限代理、独立审核、停止接管、租约恢复和死信；不接管分诊或门诊处方 |
| `pay-mock` | `:9080`（HTTP） | — | 独立模拟三方支付渠道（支持压测故障模式动态切换） |

### 2.3 Monorepo 目录树

```text
unmanned-hospital/
├── cmd/
│   ├── gateway/            # [架构组] 单体网关入口
│   ├── consult/            # [模块1] AI 无人诊疗服务入口
│   ├── pharmacy/           # [架构组] 无人药房服务组装入口
│   ├── billing/            # [模块3] 轻量实时缴费服务入口
│   ├── record/             # [模块4] 电子病历与归档服务入口
│   ├── medicalrecordassistant/      # [模块6] 独立住院病案服务入口
│   ├── medicalrecordagent/          # 病历助手首期独立执行层入口
│   ├── pay-mock/           # [模块3] 独立模拟三方支付渠道 (:9080)
│   ├── seed-drugs/         # [模块2] 幂等初始化 hospital_pharmacy 标准药品库
│   ├── seed-billing/       # [模块3] 幂等初始化 hospital_billing 测试患者预存钱包 (P10001 ¥500 / P10002 ¥10)
│   ├── seed-records/       # [模块4] 幂等初始化 hospital_record 测试患者档案 (P10001/P10002)
│   └── consultcli/         # [模块5] 命令行/前端看病演示终端
├── idl/                    # [架构组冻结] base / consult / pharmacy / billing / record / medicalrecordassistant / medicalrecordagent.thrift
├── kitex_gen/              # [自动生成] Kitex RPC 代码
├── migrations/
│   ├── pharmacy/           # [架构组 000001_outbox；模块2 000002_pharmacy]
│   ├── billing/            # [模块3] hospital_billing 迁移 SQL
│   ├── record/             # [模块4] hospital_record 迁移 SQL
│   ├── medicalrecordassistant/      # [模块6] 独立住院病案库 hospital_medicalrecordassistant
│   └── medicalrecordagent/          # 智能体任务、授权、审核和审计库 hospital_medicalrecordagent
├── pkg/                    # [架构组] 公共基础库 (config / contract / dbx / drugcatalog / errno / fault / idgen / logx / obs)
├── service/
│   ├── gateway/            # [架构组] 单体网关实现
│   ├── consult/            # [架构组负责 store/；模块1负责 openaicompat,engine,fsm,biz,handler]
│   ├── pharmacy/           # [架构组负责 cache,biz/reader.go,handler；模块2负责 dal/write.go,biz/writer.go]
│   ├── billing/            # [模块3] 缴费单状态机与渠道客户端
│   ├── record/             # [模块4] 病历预读与 Kafka 事件幂等归档
│   ├── medicalrecordassistant/      # 当前承载普通住院 P0 与既有文书 AI
│   └── medicalrecordagent/          # 任务、委托、持续授权、凭证、审核与 worker
├── deploy/                 # [架构组] Docker Compose / Prometheus / Jaeger / Redis(volatile-lru) / Kafka
├── test/                   # [架构组] load/ (k6 压测) 与 chaos/ (C-01~C-05 混沌脚本)
└── docs/                   # 按架构层级拆分的模块化工程文档（见第 3 节）
```

### 2.4 普通住院核心、既有文书 AI 与智能体的当前边界

截至 2026-12-26，首期智能体执行层已经拆分为独立服务 `medicalrecordagent`：

- `medicalrecordassistant` 服务承载普通住院 P0；实现覆盖预入院、床位、住院周期、医护组织、CPOE、护理、临床流程、文书、出院、归档、终末/纠错、权限、审计和工作量；
- `medicalrecordassistant` 住院核心权威持有住院价格、费用、调整和结算快照；`billing` 权威持有钱包、`INPATIENT` 总账订单、支付和原路退款；`pharmacy` 是药品目录、库存和配发的权威系统；`record` 是账号和基础健康资料主档；
- 仓库中的检验、手术麻醉、血库、院感、营养和供应链外部接入只有显式 `DEMO_ADAPTER` 契约，不代表真实院内系统接入；
- 当前文书生成和 `AI_QC` 是住院核心内的受限工具，默认关闭，不能签署、提交或归档；
- `medicalrecordagent` 拥有独立数据库和运行身份，通过住院核心的签名能力入口工作；首期只开放患者本人已发布资料读取、医生当前授权临床读取、管理员单病区普通护理任务创建与分派。L3、床位写操作、医嘱、给药、签署、归档和权限修改仍未开放。
- 上一提交 `f229167` 的生成契约不完整；当前 `81505a7` 已补齐并通过代码门禁。普通住院系统按功能可用口径已经完成，后续增强项与生产边界以[普通住院系统需求](./inpatient-system-requirements.md)为准。

普通住院状态见[普通住院系统需求](./inpatient-system-requirements.md)，现有实现与接入见[当前住院核心交付手册](./inpatient-system-delivery.md)，智能体目标边界见[病历助手智能体需求](./medical-record-assistant-agent-requirements.md)。

---

## 3. 按架构拆分的文档地图

- **唯一跨服务契约、上手指南与双端全流程（全员准绳）**：
  - [普通住院系统需求](./inpatient-system-requirements.md)
  - [普通住院系统需求](./inpatient-system-requirements.md)
  - [病历助手智能体需求](./medical-record-assistant-agent-requirements.md)
  - [病历助手智能体需求](./medical-record-assistant-agent-requirements.md)
  - [病历助手智能体交付说明](./medical-record-assistant-agent-delivery.md)
  - [普通住院交付与验收说明](./inpatient-system-delivery.md)
  - [病历助手与住院核心运维、备份和数据保护](./modules/medical-record-assistant-operations.md)
  - [后端开发与接口书写规范](./standards/backend-development.md)
  - [组员上手指南（业务 CRUD 与 AI 看病调用）](./crud-onboarding.md)
  - [跨业务接口规范（SSOT 契约 · v3.7）](./cross-service-interface-spec.md)
  - [双端独立登录前端全功能流程与状态机映射规范](./frontend-user-flow.md)
  - [ADR-0001：病历助手拥有独立住院病案域](./adr/0001-medicalrecordassistant-inpatient-record-ownership.md)
- **架构底座分册（`docs/infra/` · 架构组核心域）**：
  - [单体网关、流量治理与公共底座规范](./infra/gateway-and-resilience.md)
  - [药房 Redis 缓存与高并发一致性堡垒设计](./infra/pharmacy-redis-cache.md)
  - [高并发压测与混沌演练验收规范](./infra/loadtest-and-chaos.md)
- **业务模块独立开发手册（`docs/modules/` · 业务组一人一册）**：
  - [业务模块 1：AI 无人诊疗大脑与 FSM 决策引擎（`consult`）](./modules/consult.md)
  - [业务模块 2：无人药房写侧、防超卖扣库存与取药码（`pharmacy`）](./modules/pharmacy.md)
  - [业务模块 3：轻量实时缴费与模拟支付渠道（`billing` + `pay-mock`）](./modules/billing.md)
  - [业务模块 4：电子病历预读、跨小时快照与归档中心（`record`）](./modules/record.md)
  - [参考客户端交互（正式前端位于独立仓库）](./modules/client.md)
  - [业务模块 6：当前住院核心与既有文书 AI（`medicalrecordassistant`）](./inpatient-system-delivery.md)

---

## 4. 团队人员分配与原始三阶段计划（历史）

### 4.1 灵活组队分配方案（除架构负责人外的业务人数）

| 业务组人数 | 推荐模块认领组合 | 特点与负载均衡度 |
|---|---|---|
| **2 人** | **同学 A**：模块 1（`consult`）<br>**同学 B**：模块 2（`pharmacy` 写侧）+ 模块 3（`billing`）+ 模块 4（`record`）<br>*(模块 5 联调时顺手收口)* | A 专攻 AI 状态机与工具约束，B 专攻全部 MySQL 事务服务，沟通成本最低 |
| **3 人（推荐）** | **同学 A**：模块 1（`consult`）<br>**同学 B**：模块 2（`pharmacy` 写侧）+ 模块 3（`billing`）<br>**同学 C**：模块 4（`record`）+ 模块 5（`consultcli`/前端） | 负载最均衡：B 完整闭环“算钱→扣款→扣库存出取药码”，C 独立闭环病历与终端演示 |
| **4 人** | **同学 A / B / C / D 分别认领模块 1 / 2 / 3 / 4**（模块 5 由 C 或 D 兼任） | 彻底一人一册、零目录交集，各自喂给 Coding Agent 最快 3 天合流 |

### 4.2 三阶段推进里程碑

1. **M0：底座与契约代码化冻结（Day 1 ~ Day 2）** — 架构负责人主导
   - 落地 `go.mod`、`idl/*.thrift`、`kitex_gen/`、`pkg/{errno,idgen,contract,drugcatalog}` 与 `deploy/docker-compose.yml`；拉起空壳服务，业务组拉分支即刻并行。
2. **M1：模块闭门研发与全链路合流（Day 3 ~ Day 5）** — 全员并行
   - 各业务模块按专属手册完成编码并通过 `-race` 离线 Mock 单测；架构组同步完成网关与药房 Redis 缓存一致性底座；Day 5 合流跑通端到端看病取药归档闭环。
3. **M2：高并发压测与混沌验收（Day 6 ~ Day 7）** — 架构负责人主导收口
   - 执行 [`C-01 ~ C-05`](./infra/loadtest-and-chaos.md) 压测与故障演练，输出量化指标报告与答辩演示材料。
