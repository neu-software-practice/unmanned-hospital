# unmanned-hospital · 无人医院 AI 诊疗与智能协同高并发微服务系统

> **仓库定位：纯后端项目。** 正式患者端、医生端和管理端前端在独立仓库开发，只通过 [OpenAPI 3.1](docs/api/openapi.yaml) 定义的 HTTP API 与本项目交互。本仓库的 `frontend/` 仅用于接口冒烟和交互参考，不是正式前端交付物。后端开发统一遵守[后端开发与接口书写规范](docs/standards/backend-development.md)。

> **新加入的 Go 后端组员看这里**：
> 1. 先读 **[⚡ 组员上手指南（CRUD + AI 看病流程）](docs/crud-onboarding.md)** 与 **[工程红线 AGENTS.md](AGENTS.md)**；
> 2. 离线开发无需启动 Docker，直接跑 `make lint && make test`；
> 3. 正式前端从 [API 接入指南](docs/api/README.md) 和 [OpenAPI 3.1](docs/api/openapi.yaml) 开始，**仓库根目录的 `/frontend` 仅供冒烟测试**。

基于 Go 生态（CloudWeGo Hertz / Kitex + Thrift + MySQL + Redis + Kafka）构建的**双擎智能医疗高并发微服务系统**：
- **双端独立登录与全景病历预读**：患者端（`/patient`）与医生工作台（`/doctor`）独立账号鉴权；新客首次引导完善过敏/慢病（纯手动保存）；开诊自动拉取过敏史与全部过往就诊记录（自动注入 AI 上下文或供医生穿透浏览）。
- **AI 极速自诊 + AI“主攻领域 × 实时空闲度”智能分诊真人坐诊**：患者先说明哪里不舒服（支持上传患处图与化验单图），既可走 **AI 极速无人多轮问诊**，也可由 AI 按医生主攻领域与 Redis 实时在诊负载智能分配**真人医生 1 对 N 多会话并发坐诊**（医生工作台 4 大功能按钮无缝替换 AI 决策引擎，100% 共用后端护栏）。
- **预存钱包统一结算 + 药房纯 Redis 缓存防击穿**：药房读链路纯查 Redis（4 层 Fail-Fast 零回源 DB + 版本号 Lua + Outbox 一致性）；药费与检查费以 `MEDICATION`/`EXAMINATION` 订单共用支付、取消、退款接口。药品开方支持**预存钱包自动扣款当场吐出取药码 `PICK-xxxxxx`**（或自由选余额抵扣补差价 / 直接全额付）、模拟发药机刷码取药，以及未取药退单回库；检查费无取药码、不可取药，仅检验科受理前可退款，退款后撤销检查。
- **普通住院系统与智能体分层**：普通住院 P0 已落库预入院、床位、CPOE、护理、临床流程、文书、medicalrecordassistant 权威计价与本地结算、billing 轻量总账支付退款、出院、归档和终末/纠错源码；独立 `medicalrecordagent` 已实现首期任务、授权、审核、停止和恢复闭环，当前只开放只读/草稿与普通护理任务分发。

> **当前状态（2026-12-26）**：普通住院 P0 功能基线保持通过，病历助手首期独立执行层已实现患者/医生只读与草稿、管理员单病区普通护理任务持续授权、L1/L2 审核、停止接管、租约恢复和死信。床位写入、医嘱、给药、签署、归档和权限修改等其他住院写能力尚未开放。完整事实见[项目当前状态](docs/project-status.md)。

---

## 本地开发（当前开发版）

本轮院内导航、地点介绍与本次就诊卡片更新后，旧库升级和全新初始化请先看[拉取更新后的数据库升级、重建与启动说明](docs/navigation-update-startup.md)。其中列出新增表、完整导航快照、备份与导入顺序，以及三端重新编译和验收步骤。

当前已接入统一网关、在线诊疗、药房、billing、record、普通住院核心、既有文书 AI、独立病历助手执行层、模拟支付、门诊导诊预约、检查调度和导航服务，并提供数据库迁移、演示数据和联调页面。住院核心仍与既有文书 AI 共用在 `medicalrecordassistant` 服务中；分诊和门诊处方由其他智能体负责。

需要 Go 1.27、Make、OpenSSL、Docker Compose v2.20+（冒烟页需 Node.js 22.12+；本地跑 `make lint` 需安装 `golangci-lint v2`，如 `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0`）。生成代码已纳入仓库，首次运行无需安装 Kitex CLI。

```bash
make lint       # golangci-lint v2 静态检查（含 depguard/gosec/noctx/forbidigo）
make test       # 全量 Go 离线单测 (-race)、IDL 契约比对与短事务 AST 门禁（无需 Docker）
make up         # 编译并启动本地全栈（含 Java ai-triage 与检查调度），自动建表、基础 Seed、导航演示数据与药房 Redis 预热
make smoke      # 全链路集成冒烟（鉴权/传图/医生看图/过敏拦截/自动扣预存/取药/补差价退单/Kafka归档）
make down       # 停止本项目容器，保留 MySQL 和媒体卷
```

- 默认本地演示账号（密码均为 `123456`，由 `make up` 自动写入）：患者 `patient`（对应原患者 ID `P10001`，余额 ¥500，青霉素过敏）、`patient_li`（余额 ¥10）；医生 `doc_zhang`（全科/呼吸）、`doc_li` / `doc_zhao`（皮肤科）、`doc_wang`（消化内科）。
- 冒烟页面联调：在 `frontend/` 执行 `npm ci && GATEWAY=http://127.0.0.1:${GATEWAY_PORT:-8080} npm run dev`，浏览器分别打开 `/patient`（患者端）与 `/doctor`（医生工作台）；也可执行 `npm test` 运行前端单测。
- 环境变量遵循[环境变量契约](docs/cross-service-interface-spec.md#11-m1-应用环境变量契约)，按服务通过 `pkg/config` 的 `LoadGateway` / `LoadConsult` / `LoadPharmacy` / `LoadBilling` / `LoadRecord` / `LoadMedicalRecordAssistant` / `LoadMedicalRecordAgent` / `LoadPayMock` 读取。首次 `make up` 会在 `deploy/.env.local` 生成本机专用的随机 JWT 密钥和管理令牌，后续启动复用。默认 demo profile 下，`make up` 重建 ai-triage 时会幂等更新导航演示种子和成本快照；只更新代码后重跑 `make up` 即可同步导航数据。Compose 的独立导航 seed 容器默认 `auto`，只在导航表为空时运行；`EXAM_INIT_NAVIGATION_DEMO=false` 关闭它，`true` 强制 upsert；非 demo 部署需要用 `true` 更新演示图。上述初始化只适用于本项目演示地图。如需配置真实大模型（`LLM_BASE_URL` / `LLM_API_KEY` / `LLM_MODEL`）或覆盖其他配置，复制 [deploy/.env.example](deploy/.env.example) 为 `deploy/.env`。导航语音识别在同一文件填写 `NAVIGATION_STT_URL`、`NAVIGATION_STT_API_KEY` 和 `NAVIGATION_STT_MODEL`；`make up` 会加载导航语音 Compose 配置并传给 `exam-scheduling`。真实 API Key 只填本地被忽略的 `deploy/.env`，不要提交密钥。
- `make up` 默认包含检查调度与导航服务，沿用同一个 `hospital_triage` 库且不发布 8891。初始化按原 ai-triage → 导航表 → 导航演示数据 → 检查表 → 检查服务健康 → 网关的顺序执行；网关与 ai-triage 共用 `EXAM_SCHEDULING_HTTP_URL` 和 `EXAM_SCHEDULING_INTERNAL_TOKEN`。demo profile 下的导航图在每次 ai-triage 启动时幂等 upsert，保证更新代码后重新 `make up` 可同步快照；`demo-exams.sql` 中的演示检查任务仍默认不导入、也不会自动开始，需要时按[检查调度与三维导航接入](docs/exam-journey-integration.md#数据准备)为专用演示患者手工导入。
- 8080 被占用时，先执行 `export GATEWAY_PORT=18080` 再运行上述命令。修改服务后重新运行 `make up` 即可重建应用容器。
- 门诊导诊、号源与预约接口和模型配置见[门诊模块手册](docs/modules/ai-triage.md)。
- [端口表](docs/architecture.md#22-服务端口规划)中的 6060～6065 提供 `/livez`、`/readyz`、`/metrics`。本地可查看 [Prometheus 目标](http://127.0.0.1:9090/targets) 和 [Jaeger](http://127.0.0.1:16686)。
- MySQL 首次启动通过 [init.sql](deploy/init.sql) 建立独立业务库和同名模块账号。默认凭据仅限本机开发。Kafka 在宿主机使用 `127.0.0.1:9092`，容器内使用 `kafka:29092`，启动时幂等创建 `consult.events`。
- 契约变更须同步更新 [接口规范](docs/cross-service-interface-spec.md) 与 `idl/`，执行 `make generate` 并一同提交 `kitex_gen/`。Kitex 为避免命名冲突将 Go 方法生成为 `SubmitExamResult_`、结构体生成为 `ExamItemResult_`，Thrift 原名不变。
- `pkg/drugcatalog.All()` 返回 30 条独立的联调样例。规格、价格、库存与过敏标签均为模拟数据，不能用于临床判断。

## 五端联合演示

使用同一版本的前端与后端。医生默认只读库存，按需在 `deploy/.env` 设置 `INVENTORY_MANAGER_IDS=DOC_001` 为演示医生张文远开放调整权限。多名医生用逗号分隔。检验科、药房和取药端分别配置 `LAB_TOKEN`、`PHARMACY_TOKEN`、`DISPENSER_TOKEN`，每项使用独立的随机值，例如分别执行 `openssl rand -hex 32`。未配置的终端不开放接口。仅在对应工作站输入凭据，勿将其写入前端构建变量。

后端执行 `make up`。在配套前端仓库根目录执行 `bash scripts/dev-clinic.sh`，需要 Bash 4.3+ 和 npm。首次运行会为缺少工具的子工程安装依赖。已安装旧版依赖的患者端升级后需在 `patient-frontend` 执行一次 `npm ci`。脚本退出时会关闭本次启动的前端服务，保留后端和数据卷。

| 本地入口 | 登录及验收 |
| --- | --- |
| 患者端 http://127.0.0.1:5177/ | `patient`，查看就医动态、挂号、预问诊、检查、门诊缴费（药费与检查费）、取药码与随访 |
| 医生端 http://127.0.0.1:5178/doctor/ | `doc_zhang`，查看线上与线下工作台、申请检查、阅报告、撤方重开及库存 |
| 检验科 http://127.0.0.1:5176/ | 检验科凭据，受理缴费后的申请并发布报告 |
| 药房 http://127.0.0.1:5179/ | 药房凭据，核对待取药清单与取药码 |
| 自助取药端 http://127.0.0.1:5180/ | 取药端凭据，摄像头扫码、扫码枪或手输取药码，二次确认模拟发药 |

手机二维码仅含取药码，应视为取药凭证。取药码由患者端本地生成二维码，不发送第三方。摄像头需要浏览器权限与本机或 HTTPS 环境。演示不涉及真实支付或发药硬件。详见[接口指南](docs/api/README.md)和[门诊模块](docs/modules/ai-triage.md)。

### 统一流程运行验收

在仅用于本地演示的环境执行 `make up` 后，可用 `test/joint_workflow.py` 通过真实 HTTP 接口验收预约、报到、叫号、过号重排、接诊、开单缴费、正式检查导航与检验科采样发布流程。脚本不会读取 `.env`，运行时需要提供 `GATEWAY_PORT` 和 `LAB_TOKEN`；本地 `LAB_TOKEN` 位于 `deploy/.env`，不要将其打印到终端或日志。可选参数 `DOCTOR_USERNAME`、`DOCTOR_PASSWORD` 必须成对提供，否则尝试文档中的本地演示医生。

```bash
export GATEWAY_PORT=8080
export LAB_TOKEN="<从 deploy/.env 读取，勿输出>"
python3 test/joint_workflow.py
```

脚本每次运行都会注册一名新患者，成功预约时会占用当天号源，并继续生成门诊接诊、检查单和病历记录，不会自动清理；不要在生产或共享环境运行。候选医生有未结束叫号队列或当天无可用号源时，脚本会停止，避免干扰其他患者。

可按需设置两个验收开关，且允许同时启用：`EXAM_AUTO_TEST=1` 验收检查单自动建单与撤销、余额自动扣款、旧缴费入口幂等重试、自动扣款退款及账户恢复；`EXAM_REFUND_TEST=1` 验收检查费余额与渠道混合支付、受理前退款及检查与导航任务撤销、受理后伪造退款被拒绝。历史未付款检查仅补建统一计费单，不会自动扣款；历史 `SIM_` 收据只读。

## 文档体系导航（按架构结构分册 · v3.8）

> **汇报展示首推入口**：**[📊 项目结构与核心流程展示简报（3 分钟图文汇报版）](./docs/project-showcase.md)**
> **组员开发首推入口**：**[⚡ 组员上手指南（业务 CRUD 与 AI 看病调用）](./docs/crud-onboarding.md)** · **[仓库工程硬规则（AGENTS.md）](./AGENTS.md)**

### 1. 全局总纲、唯一接口契约（SSOT）与双端交互全流程
- **[项目当前状态](./docs/project-status.md)**：按代码、需求、演示边界和未实现能力列出截至 2026-12-25 的真实状态。
- **[基础住院全流程系统需求（患者/管理员/医生三端 API）](./docs/inpatient-system-requirements.md)**：覆盖预入院到归档、护士站、病房医生/排班、医护与护理等级、病区标准、CPOE/给药输液、检查检验、会诊、手术麻醉、输血、院感、不良事件、耗材、分病区收费、工作量统计及验收场景。
- **[全局架构与分工总纲](./docs/architecture.md)**：3 分钟全局速览、微服务拓扑、架构红线、Monorepo 目录树与 **组员/Coding Agent 认领索引表**。
- **[后端开发与接口书写规范](./docs/standards/backend-development.md)**：纯后端边界、微服务职责、OpenAPI/IDL 落点、目录、数据库、测试与提交规则。
- **[跨业务接口规范（SSOT 唯一契约）](./docs/cross-service-interface-spec.md)**：RPC 调用矩阵、5 份冻结版 Thrift IDL、Kafka `consult.events` 6 类强类型 Payload、公共 `pkg` Go 签名、双角色 JWT 鉴权与对外 HTTP 契约。
- **[双端独立登录前端全功能流程与状态机映射](./docs/frontend-user-flow.md)**：`/patient` 与 `/doctor` 界面骨架、智能分诊与多病人并发坐诊动线图、状态机 ↔ 双端 UI 1:1 对照表。

### 2. 高并发架构底座分册（`docs/infra/` · 架构组核心域）
- **[单体网关、流量治理与公共底座规范](./docs/infra/gateway-and-resilience.md)**：双角色无状态 JWT 鉴权、共享媒体卷隔离、双层限流、快慢 RPC 舱壁隔离（Bulkhead）与医生活跃并发队列底座。
- **[药房 Redis 缓存与高并发一致性堡垒设计](./docs/infra/pharmacy-redis-cache.md)**：`volatile-lru` 防误淘汰、单调版本号 Lua CAS 覆盖、同事务 Outbox 快慢双通道同步、4 层 Fail-Fast 零回源 DB 与冷启动限流预热。
- **[高并发压测与混沌演练验收规范](./docs/infra/loadtest-and-chaos.md)**：`C-01 ~ C-05` 压测与 Redis 强杀/空库冷启动/百人抢购防超卖量化验收标准。

### 3. 业务模块独立开发手册（`docs/modules/` · 组员一人一册闭门开发）
- **[业务模块 1：AI 诊疗大脑、智能分诊与真人坐诊编排引擎（`consult`）](./docs/modules/consult.md)**
- **[业务模块 2：无人药房写侧、防超卖扣库存、退药回库与核销（`pharmacy`）](./docs/modules/pharmacy.md)**
- **[业务模块 3：预存钱包账目、药费与检查费统一结算、模拟支付（`billing` + `pay-mock`）](./docs/modules/billing.md)**
- **[业务模块 4：双端独立认证、医生信息库与图文病历归档中心（`record`）](./docs/modules/record.md)**
- **[参考客户端交互（非正式前端交付物）](./docs/modules/client.md)**
- **[业务模块 6：当前住院核心与既有文书 AI 实现（`medicalrecordassistant`）](./docs/modules/medical-record-assistant.md)** · [普通住院系统需求](./docs/inpatient-system-requirements.md) · [病历助手智能体需求](./docs/medical-record-assistant-agent-requirements.md) · [AI Prompt 规范](./docs/modules/medical-record-assistant-ai-prompts.md) · [备份与数据保护](./docs/modules/medical-record-assistant-operations.md)

---

## 参考底座

- 微服务高并发骨架与单体网关：[pay-system](https://github.com/yym108/pay-system)
- AI 决策与工具循环底座：[medAgent](https://github.com/neu-software-practice/medAgent)

Windows 构建与启动的可复用命令见 [Windows 构建指南](docs/build-and-start-windows.md)。`make up` 不再自动生成演示业务数据。
