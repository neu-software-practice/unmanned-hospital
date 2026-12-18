# 无人医院 AI 诊疗系统 — 全局架构与分工总纲

> **文档状态**：契约已冻结（v3.5 多模态看诊与预存账目版）
> **技术生态**：Go 1.27 + CloudWeGo（Hertz / Kitex + Thrift）+ MySQL 8.4（`sqlx` + `golang-migrate`）+ Redis 8（`go-redis/v9`）+ Kafka 4.3（KRaft / `franz-go`）+ OpenTelemetry / Jaeger + Prometheus
> **双底座参考**：高并发微服务与单体网关参考 [pay-system](https://github.com/yym108/pay-system)；AI 决策与工具循环参考 [medAgent](https://github.com/neu-software-practice/medAgent)

---

## 0. 3 分钟看懂全局与一人一册导航

### 0.1 一句话说清我们在做什么
构建一个**全程无真人医生、无真人药师介入的 AI 无人医院高并发后端**：
1. **首次建档引导与开诊必预读病历**：未建档新患者首次使用仅提示 1 次完善过敏史/慢病（显式点保存才上传服务器）；开诊时后端自动拉取已存档案、过敏史与历史诊断注入 AI；
2. **多模态图文问诊 + FSM 强约束**：患者可上传患处照片或纸质化验单图片（Docker 本地共享卷隔离大文件，RPC/Redis/Kafka 仅流转轻量 `IMG_xxx`），由有限状态机按阶段锁死大模型工具调用；
3. **三条标准化处置出口与自由预存账目**：
   - **出口 A（建议线下检查）**：出检查建议单挂起；患者跨小时拍照传化验单或填指标即可恢复记忆续诊；
   - **出口 B（开方 + 预存自动扣款 / 自由补差价 + 模拟取药与双退）**：AI 查药房真实规格开方 → 若钱包开启**自动扣款**且预存够，**当轮自动扣款直出取药码 `PICK-xxxxxx`**；否则支持自由选“余额抵扣+补差价 / 直接全额付 / 先充值”；支持前端**模拟发药机刷码取药**（取药后锁死退单），以及**手动退预存余额**与**未取药订单原路拆分退药退钱**；
   - **出口 C（仅需医嘱）**：无需用药时直接输出诊断结论与居家护理医嘱完结；
4. **图文病历自动沉淀闭环**：全过程图文对话与最终诊断通过 Kafka 异步归档回病历库，下次就诊自动预读。

### 0.2 一张图看懂系统结构（1 个网关大门 + 4 个核心房间）

```text
                       [ 患者端 / consultcli 演示端 ]
                                  │
                                  ▼
                  ┌───────────────────────────────┐
                  │   1. gateway (统一大门/网关)   │  ← 架构组负责（鉴权/限流/快慢舱壁隔离）
                  └───────┬───────┬───────┬───────┘
          ┌───────────────┘       │       │       └───────────────┐
          ▼                       ▼       ▼                       ▼
┌───────────────────┐ ┌──────────────────┐ ┌──────────────────┐ ┌───────────────────┐
│  2. consult       │ │  3. pharmacy     │ │  4. billing      │ │  5. record        │
│  AI 无人看病大脑   │ │  无人药房与取药   │ │  轻量实时缴费     │ │  病历与报告档案室  │
│  · 问诊 + 诊断     │ │  · 读:纯Redis缓存 │ │  · 处方幂等建单   │ │  · 开诊前预读病历  │
│  · FSM 锁死工具    │ │  · 写:DB扣库存    │ │  · 调三方当场结算 │ │  · 跨小时快照恢复  │
│  · 过敏/库存硬校验 │ │    发自动化取药码 │ │  · 缺货自动退款   │ │  · Kafka 异步归档  │
└───────────────────┘ └──────────────────┘ └──────────────────┘ └───────────────────┘
```

### 0.3 组员与 Coding Agent 认领索引表（每人只读 2 份文档即可闭门开工）

| 角色 / 认领模块 | 你的专属独立开发手册 | 必读公共接口契约（SSOT） | 你的严格代码目录边界 |
|---|---|---|---|
| **架构组（队长）** | [`infra/gateway-and-resilience.md`](./infra/gateway-and-resilience.md)<br>[`infra/pharmacy-redis-cache.md`](./infra/pharmacy-redis-cache.md)<br>[`infra/loadtest-and-chaos.md`](./infra/loadtest-and-chaos.md) | [`cross-service-interface-spec.md`](./cross-service-interface-spec.md) 全文 | `cmd/{gateway,pharmacy}/`、`service/gateway/`、`service/pharmacy/{cache,biz/reader.go,handler}/`、`service/consult/store/`、`migrations/pharmacy/000001_*`、`pkg/`、`idl/`、`deploy/`、`test/` |
| **业务模块 1：AI 诊疗大脑** | **[`modules/consult.md`](./modules/consult.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.4`、`§4.3~§7`） | `service/consult/{openaicompat,engine,fsm,biz,handler}/`、`cmd/consult/` |
| **业务模块 2：无人药房写侧** | **[`modules/pharmacy.md`](./modules/pharmacy.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.2`、`§5~§7`） | `service/pharmacy/{dal,biz/dispense.go,biz/admin_writer.go}/`、`migrations/pharmacy/000002_*`、`cmd/seed-drugs/` |
| **业务模块 3：预存账目与缴费** | **[`modules/billing.md`](./modules/billing.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.3`、`§4.3~§7`、`§8.2~§8.3`） | `service/billing/`、`cmd/billing/`、`cmd/pay-mock/`、`cmd/seed-billing/`、`migrations/billing/` |
| **业务模块 4：电子病历归档** | **[`modules/record.md`](./modules/record.md)** | `cross-service-interface-spec.md`（`§1~§2`、`§3.4~§3.5`、`§4~§7`） | `service/record/`、`cmd/record/`、`migrations/record/`、`cmd/seed-records/` |
| **业务模块 5：交互前端/终端** | **[`modules/client.md`](./modules/client.md)**<br>[`frontend-user-flow.md`](./frontend-user-flow.md) | `cross-service-interface-spec.md`（`§5.2`、`§6~§8`） | 前端目录（或 `cmd/consultcli/`） |

---

## 1. 五条架构红线

1. **双核交付，其余从简**：紧扣**高并发微服务韧性（技术性）**与**AI 无人诊疗全链路顺畅运行（创意性）**两大核心交付点，非核心边缘流程一律从简，拒绝过度设计。
2. **FSM 锁死大模型工具调用**：高看大模型医学推理能力，工程侧聚焦**确定性预读病历 + 按状态裁剪可用 Tools + 处方库存/过敏史强校验**。
3. **高频读缓存绝不回源 DB（Fail-Fast）**：药房规格/余量读链路与会话状态依托 Redis 维护；**Redis 宕机、超时或重启未预热完成时直接快速失败返回 `50301`，绝不退回查 MySQL**（读库 QPS 恒为 `0`）。
4. **轻量实时缴费，拒绝重型记账**：仅做“幂等建单 → 实时三方扣款 → 药房原子扣库存出取药码 / 缺货自动原路退款”，不引入复式记账、分账与 T+1 对账。
5. **一包一库 + 接口注入零耦合**：严禁跨服务直连他人 MySQL 库；高并发底层中间件全部由架构组封装为纯 Go 接口注入，业务组单测 100% 离线 Mock。

---

## 2. 微服务拓扑、端口与目录结构

### 2.1 全链路架构拓扑图

```mermaid
flowchart LR
    Client["患者端 / consultcli"] -->|"HTTP :8080"| GW["gateway (:8080/:8090/:6060) 鉴权 · 限流 · 快慢舱壁"]
    Admin["药房运维管理端"] -->|"HTTP :8090"| GW

    GW -->|"Kitex RPC (慢池 15s)"| CON["consult (:8881/:6061) AI无人诊疗 · FSM强约束"]
    GW -->|"Kitex RPC (管理 2s/30s)"| PHA["pharmacy (:8882/:6062) 无人药房 · 读纯Redis / 写DB扣库存"]
    GW -->|"Kitex RPC (快池 500ms/支付8s)"| BIL["billing (:8883/:6063) 轻量实时缴费 · 三方当场结算"]
    GW -->|"Kitex RPC (快池 500ms)"| REC["record (:8884/:6064) 电子病历 · 跨小时快照 · 异步归档"]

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
```

### 2.2 服务端口规划

| 服务 / 进程 | 业务端口 | 运维探针/Metrics 端口 | 说明 |
|---|---:|---:|---|
| `gateway` | `:8080`（患者口）/ `:8090`（管理口） | `:6060` | 统一 HTTP JSON 入口、双层限流、快慢连接池隔离 |
| `consult` | `:8881`（Kitex TTHeader） | `:6061` | AI 无人诊疗大脑，无本地 DB |
| `pharmacy` | `:8882`（Kitex TTHeader） | `:6062` | 读侧纯 Redis 熔断防击穿；写侧 MySQL 扣库存 + Outbox Lua 同步 |
| `billing` | `:8883`（Kitex TTHeader） | `:6063` | 轻量缴费订单状态机，联动 `pay-mock` 与 `pharmacy` |
| `record` | `:8884`（Kitex TTHeader） | `:6064` | 电子病历预读、跨小时快照恢复、消费 `consult.events` 归档 |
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
│   ├── pay-mock/           # [模块3] 独立模拟三方支付渠道 (:9080)
│   ├── seed-drugs/         # [模块2] 幂等初始化 hospital_pharmacy 标准药品库
│   ├── seed-billing/       # [模块3] 幂等初始化 hospital_billing 测试患者预存钱包 (P10001 ¥500 / P10002 ¥10)
│   ├── seed-records/       # [模块4] 幂等初始化 hospital_record 测试患者档案 (P10001/P10002)
│   └── consultcli/         # [模块5] 命令行/前端看病演示终端
├── idl/                    # [架构组冻结] base / consult / pharmacy / billing / record.thrift
├── kitex_gen/              # [自动生成] Kitex RPC 代码
├── migrations/
│   ├── pharmacy/           # [架构组 000001_outbox；模块2 000002_pharmacy]
│   ├── billing/            # [模块3] hospital_billing 迁移 SQL
│   └── record/             # [模块4] hospital_record 迁移 SQL
├── pkg/                    # [架构组] 公共基础库 (errno / idgen / contract / drugcatalog / breaker / redislock 等)
├── service/
│   ├── gateway/            # [架构组] 单体网关实现
│   ├── consult/            # [架构组负责 store/；模块1负责 openaicompat,engine,fsm,biz,handler]
│   ├── pharmacy/           # [架构组负责 cache,biz/reader.go,handler；模块2负责 dal,biz/dispense.go,admin_writer.go]
│   ├── billing/            # [模块3] 缴费单状态机与渠道客户端
│   └── record/             # [模块4] 病历预读与 Kafka 事件幂等归档
├── deploy/                 # [架构组] Docker Compose / Prometheus / Jaeger / Redis(volatile-lru) / Kafka
├── test/                   # [架构组] load/ (k6 压测) 与 chaos/ (C-01~C-05 混沌脚本)
└── docs/                   # 按架构层级拆分的模块化工程文档（见第 3 节）
```

---

## 3. 按架构拆分的文档地图

- **唯一跨服务契约与前端全流程（全员准绳）**：
  - [跨业务接口规范（SSOT 契约 · v3.5）](./cross-service-interface-spec.md)
  - [前端视角全功能使用流程与 AI 状态机映射规范](./frontend-user-flow.md)
- **架构底座分册（`docs/infra/` · 架构组核心域）**：
  - [单体网关、流量治理与公共底座规范](./infra/gateway-and-resilience.md)
  - [药房 Redis 缓存与高并发一致性堡垒设计](./infra/pharmacy-redis-cache.md)
  - [高并发压测与混沌演练验收规范](./infra/loadtest-and-chaos.md)
- **业务模块独立开发手册（`docs/modules/` · 业务组一人一册）**：
  - [业务模块 1：AI 无人诊疗大脑与 FSM 决策引擎（`consult`）](./modules/consult.md)
  - [业务模块 2：无人药房写侧、防超卖扣库存与取药码（`pharmacy`）](./modules/pharmacy.md)
  - [业务模块 3：轻量实时缴费与模拟支付渠道（`billing` + `pay-mock`）](./modules/billing.md)
  - [业务模块 4：电子病历预读、跨小时快照与归档中心（`record`）](./modules/record.md)
  - [业务模块 5：患者全链路交互演示端（`consultcli` / 前端）](./modules/client.md)

---

## 4. 团队人员分配与三阶段里程碑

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
