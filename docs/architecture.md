# 无人医院 AI 诊疗系统 — 高并发微服务架构与分工总稿

> **文档状态**：契约已冻结（v3.3，含顶部「3 分钟人工速览」+ 后文详细工程规范供 Agent 阅读）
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

| 你认领的业务包 | 让你的 Agent 必读文档与章节 | 你的工作目录边界 |
|---|---|---|
| **业务包 1：AI 无人诊疗 FSM** | `cross-service-interface-spec.md`（`§1~§7`、`consult.thrift`）+ 本文件 `§2.3.2`、`§3.4`、`§4.1`、`§5.1`、`§5.2(包1)` | `service/consult/{openaicompat,engine,fsm,biz,handler}`、`cmd/consult/` |
| **业务包 2：无人药房与取药** | `cross-service-interface-spec.md`（`§1~§3.2`、`§5~§7`）+ 本文件 `§3.2(2)`、`§4.3(pharmacy表)`、`§5.1`、`§5.2(包2)` | `service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}`、`migrations/pharmacy/000002_*`、`cmd/seed-drugs/` |
| **业务包 3：轻量实时缴费** | `cross-service-interface-spec.md`（`§1~§3.3`、`§4~§7`、`§8.3`）+ 本文件 `§3.4`、`§4.3(billing表)`、`§5.1`、`§5.2(包3)` | `service/billing/`、`cmd/billing/`、`cmd/pay-mock/`、`migrations/billing/` |
| **业务包 4：电子病历与归档** | `cross-service-interface-spec.md`（`§1~§2`、`§3.4~§3.5`、`§4~§7`）+ 本文件 `§4.3(record表)`、`§5.1`、`§5.2(包4)` | `service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/` |
| **业务包 5：演示 CLI / 前端** | `cross-service-interface-spec.md`（`§5.2`、`§6~§8` 对外 HTTP API 与错误码）+ 本文件 `§5.2(包5)` | `cmd/consultcli/`（或前端目录） |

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
5. **双核交付，其余从简**：紧扣**高并发微服务韧性（技术性）**与**AI 无人诊疗全链路运行（创意性）**两大核心交付目标，非核心边缘流程（如药品模糊别名库、空主诉欢迎分支、后台异步退款对账等）一律从简。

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
│   ├── pay-mock/           # [业务B] 极简模拟三方支付渠道（独立进程 :9080，编入 Docker Compose 支撑压测与故障演练）
│   ├── seed-drugs/         # [业务B] 幂等初始化 hospital_pharmacy 药品库（单库独立二进制）
│   ├── seed-records/       # [业务C] 幂等初始化 hospital_record 测试患者病历（单库独立二进制）
│   └── consultcli/         # [联调演示] 命令行完整看病演示端（参考 paycli / medAgent consult）
├── idl/                    # [架构组冻结] base.thrift / consult.thrift / pharmacy.thrift / billing.thrift / record.thrift
├── kitex_gen/              # [自动生成] Kitex RPC 代码
├── migrations/
│   ├── pharmacy/           # [架构组预置 000001_outbox；业务B负责 000002_pharmacy] hospital_pharmacy 库迁移 SQL
│   ├── billing/            # [业务B] hospital_billing 库迁移 SQL
│   └── record/             # [业务C/B] hospital_record 库迁移 SQL
├── pkg/                    # [架构组] 公共基础库（复用 pay-system + 新增 breaker / redislock / contract / drugcatalog）
├── service/
│   ├── gateway/            # [架构组] 复用改造单体网关
│   ├── pharmacy/
│   │   ├── cache/          # [架构组] Redis Lua 原子同步脚本、Pipeline 读封装、熔断与冷启动预热
│   │   ├── biz/            # [架构组负责 reader.go；业务B负责 dispense.go / admin_writer.go 导出 NewDrugWriter]
│   │   ├── dal/            # [业务B] MySQL DAO（严格仅允许写路径与后台预热调用）
│   │   └── handler/        # [架构组] Kitex Handler（统一组装 DrugReader 与业务B的 DrugWriter）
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
   - **快接口独立连接池**：`pharmacy`、`billing`、`record` 路由组使用独立 Kitex Client 连接池，常规超时 `500ms`（`billing.PayOrder` 因实时调三方渠道与发药/退款单独设 `8s` 超时；`:8090` 管理口的 `UpdateDrugStock` 设 `2s`、`TriggerWarmup` 设 `30s`）。
3. **管理口（`:8090`）**：
   - 沿用 `AdminToken`（`Authorization: Bearer <ADMIN_TOKEN>`）鉴权，暴露药品上下架/补货接口（`/admin/drugs/:drug_id/stock`）与缓存预热管理接口（`/admin/cache/warmup`）。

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

    Caller->>Writer: DispenseDrugs(order_no, prescription_id, items) 或 UpdateDrugStock
    Writer->>DB: 开启事务: 首句 INSERT dispense_orders 抢占 order_no UNIQUE 行锁 (1062冲突则回滚查原取药码幂等返回)
    Writer->>DB: 按 drug_id ASC 条件原子扣减 UPDATE drugs SET stock=stock-qty, data_version=data_version+1 WHERE drug_id=? AND stock>=qty AND status=1
    Writer->>DB: 查出更新后完整行 + INSERT outbox_events(biz_key=drug_id:new_version)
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
   - 首个 Pipeline 必查 `GET hospital:pharmacy:cache_ready`。一旦缺失**立刻拒绝该请求**，同时向后台预热协程发非阻塞信号；预热协程通过 `SET lock:pharmacy:warmup 1 NX EX 60` 确保全集群仅 1 个实例工作，按**分页限流（200 条/批，每批间隔 50ms）**调用上述**同一版本号校验 Lua 脚本**将 MySQL 药品目录刷入 Redis（防止预热期间并发补货/扣减的新版本被旧快照覆盖），全部完成后最后执行 `SET hospital:pharmacy:cache_ready 1`，自动无损恢复服务。

### 3.4 会话无状态化、并发防重与轻量实时缴费一致性
- **无状态会话快照（改造 `medAgent` 内存会话）**：
  - 将 `fsm_state`、`transcript`、`patient_record_summary`、`exam_results`、`verified_drugs`、`turn_count` 序列化为 `SessionSnapshot` 存入 Redis（Key：`hospital:session:{session_id}`，TTL `30m`）。**仅当本轮 FSM 完整执行成功（含开方时的 `CreateOrder` 成功）才调用 `SessionStore.Save` 写回新快照并在其后统一投递本轮暂存的 Kafka 事件**；若遇药房 `50301` 返 `S_BUSY` 或 `CreateOrder` 失败，不覆写原 `S1_CONSULTING` 快照且不发任何事件，恢复后患者重发上一句即可无缝续诊。
  - **跨小时检查复诊恢复与 Fail-Fast 严格区分**：**仅 `SubmitExamResult`** 在 Redis 正常返回 Key 不存在（`ErrSessionNotFound`）时调用 `record.GetSessionSnapshot` 恢复 `EXAM_ADVISED` 归档的快照并强校验 `fsm_state == "S_WAIT_EXAM"`（`Chat` 遇 `ErrSessionNotFound` 直接返 `40401` 防随机 ID 穿透）；**若 Redis 宕机/超时/熔断返回 `50301`，直接快速失败拒绝，严禁调用 `record` 回源打穿 DB**。
- **分布式会话锁（替代 `sess.mu.Lock()`）**：
  - 全链路 Kitex 启用 `transport.TTHeader` 透传 Deadline，且 `consult` Handler 入口显式附加 `14s` `context.WithTimeout` 硬超时兜底；通过 `pkg/redislock` 抢占 `lock:session:{session_id}`（非阻塞 `TryLock`，TTL `25s`，严格大于 `14s/15s` 超时），连点并发直接返回 `40901`。
- **轻量实时缴费与发药幂等闭环（无复杂记账）**：
  - `billing.CreateOrder` 以 `prescription_id` 为唯一键防重复建单。
  - `billing.PayOrder` 先在 DB 原子条件抢占为 `PAYING`（含 `PAYING` 超 `12s` [`12000ms`] 租约过期自动可重入，满足 `最坏耗时6s < 网关8s < 租约12s`；若调三方 `/charge` 失败或超时立即回退为 `FAILED`），随后实时同步调用三方支付渠道当场结算（携带 `order_no` 幂等号），收到成功回执后同步调用 `pharmacy.DispenseDrugs(order_no, prescription_id, items)`（`order_no` 唯一幂等键）执行 DB 原子扣库存并生成**自动化取药码**（如 `PICK-8A9K2M`），更新为 `PAID` 并投递 `SESSION_CLOSED (S5_PAID_DISPENSED)` 归档事件。
  - 若支付已成功但调用 `pharmacy` 短暂网络抖动/超时，记录 `DISPENSE_PENDING` 状态（同步落库 `channel`、`channel_trade_no`、`paid_at_ms`），用户重试支付跳过扣款按同一 `order_no` 幂等补发取药码；若遇到确定性业务拒绝（`40902` 库存不足或 `40001` 药品停售），立即触发三方渠道原路退款并标记 `REFUNDED`（记录 `fail_code`）。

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
    S2_QUERY_DRUG --> S_BUSY: pharmacy 返回 50301 (当轮返 S_BUSY, 不覆写 Redis 原 S1 快照)
    S3_PRESCRIBE --> S4_WAIT_PAY: 调用 prescribe_and_finish + 调 billing 建缴费单
    S3_PRESCRIBE --> S4_COMPLETED: 目标药缺货且无需替代药 调用 finish_advice_only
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
| `S1_CONSULTING` | `ask_patient(question)`<br>`advise_exam(preliminary_judgment, suggested_exams, advice)`<br>`ready_to_prescribe(diagnosis, basis, candidate_drug_names)`<br>`finish_advice_only(diagnosis, basis, advice)` | `ask_patient` 一次仅问 1 个问题（累计 ≤ 8 轮）；System Prompt 注入院内常备药标准通用名白名单约束 `candidate_drug_names`；患者中途上传检查结果时立即可读；**物理禁止在此状态直接写处方** | 参数非法走 `SchemaRetryMax` 自纠；达 8 轮裁剪掉 `ask_patient` 强制收敛进入处置分支 |
| `S2_QUERY_DRUG` | **无需调 LLM（后端确定性用 S1 的 `candidate_drug_names` 直调 `pharmacy` RPC，省去一轮 LLM 往返）** | 校验 `candidate_drug_names` 非空；调用 `pharmacy.QueryDrugSpecs` 获取每盒规格、单价与当前可售状态 | **若 `pharmacy` 返回 `50301`（Redis 熔断），禁止模型编造药品规格，当轮直接返回 `code=50301` + `S_BUSY`（不保存快照，保留原 `S1` 进度）** |
| `S3_PRESCRIBE` | `prescribe_and_finish(diagnosis, basis, items[drug_id, boxes, dosage, frequency, duration], advice)`<br>`query_drug_spec(drug_names)`（可选补查替代药）<br>`finish_advice_only(diagnosis, basis, advice)` | **强校验**：1. 每个 `drug_id` 必须存在于已查回的真实可售药品中且不重复；2. 购买盒数 `boxes >= 1` 且 `<= stock`；3. 过敏史基础拦截；校验通过后汇总 `total_amount_cents` 调用 `billing.CreateOrder` 生成缴费单转 `S4_WAIT_PAY` | 药品不存在或盒数越界触发包内自纠（≤ 2 次）；若目标药缺货允许模型调 `query_drug_spec` 换替代药或调 `finish_advice_only` 转 `S4_COMPLETED` |

### 4.2 核心接口契约概览（SSOT 详见 `cross-service-interface-spec.md`）

> [!IMPORTANT]
> **唯一接口真相源（SSOT）**：全量冻结版 Thrift IDL、Kafka 事件 JSON 信封、Go 注入结构体签名及三方支付 HTTP 协议均以 **[cross-service-interface-spec.md](./cross-service-interface-spec.md)** 为唯一准绳，本节仅保留路由与错误码速览，严禁维护双份不同步的 IDL 副本。

#### (1) 对外 HTTP API（`gateway`）

| 端口 | 方法与路径 | 说明 | 下游 RPC |
|---|---|---|---|
| `:8080` | `POST /v1/consult/sessions` | 开启无人就诊会话（必填首句主诉，自动预读病历并推进首轮问诊/诊断，可附带已有检查结果） | `consult.StartSession` |
| `:8080` | `POST /v1/consult/sessions/:id/chat` | 发送患者回复，推进一轮问诊/诊断 | `consult.Chat` |
| `:8080` | `POST /v1/consult/sessions/:id/exam-results` | 上传外部检查结果（诊中补充或唤醒 `S_WAIT_EXAM` 续诊） | `consult.SubmitExamResult` |
| `:8080` | `POST /v1/billing/orders/:order_no/pay` | 实时调用三方支付当场结算，成功后直接返回**自动化取药码** | `billing.PayOrder` |
| `:8080` | `GET /v1/billing/orders/:order_no` | 查询缴费状态与取药码 | `billing.GetOrder` |
| `:8080` | `GET /v1/consult/sessions/:id` | 查询单次就诊详情、处方与检查建议单（异步归档最终一致） | `record.GetSessionDetail` |
| `:8080` | `GET /v1/records/me` | 分页查询当前患者历史就诊记录摘要列表 | `record.ListPatientRecords` |
| `:8090` | `PUT /admin/drugs/:drug_id/stock` | 药房补货 / 上下架（实时同步 Redis） | `pharmacy.UpdateDrugStock` |
| `:8090` | `POST /admin/cache/warmup` | 手动触发一次受限流的药品缓存全量预热 | `pharmacy.TriggerWarmup` |

#### (2) Kitex RPC 服务清单（冻结版 IDL 见 [`cross-service-interface-spec.md §3`](./cross-service-interface-spec.md#3-冻结版-thrift-idlidl-全量契约)）

| IDL 文件 | Kitex Service | RPC 方法清单 | 实现归属 |
|---|---|---|---|
| `idl/base.thrift` | — | `BaseResp { 1: required i32 code, 2: required string msg }` | 架构组冻结 |
| `idl/consult.thrift` | `ConsultService` | `StartSession`、`Chat`、`SubmitExamResult` | 业务包 1 |
| `idl/pharmacy.thrift` | `PharmacyService` | `QueryDrugSpecs`、`TriggerWarmup`（架构组）；`DispenseDrugs`、`UpdateDrugStock`（业务包 2） | 架构组 + 业务包 2 |
| `idl/billing.thrift` | `BillingService` | `CreateOrder`、`PayOrder`、`GetOrder`（统一返回 9 字段 `OrderResp`） | 业务包 3 |
| `idl/record.thrift` | `RecordService` | `GetPatientMedicalRecord`、`GetSessionDetail`、`ListPatientRecords`、`GetSessionSnapshot` | 业务包 4 |

#### (3) 统一错误码表（`pkg/errno`）

| 错误码 | 常量名 | HTTP 状态码 | 含义 |
|---:|---|---:|---|
| `0` | `OK` | `200` | 成功 |
| `40001` | `ErrInvalidParam` | `400` | 参数非法或当前状态不允许该操作 |
| `40101` | `ErrUnauthorized` | `401` | 患者身份/管理 Token 无效，或越权访问他人会话/订单 |
| `40401` | `ErrNotFound` | `404` | 会话、订单或记录不存在（注：查新患者病历不报 404，返回空病历） |
| `40901` | `ErrSessionBusy` | `409` | 同一会话分布式锁冲突或同一订单并发支付冲突 |
| `40902` | `ErrInsufficientStock` | `409` | 缴费结算时药房实时库存不足（已触发原路退款） |
| `42901` | `ErrRateLimited` | `429` | 触发网关令牌桶限流或慢接口舱壁上限 |
| `50001` | `ErrInternal` | `500` | 未预期内部错误（前端仅返回脱敏提示） |
| `50301` | `ErrCacheUnavailable` | `503` | **Redis 故障熔断或重启未预热（Fail-Fast 拒绝，绝不回源 DB）** |
| `50401` | `ErrUpstreamTimeout` | `504` | 大模型或三方支付渠道调用超时 |

### 4.3 数据库表设计概览（MySQL 8.4）

- **`hospital_pharmacy` 库**：
  - `outbox_events (id PK, biz_key UNIQUE, topic, payload JSON, status, retry_count, next_retry_at, created_at)`（由架构组 M0 预置 `000001_outbox.up.sql`，复用 `pkg/outbox`，`biz_key` 统一为 `"{drug_id}:{data_version}"`）
  - `drugs (drug_id PK, name UNIQUE, spec, unit_price_cents, stock, status, data_version BIGINT, updated_at)`
  - `dispense_orders (id PK, order_no UNIQUE, prescription_id UNIQUE, items_json JSON, pickup_code UNIQUE, status, created_at)`
- **`hospital_billing` 库**：
  - `pay_orders (order_no PK, prescription_id UNIQUE, session_id IDX, patient_id IDX, items_json JSON, total_amount_cents BIGINT, status, fail_code INT DEFAULT 0, channel, channel_trade_no, pickup_code, paid_at_ms BIGINT, created_at_ms BIGINT, updated_at_ms BIGINT)`
- **`hospital_record` 库**（各明细表禁建物理外键，支持跨进程异步事件乱序 `UPSERT`）：
  - `processed_events (event_id PK, event_type, created_at)`（**Kafka 消费事务入口统一幂等表**，支持单事件拆写多行消息/检查报告）
  - `patient_profiles (patient_id PK, age, gender, allergies JSON, chronic_diseases JSON, updated_at)`
  - `consult_sessions (session_id PK, patient_id IDX, fsm_state, snapshot_json MEDIUMTEXT, diagnosis, advice TEXT, exam_advice_json JSON, pickup_code, created_at, updated_at)`
  - `consult_messages (id PK, event_id IDX, session_id IDX, turn_no, role, fsm_state, content TEXT, tool_call_json JSON, created_at)`（注意 `event_id` 为普通索引，不可建单列 UNIQUE）
  - `exam_reports (report_id PK, patient_id IDX, session_id IDX, exam_name, summary TEXT, reported_at, created_at)`
  - `prescriptions (prescription_id PK, session_id UNIQUE, patient_id IDX, diagnosis, basis TEXT, items_json JSON, total_amount_cents BIGINT, advice TEXT, pay_order_no, created_at)`

---

## 5. 业务组独立任务包与 RPC 接入规范（可直接截取下发）

> [!NOTE]
> **给业务组同学的说明**：网关、限流、熔断、Redis 缓存/Lua、分布式锁、冷启动预热、Kafka 运维与高并发压测**全部由架构组统一封装兜底**。业务组无需关心并发治理细节，只需按下方 **RPC 规范** 专注实现各自业务包内的业务逻辑与单测即可。

### 5.1 业务组 RPC 开发 3 条极简规范

1. **严格按冻结 IDL 交付接口**：请求/响应结构体直接使用 `kitex_gen/` 生成代码，所有业务异常通过 `BaseResp{Code, Msg}` 返回（使用 `pkg/errno` 预定义错误码），**禁止业务错误直接 panic 或吞掉错误码**。
2. **依赖全走接口注入，不碰底层中间件**：
   - 调用其他服务时，直接调架构组注入的 Kitex Client 接口（单测时传 Mock）。
   - 不需要自己写 Redis 锁/熔断/Kafka 消费者框架——架构组通过 `NewService(deps)` 把现成的 `SessionStore`、`SessionLocker`、`DrugCacheSyncer`、`EventPublisher` 传给你，直接调用一行方法即可。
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
  2. 编写无人医院 System Prompt（直接从同源 `pkg/drugcatalog` 渲染院内 30~50 种常备药标准通用名白名单，与药房精确索引 100% 对齐）与 6 个诊疗 Tool（`ask_patient`、`advise_exam`、`ready_to_prescribe`、`query_drug_spec`、`prescribe_and_finish`、`finish_advice_only`）。
  3. 实现 FSM 状态机与 Guard 校验：Handler 入口强制加 `14s` `context.WithTimeout` 兜底；`StartSession` 强制校验 `chief_complaint` 非空；按状态动态裁剪传给 LLM 的 Tools（S2 由后端确定性直调 `pharmacy.QueryDrugSpecs`）；校验处方药品必须来自 `pharmacy` 查回的真实可售结果且无重复 `drug_id`、盒数合法、按 `pkg/drugcatalog` 禁忌过敏原标签做确定性过敏拦截；支持诊中/挂起态上传检查报告后继续诊断（**仅 `SubmitExamResult`** 在 Redis `TTL 30m` 正常过期返回 `ErrSessionNotFound` 时调 `record.GetSessionSnapshot` 恢复并强校验 `fsm_state == "S_WAIT_EXAM"`；遇药房 `50301` 返回 `code=50301` + `S_BUSY` 且不覆写原 `S1` 快照；遇 `CreateOrder` 失败同样不保存快照以便重试）。
  4. 通过注入的 `contract.SessionStore` 接口读写会话快照（禁止在内存建全局 `map` 存会话），**仅在本轮成功保存快照（或终态完结）后**使用 `pkg/contract` 强类型 Payload 结构体通过 `EventPublisher` 统一抛出本轮事件。
- **需交付的 RPC 接口**（`idl/consult.thrift`）：`StartSession`、`Chat`、`SubmitExamResult`
- **依赖的下游接口（前期 Mock）**：`record.GetPatientMedicalRecord`、`record.GetSessionSnapshot`、`pharmacy.QueryDrugSpecs`、`billing.CreateOrder`
- **验收标准**：离线 `llm_fake` 单测覆盖“预读病历 → 问诊 → 建议检查挂起 → 传检查报告续诊 → 开处方建缴费单 / 仅医嘱 / 收到 `50301` 直切 `S_BUSY`”，真实大模型端到端跑通。

#### 业务包 2：无人药房与自动化取药（偏 CRUD + 事务，工作量中偏轻）
- **代码目录**：`service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}`、`migrations/pharmacy/000002_*`、`cmd/seed-drugs/`
- **业务职责**：
  1. 从 `000002_pharmacy.up.sql` 起落地 `drugs`、`dispense_orders` 迁移 SQL（`000001_outbox.up.sql` 由架构组 M0 预置），在独立二进制 `cmd/seed-drugs` 中读取同源 `pkg/drugcatalog` 幂等初始化药品库，并在 `service/pharmacy/biz` 导出 `NewDrugWriter(db, syncer)` 供架构组 Handler 组装。
  2. 实现 `DispenseDrugs`：校验 `prescription_id` 与 `items` 非空且无重复 `drug_id`；事务内**首句先 `INSERT INTO dispense_orders` 抢占 `order_no UNIQUE` 行锁**（若 `1062` 冲突则回滚查回原 `pickup_code` 幂等返回成功，防抢购最后一盒超时重试误判 `40902` 误退款），随后按 **`drug_id ASC` 排序**条件扣减库存（`WHERE drug_id=? AND stock>=? AND status=1` 防超卖，同时 `data_version+1`）；库存不足整事务回滚返 `40902`、停售/不存在回滚返 `40001`。
  3. 实现 `UpdateDrugStock`：管理端补货与上下架。
  4. 每次写库变更药品时，在事务内查出完整药品行构造 7 字段 `DrugSnapshot`，调用注入的 `DrugCacheSyncer.RecordOutboxInTx(ctx, tx, snap)`，并在事务提交后调用 `DrugCacheSyncer.SyncAfterCommit(ctx, snap)`（**无需手写任何 Redis 读缓存或熔断逻辑**，`QueryDrugSpecs` 与 `TriggerWarmup` 由架构组直接接管）。
- **需交付的 RPC 接口**（`idl/pharmacy.thrift`）：`DispenseDrugs`、`UpdateDrugStock`
- **依赖的下游接口**：无（完全独立，仅依赖 MySQL `hospital_pharmacy`）
- **验收标准**：并发扣减最后几盒库存绝不超卖；同 `order_no` 重复调用返回同一个取药码不重复扣库存。

#### 业务包 3：轻量实时缴费与三方渠道对接（轻量订单状态机，工作量轻）
- **代码目录**：`service/billing/*`、`cmd/billing/`、`cmd/pay-mock/`、`migrations/billing/`
- **业务职责**：
  1. 落地 `hospital_billing` 库表（`pay_orders`），实现 `CreateOrder`（以 `prescription_id` 为唯一键幂等建单，校验金额 `> 0` 与明细非空无重）。
  2. 编写极简模拟三方支付渠道 `cmd/pay-mock`（作为独立进程 `:9080` 编入 Docker Compose，提供 `/mockpay/charge`、`/mockpay/refund` 及压测故障注入开关 `/admin/mockpay/mode`［故障仅作用于 `/charge`，`/refund` 恒为高可用成功］；仅对 `SUCCESS` 记录按 `order_no` 幂等锁定，允许 `FAILED` 订单重试扣款）。
  3. 实现 `PayOrder`：幂等检查订单状态（`PAID` 直返取药码；`DISPENSE_PENDING` 跳过扣款直接重调 `pharmacy.DispenseDrugs` 补发；`REFUNDED` 幂等返回落库的 `fail_code`；`UNPAID`/`FAILED` 或超 `12s` [`12000ms`] 的过期 `PAYING` 先在 DB 条件抢占为 `PAYING` 防并发双扣，扣款失败/超时立即置回 `FAILED`）→ 同步 HTTP（`2s` 超时）调三方支付渠道当场结算 → 成功后同步调用 `pharmacy.DispenseDrugs`（超时置 `DISPENSE_PENDING` 并同步保存 `channel/channel_trade_no/paid_at_ms`）拿到取药码、更新为 `PAID` 并通过注入的 `EventPublisher` 发送 `SESSION_CLOSED (S5_PAID_DISPENSED)` 归档事件；若药房返回确定性拒绝（`40902` 缺货或 `40001` 停售），立即调三方渠道退款并将订单置为 `REFUNDED`（记录 `fail_code`）。
  4. 实现 `GetOrder`：查询缴费状态与取药码。
  5. **明确不做**：不做复式记账、不做分账抽佣、不做 T+1 对账。
- **需交付的 RPC 接口**（`idl/billing.thrift`）：`CreateOrder`、`PayOrder`、`GetOrder`
- **依赖的下游接口（前期 Mock）**：`pharmacy.DispenseDrugs` + 自建 `pay-mock` HTTP 接口
- **验收标准**：重复点击支付不会重复扣款；支付成功但药房缺货时能自动触发退款；正常流程一次返回取药码。

#### 业务包 4：电子病历、检查报告与归档中心（纯数据服务，边界最独立）
- **代码目录**：`service/record/*`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/`
- **业务职责**：
  1. 落地 `hospital_record` 库表（`processed_events`、`patient_profiles`、`consult_sessions`、`consult_messages`、`exam_reports`、`prescriptions`，各表不建物理外键），在独立二进制 `cmd/seed-records` 中初始化固定测试患者档案（`P10001`：`"青霉素"` 过敏+慢病+历史血常规报告；`P10002`：无过敏普通患者）。
  2. 实现 `GetPatientMedicalRecord`：按 `patient_id` 聚合查询基础档案、过敏史、历史诊断（`diagnosis != ''` 最近 5 条）与近期检查报告（供 `consult` 开诊预读，新患者无档案返回 `code=0` 空档案）。
  3. 实现 `GetSessionDetail`、`ListPatientRecords` 与 `GetSessionSnapshot`：查询单次就诊完整对话/处方/检查建议/取药码、分页历史记录列表，以及供 `S_WAIT_EXAM` 跨小时复诊恢复的会话快照。
  4. 实现纯业务逻辑函数 `HandleConsultEvent(ctx, evt)`：反序列化 `pkg/contract` 强类型事件结构体，在事务入口通过 `processed_events(event_id PK)` 统一判重幂等，按固定顺序拆行落库明细；**全部 5 类事件写 `consult_sessions` 统一使用 `INSERT ... ON DUPLICATE KEY UPDATE`**（状态离开 `S_WAIT_EXAM` 时同步清空 `snapshot_json = NULL`，并用 `CASE WHEN` 保证终态 `fsm_state` 单调不倒退）。
- **需交付的 RPC 接口**（`idl/record.thrift`）：`GetPatientMedicalRecord`、`GetSessionDetail`、`ListPatientRecords`、`GetSessionSnapshot` + `HandleConsultEvent` 回调
- **依赖的下游接口**：无（完全独立，仅依赖 MySQL `hospital_record`）
- **验收标准**：重复消费同一事件不产生脏数据；开完处方落库后，再次调用 `GetPatientMedicalRecord` 能立刻读出新沉淀的病历。

#### 业务包 5（可选）：演示 CLI / 简易 Web 前端
- **代码目录**：`cmd/consultcli/`（或独立前端仓库）
- **业务职责**：仅对接网关 `:8080` 的 7 个患者侧 HTTP 接口，串起“开诊预读病历 → 问诊 → 收到检查建议 → 上传检查报告续诊 → 拿到处方 → 一键缴费拿自动化取药码 → 查历史病历”完整可视化演示。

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
