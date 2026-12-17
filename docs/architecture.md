# 无人医院 AI 诊疗系统 — 高并发微服务架构与分工总稿

> **文档状态**：总稿待审（v3.2，含顶部「3 分钟人工速览」+ 后文详细工程规范供 Agent 阅读）
> **跨业务接口契约（SSOT）**：详见 [cross-service-interface-spec.md](./cross-service-interface-spec.md)（全量 Thrift IDL、Kafka 事件、Go 注入接口与错误码传播规范）
> **技术生态**：Go 1.27 + CloudWeGo（Hertz / Kitex + Thrift）+ MySQL 8.4（`sqlx` + `golang-migrate`）+ Redis 8（`go-redis/v9`）+ Kafka 4.3（KRaft / `franz-go`）+ OpenTelemetry / Jaeger + Prometheus
> **双底座复用**：高并发微服务与单体网关复用 [pay-system](https://github.com/yym108/pay-system)；AI 决策与工具循环底座复用改造 [medAgent](https://github.com/neu-software-practice/medAgent)

---

## 0. 3 分钟快速看懂本项目（写给团队成员的人工速览）

> [!TIP]
> **阅读建议**：本节专门写给**人**看，花 3 分钟理清全局即可；后面的 **§1 ~ §6** 是给 **Coding Agent / 架构实现** 准备的详细工程规范（IDL、库表、状态机、缓存脚本），直接按文末索引喂给你的 Agent 照着写就行。

### 0.1 一句话说清我们在做什么
做一个**彻底无人工（无真人医生、无真人药师）的 AI 无人医院后端**：患者进来后，系统先自动读他的历史病历，再由 AI 和他沟通诊断——如果判断必须做线下检查，系统不做检查只给检查建议（患者把检查报告传回来 AI 能直接看懂继续诊）；如果信息足够，AI 直接开药、患者实时缴费当场结算，拿一个「自动化取药码」走人。

### 0.2 一张图看懂整个系统（只有 1 个大门 + 4 个房间）

```text
                       [ 患者端 / 命令行演示端 ]
                                  │
                                  ▼
                  ┌───────────────────────────────┐
                  │   1. gateway (统一大门/网关)   │  ← 队长全权负责（限流/鉴权/转发）
                  └───────┬───────┬───────┬───────┘
          ┌───────────────┘       │       │       └───────────────┐
          ▼                       ▼       ▼                       ▼
┌───────────────────┐ ┌──────────────────┐ ┌──────────────────┐ ┌───────────────────┐
│  2. consult       │ │  3. pharmacy     │ │  4. billing      │ │  5. record        │
│  AI 无人看病大脑   │ │  无人药房与取药   │ │  轻量实时缴费     │ │  病历与报告档案室  │
│  · 问诊 + 诊断     │ │  · 查药规格/库存  │ │  · 算钱建缴费单   │ │  · 开诊前预读病历  │
│  · FSM 管住 AI    │ │  · 扣库存发取药码 │ │  · 调三方当场结账 │ │  · 存历史病历/处方 │
│    不乱调工具      │ │  (模拟发药机)     │ │  (不搞复杂记账)   │ │  · 存上传检查报告  │
└───────────────────┘ └──────────────────┘ └──────────────────┘ └───────────────────┘
```

### 0.3 患者一次看病的 30 秒故事线
1. **开诊预读病历**：患者点“开始看病”，`consult` 先找 `record` 要出他的历史病历、过敏史和已有检查报告，塞给 AI。
2. **多轮沟通**：AI 像医生一样一轮轮问诊（后端用状态机盯着 AI，不让它乱跳步骤）。
3. **三条出口**：
   - **出口 A（要线下检查）**：AI 说“先去线下做个血常规”，会话挂起；等患者把报告结果传上来，AI 看完报告接着诊。
   - **出口 B（直接开药）**：AI 先找 `pharmacy` 查药的每盒规格和库存 → 写出明确盒数的电子处方 → 找 `billing` 生成缴费单 → 患者点击缴费，`billing` 实时调三方支付结账 → 结完账立刻通知 `pharmacy` 扣库存并吐出一个「取药码」给患者。
   - **出口 C（仅需医嘱）**：不用开药也不用检查，AI 直接给诊断和居家建议结束。
4. **自动留档**：看完病后，对话和处方后台异步存回 `record`，下次再来直接就能预读到。

### 0.4 分工怎么一刀切（大家各自不用操心什么）
- **架构组（队长）全权兜底**：网关、高并发限流、Redis 缓存与“Redis 崩了直接拒绝不打死数据库”的熔断防线、分布式锁、Kafka 消费壳子、Docker 一键环境和压测。
- **业务组只管写纯业务逻辑 + 单测**：**完全不用管高并发、Redis 熔断和网关**。你们只认 3 样东西：自己那块服务的 **Thrift 接口定义**、自己名下的 **MySQL 表**、以及队长通过构造函数注入给你们的现成接口（单测全 Mock）。

### 0.5 怎么把规范喂给你的 Coding Agent（直接照抄）

认领完任务后，让你的 Agent 直接读本文件对应章节，并限定它只修改你的归属目录：

| 你认领的业务包 | 让你的 Agent 必读本文件章节 | 你的工作目录边界 |
|---|---|---|
| **业务包 1：AI 无人诊疗 FSM** | `§2.3.2` + `§4.1` + `§4.2(consult.thrift)` + `§5.1` + `§5.2(包1)` | `service/consult/`、`cmd/consult/` |
| **业务包 2：无人药房与取药** | `§4.2(pharmacy.thrift)` + `§4.3(pharmacy表)` + `§5.1` + `§5.2(包2)` | `service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}`、`migrations/pharmacy/` |
| **业务包 3：轻量实时缴费** | `§4.2(billing.thrift)` + `§4.3(billing表)` + `§5.1` + `§5.2(包3)` | `service/billing/`、`cmd/billing/`、`cmd/pay-mock/`、`migrations/billing/` |
| **业务包 4：电子病历与归档** | `§4.2(record.thrift)` + `§4.3(record表)` + `§5.1` + `§5.2(包4)` | `service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed/` |
| **业务包 5：演示 CLI / 前端** | `§4.2(对外 HTTP API & 错误码)` + `§5.2(包5)` | `cmd/consultcli/`（或前端目录） |

---

## 1. 项目定位与架构红线

### 1.1 彻底无人化业务全流程
本系统实现**全程无人工介入**、除线下实体检查执行外的完整看病闭环（以大模型医学判断可信为前提）：
1. **预先读病历**：患者开诊时，后端自动拉取历史病历、过敏史、既往慢病及近期已上传检查报告，作为不可绕过的初始上下文注入 AI。
2. **多轮沟通诊断**：AI 通过多轮结构化问诊收集症状与鉴别诊断信息。
3. **检查结果可读、但不提供直接检查**：
   - 无人医院不执行任何实际检查；若 AI 认为信息不足必须线下检查，直接出具**检查建议单**并挂起会话（`S_WAIT_EXAM`）。
   - 患者可在开诊时携带、诊中随时上传或线下做完检查后回传报告文本/指标，AI 立即可读并继续诊断。
4. **充分判断后的无人处置闭环**：
   - **直接开药 + 实时缴费 + 自动化取药（`PRESCRIBE`）**：AI 查询药品目录与每盒规格 → 直接开具电子处方（精确到盒数）→ 生成轻量缴费单 → 患者实时调用三方支付渠道当场结算 → 结算成功后数据库原子扣减库存并生成**线下自动化取药码**（模拟对接线下自动化取药机）。
   - **仅医嘱完结（`ADVICE_ONLY`）**：无需用药或检查时，直接输出诊断结论与居家医嘱。
5. **病历自动沉淀**：本次对话轨迹、处方、检查建议单通过 Kafka 异步归档到病历库，自动成为患者下次就诊“预先读病历”的数据来源。

### 1.2 架构设计红线
1. **聚焦传统 Go 高并发微服务**：高看大模型算力与回答准确性，LLM 侧**仅聚焦 Tool Call 正确性（由有限状态机 FSM 强约束决策路线）**。
2. **高频读缓存绝不回源 DB（Fail-Fast）**：药品规格/可售目录读链路与会话状态依托 Redis 实时维护；**Redis 崩溃、超时或重启空库未预热时，读路径直接快速失败拒绝（`50301`），绝不退回 MySQL**，防止瞬时洪峰打垮数据库。
3. **轻量实时缴费，拒绝过度复杂**：缴费服务仅做“建单 → 实时调三方渠道当场结算 → 幂等通知药房扣库存发取药码”，**不引入 `pay-system` 的双分片复式记账、TCC 与对账体系**。
4. **契约先行，零阻塞并行**：架构组（你）先冻结 IDL、公共 `pkg/` 与高并发读/网关底座，业务团队按服务边界 Day 1 并行研发。

---

## 2. 总体系统架构与双底座复用方案

### 2.1 微服务总体架构图（1 网关 + 4 核心微服务）

沿用 `pay-system` 的**端口职责隔离**规范（患者口 `:8080`、管理口 `:8090`、Kitex RPC `:888x`、统一运维探针/Metrics `:606x`）：

```mermaid
flowchart LR
    Client["患者端 / consultcli"] -->|"HTTPS :8080"| GW["gateway (:8080/:8090/:6060) 鉴权 · 限流 · 快慢隔离"]
    Admin["药房运维管理端"] -->|"HTTPS :8090"| GW

    GW -->|"Kitex RPC (慢池 15s)"| CON["consult (:8881/:6061) AI无人诊疗 · FSM强约束"]
    GW -->|"Kitex RPC (快池 500ms)"| PHA["pharmacy (:8882/:6062) 无人药房 · 读纯Redis / 写DB扣库存"]
    GW -->|"Kitex RPC (快池 500ms)"| BIL["billing (:8883/:6063) 轻量实时缴费 · 三方当场结算"]
    GW -->|"Kitex RPC (快池 500ms)"| REC["record (:8884/:6064) 电子病历 · 检查报告 · 异步归档"]

    CON -->|"1. 预读历史病历与检查报告"| REC
    CON -->|"2. 查药品规格与可售(纯Redis熔断)"| PHA
    CON -->|"3. 开处方建缴费单"| BIL
    CON <-->|"HTTPS Function Calling"| LLM["外部大模型 API"]
    CON -->|"无状态会话快照 / 并发防重锁"| REDIS[("Redis 8 药品读缓存 + Ready哨兵 + 会话")]
    CON -->|"诊疗与处方归档事件"| KAFKA[("Kafka 4.3 KRaft")] --> REC

    BIL -->|"实时当场结算"| PAYCH["三方支付渠道 / Mock"]
    BIL -->|"结算成功: 幂等扣库存出取药码"| PHA

    PHA -->|"读纯Redis / 写DB后Lua同步"| REDIS
    PHA -->|"写路径扣库存与后台限流预热"| DB_PHA[("MySQL: hospital_pharmacy")]
    BIL --> DB_BIL[("MySQL: hospital_billing")]
    REC --> DB_REC[("MySQL: hospital_record")]
```

### 2.2 服务职责与端口规划

| 服务名        |                  对外 / RPC 端口 |    运维端口 | 核心职责                                                                                                               |
| ---------- | ---------------------------: | ------: | ------------------------------------------------------------------------------------------------------------------ |
| `gateway`  | `:8080`（患者口）<br>`:8090`（管理口） | `:6060` | 复用 `pay-system/service/gateway`：统一入口、鉴权、双层限流、快慢 RPC 舱壁隔离、统一错误码映射                                                   |
| `consult`  |           `:8881`（Kitex RPC） | `:6061` | **无人诊疗核心编排**：预读病历组装、FSM 强约束 Tool Call、检查结果注入续诊、无状态 Redis 会话、发送 Kafka 审计与归档事件                                       |
| `pharmacy` |           `:8882`（Kitex RPC） | `:6062` | **无人药房与高并发缓存堡垒**：**读路径**（药品规格/可售库存）纯查 Redis + 熔断直拒 + 冷启动哨兵；**写路径**（补货/缴费后出药）MySQL 原子扣减库存 + 生成自动化取药码 + Lua 同步 Redis |
| `billing`  |           `:8883`（Kitex RPC） | `:6063` | **轻量实时缴费服务**：根据处方计价建单、实时调用三方支付渠道当场结算、幂等防重扣、结算成功后触发 `pharmacy` 扣库存生成取药码                                             |
| `record`   |           `:8884`（Kitex RPC） | `:6064` | **电子病历与报告中心**：提供历史病历与已有检查报告同步预读；接收患者外部检查报告上传；消费 Kafka 异步归档完整对话、处方与新病历                                              |

> [!TIP]
> **通信协议取舍**：首版采用**按轮同步 JSON 请求/响应**（与 `medAgent` 的 `PatientSay -> Step` 天然对齐），直接复用 Kitex Unary RPC 与 `pay-system` 现有网关中间件；后续如需流式打字机效果，可在 `gateway -> consult` 独立增开一条 Hertz SSE + Kitex Streaming 路由。

### 2.3 双代码库复用与改造清单

#### 2.3.1 `pay-system` 微服务与高并发底座复用

| 分类 | `pay-system` 模块 | 本项目处理方式 |
|---|---|---|
| **直接复用** | `pkg/server`、`pkg/obs`、`pkg/logx`、`pkg/dbx`、`pkg/mq`、`pkg/outbox`、`pkg/idgen`、`pkg/clock`、`pkg/errno`、`pkg/fault`、`pkg/config` | 整包迁移替换模块路径；复用 `:606x /readyz /livez /metrics`、OTel Trace、slog 隐私脱敏、故障注入与 Outbox 补偿 |
| **改造复用** | `service/gateway`、`deploy/`、`test/load/`、`Makefile` | 保留双 Hertz 引擎（`standard.NewTransporter`）、中间件顺序、`golang.org/x/time/rate` 限流与 `:8090` Admin Token；**移除**商户 HMAC 验签、Nonce 和渠道回调，**新增**患者鉴权与快慢接口信号量隔离 |
| **参考极简复用** | `cmd/channel-mock` | 简化剥离出单接口模拟三方支付渠道（支持正常当场成功/慢响应/失败故障场景），供 `billing` 联调与压测 |
| **本期新增** | `pkg/breaker`、`pkg/redislock` | 进程内三态熔断器（`Closed/Open/Half-Open`）与会话级 Redis 分布式锁（`SET NX PX` + Lua 释放） |

#### 2.3.2 `medAgent` AI 决策引擎复用与分布式无状态化改造

| `medAgent` 模块 | 复用策略 | 改造要点 |
|---|---|---|
| `internal/openaicompat/` | **直接复用** | 零依赖 OpenAI 兼容 Function Calling 客户端（支持 `tool_choice=required`、多工具调用与真实 Token 计数） |
| `internal/ai/llm_fake.go`<br>`internal/ai/compact.go` | **直接复用** | 离线确定性 Fake LLM（支撑 `go test ./... -race` 无网单测）与超 60% 上下文窗口自动压缩 |
| `internal/ai/agent_loop.go` | **核心改造** | 保留 `Engine.Step` 无状态结构、`Boundary/Terminal` 与 `SchemaRetryMax` 自纠循环；**升级为由 FSM 按当前态动态传入 `allowedTools []ToolSpec`**，彻底锁死工具调用路径 |
| `internal/ai/tools.go` | **精准裁剪** | **移除** `order_test`（不做直接检查）与 `purchase_drug`（改为处方生成后由 `billing` + `pharmacy` 闭环）；**保留并收敛为**：`ask_patient`、`advise_exam`、`ready_to_prescribe`、`query_drug_spec`、`prescribe_and_finish`、`finish_advice_only` |
| `internal/ai/agent_guardian.go` | **可选复用** | 并发急症守护做成配置开关（演示可开、纯吞吐压测可关），命中急症直接短路转 `S_EMERGENCY` |
| `agent/session.go`（内存 Map + `sync.Mutex`） | **彻底重构** | 剥离单机内存会话，改为无状态 `consult` 服务：会话快照外置 **Redis**，进程锁替换为 `pkg/redislock` |
| `internal/consultlog/file.go` | **彻底替换** | 替换为 `pkg/mq` 异步发 Kafka 事件交由 `record` 服务统一入库审计 |

### 2.4 Monorepo 目录规划

```text
unmanned-hospital/
├── cmd/
│   ├── gateway/            # [架构组] 外层单体网关入口
│   ├── consult/            # [业务A] AI 无人诊疗服务入口
│   ├── pharmacy/           # [架构组+业务B] 无人药房服务入口
│   ├── billing/            # [业务B] 轻量实时缴费服务入口
│   ├── record/             # [业务C/B] 电子病历与报告归档服务入口
│   ├── pay-mock/           # [架构组/业务B] 极简模拟三方支付渠道（可选独立进程）
│   ├── seed/               # [业务B/C] 幂等初始化药品库与测试患者病历
│   └── consultcli/         # [联调演示] 命令行完整看病演示端（参考 paycli / medAgent consult）
├── idl/                    # [架构组冻结] base.thrift / consult.thrift / pharmacy.thrift / billing.thrift / record.thrift
├── kitex_gen/              # [自动生成] Kitex RPC 代码
├── migrations/
│   ├── pharmacy/           # [业务B] hospital_pharmacy 库迁移 SQL
│   ├── billing/            # [业务B] hospital_billing 库迁移 SQL
│   └── record/             # [业务C/B] hospital_record 库迁移 SQL
├── pkg/                    # [架构组] 公共基础库（复用 pay-system + 新增 breaker / redislock）
├── service/
│   ├── gateway/            # [架构组] 复用改造单体网关
│   ├── pharmacy/
│   │   ├── cache/          # [架构组] Redis Lua 原子同步脚本、Pipeline 读封装、熔断与冷启动预热
│   │   ├── biz/            # [架构组负责 reader.go；业务B负责 dispense.go / admin_writer.go]
│   │   ├── dal/            # [业务B] MySQL DAO（严格仅允许写路径与后台预热调用）
│   │   └── handler/        # [架构组+业务B] Kitex Handler
│   ├── consult/
│   │   ├── openaicompat/   # [业务A] 直接复用 medAgent/internal/openaicompat
│   │   ├── engine/         # [业务A] 改造 medAgent/internal/ai（FSM按态裁剪工具 + compact + guardian + fake）
│   │   ├── fsm/            # [业务A] 有限状态机定义、状态转移表与 Guard 校验
│   │   ├── store/          # [架构组定接口，业务A接入] Redis 无状态会话存储（含 Fail-Fast）
│   │   ├── biz/            # [业务A] 诊疗编排核心（预读病历 + 检查结果续诊 + redislock + RPC + mq）
│   │   └── handler/        # [业务A] Kitex Handler
│   ├── billing/            # [业务B] 轻量缴费单 + 实时三方渠道客户端 + 幂等通知 pharmacy
│   └── record/             # [业务C/B] 历史病历预读 + 检查报告上传 + Kafka 异步处方/病历归档
├── deploy/                 # [架构组] Docker Compose / Prometheus / Jaeger / Kafka init
└── test/
    ├── load/               # [架构组] k6 压测脚本与指标采集
    └── chaos/              # [架构组] Redis 强杀、空库冷启动与高并发防超卖混沌脚本
```

---

## 3. 高并发微服务底座设计（架构负责人核心域）

### 3.1 单体网关高并发改造（`service/gateway`）

1. **患者口（`:8080`）中间件链顺序**：
   `bodyLimit(64KB)` → `recovery` → `requestID` → `trace` → `accessLog` → `patientAuth` → `rateLimit` → `bulkhead` → `handler`
2. **双层限流与快慢舱壁隔离（Bulkhead）**：
   - **单用户/IP 令牌桶**：复用 `pay-system/service/gateway/ratelimit.go`（`golang.org/x/time/rate` + `sync.Map`），限制单患者高频刷诊疗接口（默认 `5 req/s, burst 10`）。
   - **慢接口独立信号量**：`consult` 路由组含 LLM 网络等待（1~8s），配置独立最大在途并发信号量（如单实例 `maxInFlight = 200`）与 `15s` Kitex 超时（禁用重试）；打满时直接返回 `42901`，**绝不拖垮缴费、取药、病历查询等快接口**。
   - **快接口独立连接池**：`pharmacy`、`billing`、`record` 路由组使用独立 Kitex Client 连接池，常规超时 `500ms`（`billing.Pay` 因实时调三方渠道单独设 `5s` 超时）。
3. **管理口（`:8090`）**：
   - 沿用 `AdminToken` 鉴权，暴露药品上下架/补货接口（`/admin/drugs/:id/stock`）与缓存预热管理接口（`/admin/cache/warmup`）。

### 3.2 实时药品可售/规格的 Redis 缓存与一致性（`service/pharmacy`）

#### (1) Redis Key 与数据结构设计

| Key 命名 | 数据类型 | 存储内容与 TTL | 设计意图 |
|---|---|---|---|
| `hospital:drug:name_idx` | `Hash` | `field = drug_name(标准通用名)`, `value = drug_id`，无 TTL | AI 按药名批量查规格时 O(1) 映射至 `drug_id` |
| `hospital:drug:{drug_id}` | `Hash` | `drug_id`, `name`, `spec(每盒规格)`, `unit_price_cents`, `stock`, `status(1可售/0停售)`, `data_version`，无 TTL | 单药品实时快照，Pipeline 批量拉取规格与可售库存 |
| `hospital:pharmacy:cache_ready` | `String` | `"1"`，无 TTL | **冷启动哨兵标记**，区分“真缺货/无此药”与“Redis 刚重启空库” |
| `lock:pharmacy:warmup` | `String` | 分布式锁（`EX 60`） | 保证全集群同一时刻仅 1 个后台协程执行限流预热 |

#### (2) 写路径（补货 / 缴费扣库存）与防乱序同步

```mermaid
sequenceDiagram
    participant Caller as billing(结算成功) / 管理端补货
    participant Writer as pharmacy Writer
    participant DB as MySQL (hospital_pharmacy)
    participant Redis as Redis 8
    participant Outbox as Outbox + Kafka 补偿

    Caller->>Writer: DispenseDrugs(order_no, items) 或 UpdateDrugStock
    Writer->>DB: 开启事务: 幂等检查 dispense_orders(order_no UNIQUE)
    Writer->>DB: 条件原子扣减 UPDATE drugs SET stock=stock-qty, data_version=data_version+1 WHERE drug_id=? AND stock>=qty AND status=1
    Writer->>DB: 生成自动化取药码 INSERT dispense_orders + INSERT outbox_events(带 new_version)
    DB-->>Writer: 事务提交成功 (返回取药码 + new_version)
    Writer->>Redis: 执行 Lua 脚本 (校验 new_version > old_version 原子刷入最新 stock/status)
    alt Lua 同步成功
        Writer->>DB: 标记 Outbox 完成
    else Lua 同步失败
        Outbox->>Redis: 后台异步重试同一 Lua 脚本 (版本号天然幂等防旧覆盖)
    end
```

**Lua 原子更新核心逻辑（防高并发乱序覆盖）**：
```lua
-- KEYS[1]: hospital:drug:{drug_id}
-- KEYS[2]: hospital:drug:name_idx
-- ARGV[1]: new_version, ARGV[2]: drug_id, ARGV[3]: name, ARGV[4]: spec, ARGV[5]: price, ARGV[6]: stock, ARGV[7]: status
local cur_ver = tonumber(redis.call('HGET', KEYS[1], 'data_version') or '-1')
local new_ver = tonumber(ARGV[1])
if cur_ver >= new_ver then
    return 0 -- 丢弃并发乱序到达的旧版本事件
end
redis.call('HSET', KEYS[1],
    'drug_id', ARGV[2], 'name', ARGV[3], 'spec', ARGV[4],
    'unit_price_cents', ARGV[5], 'stock', ARGV[6], 'status', ARGV[7],
    'data_version', ARGV[1])
redis.call('HSET', KEYS[2], ARGV[3], ARGV[2])
return 1
```

### 3.3 核心红线：Redis 崩溃绝不回源 DB（4 层 Fail-Fast 闭环）

> [!CAUTION]
> **系统铁律**：`pharmacy` 高频读链路（AI 查药品规格与可售库存）与 `consult` 会话状态读写**任何情况下严禁退回查询 MySQL**。Redis 宕机、超时、熔断打开或重启未预热时，一律快速失败拒绝返回 `50301 (ErrCacheUnavailable)`，防止流量击穿数据库。

```mermaid
flowchart TD
    Req["RPC: QueryDrugSpecs (AI查药)"] --> CB{"L3: 熔断器状态检查"}
    CB -->|"OPEN (熔断中)"| FailFast["微秒级直接拒绝 50301"]
    CB -->|"CLOSED / HALF-OPEN"| Pipe["L2: 短超时 Pipeline (50ms, 0重试) 查 cache_ready + HMGET name_idx"]
    Pipe -->|"网络超时 / 连接拒绝"| RecordErr["上报熔断器失败计数"] --> FailFast
    Pipe -->|"Redis正常返回"| CheckReady{"L4: cache_ready == 1 ?"}
    CheckReady -->|"否 (Redis刚重启空库)"| TriggerWarmup["非阻塞触发后台预热信号 (抢锁分页限流加载)"] --> FailFast
    CheckReady -->|"是"| FetchHash["Pipeline 批量 HGETALL 药品规格与可售余量"] --> Success["返回真实药品规格列表"]
```

四层硬防线明细：
1. **L1 编译期物理隔离**：`service/pharmacy/biz/reader.go` 的 `DrugReader` 结构体**只注入 `cache.DrugCache`，不注入 `*sqlx.DB`**，从编译期根绝回源 DB。
2. **L2 极短超时 + 零重试**：读专用 `go-redis` 客户端配置 `DialTimeout=100ms`、`ReadTimeout=50ms`、`WriteTimeout=50ms`、`MaxRetries=0`、`PoolTimeout=50ms`。
3. **L3 进程内三态熔断器（`pkg/breaker`）**：
   - `CLOSED -> OPEN`：5 秒统计窗口内请求数 ≥ 20 且失败率 ≥ 30%（或连续 10 次 Redis IO 错误）。
   - `OPEN` 持续 `10s`，期间本地内存直接返回 `50301`，零网络探测。
   - `HALF-OPEN`：放行最多 3 个探针请求，全部成功恢复 `CLOSED`，任一失败立刻重回 `OPEN`。
4. **L4 防“Redis 重启空库假正常”冷启动保护**：
   - Redis 重启后网络连通但内存为空，若直接放行会误返回“全院无药”。
   - 首个 Pipeline 必查 `GET hospital:pharmacy:cache_ready`。一旦缺失**立刻拒绝该请求**，同时向后台预热协程发非阻塞信号；预热协程通过 `SET lock:pharmacy:warmup 1 NX EX 60` 确保全集群仅 1 个实例工作，按**分页限流（200 条/批，每批间隔 50ms）**将 MySQL 药品目录刷入 Redis，全部完成后最后执行 `SET hospital:pharmacy:cache_ready 1`，自动无损恢复服务。

### 3.4 会话无状态化、并发防重与轻量实时缴费一致性
- **无状态会话快照（改造 `medAgent` 内存会话）**：
  - 将 `fsm_state`、`transcript`、`patient_record_summary`、`exam_results`、`verified_drugs`、`turn_count` 序列化为 `SessionSnapshot` 存入 Redis（Key：`hospital:session:{session_id}`，TTL `30m`）。仅当本轮 FSM 执行成功时写回新快照（天然具备 `medAgent` 原生 Checkpoint 语义）。
  - **Redis 崩溃同样 Fail-Fast**：`consult` 读写会话锁与快照遇 Redis 不可用时直接返回 `50301`，不打穿 `record` DB。
- **分布式会话锁（替代 `sess.mu.Lock()`）**：
  - `consult` 入口通过 `pkg/redislock` 抢占 `lock:session:{session_id}`（非阻塞 `TryLock`，TTL `20s`），连点并发直接返回 `40901`。
- **轻量实时缴费与发药幂等闭环（无复杂记账）**：
  - `billing.CreateOrder` 以 `prescription_id` 为唯一键防重复建单。
  - `billing.Pay` 实时同步调用三方支付渠道当场结算（携带 `order_no` 幂等号），收到成功回执后更新缴费单为 `PAID`，并同步调用 `pharmacy.DispenseDrugs(order_no, items)`（`order_no` 唯一幂等键）执行 DB 原子扣库存并生成**自动化取药码**（如 `PICK-884210`）。
  - 若支付已成功但调用 `pharmacy` 短暂网络抖动，记录 `DISPENSE_PENDING` 状态由轻量后台任务（或用户重试查单）按同一 `order_no` 幂等补发取药码；若遇到极端并发库存不足（`ErrInsufficientStock`），直接触发三方渠道原路退款并标记 `REFUNDED`。

---

## 4. 核心业务设计规范（派发给业务研发团队）

### 4.1 有限状态机（FSM）约束无人医院 AI 诊疗全流程（`service/consult`）

复用 `medAgent` 的 **`tool_choice="required"` + `Boundary/Terminal` 让出模型 + `SchemaRetryMax` 自纠**，升级为 FSM 按当前状态动态注入 `allowedTools []ToolSpec`：

```mermaid
stateDiagram-v2
    [*] --> S0_LOAD_RECORD
    S0_LOAD_RECORD --> S1_CONSULTING: 后端自动预读历史病历与已有检查报告
    S1_CONSULTING --> S1_CONSULTING: 调用 ask_patient 追问 (最多8轮)
    S1_CONSULTING --> S1_CONSULTING: 患者上传外部检查结果 (立即可读续诊)
    S1_CONSULTING --> S_WAIT_EXAM: 调用 advise_exam (不出检查 仅给检查建议)
    S_WAIT_EXAM --> S1_CONSULTING: 患者线下检查后回传报告唤醒续诊
    S1_CONSULTING --> S2_QUERY_DRUG: 调用 ready_to_prescribe (信息足够且需开药)
    S1_CONSULTING --> S4_COMPLETED: 调用 finish_advice_only (仅需医嘱完结)
    S2_QUERY_DRUG --> S3_PRESCRIBE: 调 pharmacy(纯Redis) 查回真实药品规格与余量
    S2_QUERY_DRUG --> S_BUSY: pharmacy 返回 50301 (Redis熔断)
    S3_PRESCRIBE --> S4_WAIT_PAY: 调用 prescribe_and_finish + 调 billing 建缴费单
    S4_WAIT_PAY --> S5_PAID_DISPENSED: 患者调用 billing 实时三方结算 + pharmacy 出取药码
    S1_CONSULTING --> S_EMERGENCY: 并发 Guardian 命中急症 (可配置开关)
    S_BUSY --> [*]
    S_EMERGENCY --> [*]
    S4_COMPLETED --> [*]
    S5_PAID_DISPENSED --> [*]
```

#### 状态与 Tool Call 强约束表（`Engine.Step(ctx, transcript, allowedTools)`）

| 状态 | 注入给 LLM 的合法 Tools（`tool_choice="required"`） | Guard 强校验规则 | 异常与边界处理 |
|---|---|---|---|
| `S0_LOAD_RECORD` | **无需调 LLM（后端确定性执行）** | 强制调 `record.GetPatientMedicalRecord(patient_id)` 拉取过敏史、慢病史、历史诊断与已有检查报告注入上下文 | 100% 必读病历，零模型遗漏 |
| `S1_CONSULTING` | `ask_patient(question)`<br>`advise_exam(preliminary_judgment, exam_items, advice)`<br>`ready_to_prescribe(diagnosis, basis, candidate_drug_names)`<br>`finish_advice_only(diagnosis, basis, advice)` | `ask_patient` 一次仅问 1 个问题（累计 ≤ 8 轮）；患者中途上传检查结果时立即可读；**物理禁止在此状态直接写处方** | 参数非法走 `SchemaRetryMax` 自纠；达 8 轮裁剪掉 `ask_patient` 强制收敛进入处置分支 |
| `S2_QUERY_DRUG` | `query_drug_spec(drug_names)`（或后端直接用 S1 的 `candidate_drug_names` 调 `pharmacy` RPC） | 校验 `drug_names` 非空；调用 `pharmacy.QueryDrugSpecs` 获取每盒规格、单价与当前可售状态 | **若 `pharmacy` 返回 `50301`（Redis 熔断），禁止模型编造药品规格，FSM 直接强切 `S_BUSY`** |
| `S3_PRESCRIBE` | `prescribe_and_finish(diagnosis, basis, items[drug_id, boxes, dosage, frequency, duration], advice)` | **强校验**：1. 每个 `drug_id` 必须存在于 S2 返回的真实可售药品中；2. 购买盒数 `boxes >= 1` 且 `<= stock`；3. 过敏史基础拦截；校验通过后调用 `billing.CreateOrder` 生成缴费单转 `S4_WAIT_PAY` | 药品不存在或盒数越界触发包内自纠（≤ 2 次）；若目标药缺货允许模型调整替代药或转 `finish_advice_only` |

### 4.2 核心接口契约（冻结后即可并行开发）

#### (1) 对外 HTTP API（`gateway`）

| 端口 | 方法与路径 | 说明 | 下游 RPC |
|---|---|---|---|
| `:8080` | `POST /v1/consult/sessions` | 开启无人就诊会话（自动预读病历，可附带首句主诉/已有检查结果） | `consult.StartSession` |
| `:8080` | `POST /v1/consult/sessions/:session_id/chat` | 发送患者回复，推进一轮问诊/诊断 | `consult.Chat` |
| `:8080` | `POST /v1/consult/sessions/:session_id/exam-results` | 上传外部检查结果（诊中补充或唤醒 `S_WAIT_EXAM` 续诊） | `consult.SubmitExamResult` |
| `:8080` | `POST /v1/billing/orders/:order_no/pay` | 实时调用三方支付当场结算，成功后直接返回**自动化取药码** | `billing.PayOrder` |
| `:8080` | `GET /v1/billing/orders/:order_no` | 查询缴费状态与取药码 | `billing.GetOrder` |
| `:8080` | `GET /v1/consult/sessions/:session_id` | 查询单次就诊详情、处方与检查建议单 | `record.GetSessionDetail` |
| `:8090` | `PUT /admin/drugs/:drug_id/stock` | 药房补货 / 上下架（实时同步 Redis） | `pharmacy.UpdateDrugStock` |
| `:8090` | `POST /admin/cache/warmup` | 手动触发一次受限流的药品缓存全量预热 | `pharmacy.TriggerWarmup` |

#### (2) 核心 Thrift IDL 草案（`idl/`）

```thrift
// idl/base.thrift
namespace go base

struct BaseResp {
    1: i32 code     // 0=成功，非0见 pkg/errno
    2: string msg
}
```

```thrift
// idl/pharmacy.thrift
include "base.thrift"
namespace go pharmacy

struct DrugSpecInfo {
    1: i64 drug_id
    2: string name
    3: string spec              // 如 "0.25g*24粒/盒"
    4: i64 unit_price_cents     // 单盒价格（分）
    5: i32 stock                // 当前可售盒数
    6: i32 status               // 1=可售, 0=停售
}

struct QueryDrugSpecsReq {
    1: list<string> drug_names
}

struct QueryDrugSpecsResp {
    1: base.BaseResp base       // Redis不可用/未预热直接返回 code=50301
    2: list<DrugSpecInfo> drugs
}

struct DispenseItem {
    1: i64 drug_id
    2: i32 boxes                // 购买盒数 >= 1
}

struct DispenseDrugsReq {
    1: string order_no          // 幂等键（同 order_no 重复调用返回同一个取药码）
    2: string prescription_id
    3: list<DispenseItem> items
}

struct DispenseDrugsResp {
    1: base.BaseResp base       // 库存不足返回 40902
    2: string pickup_code       // 线下自动化取药机取药码，如 "PICK-884210"
}

struct UpdateDrugStockReq {
    1: i64 drug_id
    2: i32 stock
    3: i32 status
}

struct UpdateDrugStockResp {
    1: base.BaseResp base
    2: i64 data_version
}

struct TriggerWarmupReq {}
struct TriggerWarmupResp {
    1: base.BaseResp base
    2: i32 loaded_count
}

service PharmacyService {
    QueryDrugSpecsResp QueryDrugSpecs(1: QueryDrugSpecsReq req)
    DispenseDrugsResp DispenseDrugs(1: DispenseDrugsReq req)
    UpdateDrugStockResp UpdateDrugStock(1: UpdateDrugStockReq req)
    TriggerWarmupResp TriggerWarmup(1: TriggerWarmupReq req)
}
```

```thrift
// idl/billing.thrift
include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct CreateOrderReq {
    1: string prescription_id   // 幂等键
    2: string session_id
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents
}

struct CreateOrderResp {
    1: base.BaseResp base
    2: string order_no
    3: i64 total_amount_cents
    4: string status            // UNPAID / PAID / DISPENSE_PENDING / REFUNDED
}

struct PayOrderReq {
    1: string order_no
    2: string patient_id
    3: string channel           // 如 "mockpay" / "alipay" / "wxpay"
}

struct PayOrderResp {
    1: base.BaseResp base
    2: string order_no
    3: string status            // PAID / DISPENSE_PENDING / FAILED / REFUNDED
    4: string channel_trade_no
    5: string pickup_code       // 结算并扣库存成功后直接返回取药码
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id
}

service BillingService {
    CreateOrderResp CreateOrder(1: CreateOrderReq req)
    PayOrderResp PayOrder(1: PayOrderReq req)
    PayOrderResp GetOrder(1: GetOrderReq req)
}
```

```thrift
// idl/consult.thrift
include "base.thrift"
namespace go consult

struct ExamItemResult {
    1: string exam_name
    2: string summary
    3: string reported_at
}

struct PrescriptionItemDTO {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: string dosage
    6: string frequency
    7: string duration
}

struct PrescriptionDTO {
    1: string prescription_id
    2: string diagnosis
    3: string basis
    4: list<PrescriptionItemDTO> items
    5: string advice
    6: string pay_order_no      // 已联动 billing 生成的缴费单号
    7: i64 total_amount_cents
}

struct ExamAdviceDTO {
    1: string preliminary_judgment
    2: list<string> suggested_exams
    3: string advice
}

struct StartSessionReq {
    1: string patient_id
    2: string chief_complaint
    3: list<ExamItemResult> initial_exams
}

struct ChatReq {
    1: string session_id
    2: string patient_id
    3: string message
}

struct SubmitExamResultReq {
    1: string session_id
    2: string patient_id
    3: list<ExamItemResult> exam_results
}

struct ConsultStepResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state         // S1_CONSULTING / S_WAIT_EXAM / S4_WAIT_PAY / S4_COMPLETED / S_BUSY / S_EMERGENCY
    4: string action_kind       // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / BUSY / EMERGENCY
    5: string reply_text
    6: optional PrescriptionDTO prescription
    7: optional ExamAdviceDTO exam_advice
}

service ConsultService {
    ConsultStepResp StartSession(1: StartSessionReq req)
    ConsultStepResp Chat(1: ChatReq req)
    ConsultStepResp SubmitExamResult(1: SubmitExamResultReq req)
}
```

```thrift
// idl/record.thrift
include "base.thrift"
include "consult.thrift"
namespace go record

struct MedicalRecordSummary {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
    6: list<string> past_diagnoses
    7: list<consult.ExamItemResult> recent_exams
}

struct GetPatientMedicalRecordReq {
    1: string patient_id
}

struct GetPatientMedicalRecordResp {
    1: base.BaseResp base
    2: MedicalRecordSummary record
}

struct GetSessionDetailReq {
    1: string session_id
    2: string patient_id
}

struct GetSessionDetailResp {
    1: base.BaseResp base
    2: string session_id
    3: string final_state
    4: string detail_json
}

service RecordService {
    GetPatientMedicalRecordResp GetPatientMedicalRecord(1: GetPatientMedicalRecordReq req)
    GetSessionDetailResp GetSessionDetail(1: GetSessionDetailReq req)
}
```

#### (3) 统一错误码表（`pkg/errno`）

| 错误码 | 常量名 | HTTP 状态码 | 含义 |
|---:|---|---:|---|
| `0` | `OK` | `200` | 成功 |
| `40001` | `ErrInvalidParam` | `400` | 参数非法或当前状态不允许该操作 |
| `40101` | `ErrUnauthorized` | `401` | 患者身份或管理 Token 无效 |
| `40901` | `ErrSessionBusy` | `409` | 同一会话并发冲突（分布式锁未抢到） |
| `40902` | `ErrInsufficientStock` | `409` | 缴费结算时药房实时库存不足（已触发原路退款） |
| `42901` | `ErrRateLimited` | `429` | 触发网关令牌桶限流或慢接口舱壁上限 |
| `50301` | `ErrCacheUnavailable` | `503` | **Redis 故障熔断或重启未预热（Fail-Fast 拒绝，绝不回源 DB）** |
| `50401` | `ErrUpstreamTimeout` | `504` | 大模型或三方支付渠道调用超时 |

### 4.3 数据库表设计概览（MySQL 8.4）

- **`hospital_pharmacy` 库**：
  - `drugs (drug_id PK, name UNIQUE, spec, unit_price_cents, stock, status, data_version BIGINT, updated_at)`
  - `dispense_orders (id PK, order_no UNIQUE, prescription_id UNIQUE, items_json JSON, pickup_code UNIQUE, status, created_at)`
  - `outbox_events (id PK, biz_key UNIQUE, topic, payload JSON, status, retry_count, next_retry_at, created_at)`（复用 `pkg/outbox`）
- **`hospital_billing` 库**：
  - `pay_orders (order_no PK, prescription_id UNIQUE, session_id IDX, patient_id IDX, items_json JSON, total_amount_cents, status, channel, channel_trade_no, pickup_code, created_at, updated_at)`
- **`hospital_record` 库**：
  - `patient_profiles (patient_id PK, age, gender, allergies JSON, chronic_diseases JSON, updated_at)`
  - `consult_sessions (session_id PK, patient_id IDX, fsm_state, snapshot_json MEDIUMTEXT, final_disposition, created_at, updated_at)`
  - `consult_messages (id PK, event_id UNIQUE, session_id IDX, turn_no, role, fsm_state, content TEXT, tool_call_json JSON, created_at)`（`event_id UNIQUE` 保证 Kafka 消费幂等）
  - `exam_reports (report_id PK, patient_id IDX, session_id IDX, exam_name, summary TEXT, reported_at, created_at)`
  - `prescriptions (prescription_id PK, session_id UNIQUE, patient_id IDX, diagnosis, basis TEXT, items_json JSON, advice TEXT, pay_order_no, created_at)`

---

## 5. 业务组独立任务包与 RPC 接入规范（可直接截取下发）

> [!NOTE]
> **给业务组同学的说明**：网关、限流、熔断、Redis 缓存/Lua、分布式锁、冷启动预热、Kafka 运维与高并发压测**全部由架构组统一封装兜底**。业务组无需关心并发治理细节，只需按下方 **RPC 规范** 专注实现各自业务包内的业务逻辑与单测即可。

### 5.1 业务组 RPC 开发 3 条极简规范

1. **严格按冻结 IDL 交付接口**：请求/响应结构体直接使用 `kitex_gen/` 生成代码，所有业务异常通过 `BaseResp{Code, Msg}` 返回（使用 `pkg/errno` 预定义错误码），**禁止业务错误直接 panic 或吞掉错误码**。
2. **依赖全走接口注入，不碰底层中间件**：
   - 调用其他服务时，直接调架构组注入的 Kitex Client 接口（单测时传 Mock）。
   - 不需要自己写 Redis 锁/熔断/Kafka 消费者框架——架构组通过 `NewService(deps)` 把现成的 `SessionStore`、`CacheSyncHook`、`EventPublisher` 传给你，直接调用一行方法即可。
   - **唯一需要配合的降级约定**：当调用下游 RPC 收到 `code == 50301`（缓存/服务熔断）时，直接透传或结束当前步骤，不要死循环重试，也不要自己直连别人的数据库。
3. **一包一库，严禁跨库直连**：每个业务包只读写自己名下的 MySQL 库（使用 `pkg/dbx`），需要别的业务数据一律走 RPC。

---

### 5.2 五个独立业务包拆解（零耦合、可自由拼装）

```text
[业务包 1: AI 无人诊疗 FSM] ──RPC──► [业务包 4: 电子病历与报告] (预读历史病历 / 归档)
          │
          ├──RPC──► [业务包 2: 无人药房与取药] (查药规格由架构组接管读缓存; 扣库存/出码归包2)
          └──RPC──► [业务包 3: 轻量实时缴费] ──RPC──► [业务包 2] (结算成功触发扣库存出取药码)

[业务包 5: 演示 CLI / 前端联调] ──HTTP :8080──► 网关 (只认 HTTP JSON，不碰任何后端服务)
```

#### 业务包 1：AI 无人诊疗与 FSM 决策引擎（核心主业务，建议 1 人独担）
- **代码目录**：`service/consult/{openaicompat,engine,fsm,biz,handler}`、`cmd/consult/`
- **业务职责**：
  1. 复用 [medAgent](https://github.com/neu-software-practice/medAgent) 的 `openaicompat`、`compact`、`llm_fake`、`agent_loop`。
  2. 编写无人医院 System Prompt 与 6 个诊疗 Tool（`ask_patient`、`advise_exam`、`ready_to_prescribe`、`query_drug_spec`、`prescribe_and_finish`、`finish_advice_only`）。
  3. 实现 FSM 状态机与 Guard 校验：按状态动态裁剪传给 LLM 的 Tools；校验处方药品必须来自 `pharmacy` 查回的真实结果、盒数合法、过敏史不冲突；支持诊中/挂起态上传检查报告后继续诊断。
  4. 通过注入的 `SessionStore` 接口读写会话快照（禁止在内存建全局 `map` 存会话），通过 `EventPublisher` 抛出每轮对话与处方事件。
- **需交付的 RPC 接口**（`idl/consult.thrift`）：`StartSession`、`Chat`、`SubmitExamResult`
- **依赖的下游接口（前期 Mock）**：`record.GetPatientMedicalRecord`、`pharmacy.QueryDrugSpecs`、`billing.CreateOrder`
- **验收标准**：离线 `llm_fake` 单测覆盖“预读病历 → 问诊 → 建议检查挂起 → 传检查报告续诊 → 开处方建缴费单 / 仅医嘱 / 收到 `50301` 直切 `S_BUSY`”，真实大模型端到端跑通。

#### 业务包 2：无人药房与自动化取药（偏 CRUD + 事务，工作量中偏轻）
- **代码目录**：`service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}`、`migrations/pharmacy/`
- **业务职责**：
  1. 设计并落地 `hospital_pharmacy` 库表（`drugs`、`dispense_orders`）迁移 SQL，编写 30~50 种常见药品（含规格、单价、库存）的 Seed 脚本。
  2. 实现 `DispenseDrugs`：按 `order_no` 幂等查重；事务内条件扣减库存（`WHERE drug_id=? AND stock>=? AND status=1` 防超卖，同时 `data_version+1`）；库存不足返回 `40902`；扣减成功生成唯一线下自动化取药码（如 `PICK-884210`）。
  3. 实现 `UpdateDrugStock`：管理端补货与上下架。
  4. 每次写库提交后，调用架构组提供的 `cacheSync.SyncDrug(ctx, drug)` 钩子（**无需手写任何 Redis 读缓存或熔断逻辑**，`QueryDrugSpecs` 与 `TriggerWarmup` 由架构组直接接管）。
- **需交付的 RPC 接口**（`idl/pharmacy.thrift`）：`DispenseDrugs`、`UpdateDrugStock`
- **依赖的下游接口**：无（完全独立，仅依赖 MySQL `hospital_pharmacy`）
- **验收标准**：并发扣减最后几盒库存绝不超卖；同 `order_no` 重复调用返回同一个取药码不重复扣库存。

#### 业务包 3：轻量实时缴费与三方渠道对接（轻量订单状态机，工作量轻）
- **代码目录**：`service/billing/*`、`cmd/billing/`、`cmd/pay-mock/`、`migrations/billing/`
- **业务职责**：
  1. 落地 `hospital_billing` 库表（`pay_orders`），实现 `CreateOrder`（以 `prescription_id` 为唯一键幂等建单，汇总金额）。
  2. 编写极简模拟三方支付渠道 `cmd/pay-mock`（支持配置返回：当场成功 / 余额不足失败 / 慢响应超时，以及原路退款接口）。
  3. 实现 `PayOrder`：幂等检查订单状态 → 同步 HTTP 调三方支付渠道当场结算 → 成功后更新为 `PAID` 并同步调用 `pharmacy.DispenseDrugs` 拿到取药码返回患者；若药房返回 `40902`（缺货），立即调三方渠道退款并将订单置为 `REFUNDED`。
  4. 实现 `GetOrder`：查询缴费状态与取药码。
  5. **明确不做**：不做复式记账、不做分账抽佣、不做 T+1 对账。
- **需交付的 RPC 接口**（`idl/billing.thrift`）：`CreateOrder`、`PayOrder`、`GetOrder`
- **依赖的下游接口（前期 Mock）**：`pharmacy.DispenseDrugs` + 自建 `pay-mock` HTTP 接口
- **验收标准**：重复点击支付不会重复扣款；支付成功但药房缺货时能自动触发退款；正常流程一次返回取药码。

#### 业务包 4：电子病历、检查报告与归档中心（纯数据服务，边界最独立）
- **代码目录**：`service/record/*`、`cmd/record/`、`migrations/record/`、`cmd/seed/`
- **业务职责**：
  1. 落地 `hospital_record` 库表（`patient_profiles`、`consult_sessions`、`consult_messages`、`exam_reports`、`prescriptions`），编写典型测试患者病历 Seed（如青霉素过敏史、糖尿病史、已有血常规报告等）。
  2. 实现 `GetPatientMedicalRecord`：按 `patient_id` 聚合查询基础档案、过敏史、历史诊断与近期检查报告（供 `consult` 开诊预读）。
  3. 实现 `GetSessionDetail`：查询某次就诊完整对话、处方或检查建议单。
  4. 实现纯业务逻辑函数 `HandleConsultEvent(ctx, evt)`：按 `event_id` 唯一键幂等落库对话记录、外部检查报告、电子处方与新诊断（Kafka 消费壳子由架构组套好，业务只管写库）。
- **需交付的 RPC 接口**（`idl/record.thrift`）：`GetPatientMedicalRecord`、`GetSessionDetail` + `HandleConsultEvent` 回调
- **依赖的下游接口**：无（完全独立，仅依赖 MySQL `hospital_record`）
- **验收标准**：重复消费同一事件不产生脏数据；开完处方落库后，再次调用 `GetPatientMedicalRecord` 能立刻读出新沉淀的病历。

#### 业务包 5（可选）：演示 CLI / 简易 Web 前端
- **代码目录**：`cmd/consultcli/`（或独立前端仓库）
- **业务职责**：仅对接网关 `:8080` 的 6 个 HTTP 接口，串起“开诊预读病历 → 问诊 → 收到检查建议 → 上传检查报告续诊 → 拿到处方 → 一键缴费拿自动化取药码”完整可视化演示。

---

### 5.3 按业务组人数的灵活分配建议

你可以根据手头业务同学的人数，直接按下面任意一种方案切分：

| 业务组人数        | 推荐分配方案                                                                                                | 特点与负载均衡度                                            |
| ------------ | ----------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| **2 人**      | **同学 A**：业务包 1（AI 诊疗 FSM）<br>**同学 B**：业务包 2（药房）+ 业务包 3（缴费）+ 业务包 4（病历）                                 | A 专攻 LLM/FSM 复杂逻辑，B 专攻全部 MySQL CRUD 与三方对接，职责一刀切最省沟通 |
| **3 人（最推荐）** | **同学 A**：业务包 1（AI 诊疗 FSM）<br>**同学 B**：业务包 2（药房）+ 业务包 3（缴费）<br>**同学 C**：业务包 4（病历与归档）+ 业务包 5（演示 CLI/联调） | 负载均衡度最佳！B 完整闭环“开药→缴费→取药码”，C 独立负责病历闭环与端到端演示          |
| **4 人**      | **A/B/C/D 分别认领业务包 1 / 2 / 3 / 4**（包 5 由 C 或 D 兼任）                                                     | 彻底一包一人、零文件冲突，最快 3 天齐活合流                             |

### 5.4 三阶段里程碑

1. **M0：底座与契约冻结（Day 1 ~ Day 2）** — 架构负责人（你）主导
   - 迁移 `pay-system` 公共 `pkg/` 与 `deploy/`；提交冻结版 `idl/*.thrift` 与 `kitex_gen/`；拉起 1 网关 + 4 空壳服务与探针，把各业务包的依赖接口与 Mock 模板交给业务组。
2. **M1：业务并行与全链路联调（Day 3 ~ Day 5）** — 架构与业务全员并行
   - 业务组按认领包各自开发并通过离线单测；你同步完成网关改造与 `pharmacy` Redis 读/Lua/熔断/冷启动预热。
   - Day 5 合流跑通：**预读病历 → 建议线下检查 → 上传检查结果续诊 → AI 查药开处方 → 当场三方结算 → 拿到自动化取药码 → 新病历自动归档**。
3. **M2：高并发压测与混沌验收（Day 6 ~ Day 7）** — 架构负责人（你）主导收口
   - 复用 `pkg/fault` + k6 执行高并发压测与 Redis 故障演练，输出量化验收报告。

---

## 6. 高并发压测与混沌演练验收清单

| 编号 | 演练场景 | 故障 / 流量注入方式 | 硬性验收指标 |
|---|---|---|---|
| **C-01** | 高并发查药压测 | k6 持续压测 `pharmacy.QueryDrugSpecs` 链路 | 错误率 `0.00%`，P99 稳定低延迟，**MySQL 读 QPS = `0`** |
| **C-02** | **Redis 强杀故障演练** | 压测中 `docker stop redis`（或 `pkg/fault` 注入） | 5s 内熔断进入 `OPEN`；**MySQL QPS 严格为 `0`**；网关快速返回 `50301`；`consult` 强切 `S_BUSY` 不编造药品 |
| **C-03** | **Redis 重启空库冷启动演练** | 清空/重启空 Redis 实例恢复网络 | `cache_ready` 拦截生效（绝不误报“全院缺药”）；全集群仅 1 个后台协程限流预热 DB；预热完毕自动无损恢复 |
| **C-04** | 高并发扣库存与缓存防乱序演练 | 100 并发同时缴费抢购最后 5 盒药 + 并发补货 | DB 库存精确归 `0` 绝不超卖；Redis 最终 `data_version` 与 `stock` 严格等于 DB 最新态，无旧版本覆盖 |
| **C-05** | 会话连点与慢 LLM 舱壁隔离演练 | 同 `session_id` 并发 10 请求 + 注入 LLM `10s` 慢响应 | 同会话并发准确返回 `40901` 仅 1 个推进；慢 LLM 打满 `consult` 舱壁配额时，缴费/取药/病历快接口延迟无劣化 |
