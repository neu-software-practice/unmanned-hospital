# 无人医院 AI 诊疗系统 — 跨业务接口规范（SSOT 契约 · v3.7）

> **文档定位**：**服务间 RPC 与事件契约**（对外 HTTP 以 [OpenAPI](api/openapi.yaml) 为准），供各业务组及各自 Coding Agent 直接对照实现与 Mock 联调。
> **适用范围**：`gateway`、`consult`、`pharmacy`、`billing`、`record`、`ai-triage`、`pay-mock` 以及 `medicalrecordassistant` 之间的同步 RPC、内部 HTTP、异步 Kafka 事件、Go 内部注入接口、双端独立 JWT 鉴权与对外 HTTP API。
> **关联总纲**：[全局架构与分工总纲](./architecture.md) · **双端交互动线**：[患者端与医生工作台全功能流程](./frontend-user-flow.md)
> **架构底座分册**：[网关治理](./infra/gateway-and-resilience.md) / [药房 Redis 缓存一致性](./infra/pharmacy-redis-cache.md) / [压测混沌](./infra/loadtest-and-chaos.md)
> **业务模块手册**：[1. consult](./modules/consult.md) · [2. pharmacy](./modules/pharmacy.md) · [3. billing](./modules/billing.md) · [4. record](./modules/record.md) · [5. client](./modules/client.md) · [6. medicalrecordassistant](./inpatient-system-delivery.md)

---

## 1. 跨服务通信总则（全员必守 5 条铁律）

1. **业务错误走 `BaseResp`，系统故障走 `error`**：
   - 业务可预期失败（账号密码错、参数错、库存不足、余额不足、会话并发冲突、Redis 熔断 `50301`）一律**正常返回 Response 并在 `BaseResp{Code, Msg}` 中填错误码，RPC 函数返回 `err = nil`**。
   - 仅网络断连、序列化失败、未捕获异常或超时才由 Kitex 返回 `err != nil`。
2. **数据口径硬统一**：
   - **金额**：一律用人民币**分**（`i64`），字段名必须带 `_cents` 后缀，**严禁 `double`/`float`**。
   - **时间**：RPC 与 Kafka 统一用 **Unix 毫秒时间戳（`i64`，后缀 `_at_ms`）**；外部检查报告日期字符串统一 `YYYY-MM-DD`。
   - **ID 前缀规范**（由 `pkg/idgen` 生成）：患者 `P`、医生 `DOC_`、会话 `SES_`、处方 `RX_`、缴费单 `ORD_`、事件 `EVT_`、检查报告 `RPT_`、上传图片 `IMG_`、账目流水 `LDG_`、提现退钱单 `WDR_`、取药码 `PICK-`（6 位大写字母数字，如 `PICK-8A9K2M`）。
   - **多媒体文件禁入 RPC / Redis / Kafka**：患者上传图片统一由网关落盘至 Docker 本地共享卷 `/data/hospital-media`（`consult` 只读挂载），跨服务仅传递轻量 `media_id`（`IMG_xxx`）字符串。
3. **双角色无状态 JWT 鉴权与公共上下文透传**：
   - 患者端（`/patient`）与医生工作台（`/doctor`）使用**两套独立登录接口与独立 JWT 角色声明**（`role="PATIENT"` vs `role="DOCTOR"`）；网关纯内存 HMAC 验签后通过 Kitex `TTHeader` `metainfo` 透传 `traceparent`、`x-request-id`、`x-patient-id` / `x-doctor-id` 及超时 Deadline，并强制覆盖下游 RPC 请求体中的身份 ID。
4. **幂等性要求**：所有**写类 RPC** 与 **Kafka 消费**必须天然幂等（见下表幂等键），重复调用不得产生重复扣款、重复充值、重复扣/退库存或重复落库。
5. **严禁跨库直连**：任何服务禁止连接其他服务的 MySQL 数据库；跨业务数据获取一律走本规范定义的 RPC 或 Kafka 事件。
6. **严禁事务内发起网络调用（保持短事务）**：任何服务在持有 MySQL 事务期间禁止发起 Kitex RPC、HTTP、Redis、Kafka 等网络 I/O（由 `test/short_tx_test.go` 自动校验）；Kafka 消费遇到不可恢复消息或超过重试上限时统一投递至死信主题 `consult.events.dlq` 并触发指标/日志报警，严禁毒丸消息永久阻塞分区。

---

### 1.1 M1 应用环境变量契约

现有 Go 入口统一通过 [`pkg/config`](../pkg/config/config.go) 读取配置。Spring Boot 门诊服务读取下表中对应的环境变量。新增配置时同步更新本表、[Compose](../deploy/docker-compose.yml)、[覆盖示例](../deploy/.env.example) 和 [配置检查](../test/compose_test.go)。

| 服务 | 监听地址 | 数据源及其他配置 | 下游地址 |
|---|---|---|---|
| gateway | `HTTP_ADDR`、`ADMIN_ADDR`、`OPS_ADDR` | `JWT_SECRET`、`ADMIN_TOKEN`、`DISPENSER_TOKEN`、`PHARMACY_TOKEN`、`LAB_TOKEN`、`INVENTORY_MANAGER_IDS`、`MEDIA_DIR`、`TRIAGE_INTERNAL_TOKEN`、`SCHEDULE_ADMIN_USERNAME`、`SCHEDULE_ADMIN_PASSWORD_HASH` | `CONSULT_ADDR`、`PHARMACY_ADDR`、`BILLING_ADDR`、`RECORD_ADDR`、`MEDICALRECORDASSISTANT_ADDR`、`TRIAGE_HTTP_URL`、`EXAM_SCHEDULING_HTTP_URL` |
| consult | `RPC_ADDR`、`OPS_ADDR` | `REDIS_ADDR`、`KAFKA_BROKERS`、`MEDIA_DIR`、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL` | `PHARMACY_ADDR`、`BILLING_ADDR`、`RECORD_ADDR` |
| pharmacy | `RPC_ADDR`、`OPS_ADDR` | `MYSQL_DSN`、`REDIS_ADDR` | — |
| billing | `RPC_ADDR`、`OPS_ADDR` | `MYSQL_DSN`、`KAFKA_BROKERS` | `PHARMACY_ADDR`、`PAY_MOCK_BASE_URL` |
| record | `RPC_ADDR`、`OPS_ADDR` | `MYSQL_DSN`、`KAFKA_BROKERS`、`KAFKA_GROUP_ID`、`MEDICALRECORDASSISTANT_IMPORT_TOKEN` | — |
| medicalrecordassistant | `RPC_ADDR`、`OPS_ADDR` | `MYSQL_DSN`、`RECORD_IMPORT_TOKEN`、`MEDICALRECORDASSISTANT_LLM_*`（文书生成）、`MEDICALRECORDASSISTANT_QC_LLM_*`（独立 AI 质控） | `RECORD_ADDR` |
| pay-mock | `HTTP_ADDR` | — | — |
| ai-triage（Spring Boot） | `TRIAGE_HTTP_PORT`，默认 `8890`（容器内） | `TRIAGE_DB_URL`、`TRIAGE_DB_USER`、`TRIAGE_DB_PASSWORD`、`TRIAGE_INTERNAL_TOKEN`、`EXAM_SCHEDULING_INTERNAL_TOKEN`、`TRIAGE_LLM_BASE_URL`、`TRIAGE_LLM_API_KEY`、`TRIAGE_LLM_MODEL`、`TRIAGE_VISION_URL`、`TRIAGE_VISION_API_KEY`、`TRIAGE_VISION_MODEL`、`TRIAGE_WECHAT_APP_ID`、`TRIAGE_WECHAT_APP_SECRET` | 外部模型与微信登录 HTTPS API、`EXAM_SCHEDULING_HTTP_URL` |

- 监听端口遵循[架构端口表](architecture.md#22-服务端口规划)。下游 RPC 和 Redis 使用 `host:port`，HTTP 基址带协议。宿主机直跑默认连接回环地址，容器使用 Compose 服务名。媒体目录本地默认 `./data/hospital-media`，容器固定为 `/data/hospital-media`。
- `EXAM_SCHEDULING_HTTP_URL` 与 `EXAM_SCHEDULING_INTERNAL_TOKEN` 同时配置在网关和门诊服务。网关用于患者检查行程与导航转发，门诊服务用于事务外 outbox 投递正式检查任务及队列；令牌只在服务之间使用，不得进入客户端。任一项缺失时对应链路不注册或保持待投递，不影响普通门诊流程。
- Go 服务 `pharmacy`、`billing`、`record` 和 `medicalrecordassistant` 分别使用自己的 MySQL 驱动 DSN。Compose 在插值时使用 `PHARMACY_MYSQL_DSN`、`BILLING_MYSQL_DSN`、`RECORD_MYSQL_DSN`、`MEDICALRECORDASSISTANT_MYSQL_DSN` 分开覆盖，进程内统一映射到 `MYSQL_DSN`。`MEDICALRECORDASSISTANT_INTERNAL_TOKEN` 同时映射到 `record` 的 `MEDICALRECORDASSISTANT_IMPORT_TOKEN` 和病历助手的 `RECORD_IMPORT_TOKEN`，不得传递给正式前端。门诊服务通过 `TRIAGE_DB_URL` 等变量配置本服务的 JDBC 连接。
- 病历助手 AI 文书模型和 AI 质控模型分别默认关闭，只读取各自独立的 `MEDICALRECORDASSISTANT_LLM_*`、`MEDICALRECORDASSISTANT_QC_LLM_*` 配置，不得互相回退。显式启用前必须确认患者数据出域策略；模型调用在数据库事务外执行，生成内容通过证据/引用校验后才创建 `GENERATED` 草稿，AI 质控只产生独立语义缺陷，不能关闭确定性规则或代替医生裁决。
- `KAFKA_BROKERS` 为逗号分隔的地址列表，宿主机默认 `127.0.0.1:9092`，容器默认 `kafka:29092`。消费组默认 `hospital-record`，主题固定为 `contract.ConsultTopic`（`consult.events`）。
- M0 允许鉴权和模型配置留空。M1 启用对应功能前应检查必需配置，禁止使用空密钥签发或验证令牌。配置含凭据，避免整对象写日志。

### 1.2 门诊导诊服务的内部 HTTP 接入

对外接口遵循 [OpenAPI](api/openapi.yaml) 的患者 JWT、下划线字段、响应包体及错误码约定。门诊模块采用 Java/Spring Boot，网关到该服务的 HTTP 是这条接入链路的约定。现有 Kitex 服务继续使用冻结版 IDL。

- 网关为 `/v1/ai-triage` 的已注册方法建立转发。患者路由校验患者 JWT 并生成 `X-Patient-ID`，门诊医生路由校验医生 JWT 并生成 `X-Doctor-ID`。网关传递处理后的 `X-Request-ID` 和追踪上下文，注入服务凭据 `X-Triage-Token`。门诊服务按可信身份校验预约与就诊归属。医生查询档案的授权顺序见下文。
- 小程序用户先按现有联合账号登录并绑定微信。网关通过仅限服务内网的 `/internal/wechat/login` 验证微信登录凭证关联，随后以已绑定的 `patient_id` 签发普通患者 JWT。门诊服务保存微信关联和补充联系资料，账户及医疗档案仍由联合账号和病历服务管理。
- 网关和服务共同配置 `TRIAGE_INTERNAL_TOKEN`，网关还需配置 HTTP 上游基址 `TRIAGE_HTTP_URL`。直接运行原有网关且两项都未配置时，门诊路由不注册。Compose 的门诊服务端口仅在内部网络使用。
- 网关查询超时为 2 秒，常规写入为 5 秒，微信凭证交换为 8 秒，健康顾问为 20 秒，门诊导诊消息和确认为 30 秒。网关不重试这些请求。
- 门诊服务使用自己的 `hospital_triage` MySQL 库。日期按北京时间传递 `YYYY-MM-DD`，时间戳使用 Unix 毫秒。导诊会话编号以 `SES_TRIAGE_` 开头，号源和预约使用本模块的 `SLOT_`、`APPT_` 字符串编号。患者和医生引用继续使用联合项目的 `P`、`DOC_` 编号。
- 手动预约要求客户端提供 `X-Request-ID`，与患者编号一起做幂等。同一次提交重试必须复用原值。导诊确认另以会话约束同一次挂号，取消以预约编号和状态做幂等。数据库事务只执行本地校验、行锁和写入。模型工具调用在事务外完成。
- 门诊预约的状态为 `BOOKED`、`IN_PROGRESS`、`COMPLETED`、`CANCELLED`。就诊当日报到以 `checked_in_at_ms` 表示。门诊接诊独立于在线问诊会话，医生的在线接诊开关不改变门诊队列。
- 患者查号和门诊导诊仅使用已发布且有余号的时段。省略日期时查询北京时间当天及之后 13 天。
- 门诊服务持有线下就诊和正式门诊病历，患者仅能读取本人已签记录。已有演示病历通过 `demo` 标记区分。检查、处方和随访继续从本模块的患者读库获取，跨服务资料通过接口或事件传递，各服务不直接访问其他服务的数据库。

#### 线下接诊的授权与一致性

- 医生通过 `/v1/ai-triage/doctor` 访问本人预约和病历。除 `/chart` 外，网关使用相同 HTTP 方法及路径转发。带药品的签署请求先由网关校验并重新构造处方。查询范围、分页和请求结构见 [OpenAPI](api/openapi.yaml)。导诊确认挂号时留存患者首条陈述供接诊医生核实，门诊就诊不依赖内存中的导诊会话。
- 首次接诊要求预约属于当前医生、当天已报到且尚未取消。以预约编号唯一关联 `ENC_` 前缀的门诊就诊编号。门诊服务在本地短事务内创建就诊、初始病历和在诊状态。已在诊时可跨日恢复。旧 `visit-status` 的 `IN_PROGRESS` 复用开始接诊逻辑，`COMPLETED` 只允许重放已签结果。
- 版本从 0 开始。草稿保存和签署按就诊编号、操作、原版本与归一化正文判定上一次成功写入的重放，`X-Request-ID` 用于请求追踪。过期版本或签署后改写返回 `40901`。签署在同一门诊库事务中完成病历签署、预约结束和患者可见的病历写入。患者病历的 `id` 对应 `encounter_id`，创建时间对应签署时间。
- `GET /v1/ai-triage/doctor/encounters/{id}/chart` 由网关聚合。先以医生身份向门诊服务读取 `GET /v1/ai-triage/doctor/encounters/{id}`，校验就诊编号、医生编号、`IN_PROGRESS` 状态和患者编号。仅使用受信响应中的患者编号调用 `record.GetPatientMedicalRecord`，再次核对返回档案归属。授权失败或就诊已完成时禁止读档案。任一上游失败时不得返回其他患者的数据或伪造空病史。

#### 门诊处方签署与结算回执

1. 门诊处方随病历签署，每次就诊同时最多一张有效处方，撤销后可重开。无药时省略 `rx_items`。带药时，网关从本人就诊详情确定患者，读最新档案并按药品目录向药房查规格。药品、过敏、盒数、库存、医生确认的单价和金额溢出校验通过后，网关生成 `RX_` 编号，把 `rx_items` 替换为内部 `prescription` 对象，包含 `prescription_id`、`total_amount_cents` 和 `items`（下文 OrderItem 的八个字段）。外部签署请求不能指定该对象。已完成就诊的重试使用原处方，门诊服务复核原版本、正文与药品明细。
2. 门诊服务在同一短事务内提交病历、预约、患者副本和 `ai_triage_prescription_outbox`。提交前不访问计费。患者可先看到 `PENDING` 的已签处方。仅网关后台任务凭 `X-Triage-Token`、`X-Request-ID` 使用下列内部 HTTP 接口，均沿用标准响应包，单次超时 3 秒。
3. `POST /internal/outpatient/claim` 无请求体。响应 `data.task` 为空时等待 3 秒再查。有任务时返回 `encounter_id`、`patient_id`、`prescription_id`、`lease_id`、`total_amount_cents` 和 `items`。服务用行锁跳过并发占用，领取租期 30 秒。每次只处理一张处方。
4. 网关先按患者、就诊编号及处方编号调用 `billing.ListOrders`。若已存在同一订单，核对处方、金额和明细后直接关联，退款后也不重新扣款。若无订单，重新检查档案、库存及价格，调用 `CreateAndSettleOrder`。其中 `session_id` 复用门诊编号 `ENC_…`，线上保留 `SES_…`。签署明细存入 `item_details`，与药房发药的 `items` 逐项对应。门诊订单不投递在线会话事件。
5. `POST /internal/outpatient/ack` 携带 `prescription_id`、`lease_id` 和 `status`。建单成功为 `ORDERED` 并带 `order_no`（仅表示订单已关联）。确定不能建单为 `FAILED` 并带 `error_message`。暂时不可用或结果不明为 `RETRY`，按 3 秒起步、最长 60 秒的退避重新领取。过期或不匹配的租约返回 `40901`，相同终态回执可重放。终态和患者病历副本同步写入同一事务。网关重启、超时或回执丢失时，租约到期后按第 4 步恢复。
6. 支付、退款与取药的实时状态以 `billing.GetOrder` 为准。患者可通过 `GET /v1/billing/orders` 分页查本人订单，按 `session_id` 可选过滤。旧订单缺失用量或单价时不按现价补填。已签病历正文不可改写。医生可在原就诊中查询订单状态，撤销处方并重开。未支付及支付失败订单可由患者取消为 `CANCELLED`。

#### 撤方与重开

- 草稿的 `rx_items` 可暂存未填写完整的用法和规格。草稿始终不扣费，签署及重开时由网关重新核价并核对过敏史。
- 撤方以医生本人、就诊编号、版本、当前处方编号和原因校验。网关读取原订单并核对处方与金额，未付或支付失败调用 `CancelOrder`，已付未取药调用 `RefundOrder`，已核销拒绝。处理中的请求须等原订单收敛。确定建单失败且尚无订单时允许撤销。
- 网关将已核实的 `order_status`、`order_no` 随撤销请求发至门诊服务。原处方历史与患者病历副本在同一本地事务内更新。若退款成功后门诊写入失败，使用原请求重试，按最新订单状态继续。重开必须生成新的处方编号。后台任务按具体处方查单并检查 `prescription_filter_applied`，旧计费服务未明确支持筛选时保留任务重试。
- 部署时先更新计费和药房服务，再更新门诊服务与网关。面向客户端的字段以 [OpenAPI](api/openapi.yaml) 为准。

#### 工作站授权与检查回诊

- 取药端、检验科、药房分别使用独立的 `DISPENSER_TOKEN`、`LAB_TOKEN`、`PHARMACY_TOKEN`。缺省关闭对应入口。网关对工作站的 Bearer 凭据做等时比较，按角色和客户端地址限流，禁止将工作站密钥写入页面包。当前检验工作站身份固定为 `LAB_001`，网关注入 `X-Lab-ID`。患者和医生继续使用各自的 JWT。
- 药房服务原生持有待取药队列与发药核销状态（`hospital_pharmacy.dispense_orders`）：药房端 `pharmacy.ListPickupQueue` 仅展示 `READY` 待取药发药单及药品明细（按 `paid_at_ms, order_no` 升序，禁止含取药码及患者标识）；自助发药机与药房人工核销均直调 `pharmacy.RedeemPickup` 预览或确认（药房人工确认还要求订单编号匹配；自助端对外将 `READY` 映射为 `PAID`）。物理核销完成后网关立即返回，并异步调用 `billing.MarkOrderPickedUp` 将总账订单状态收敛为 `PICKED_UP`（计费服务不再承担待取药队列扫描）。两端与患者模拟取药复用同一发药状态；二维码只编码取药码，重复扫码不可再次发药，核销后不可普通退款。
- 住院核心调用药房时必须把 `source` 设为 `INPATIENT`。这类发药单仍使用既有库存扣减和 `CancelDispense` 回库能力，但不得进入患者待取药队列或药房人工取药队列。住院退药足量退回时，住院核心先调用 `CancelDispense`，成功后才记录本地退药事实。
- 医生的库存写入权限由 `INVENTORY_MANAGER_IDS` 逗号分隔名单控制。库存更新要求提供最新 `data_version`，冲突时刷新重试。保留运维管理端的原接口。
- 门诊检查按申请编号独立流转。创建时使用请求编号去重。检查费以 `EXAMINATION` 订单进入计费，请求约束与退款授权见 3.3 节。检验科叫号、受理、采样和发布均使用 `LAB_TOKEN` 并返回同一 Exam DTO；接诊医生用医生令牌确认已阅。未撤销且未阅的申请阻止签署。
- 候诊摘要只在患者确认后入库。门诊医生辅助仅读取本人当前接诊的资料，医生决定是否使用建议。AI 超时不阻止手填。签署时可选七天随访，与病历同事务写入。

#### 门诊叫号与跨端导航

- 患者通过 `GET /v1/ai-triage/appointments/{id}/queue` 读取本人已报到预约的叫号状态，医生通过 `GET /v1/ai-triage/doctor/call-queue` 读取本人北京时间当天已报到患者。队列项统一为 `appointment_id`、`queue_no`、`current_no`、`ahead_count`、`estimated_minutes`、`queue_status`、`called_at_ms`、`location_id`、`location_name`，字段使用 `snake_case`，时间为 Unix 毫秒。`queue_status` 为 `WAITING`、`CALLED`、`SKIPPED`、`IN_PROGRESS` 或 `COMPLETED`。
- 医生可调用 `POST /doctor/appointments/{id}/call` 叫号或重呼、`/skip` 过号、`/requeue` 将过号患者追加到当前时段末尾；三者均无请求体并返回单个队列项。`POST /doctor/call-next` 无请求体且必须携带 `X-Request-ID`，按上下午时段内的报到先后叫下一位；同一请求编号重试返回同一队列项，不重复叫下一位。单医生同一时刻至多一人 `CALLED`，换人必须先过号或开始接诊。叫号可选，开始接诊、保存草稿和签署病历保持原流程。
- 诊室导航只在存在映射时返回目标：`DOC_001` 对应 `demo-1-10` 呼吸内科诊室，`DOC_004` 对应 `demo-1-11` 消化内科诊室，其他医生返回 `location_id=null`、`location_name=null`。患者端直接查看叫号，不建设独立叫号屏；点击导航时进入 `/pages/exam-journey/index?mode=normal&target=<location_id>`，前端须支持 `target` 作为初始导航目标。
- 正式检查任务同样进入 `/v1/ai-triage/journey/view` 等检查行程接口。患者按服务端返回的 `task_id`、`location_id` 和计划版本导航、确认到达；正式任务不得由患者通过 `/journey/completions` 自行完成。完成状态只由检验科 `perform` 或上游任务同步写入。

#### 检验流程、正式任务同步与演示边界

- Exam DTO 保留既有字段，并增加可为空的 `called_at_ms`、`performed_at_ms`，状态增加 `PERFORMED`。患者缴费后状态为 `PAID`，事务内写入 `TASK_SYNC(PENDING)` outbox，提交后在事务外同步调度服务。检验科 `POST /lab/exam-orders/{id}/call` 叫号时保持 `PAID`，只更新 `called_at_ms`，患者从本人检查详情直接看到叫号；`accept` 将状态改为 `ACCEPTED`，`perform` 完成采样并改为 `PERFORMED`，同时写入任务 `COMPLETED` 和队列 `COMPLETED` 事件；`publish` 发布报告并改为 `PUBLISHED`，原接诊医生 `review` 后为 `REVIEWED`。
- 兼容历史检验客户端：`ACCEPTED` 仍可直接 `publish`，服务在同一本地事务补齐 `performed_at_ms` 并安排任务、队列完成事件。患者没有正式采样或完成接口。所有状态迁移和 outbox 写入均在短事务内完成，网络投递只能由提交后的后台任务执行，失败按租约和退避重试。
- 正式任务固定映射为 `source_system=outpatient`，`task_id=exam_id=EXAM_...`，`source_order_item_id=exam_id`，`source_order_id=encounter_id`，`source_registration_id=appointment_id`，患者标识使用原始 `patient_id`。`exam_item_id` 保留 `CBC`、`URINE`、`GLU`、`CRP`、`LIVER`、`RENAL`，并映射 `CT→ct`、`US→ultrasound`；队列 `location_id` 对 CT、US 使用 `ct`、`ultrasound`，其余检验任务使用采血处 `blood`。该链路不依赖 `demo` 开关或演示数据。
- 门诊服务通过 `POST /internal/v1/ai-triage/exam-tasks/sync` 投递任务，通过 `PUT /internal/v1/ai-triage/exam-queues/{taskId}` 投递队列快照，均携带 `X-Internal-Token` 和事件编号作为 `X-Request-ID`。队列条目编号固定为 `JQ_` 加 `UUID.nameUUIDFromBytes(taskId.getBytes(UTF_8)).toString().replace("-","")`，重试沿用同一编号。任务按 `source_system + source_order_item_id` 幂等，迟到事件不得覆盖已完成或已取消终态。
- 原 `GET /v1/ai-triage/exam-queue` 与 `POST /exam-queue/{task_id}/join` 保留为虚构演示入口，不能作为正式检查任务、检验采样完成或患者完成正式任务的依据。演示地图、演示队列和 `journey/restart` 只服务显式启用的演示数据；正式来源必须使用真实任务同步和检查行程链路。

详细部署和业务范围见[门诊导诊与预约模块](modules/ai-triage.md)。

### 1.3 门诊周排班接入提案

- 排班管理员是联合演示的业务角色。网关同时配置 `SCHEDULE_ADMIN_USERNAME` 和 `SCHEDULE_ADMIN_PASSWORD_HASH` 后开放登录及周排班入口，校验 BCrypt 哈希后签发 `SCHEDULE_ADMIN` JWT。排班业务通过 `:8080 /v1/admin/*` 接入，运维通过 `:8090 /admin/*` 接入。正式账号来源、角色及目录访问路径待联合架构评审。
- 网关为排班请求验证角色和账号编号，并注入 `X-Schedule-Admin-ID`、内部服务凭据、请求编号和追踪上下文。医生目录由 `record.ListDoctors` 提供。网关根据科室核对候选医生编号及姓名，再把目录结果交给门诊服务。
- `ai-triage` 保存每科室每周的不可变草稿修订和已发布周表，发布时在本地事务更新同一库中的可预约号源。患者查号及预约继续使用原门诊接口。排班服务使用统一 `doctor_id`，医生档案由 `record` 维护。
- 排班草稿生成可以提交 `locked_assignments`，网关验证锁定医生属于已选候选医生，且日期、半天和号源数处于契约范围。排班服务求解时必须保留这些班次。读取历史版本和差异不会修改排班。恢复历史版本必须传来源版本及当前 `revision`，恢复结果追加为新草稿版本，不回退历史编号，也不自动发布。
- 排班查询、历史版本和差异读取超时 2 秒，草稿生成超时 30 秒，保存、恢复与发布超时 5 秒。网关直接转发排班操作且不重试。草稿保存、恢复和发布按 `revision` 检查并发修改，同版本重复发布返回已有结果。 [排班字段及演示](modules/weekly-scheduling.md) · [OpenAPI](api/openapi.yaml)

---

## 2. 同步 RPC 跨服务调用矩阵（超时 / 重试 / 幂等 / 降级）

| 调用链路 | RPC 方法 | 超时 | 重试策略 | 幂等键 | 关键错误码与调用方必做处理 |
|---|---|---:|---|---|---|
| `gateway -> record`（认证） | `RegisterPatient` / `AuthPatient` / `AuthDoctor` | `1s` | 0 次 | `username` | 校验通过后由网关签发 `PATIENT` 或 `DOCTOR` JWT |
| `gateway -> record`（门诊档案） | `GetPatientMedicalRecord` | `500ms` | 0 次 | 只读 | 前置门诊就诊详情授权查询为 HTTP `2s`，不重试。只允许在诊医生访问 |
| `gateway -> consult`（患者） | `TriageRecommend` | `10s` | **0 次** | 天然幂等 | 结合症状/图片 + 在线医生主攻领域（70%）+ Redis 实时空闲度（30%）返回推荐医生列表 |
| `gateway -> consult`（患者） | `StartSession` / `Chat` / `SubmitExamResult` | `40s` | **0 次** | `session_id` | `AI` 模式同步返回决策；`HUMAN` 模式入医生活跃池立即返 `S_WAIT_DOCTOR`（锁定模式不转 AI） |
| `gateway -> consult`（患者） | `GetLiveSession` | `200ms` | 1 次 | 天然幂等 | 纯读 Redis `SessionStore`（供 `S_WAIT_DOCTOR` 轮询，0 MySQL QPS） |
| `gateway -> consult`（医生） | `ListDoctorSessions` / `GetDoctorSessionView` | `500ms` | 1 次 | 天然幂等 | 纯读 Redis 活跃池与会话快照，支持 1 对 N 多病人并发切换 |
| `gateway -> consult`（医生） | `DoctorDecide` | `5s` | **0 次** | `session_id` | 医生点 4 大功能按钮驱动同一 `ApplyDecision()` 内核（含过敏/库存 Guard 与自动扣预存出码） |
| `gateway(/v1/doctor) -> pharmacy` | `QueryDrugSpecs` | `200ms` | **0 次** | 天然幂等 | 医生开方选药直查纯 Redis 缓存（0 MySQL QPS）；`50301` 提示缓存维护中 |
| `gateway(/v1/dispenser,/v1/pharmacy) -> pharmacy` | `RedeemPickup` / `ListPickupQueue` | `3s` / `2s` | **0 次** | `pickup_code` / 只读 | 药房原生持有 `dispense_orders` 待取药队列与核销；核销完成后由网关异步调 `billing.MarkOrderPickedUp` 同步总账状态 |
| `gateway -> billing` | `PayOrder` / `RechargeAccount` / `WithdrawAccount` / `RefundOrder` | `8s` | **0 次** | `order_no` / `request_id` | `40902` 缺货自动退款；`50401` 提示重新点击确认（幂等不重扣）。患者退款请求不得传入 `exam_refund_authorized` |
| `gateway -> billing` | `PickupOrder` / `MarkOrderPickedUp` / `UpdateAccountSettings` / `GetOrder` / `GetAccount` | `2s` / `500ms` | 0~1 次 | `order_no` / `patient_id` | `PickupOrder` 为患者模拟取药；`MarkOrderPickedUp` 仅供网关在药房核销后异步收敛总账单至 `PICKED_UP` 并锁死退单 |
| `gateway -> billing`（患者） | `ListOrders` | `500ms` | 1 次 | `patient_id`（来自 JWT，只读） | 可按订单分类、状态等条件取交集筛选，按下单时间倒序分页；默认 20、最大 100，只返回本人订单及当前余额 |
| `gateway -> record` | `GetSessionDetail` / `ListPatientRecords` / `GetPatientProfile` / `UpsertPatientProfile` / `ListDoctors` / `UpdateDoctorStatus` | `500ms~1s` | 1 次 | `patient_id` / `doctor_id` | 医生浏览接诊患者历史会话详情时由网关置 `by_doctor=true` |
| `gateway(:8090) -> pharmacy` | `ListDrugs` / `CreateDrug` / `UpdateDrug` / `UpdateDrugStock` / `TriggerWarmup` | `1s` / `2s` / `2s` / `2s` / `30s` | `ListDrugs` 可重试 1 次，写操作 0 次 | `drug_id` + `name` 唯一 / `data_version` | 管理口校验 `Authorization: Bearer <ADMIN_TOKEN>`；`ListDrugs` 直查 MySQL 仅供后台展示；`CreateDrug` / `UpdateDrug` 写库递增 `data_version` + 同事务 Outbox + 提交后 Lua CAS 原子维护 `name_idx` |
| `gateway(:8090) -> record` | `CreateDoctor` / `UpdateDoctor` | `2s` | 0 次 | `username` 唯一 / `doctor_id` | 管理口校验 `Authorization: Bearer <ADMIN_TOKEN>`；创建时只存 bcrypt 密码哈希，编辑只带业务字段，响应永不返回凭据 |
| **`consult -> record`** | `GetPatientMedicalRecord` | `500ms` | 1 次 | 天然幂等 | 开诊 `S0` 必调：拉取过敏史、慢病、检查报告及 **`past_visits` 过往就诊记录**（注入 AI 上下文或供医生端浏览） |
| **`consult -> record`** | `ListDoctors` | `500ms` | 1 次 | 天然幂等 | `TriageRecommend` 与 `StartSession(HUMAN)` 拉取在线医生主攻领域 `specialties` |
| **`consult -> record`** | `GetPatientProfile` / `GetSessionSnapshot` | `500ms` | 1 次 | 天然幂等 | `S3` 校验前实时合并诊中新保存过敏史；`SubmitExamResult` 跨小时恢复 `S_WAIT_EXAM` 快照 |
| **`consult -> pharmacy`** | `QueryDrugSpecs` | `200ms` | **0 次** | 天然幂等 | **收到 `50301` 立刻返 `code=50301 + S_BUSY`，不覆写原快照，严禁编造药品** |
| **`consult -> billing`** | `CreateAndSettleOrder` | `3s` | **0 次** | `session_id` + `prescription_id` | AI 与真人医生签发的药品订单**共用**：`auto_deduct && balance>=total` 时自动扣预存直出取药码；`40902` 刚售罄本地回滚预存返错供换药 |
| **`billing -> pharmacy`** | `DispenseDrugs` / `CancelDispense` / `ConfirmPickup` | `1s` | 1 次（超时） | `order_no` | 正向扣库、未取药退单回库、模拟发药机取药核销（与坐诊模式无关，0 改动复用） |
| **`medicalrecordassistant -> record`** | `GetInpatientCaseImportSource` | `1s` | 1 次 | `patient_id`（天然幂等） | 只读导入患者身份和健康资料；超时或不可用时住院端标记 `IMPORT_FAILED`，仍允许人工维护，不得清空已有病案资料 |

### 2.1 病历助手住院病案导入契约

病历助手拥有导入后的独立住院病案副本。`record` 只提供可选读取，不成为住院业务运行时依赖；本期不实现从住院端向 `record` 回写。

- 导入方法为 `record.GetInpatientCaseImportSource`，已以新增 Kitex 方法的方式登记到 `record.thrift`、本文和生成代码；不改变 `GetPatientMedicalRecord` 及其他既有字段语义。
- 请求至少包含目标 `patient_id`。`record` 必须校验病历助手的受信服务凭据、调用者身份和追踪上下文后才返回敏感资料；操作者身份不能由客户端请求体自行声明，日志不记录完整健康资料。
- 响应包含 `source_snapshot_id`、`source_version`、`fetched_at_ms`、可用身份字段、健康资料和历史就诊摘要。来源不具备某个字段时返回明确的 `NOT_PROVIDED`，不能用空值表示已知阴性。
- 每个导入字段状态至少区分 `AVAILABLE`、`KNOWN_NONE`、`NOT_PROVIDED`；调用失败状态 `IMPORT_FAILED` 由病历助手记录，字段冲突 `CONFLICT` 在生成候选差异时计算。
- 读取没有业务副作用，可安全重试。病历助手必须先把导入结果写成候选快照，再展示与当前住院版本的字段级差异；只有接受字段后才创建新的住院病案版本。
- 相同 `source_snapshot_id` 和源版本的重复导入按幂等处理，不产生重复候选或版本。人工修改后的字段不会因再次导入被静默覆盖。
- 读取在病历助手的数据库事务外执行。网络失败、超时或来源未配置只记录本次导入状态，不阻止住院端读取、编辑、文书、任务、质控和归档。

---

### 在线问诊的院内检查

- 网关在患者发起问诊、回复和提交报告时，以已认证的患者身份向检查服务读取 `GET /v1/ai-triage/exam-catalog`。最多等待 400ms。通过 TTHeader 的 `x-consult-exam-catalog` 传递项目编码、名称和分为单位的价格。目录不可用时仍可问诊。AI 只能给出建议，患者可把建议带给真人医生独立审核。
- 患者调用 `GET /v1/consult/sessions/:id/exams` 查看当前轮的 `turn_no`、精确匹配的 `items` 和本人已开的 `orders`。目录外的项目仍可手动报告。此查询不建单。
- 患者确认单项时向同一路径发送 POST，正文为 `{"turn_no":2,"code":"CBC","price_cents":2000}`。网关从本人病历的 `S_WAIT_EXAM` 快照读取接诊医生和项目，校验真人医生的 `ADVISE_EXAM` 及实时状态。实时会话过期时使用可恢复快照。目录变价、轮次变化或未审核时不建单。
- 内部接口 `POST /internal/outpatient/exams/online` 仅接受带内部令牌的网关调用。检查服务使用会话、轮次与项目编码去重，确认后原子写入线上就诊来源、检查单、结算任务。线上就诊没有挂号编号，不占号源。结算任务禁止自动扣款。缴费、调度、导航、报告与退款复用现有检查接口。患者可以核对已发布报告的摘要并回传。
- 旧库先执行 `deploy/migrate-online-exams.sql`（已接入 `make migrate`），允许线上就诊的挂号编号为空。启动 ai-triage 时创建 `ai_triage_online_exam_visits`，保留线下挂号外键。新库直接使用更新后的 schema。

## 3. 冻结版 Thrift IDL（`idl/` 全量契约）

> 各服务生成命令统一为 `kitex -module github.com/neu-software-practice/unmanned-hospital -I idl idl/<name>.thrift`，生成产物放入 `kitex_gen/`，**业务组禁止私自修改已有字段编号与类型**。

### 3.1 `idl/base.thrift`
```thrift
namespace go base

struct BaseResp {
    1: required i32 code      // 0=成功，非0见第 6 节错误码表
    2: required string msg
}
```

### 3.2 `idl/pharmacy.thrift`（含管理端库存分页与药品基础信息增改）
```thrift
include "base.thrift"
namespace go pharmacy

struct DrugSpecInfo {
    1: i64 drug_id
    2: string name                  // 标准通用名，如 "阿莫西林胶囊"
    3: string spec                  // 每盒规格，如 "0.25g*24粒/盒"
    4: i64 unit_price_cents         // 单盒价格（分）
    5: i32 stock                    // 当前可售盒数
    6: i32 status                   // 1=可售, 0=停售
}

struct QueryDrugSpecsReq {
    1: list<string> drug_names      // 最多 20 个标准通用名或搜索词
    2: optional bool fuzzy          // 仅选药搜索启用，省略时按完整通用名精确匹配
}

struct QueryDrugSpecsResp {
    1: base.BaseResp base           // Redis不可用/未预热必须返回 code=50301
    2: list<DrugSpecInfo> drugs     // 凡命中 name_idx 的记录（含 stock==0 或 status==0）均原样返回
}

struct DispenseItem {
    1: i64 drug_id
    2: i32 boxes                    // 购买盒数 >= 1
}

struct DispenseOrderItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct DispenseDrugsReq {
    1: string order_no              // 必填非空，幂等键（事务首句先 INSERT dispense_orders 抢唯一键锁）
    2: string prescription_id       // 必填非空
    3: list<DispenseItem> items     // 非空无重复 drug_id；按 drug_id ASC 排序扣减防死锁
    4: optional string source       // ONLINE / OUTPATIENT / INPATIENT；省略按 ONLINE 处理
    5: optional i64 paid_at_ms      // 付款时间戳（毫秒）；省略或 <=0 按发药时间处理
    6: optional list<DispenseOrderItem> item_details // 可选处方快照，省略时由药房在发药事务内回填药名与规格
}

struct DispenseDrugsResp {
    1: base.BaseResp base           // 库存不足返 40902；停售/不存在/参数非法返 40001
    2: string pickup_code           // 如 "PICK-8A9K2M"（初始状态 READY）
}

struct CancelDispenseReq {
    1: string order_no              // 幂等键（已 CANCELLED 重入返 code=0）
}

struct CancelDispenseResp {
    1: base.BaseResp base           // 不存在返 40401；已取药 PICKED_UP 返 40001 禁退
}

struct ConfirmPickupReq {
    1: string order_no
    2: string pickup_code
}

struct ConfirmPickupResp {
    1: base.BaseResp base           // 已 PICKED_UP 重入幂等返 code=0；已 CANCELLED 返 40001
    2: list<DispenseItem> items
}

struct UpdateDrugStockReq {
    1: i64 drug_id
    2: i32 stock
    3: i32 status
    4: optional i64 data_version     // 医生库存管理必填，版本不符返 40901；原管理接口省略时保留兼容行为
}

struct UpdateDrugStockResp {
    1: base.BaseResp base           // drug_id 不存在返 40401
    2: i64 data_version
}

struct AdminDrugInfo {
    1: i64 drug_id
    2: string name
    3: string spec
    4: i64 unit_price_cents
    5: i32 stock
    6: i32 status                   // 1=可售, 0=停售
    7: i64 data_version
    8: i64 updated_at_ms
}

struct ListDrugsReq {
    1: i32 limit                    // 0 默认 20；超过 100 按 100 处理
    2: i32 offset                   // 必须 >= 0
}

struct ListDrugsResp {
    1: base.BaseResp base
    2: list<AdminDrugInfo> drugs     // 直查 MySQL，按 drug_id 升序；仅供管理端展示
}

struct CreateDrugReq {
    1: i64 drug_id                   // 可选：0 自动分配 MAX(drug_id)+1；>0 指定编号
    2: string name                   // 必填，标准通用名，全库唯一
    3: string spec                   // 必填，规格描述
    4: i64 unit_price_cents          // 必填，单盒价格（人民币分 > 0）
    5: i32 stock                     // 初始库存 >= 0
    6: i32 status                    // 1=可售, 0=停售
}

struct CreateDrugResp {
    1: base.BaseResp base            // 名称或编号冲突返 40901；参数非法返 40001
    2: AdminDrugInfo drug
}

struct UpdateDrugReq {
    1: i64 drug_id                   // 路径参数 > 0
    2: optional string name          // 可选，修改名称时通过 Lua CAS 原子清理旧 name_idx
    3: optional string spec          // 可选，非空规格
    4: optional i64 unit_price_cents // 可选，> 0
    5: optional i32 stock            // 可选，>= 0
    6: optional i32 status           // 可选，0 或 1
    7: optional i64 data_version     // 可选乐观锁版本号，不符返 40901
}

struct UpdateDrugResp {
    1: base.BaseResp base            // 不存在返 40401；重名或版本冲突返 40901
    2: AdminDrugInfo drug
}

struct RedeemPickupReq {
    1: string pickup_code
    2: bool confirm                  // false 仅预览，true 确认取药
    3: optional string order_no      // 药房人工核销须同时核对订单号与取药码，重复核销返 40901
}

struct PickupItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
}

struct RedeemPickupResp {
    1: base.BaseResp base
    2: string status                 // READY / PICKED_UP
    3: list<PickupItem> items        // 仅含分发所需药品信息
    4: string order_no               // 对应总账订单号，供网关异步同步 billing 总账状态
    5: bool newly_picked             // true=本次请求完成了 READY->PICKED_UP 转换
}

struct ListPickupQueueReq {
    1: i32 limit                     // 0 默认 20，最多 100
    2: i32 offset                    // 从 0 开始
}

struct PickupQueueEntry {
    1: string order_no
    2: string source                 // ONLINE / OUTPATIENT；INPATIENT 不进患者取药队列
    3: i64 paid_at_ms
    4: list<DispenseOrderItem> items
}

struct ListPickupQueueResp {
    1: base.BaseResp base
    2: list<PickupQueueEntry> items  // 仅 READY，按付款时间、单号升序，禁止含取药码及患者标识
    3: i64 total
}

struct TriggerWarmupReq {}

struct TriggerWarmupResp {
    1: base.BaseResp base
    2: i32 loaded_count
}

service PharmacyService {
    QueryDrugSpecsResp QueryDrugSpecs(1: QueryDrugSpecsReq req)
    DispenseDrugsResp DispenseDrugs(1: DispenseDrugsReq req)
    CancelDispenseResp CancelDispense(1: CancelDispenseReq req)
    ConfirmPickupResp ConfirmPickup(1: ConfirmPickupReq req)
    RedeemPickupResp RedeemPickup(1: RedeemPickupReq req)
    ListPickupQueueResp ListPickupQueue(1: ListPickupQueueReq req)
    UpdateDrugStockResp UpdateDrugStock(1: UpdateDrugStockReq req)
    TriggerWarmupResp TriggerWarmup(1: TriggerWarmupReq req)
    ListDrugsResp ListDrugs(1: ListDrugsReq req)
    CreateDrugResp CreateDrug(1: CreateDrugReq req)
    UpdateDrugResp UpdateDrug(1: UpdateDrugReq req)
}
```

### 3.3 `idl/billing.thrift`（药费订单、处方明细和钱包）
```thrift
include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct OrderItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct CreateAndSettleOrderReq {
    1: string prescription_id       // RX_xxx
    2: string session_id            // 线上 SES_xxx 或线下 ENC_xxx（防超时重试双扣）
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents
    6: optional list<OrderItem> item_details // 与 items 顺序、药品和盒数一致的签发快照
    7: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    8: string exam_id = ""           // EXAM_xxx
    9: string exam_name = ""         // 检查项目真实名称
    10: bool disable_auto_deduct = false // true=检查单不自动扣预存，留待患者主动支付
    11: string external_ref = ""     // 跨服务总账幂等引用；住院为 STL_xxx
}

struct PayOrderReq {
    1: string order_no
    2: string patient_id
    3: string channel               // "mockpay" / "alipay" / "wxpay"
    4: bool use_balance             // true=优先抵扣预存余额+差额走三方；false=不动预存直接全额三方付
}

struct OrderResp {
    1: base.BaseResp base
    2: string order_no
    3: string prescription_id
    4: string session_id
    5: i64 total_amount_cents
    6: i64 balance_paid_cents
    7: i64 channel_paid_cents
    8: i64 current_balance_cents
    9: string status                // UNPAID / PAYING / PAID / PICKED_UP / DISPENSE_PENDING / REFUNDING / REFUNDED / FAILED / CANCELLED
    10: string channel
    11: string channel_trade_no
    12: string pickup_code
    13: i64 paid_at_ms
    14: string source                // ONLINE / OUTPATIENT
    15: i64 created_at_ms
    16: list<OrderItem> items        // 历史无快照订单只有 drug_id 和 boxes，其他字段为空串或 0
    17: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    18: string exam_id = ""           // EXAM_xxx
    19: string exam_name = ""         // 检查项目真实名称
    20: string external_ref = ""      // 跨服务总账幂等引用
}

struct OrderSummary {
    1: string order_no
    2: string prescription_id
    3: string session_id
    4: i64 total_amount_cents
    5: i64 balance_paid_cents
    6: i64 channel_paid_cents
    7: string status                // 同 OrderResp.status
    8: string channel
    9: string channel_trade_no
    10: string pickup_code
    11: i64 paid_at_ms
    12: i64 created_at_ms
    13: string source
    14: list<OrderItem> items
    15: i64 current_balance_cents
    16: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    17: string exam_id = ""           // EXAM_xxx
    18: string exam_name = ""         // 检查项目真实名称
    19: string external_ref = ""      // 跨服务总账幂等引用
}

struct ListOrdersReq {
    1: string patient_id            // 仅由网关注入 JWT sub，不接受客户端指定
    2: i32 limit                    // 0 默认 20；超过 100 按 100 处理
    3: i32 offset                   // 必须 >= 0
    4: string status                // 空=全部；否则为 OrderResp.status 中的状态值
    5: string session_id            // 可选的线上会话或门诊就诊编号
    6: string prescription_id       // 可选的处方编号，与其他条件取交集
    7: string category = ""         // unpaid / paid / pickup / refunded；空=全部，非法值拒绝
}

struct ListOrdersResp {
    1: base.BaseResp base
    2: list<OrderSummary> orders     // 按下单时间倒序、单号倒序
    3: i64 current_balance_cents     // 当前钱包余额，便于一次刷新列表与余额
    4: i64 total                     // 筛选后的总记录数
    5: bool prescription_filter_applied // 仅按处方筛选时为 true；旧服务无此字段，结算任务须等待升级
}

struct CancelOrderReq {
    1: string order_no
    2: string patient_id
}

struct MarkOrderPickedUpReq {
    1: string order_no              // 内部异步同步：药房完成物理发药核销后将总账单置为 PICKED_UP
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id
}

struct RefundOrderReq {
    1: string order_no
    2: string patient_id
    3: string reason
    4: bool exam_refund_authorized = false // 仅网关内部填写，患者不能传入
    5: bool inpatient_refund_authorized = false // 仅住院审批流程内部填写，患者不能传入
}

struct PickupOrderReq {
    1: string order_no
    2: string patient_id
    3: string pickup_code
}

struct LedgerItem {
    1: string ledger_id
    2: string change_type           // RECHARGE / ORDER_PAY / ORDER_PAY_ROLLBACK / ORDER_REFUND / BALANCE_WITHDRAW
    3: i64 delta_cents
    4: i64 balance_after_cents
    5: string related_order_no
    6: string remark
    7: i64 created_at_ms
}

struct GetAccountReq {
    1: string patient_id
    2: i32 ledger_limit
}

struct AccountResp {
    1: base.BaseResp base
    2: string patient_id
    3: i64 balance_cents
    4: bool auto_deduct
    5: list<LedgerItem> recent_ledgers
}

struct RechargeAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents
    4: string channel
}

struct WithdrawAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents             // 0=一键全部退清；>0 退指定金额
}

struct UpdateAccountSettingsReq {
    1: string patient_id
    2: bool auto_deduct
}

service BillingService {
    OrderResp CreateAndSettleOrder(1: CreateAndSettleOrderReq req)
    OrderResp PayOrder(1: PayOrderReq req)
    OrderResp GetOrder(1: GetOrderReq req)
    ListOrdersResp ListOrders(1: ListOrdersReq req)
    OrderResp RefundOrder(1: RefundOrderReq req)
    OrderResp PickupOrder(1: PickupOrderReq req)
    AccountResp GetAccount(1: GetAccountReq req)
    AccountResp RechargeAccount(1: RechargeAccountReq req)
    AccountResp WithdrawAccount(1: WithdrawAccountReq req)
    AccountResp UpdateAccountSettings(1: UpdateAccountSettingsReq req)
    OrderResp CancelOrder(1: CancelOrderReq req)
    OrderResp MarkOrderPickedUp(1: MarkOrderPickedUpReq req)
}
```

`CreateAndSettleOrder` 的 `order_type` 为 `MEDICATION` 或空值时保持既有药品订单语义。`EXAMINATION` 订单遵循以下约束：

- 请求的 `prescription_id` 为空，`session_id` 为 `ENC_...`，`exam_id` 为 `EXAM_...`，`exam_name` 为真实检查项目名称，`total_amount_cents` 来自门诊服务，`items` 为空列表，`item_details` 为 `nil`。
- `disable_auto_deduct` 默认为 `false`，新开检查沿用钱包自动扣款设置；补建的历史 `UNPAID` 检查单传 `true`，只创建待支付订单，不自动扣预存，患者仍可主动支付。
- `OrderResp` 与 `OrderSummary` 中的检查订单返回 `order_type=EXAMINATION` 及对应的 `exam_id`、`exam_name`。响应的 `prescription_id` 与 `items` 为空，`pickup_code` 为空。
- `RefundOrderReq.exam_refund_authorized` 默认为 `false`，只能由网关在内部核实后填写。面向患者的退款请求不得接受或透传该字段。

### 3.4 `idl/consult.thrift`（含 AI 智能分诊推荐 + 真人医生多会话接诊工作台）
```thrift
include "base.thrift"
namespace go consult

struct ExamItemResult {
    1: string exam_name
    2: string summary
    3: string reported_at           // YYYY-MM-DD
}

struct PrescriptionItemDTO {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct PrescriptionDTO {
    1: string prescription_id       // RX_xxx
    2: string diagnosis
    3: string basis
    4: list<PrescriptionItemDTO> items
    5: string advice
    6: string pay_order_no          // ORD_xxx
    7: i64 total_amount_cents
    8: string pay_status            // "PAID" / "UNPAID"
    9: i64 balance_paid_cents
    10: i64 current_balance_cents
    11: string pickup_code          // pay_status == "PAID" 时当轮直接返回 "PICK-xxxxxx"
}

struct ExamAdviceDTO {
    1: string preliminary_judgment
    2: list<string> suggested_exams
    3: string advice
}

// --- AI 智能分诊推荐（主攻领域 70% + 实时空闲度 30%） ---
struct RecommendedDoctorDTO {
    1: string doctor_id
    2: string name
    3: string department
    4: string title
    5: list<string> specialties     // 主攻领域标签
    6: i32 active_count             // 当前同时在诊活跃病人数（纯读 Redis）
    7: i32 max_concurrent           // 建议并发上限（如 5）
    8: string load_level            // "IDLE"（空闲） / "NORMAL"（适中） / "BUSY"（繁忙）
    9: string match_reason          // AI 生成的一句话专业与空闲推荐理由
    10: i32 final_score             // 综合评分 (0~100)
    11: bool recommended            // Top 1 首推标记
}

struct TriageRecommendReq {
    1: string patient_id
    2: string chief_complaint       // 患者初步说明哪里不舒服（必填非空）
    3: list<string> media_ids       // 可选患处图片 ID 列表
}

struct TriageRecommendResp {
    1: base.BaseResp base
    2: string triage_department     // 建议就诊科室
    3: string triage_summary        // AI 初步分诊说明
    4: list<RecommendedDoctorDTO> doctors // 按 final_score 降序排列的在线医生列表
}

// --- 患者侧会话推进 ---
struct StartSessionReq {
    1: string patient_id
    2: string chief_complaint       // 必填非空（<= 2000 字符）；分诊后接入真人医生时直接透传无需重输
    3: list<ExamItemResult> initial_exams
    4: list<string> media_ids       // 可选（IMG_xxx，最多 3 张）
    5: string consult_mode          // "AI"（默认） / "HUMAN"（创建后会话模式永久锁定，绝不中途互转）
    6: string doctor_id             // HUMAN 模式：传选定的在线医生 ID；若为空则自动按 TriageRecommend Top 1 分配
}

struct ChatReq {
    1: string session_id
    2: string patient_id
    3: string message               // 与 media_ids 至少一项非空；仅 S1_CONSULTING 允许调用
    4: list<string> media_ids
}

struct SubmitExamResultReq {
    1: string session_id
    2: string patient_id
    3: list<ExamItemResult> exam_results // 与 media_ids 至少一项非空（支持纯拍化验单图）
    4: list<string> media_ids
}

struct GetLiveSessionReq {
    1: string session_id
    2: string patient_id
}

struct ConsultStepResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state             // 含 S_WAIT_DOCTOR（等待真人医生点击决策）
    4: string action_kind           // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / WAIT_DOCTOR / BUSY / EMERGENCY
    5: string reply_text
    6: optional PrescriptionDTO prescription
    7: optional ExamAdviceDTO exam_advice
    8: string consult_mode          // "AI" / "HUMAN"
    9: string doctor_id             // HUMAN 模式接诊医生 ID
    10: string doctor_name          // HUMAN 模式接诊医生姓名与职称
}

// --- 真人医生 1 对 N 多病人并发工作台 ---
struct DoctorSessionBrief {
    1: string session_id
    2: string patient_id
    3: string chief_complaint
    4: string fsm_state             // S_WAIT_DOCTOR（🔴待医生回复置顶） / S1_CONSULTING（💬等病人打字）
    5: string last_message
    6: bool has_images
    7: i64 updated_at_ms
}

struct ListDoctorSessionsReq {
    1: string doctor_id
}

struct ListDoctorSessionsResp {
    1: base.BaseResp base
    2: i32 active_count
    3: list<DoctorSessionBrief> sessions
}

struct DoctorSessionMessage {
    1: string role                  // "patient" / "assistant" / "exam_upload"
    2: string content
    3: list<string> media_ids
    4: i64 created_at_ms
}

struct GetDoctorSessionViewReq {
    1: string doctor_id             // 校验该会话归属本医生（不符返 40101）
    2: string session_id
}

struct GetDoctorSessionViewResp {
    1: base.BaseResp base
    2: string session_id
    3: string patient_id
    4: string fsm_state
    5: string chief_complaint
    6: list<DoctorSessionMessage> messages
    7: string patient_record_json   // S0 预读的 MedicalRecordSummary JSON（含过敏史/慢病/past_visits 过往就诊记录）
}

struct DoctorPrescribeItem {
    1: i64 drug_id
    2: i32 boxes
    3: string dosage
    4: string frequency
    5: string duration
}

struct DoctorDecideReq {
    1: string doctor_id             // 校验会话归属本医生且当前处于 S_WAIT_DOCTOR（否则返 40101/40001）
    2: string session_id
    3: string action_kind           // 枚举: "ASK" | "ADVISE_EXAM" | "PRESCRIBE" | "ADVICE_ONLY"
    4: string question              // action_kind == "ASK" 时必填
    5: optional ExamAdviceDTO exam_advice // action_kind == "ADVISE_EXAM" 时必填
    6: string diagnosis             // action_kind == "PRESCRIBE" 或 "ADVICE_ONLY" 时必填
    7: string basis                 // 诊断依据
    8: string advice                // 医嘱（必填）
    9: list<DoctorPrescribeItem> rx_items // action_kind == "PRESCRIBE" 时必填（复用同一 S3 过敏/库存 Guard + 自动扣预存）
}

service ConsultService {
    TriageRecommendResp TriageRecommend(1: TriageRecommendReq req)
    ConsultStepResp StartSession(1: StartSessionReq req)
    ConsultStepResp Chat(1: ChatReq req)
    ConsultStepResp SubmitExamResult(1: SubmitExamResultReq req)
    ConsultStepResp GetLiveSession(1: GetLiveSessionReq req)
    ListDoctorSessionsResp ListDoctorSessions(1: ListDoctorSessionsReq req)
    GetDoctorSessionViewResp GetDoctorSessionView(1: GetDoctorSessionViewReq req)
    ConsultStepResp DoctorDecide(1: DoctorDecideReq req)
}
```

### 3.5 `idl/record.thrift`（含双端独立认证 + 医生信息库 + 过往就诊记录 `past_visits`）
```thrift
include "base.thrift"
include "consult.thrift"
namespace go record

// --- 双端独立账号认证 ---
struct RegisterPatientReq {
    1: string username
    2: string password
}

struct AuthPatientReq {
    1: string username
    2: string password
}

struct AuthPatientResp {
    1: base.BaseResp base           // 账号已存在返 40001；账号密码错误返 40101
    2: string patient_id
    3: string username
    4: bool is_initialized          // 是否已手动保存过健康档案
}

struct DoctorInfoDTO {
    1: string doctor_id             // DOC_001
    2: string name
    3: string department
    4: string title
    5: list<string> specialties     // 主攻领域标签数组
    6: string bio
    7: i32 max_concurrent           // 默认 5
    8: i32 online_status            // 1=在线接诊, 0=暂停接诊
}

struct AuthDoctorReq {
    1: string username
    2: string password
}

struct AuthDoctorResp {
    1: base.BaseResp base           // 账号密码错误返 40101
    2: DoctorInfoDTO doctor
}

struct ListDoctorsReq {
    1: bool online_only
}

struct ListDoctorsResp {
    1: base.BaseResp base
    2: list<DoctorInfoDTO> doctors
}

struct UpdateDoctorStatusReq {
    1: string doctor_id
    2: i32 online_status            // 1=在线, 0=暂停
}

struct UpdateDoctorStatusResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

// --- 过往就诊记录与档案预读（自动注入 AI 上下文或供医生工作台浏览） ---
struct PastVisitSummary {
    1: string session_id
    2: string consult_mode          // "AI" / "HUMAN"
    3: string doctor_name           // AI模式为 "AI诊疗引擎"，真人模式为接诊医生名
    4: string chief_complaint       // 当次主诉（含近期未完结会话已提交主诉）
    5: string fsm_state
    6: string diagnosis             // 已确诊病名（未完结时可为空）
    7: string advice
    8: i64 created_at_ms
}

struct MedicalRecordSummary {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
    6: list<string> past_diagnoses  // 最近最多 5 条非空历史诊断
    7: list<consult.ExamItemResult> recent_exams // 最近最多 10 条检查报告
    8: list<PastVisitSummary> past_visits        // 最近最多 10 次过往就诊记录（AI上下文与医生端共用）
}

struct GetPatientMedicalRecordReq {
    1: string patient_id
}

struct GetPatientMedicalRecordResp {
    1: base.BaseResp base
    2: MedicalRecordSummary record
}

// --- 病历助手住院病案只读导入 ---
struct ImportTextField {
    1: string value
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportNumberField {
    1: i32 value
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportStringListField {
    1: list<string> values
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportPastVisit {
    1: string session_id
    2: string consult_mode
    3: string doctor_name
    4: string chief_complaint
    5: string diagnosis
    6: string advice
    7: i64 created_at_ms
}

struct GetInpatientCaseImportSourceReq {
    1: string patient_id
}

struct GetInpatientCaseImportSourceResp {
    1: base.BaseResp base
    2: string source_snapshot_id
    3: string source_version
    4: i64 fetched_at_ms
    5: ImportTextField display_name
    6: ImportTextField gender
    7: ImportNumberField age
    8: ImportTextField identity_no
    9: ImportTextField contact
    10: ImportStringListField allergies
    11: ImportStringListField chronic_diseases
    12: ImportTextField past_history
    13: ImportTextField personal_history
    14: ImportTextField family_history
    15: ImportStringListField immunizations
    16: ImportTextField history_summary
    17: list<ImportPastVisit> past_visits
}

struct PatientProfileDTO {
    1: string patient_id
    2: bool is_initialized          // false=从未点击过“保存档案”（触发前端首次 1 次弹窗提醒）
    3: i32 age
    4: string gender
    5: list<string> allergies
    6: list<string> chronic_diseases
    7: i64 updated_at_ms
}

struct GetPatientProfileReq {
    1: string patient_id
}

struct GetPatientProfileResp {
    1: base.BaseResp base
    2: PatientProfileDTO profile
}

struct UpsertPatientProfileReq {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
}

struct UpsertPatientProfileResp {
    1: base.BaseResp base
    2: PatientProfileDTO profile
}

struct MessageItem {
    1: i32 turn_no
    2: string role
    3: string fsm_state
    4: string content
    5: string tool_call_json
    6: i64 created_at_ms
    7: list<string> media_ids
}

struct GetSessionDetailReq {
    1: string session_id
    2: string patient_id            // 患者查自己时校验归属；医生穿透查阅接诊患者过往记录时传该患者 ID 并置 by_doctor=true
    3: bool by_doctor
}

struct GetSessionDetailResp {
    1: base.BaseResp base
    2: string session_id
    3: string final_state
    4: list<MessageItem> messages
    5: optional consult.PrescriptionDTO prescription
    6: optional consult.ExamAdviceDTO exam_advice
    7: optional string diagnosis
    8: optional string advice
    9: optional string pickup_code
    10: optional string order_status
    11: string consult_mode
    12: string doctor_name
}

struct SessionBrief {
    1: string session_id
    2: string consult_mode
    3: string doctor_name
    4: string chief_complaint
    5: string final_state
    6: string diagnosis_summary
    7: i64 created_at_ms
}

struct ListPatientRecordsReq {
    1: string patient_id
    2: i32 limit
    3: i32 offset
}

struct ListPatientRecordsResp {
    1: base.BaseResp base
    2: list<SessionBrief> sessions
}

struct GetSessionSnapshotReq {
    1: string session_id
    2: string patient_id
}

struct GetSessionSnapshotResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state
    4: string snapshot_json
}

struct CreateDoctorReq {
    1: string username              // 医生登录账号，全局唯一
    2: string password              // 明文仅用于本次请求，服务端只保存 bcrypt 哈希
    3: string name
    4: string department
    5: string title
    6: list<string> specialties     // 主攻领域标签，可传空数组
    7: string bio
    8: optional i32 max_concurrent  // 省略时默认 5
    9: optional i32 online_status   // 省略时默认 1；0=暂停, 1=在线
}

struct CreateDoctorResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

struct UpdateDoctorReq {
    1: string doctor_id             // 仅由网关从路径注入
    2: optional string name
    3: optional string department
    4: optional string title
    5: optional list<string> specialties
    6: optional string bio
    7: optional i32 max_concurrent
    8: optional i32 online_status
}

struct UpdateDoctorResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

service RecordService {
    AuthPatientResp RegisterPatient(1: RegisterPatientReq req)
    AuthPatientResp AuthPatient(1: AuthPatientReq req)
    AuthDoctorResp AuthDoctor(1: AuthDoctorReq req)
    ListDoctorsResp ListDoctors(1: ListDoctorsReq req)
    UpdateDoctorStatusResp UpdateDoctorStatus(1: UpdateDoctorStatusReq req)
    GetPatientMedicalRecordResp GetPatientMedicalRecord(1: GetPatientMedicalRecordReq req)
    GetInpatientCaseImportSourceResp GetInpatientCaseImportSource(1: GetInpatientCaseImportSourceReq req)
    GetPatientProfileResp GetPatientProfile(1: GetPatientProfileReq req)
    UpsertPatientProfileResp UpsertPatientProfile(1: UpsertPatientProfileReq req)
    GetSessionDetailResp GetSessionDetail(1: GetSessionDetailReq req)
    ListPatientRecordsResp ListPatientRecords(1: ListPatientRecordsReq req)
    GetSessionSnapshotResp GetSessionSnapshot(1: GetSessionSnapshotReq req)
    CreateDoctorResp CreateDoctor(1: CreateDoctorReq req)
    UpdateDoctorResp UpdateDoctor(1: UpdateDoctorReq req)
}
```

---

### 3.6 `idl/medicalrecordassistant.thrift`

```thrift
include "base.thrift"

namespace go medicalrecordassistant

struct CaseProfile {
    1: string patient_id
    2: string display_name
    3: string gender
    4: i32 age
    5: string identity_no
    6: string contact
    7: list<string> allergies
    8: list<string> chronic_diseases
    9: string past_history
    10: string personal_history
    11: string family_history
    12: list<string> immunizations
    13: string history_summary
}

struct InpatientCaseDTO {
    1: string case_no
    2: string patient_id
    3: CaseProfile profile
    4: map<string, string> field_states
    5: i64 version
    6: bool demo
    7: i64 created_at_ms
    8: i64 updated_at_ms
    9: list<CasePastVisitDTO> past_visits
}

struct CasePastVisitDTO {
    1: string past_visit_id
    2: string session_id
    3: string consult_mode
    4: string doctor_name
    5: string chief_complaint
    6: string diagnosis
    7: string advice
    8: i64 created_at_ms
    9: string source_snapshot_id
    10: string source_version
}

struct CreateCaseReq {
    1: string patient_id
    2: CaseProfile profile
    3: string reason
    4: string request_id
    5: string doctor_id
    6: map<string, string> field_states
}

struct CreateCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct GetCaseReq {
    1: string case_no
    2: string doctor_id
}

struct GetCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct ListCasesReq {
    1: string patient_id
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListCasesResp {
    1: base.BaseResp base
    2: list<InpatientCaseDTO> cases
}

struct UpdateCaseReq {
    1: string case_no
    2: i64 expected_version
    3: CaseProfile profile
    4: list<string> changed_fields
    5: string reason
    6: string request_id
    7: string doctor_id
    8: map<string, string> field_states
}

struct UpdateCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct ImportCandidateDTO {
    1: string candidate_id
    2: string patient_id
    3: string case_no
    4: string source_snapshot_id
    5: string source_version
    6: i64 fetched_at_ms
    7: CaseProfile profile
    8: map<string, string> field_states
    9: map<string, string> current_values
    10: map<string, string> diff_fields
    11: string status
    12: i64 created_at_ms
    13: i64 accepted_at_ms
    14: list<CasePastVisitDTO> past_visits
}

struct CreateImportCandidateReq {
    1: string patient_id
    2: string request_id
    3: string doctor_id
}

struct CreateImportCandidateResp {
    1: base.BaseResp base
    2: ImportCandidateDTO candidate
}

struct GetImportCandidateReq {
    1: string candidate_id
    2: string doctor_id
}

struct GetImportCandidateResp {
    1: base.BaseResp base
    2: ImportCandidateDTO candidate
}

struct AcceptImportCandidateReq {
    1: string candidate_id
    2: string case_no
    3: list<string> selected_fields
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct AcceptImportCandidateResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct DiscardImportCandidateReq {
    1: string candidate_id
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct DiscardImportCandidateResp {
    1: base.BaseResp base
    2: string candidate_id
    3: string status
}

struct PatientMergeCandidateDTO {
    1: string candidate_id
    2: string source_patient_id
    3: string target_patient_id
    4: string reason
    5: string evidence_json
    6: string status
    7: i64 version
    8: string decision_reason
    9: string secondary_actor_id
    10: string decided_by
    11: i64 decided_at_ms
    12: string created_by
    13: i64 created_at_ms
}

struct CreatePatientMergeCandidateReq {
    1: string source_patient_id
    2: string target_patient_id
    3: string reason
    4: string evidence_json
    5: string request_id
    6: string operator_id
}

struct CreatePatientMergeCandidateResp {
    1: base.BaseResp base
    2: PatientMergeCandidateDTO candidate
}

struct DecidePatientMergeCandidateReq {
    1: string candidate_id
    2: string action
    3: i64 expected_version
    4: string reason
    5: string secondary_actor_id
    6: string request_id
    7: string operator_id
}

struct DecidePatientMergeCandidateResp {
    1: base.BaseResp base
    2: PatientMergeCandidateDTO candidate
}

struct ListPatientMergeCandidatesReq {
    1: string status
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListPatientMergeCandidatesResp {
    1: base.BaseResp base
    2: list<PatientMergeCandidateDTO> candidates
}

struct WardDTO {
    1: string ward_id
    2: string name
    3: string department
    4: bool enabled
    5: bool demo
    6: i64 created_at_ms
    7: string campus_id
    8: string department_id
}

struct CreateWardReq {
    1: string name
    2: string department
    3: bool demo
    4: string request_id
    5: string doctor_id
    6: string campus_id
    7: string department_id
}

struct CreateWardResp {
    1: base.BaseResp base
    2: WardDTO ward
}

struct ListWardsReq {
    1: bool include_disabled
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListWardsResp {
    1: base.BaseResp base
    2: list<WardDTO> wards
}

struct CampusDTO {
    1: string campus_id
    2: string name
    3: string status
    4: i64 version
    5: i64 created_at_ms
    6: i64 updated_at_ms
}

struct CreateCampusReq {
    1: string name
    2: string request_id
    3: string operator_id
}

struct CreateCampusResp {
    1: base.BaseResp base
    2: CampusDTO campus
}

struct ListCampusesReq {
    1: bool include_disabled
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListCampusesResp {
    1: base.BaseResp base
    2: list<CampusDTO> campuses
}

struct DepartmentDTO {
    1: string department_id
    2: string campus_id
    3: string name
    4: string status
    5: i64 version
    6: i64 created_at_ms
    7: i64 updated_at_ms
}

struct CreateDepartmentReq {
    1: string campus_id
    2: string name
    3: string request_id
    4: string operator_id
}

struct CreateDepartmentResp {
    1: base.BaseResp base
    2: DepartmentDTO department
}

struct SetDepartmentDisabledReq {
    1: string department_id
    2: bool disabled
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct SetDepartmentDisabledResp {
    1: base.BaseResp base
    2: DepartmentDTO department
}

struct ListDepartmentsReq {
    1: string campus_id
    2: bool include_disabled
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListDepartmentsResp {
    1: base.BaseResp base
    2: list<DepartmentDTO> departments
}

struct BedDTO {
    1: string bed_id
    2: string ward_id
    3: string room_no
    4: string bed_no
    5: string status
    6: string allowed_gender
    7: string isolation_kind
    8: i64 version
    9: bool demo
    10: i64 updated_at_ms
    11: string nurse_station_id
    12: string bed_class
}

struct CreateBedReq {
    1: string ward_id
    2: string room_no
    3: string bed_no
    4: string allowed_gender
    5: string isolation_kind
    6: bool demo
    7: string request_id
    8: string doctor_id
    9: string bed_class
}

struct CreateBedResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct ListBedsReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedsResp {
    1: base.BaseResp base
    2: list<BedDTO> beds
}

struct UpdateBedStatusReq {
    1: string bed_id
    2: string status
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct UpdateBedStatusResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct EncounterDTO {
    1: string encounter_no
    2: string case_no
    3: string patient_id
    4: string department
    5: string ward_id
    6: string bed_id
    7: string attending_doctor_id
    8: string responsible_nursing_resource
    9: string nursing_level
    10: string condition_level
    11: string chief_complaint
    12: string admission_diagnosis
    13: string status
    14: i64 admitted_at_ms
    15: i64 discharged_at_ms
    16: i64 recorded_at_ms
    17: i64 version
    18: bool demo
    19: i64 updated_at_ms
    20: string standard_id
}

struct AdmitPatientReq {
    1: string case_no
    2: string ward_id
    3: string bed_id
    4: string attending_doctor_id
    5: string responsible_nursing_resource
    6: string nursing_level
    7: string condition_level
    8: string chief_complaint
    9: string admission_diagnosis
    10: i64 effective_admitted_at_ms
    11: string reason
    12: string request_id
    13: string doctor_id
}

struct AdmitPatientResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct GetEncounterReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct ListEncountersReq {
    1: string case_no
    2: string ward_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListEncountersResp {
    1: base.BaseResp base
    2: list<EncounterDTO> encounters
}

struct UpdateEncounterReq {
    1: string encounter_no
    2: i64 expected_version
    3: string responsible_nursing_resource
    4: string nursing_level
    5: string condition_level
    6: string chief_complaint
    7: string admission_diagnosis
    8: string reason
    9: string request_id
    10: string doctor_id
}

struct UpdateEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct TransferBedReq {
    1: string encounter_no
    2: string bed_id
    3: string reason
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct TransferBedResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct DischargeEncounterReq {
    1: string encounter_no
    2: string reason
    3: i64 effective_discharged_at_ms
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct DischargeEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct EncounterEventDTO {
    1: string event_id
    2: string encounter_no
    3: string event_type
    4: string payload_json
    5: i64 effective_at_ms
    6: i64 recorded_at_ms
    7: string actor_id
    8: string request_id
}

struct ListEncounterEventsReq {
    1: string encounter_no
    2: string event_type
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListEncounterEventsResp {
    1: base.BaseResp base
    2: list<EncounterEventDTO> events
}

struct CareSourceDTO {
    1: string source_id
    2: string name
    3: string source_type
    4: string ward_id
    5: list<string> task_categories
    6: bool enabled
    7: bool demo
    8: i64 created_at_ms
}

struct CreateCareSourceReq {
    1: string name
    2: string source_type
    3: string ward_id
    4: list<string> task_categories
    5: bool enabled
    6: bool demo
    7: string request_id
    8: string doctor_id
}

struct CreateCareSourceResp {
    1: base.BaseResp base
    2: CareSourceDTO source
}

struct UpdateCareSourceReq {
    1: string source_id
    2: string name
    3: list<string> task_categories
    4: bool enabled
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpdateCareSourceResp {
    1: base.BaseResp base
    2: CareSourceDTO source
}

struct ListCareSourcesReq {
    1: string ward_id
    2: bool include_disabled
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListCareSourcesResp {
    1: base.BaseResp base
    2: list<CareSourceDTO> sources
}

struct CareTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string task_name
    4: string requirements
    5: string task_kind
    6: string priority
    7: i64 due_at_ms
    8: string source_id
    9: string source_name
    10: string source_type
    11: string status
    12: string dispatched_by
    13: i64 dispatched_at_ms
    14: string completed_by
    15: i64 completed_at_ms
    16: bool demo
    17: i64 version
}

struct CreateCareTaskReq {
    1: string encounter_no
    2: string task_name
    3: string requirements
    4: string task_kind
    5: string priority
    6: i64 due_at_ms
    7: string source_id
    8: string request_id
    9: string doctor_id
}

struct CreateCareTaskResp {
    1: base.BaseResp base
    2: CareTaskDTO task
}

struct ConfirmCareTaskReq {
    1: string task_id
    2: string request_id
    3: string doctor_id
}

struct ConfirmCareTaskResp {
    1: base.BaseResp base
    2: CareTaskDTO task
}

struct ListCareTasksReq {
    1: string encounter_no
    2: string status
    3: string source_id
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListCareTasksResp {
    1: base.BaseResp base
    2: list<CareTaskDTO> tasks
}

struct DocumentTemplateDTO {
    1: string template_id
    2: string doc_type
    3: string name
    4: string standard_profile
    5: i32 version
    6: list<string> sections
    7: i32 due_minutes
    8: bool published
    9: i64 created_at_ms
}

struct CreateDocumentTemplateReq {
    1: string doc_type
    2: string name
    3: list<string> sections
    4: i32 due_minutes
    5: string request_id
    6: string doctor_id
}

struct CreateDocumentTemplateResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct ListDocumentTemplatesReq {
    1: string doc_type
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListDocumentTemplatesResp {
    1: base.BaseResp base
    2: list<DocumentTemplateDTO> templates
}

struct SetDocumentTemplatePublishedReq {
    1: string template_id
    2: bool published
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SetDocumentTemplatePublishedResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct RollbackDocumentTemplateReq {
    1: string doc_type
    2: i32 target_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct RollbackDocumentTemplateResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct DocumentCitationDTO {
    1: string evidence_id
    2: string field
    3: string quote
}

struct DocumentSignatureDTO {
    1: string signature_id
    2: string document_id
    3: string version_id
    4: string signer_id
    5: string statement
    6: string content_hash
    7: i64 signed_at_ms
}

struct DocumentVersionDTO {
    1: string version_id
    2: string document_id
    3: i32 version_no
    4: map<string, string> sections
    5: string narrative
    6: string source_type
    7: string author_id
    8: string model_provider
    9: string model_name
    10: string prompt_version
    11: string generation_task_id
    12: i32 revision_of_version
    13: string reason
    14: list<DocumentCitationDTO> citations
    15: bool signed
    16: DocumentSignatureDTO signature
    17: i64 created_at_ms
}

struct DocumentDTO {
    1: string document_id
    2: string encounter_no
    3: string case_no
    4: string patient_id
    5: string doc_type
    6: string title
    7: string template_id
    8: i32 template_version
    9: i32 current_version
    10: string status
    11: string created_by
    12: i64 created_at_ms
    13: i64 updated_at_ms
    14: DocumentVersionDTO current
    15: i32 sequence_no
    16: i64 occurred_at_ms
}

struct CreateDocumentDraftReq {
    1: string encounter_no
    2: string doc_type
    3: string title
    4: string reason
    5: string request_id
    6: string doctor_id
    7: i64 occurred_at_ms
}

struct CreateDocumentDraftResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct GetDocumentReq {
    1: string document_id
    2: string doctor_id
}

struct GetDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ListDocumentsReq {
    1: string encounter_no
    2: string doc_type
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListDocumentsResp {
    1: base.BaseResp base
    2: list<DocumentDTO> documents
}

struct UpdateDocumentVersionReq {
    1: string document_id
    2: i64 expected_version
    3: map<string, string> sections
    4: string narrative
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpdateDocumentVersionResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct SubmitDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SubmitDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct SignDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string statement
    4: string request_id
    5: string doctor_id
}

struct SignDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ReviseDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ReviseDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ListDocumentVersionsReq {
    1: string document_id
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListDocumentVersionsResp {
    1: base.BaseResp base
    2: list<DocumentVersionDTO> versions
}

struct DocumentDeadlineDTO {
    1: string deadline_id
    2: string encounter_no
    3: string doc_type
    4: string template_id
    5: i32 template_version
    6: i64 due_at_ms
    7: string status
    8: i64 completed_at_ms
    9: string completed_document_id
    10: i32 completed_version
    11: i64 remaining_seconds
}

struct ListDocumentDeadlinesReq {
    1: string encounter_no
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListDocumentDeadlinesResp {
    1: base.BaseResp base
    2: list<DocumentDeadlineDTO> deadlines
}

struct DocumentGenerationTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string document_id
    4: i32 base_document_version
    5: string doc_type
    6: string template_id
    7: i32 template_version
    8: string status
    9: string prompt_version
    10: string model_provider
    11: string model_name
    12: string error_code
    13: string error_message
    14: string result_document_id
    15: string result_version_id
    16: string requested_by
    17: i64 created_at_ms
    18: i64 started_at_ms
    19: i64 completed_at_ms
}

struct CreateDocumentGenerationTaskReq {
    1: string encounter_no
    2: string document_id
    3: string doc_type
    4: string clinician_notes
    5: string request_id
    6: string doctor_id
}

struct CreateDocumentGenerationTaskResp {
    1: base.BaseResp base
    2: DocumentGenerationTaskDTO task
}

struct GetDocumentGenerationTaskReq {
    1: string task_id
    2: string doctor_id
}

struct GetDocumentGenerationTaskResp {
    1: base.BaseResp base
    2: DocumentGenerationTaskDTO task
}

struct QualityDefectDTO {
    1: string defect_id
    2: string run_id
    3: string encounter_no
    4: string document_id
    5: string document_version_id
    6: string rule_code
    7: i32 rule_version
    8: string source
    9: string category
    10: string location
    11: string severity
    12: string status
    13: bool blocking
    14: string message
    15: string suggestion
    16: string evidence_json
    17: string assigned_to
    18: i64 due_at_ms
    19: string closure_evidence
    20: string doctor_decision
    21: string doctor_reason
    22: string decided_by
    23: i64 decided_at_ms
    24: i64 created_at_ms
    25: i64 closed_at_ms
    26: i64 waiver_expires_at_ms
}

struct QualityRunDTO {
    1: string run_id
    2: string encounter_no
    3: string document_id
    4: string document_version_id
    5: i32 document_version
    6: string status
    7: string deterministic_status
    8: string ai_status
    9: string ai_task_id
    10: i32 blocker_count
    11: i32 defect_count
    12: string requested_by
    13: i64 created_at_ms
    14: i64 completed_at_ms
}

struct CreateQualityRunReq {
    1: string encounter_no
    2: string document_id
    3: string request_id
    4: string doctor_id
}

struct CreateQualityRunResp {
    1: base.BaseResp base
    2: QualityRunDTO run
}

struct GetQualityRunReq {
    1: string run_id
    2: string doctor_id
}

struct GetQualityRunResp {
    1: base.BaseResp base
    2: QualityRunDTO run
}

struct ListQualityDefectsReq {
    1: string encounter_no
    2: string document_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListQualityDefectsResp {
    1: base.BaseResp base
    2: list<QualityDefectDTO> defects
}

struct SubmitDefectRemediationReq {
    1: string defect_id
    2: string evidence
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SubmitDefectRemediationResp {
    1: base.BaseResp base
    2: QualityDefectDTO defect
}

struct AdjudicateQualityDefectReq {
    1: string defect_id
    2: string decision
    3: string reason
    4: string request_id
    5: string doctor_id
    6: i64 waiver_expires_at_ms
}

struct AdjudicateQualityDefectResp {
    1: base.BaseResp base
    2: QualityDefectDTO defect
}

struct HomepageDTO {
    1: string encounter_no
    2: i32 version
    3: string status
    4: map<string, string> fields
    5: map<string, string> field_states
    6: list<string> diagnoses
    7: string primary_diagnosis
    8: string confirmed_by
    9: i64 confirmed_at_ms
    10: i64 generated_at_ms
    11: i64 updated_at_ms
    12: map<string, i64> field_updated_at_ms
}

struct GetHomepageReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetHomepageResp {
    1: base.BaseResp base
    2: optional HomepageDTO homepage
}

struct RefreshHomepageReq {
    1: string encounter_no
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct RefreshHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct UpdateHomepageReq {
    1: string encounter_no
    2: i32 expected_version
    3: map<string, string> fields
    4: map<string, string> field_states
    5: list<string> changed_fields
    6: string reason
    7: string request_id
    8: string doctor_id
}

struct UpdateHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct ConfirmHomepageReq {
    1: string encounter_no
    2: i32 expected_version
    3: string primary_diagnosis
    4: list<string> diagnoses
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ConfirmHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct IcdSuggestionDTO {
    1: string mapping_id
    2: string encounter_no
    3: string diagnosis
    4: string diagnosis_role
    5: string code
    6: string catalog_version
    7: double confidence
    8: string source
    9: string status
    10: string evidence
    11: string confirmed_by
    12: i64 confirmed_at_ms
    13: i64 created_at_ms
}

struct SuggestIcdMappingsReq {
    1: string encounter_no
    2: string diagnosis
    3: string diagnosis_role
    4: string catalog_version
    5: string request_id
    6: string doctor_id
}

struct SuggestIcdMappingsResp {
    1: base.BaseResp base
    2: list<IcdSuggestionDTO> suggestions
}

struct ConfirmIcdMappingReq {
    1: string mapping_id
    2: string code
    3: string catalog_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct ConfirmIcdMappingResp {
    1: base.BaseResp base
    2: IcdSuggestionDTO mapping
}

struct StandardPackageDTO {
    1: string package_id
    2: string package_kind
    3: string name
    4: string version
    5: string standard_profile
    6: string source
    7: string status
    8: bool demo
    9: i64 created_at_ms
}

struct ImportStandardPackageReq {
    1: string package_kind
    2: string name
    3: string version
    4: string source
    5: string content_json
    6: bool demo
    7: string request_id
    8: string doctor_id
}

struct ImportStandardPackageResp {
    1: base.BaseResp base
    2: StandardPackageDTO package
}

struct ListStandardPackagesReq {
    1: string package_kind
    2: bool include_disabled
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListStandardPackagesResp {
    1: base.BaseResp base
    2: list<StandardPackageDTO> packages
}

struct CatalogTermDTO {
    1: string code
    2: string term
    3: list<string> synonyms
    4: string catalog_version
}

struct SuggestTerminologyReq {
    1: string term
    2: string catalog_version
    3: string doctor_id
    4: i32 limit
}

struct SuggestTerminologyResp {
    1: base.BaseResp base
    2: list<CatalogTermDTO> matches
}

struct ArchiveDTO {
    1: string archive_id
    2: string encounter_no
    3: string case_no
    4: string snapshot_hash
    5: i32 snapshot_version
    6: string status
    7: string manifest_json
    8: string created_by
    9: i64 created_at_ms
}

struct CreateArchiveReq {
    1: string encounter_no
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct CreateArchiveResp {
    1: base.BaseResp base
    2: ArchiveDTO archive
}

struct GetArchiveReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetArchiveResp {
    1: base.BaseResp base
    2: ArchiveDTO archive
}

struct ArchiveSearchResultDTO {
    1: string archive_id
    2: string encounter_no
    3: string case_no
    4: string patient_id
    5: string department
    6: string attending_doctor_id
    7: string match_location
    8: string snippet
    9: string snapshot_hash
    10: i64 archived_at_ms
    11: string patient_name
    12: string ward_id
    13: string ward_name
}

struct SearchArchivesReq {
    1: string query
    2: string department
    3: string doc_type
    4: i64 from_ms
    5: i64 to_ms
    6: string doctor_id
    7: i32 limit
    8: i32 offset
}

struct SearchArchivesResp {
    1: base.BaseResp base
    2: list<ArchiveSearchResultDTO> results
}

struct CreateExportTaskReq {
    1: string archive_id
    2: string export_kind
    3: string request_id
    4: string doctor_id
}

struct CreateExportTaskResp {
    1: base.BaseResp base
    2: ExportTaskDTO task
}

struct ExportTaskDTO {
    1: string task_id
    2: string archive_id
    3: string export_kind
    4: string status
    5: string file_name
    6: string content_type
    7: string content_hash
    8: i64 content_size
    9: string error_code
    10: string requested_by
    11: i64 created_at_ms
    12: i64 completed_at_ms
}

struct GetExportTaskReq {
    1: string task_id
    2: string doctor_id
}

struct GetExportTaskResp {
    1: base.BaseResp base
    2: ExportTaskDTO task
}

struct GetExportContentReq {
    1: string task_id
    2: string doctor_id
}

struct GetExportContentResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: string content_hash
    5: binary content
}

struct StatisticRowDTO {
    1: string dataset
    2: string grouping
    3: string dimension
    4: string metric
    5: i64 value
}

struct GetStatisticsReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string doctor_id
}

struct GetStatisticsResp {
    1: base.BaseResp base
    2: list<StatisticRowDTO> rows
    3: i64 generated_at_ms
}

struct GetStatisticsCsvResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: binary content
}

struct DoctorWardAssignmentDTO {
    1: string assignment_id
    2: string doctor_id
    3: string ward_id
    4: string assignment_role
    5: bool active
    6: i64 valid_from_ms
    7: i64 valid_until_ms
    8: string reason
    9: string created_by
    10: i64 created_at_ms
    11: i64 updated_at_ms
}

struct UpsertDoctorWardAssignmentReq {
    1: string target_doctor_id
    2: string ward_id
    3: string assignment_role
    4: bool active
    5: i64 valid_from_ms
    6: i64 valid_until_ms
    7: string reason
    8: string request_id
    9: string doctor_id
}

struct UpsertDoctorWardAssignmentResp {
    1: base.BaseResp base
    2: DoctorWardAssignmentDTO assignment
}

struct UpsertDoctorPatientGrantReq {
    1: string target_doctor_id
    2: string patient_id
    3: bool active
    4: i64 valid_until_ms
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpsertDoctorPatientGrantResp {
    1: base.BaseResp base
    2: string target_doctor_id
    3: string patient_id
    4: bool active
}

struct ListPatientArchivesReq {
    1: string patient_id
    2: i32 limit
    3: i32 offset
}

struct ListPatientArchivesResp {
    1: base.BaseResp base
    2: list<ArchiveDTO> archives
}

struct RebuildArchiveSearchIndexReq {
    1: string request_id
    2: string doctor_id
}

struct RebuildArchiveSearchIndexResp {
    1: base.BaseResp base
    2: i32 rebuilt_count
}

struct PreAdmissionDTO {
    1: string pre_admission_no
    2: string case_no
    3: string patient_id
    4: string source
    5: string department
    6: string preferred_ward_id
    7: string preferred_bed_id
    8: string reservation_no
    9: string reserved_bed_id
    10: i64 reservation_expires_at_ms
    11: string admission_reason
    12: string preliminary_diagnosis
    13: i64 expected_admitted_at_ms
    14: string priority
    15: string attention
    16: string status
    17: string encounter_no
    18: string cancellation_reason
    19: i64 cancelled_at_ms
    20: i64 version
    21: bool demo
    22: i64 created_at_ms
    23: i64 updated_at_ms
    24: string source_encounter_id
}

struct CreatePreAdmissionReq {
    1: string case_no
    2: string source
    3: string department
    4: string ward_id
    5: string bed_id
    6: string admission_reason
    7: string preliminary_diagnosis
    8: i64 expected_admitted_at_ms
    9: string priority
    10: string attention
    11: i64 reservation_expires_at_ms
    12: string request_id
    13: string doctor_id
    14: string source_encounter_id
}

struct CreatePreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct GetPreAdmissionReq {
    1: string pre_admission_no
    2: string doctor_id
}

struct GetPreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct ListPreAdmissionsReq {
    1: string patient_id
    2: string ward_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListPreAdmissionsResp {
    1: base.BaseResp base
    2: list<PreAdmissionDTO> pre_admissions
}

struct ReservePreAdmissionBedReq {
    1: string pre_admission_no
    2: string bed_id
    3: i64 expires_at_ms
    4: i64 expected_version
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ReservePreAdmissionBedResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct CancelPreAdmissionReq {
    1: string pre_admission_no
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CancelPreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct AdmitPreAdmissionReq {
    1: string pre_admission_no
    2: string attending_doctor_id
    3: string responsible_nursing_resource
    4: string nursing_level
    5: string condition_level
    6: string chief_complaint
    7: string admission_diagnosis
    8: i64 effective_admitted_at_ms
    9: string reason
    10: i64 expected_version
    11: string request_id
    12: string doctor_id
}

struct AdmitPreAdmissionResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
    3: PreAdmissionDTO pre_admission
}

struct BedWaitlistDTO {
    1: string waitlist_id
    2: string pre_admission_no
    3: string patient_id
    4: string ward_id
    5: string priority
    6: string status
    7: i64 enqueued_at_ms
    8: i64 expires_at_ms
    9: i64 ended_at_ms
}

struct ListBedWaitlistReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedWaitlistResp {
    1: base.BaseResp base
    2: list<BedWaitlistDTO> entries
}

struct BedCleaningTaskDTO {
    1: string task_id
    2: string bed_id
    3: string ward_id
    4: string encounter_no
    5: string status
    6: string priority
    7: string reason
    8: i64 requested_at_ms
    9: i64 due_at_ms
    10: string started_by
    11: i64 started_at_ms
    12: string completed_by
    13: i64 completed_at_ms
    14: i64 version
}

struct ListBedCleaningTasksReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedCleaningTasksResp {
    1: base.BaseResp base
    2: list<BedCleaningTaskDTO> tasks
}

struct CompleteBedCleaningReq {
    1: string task_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CompleteBedCleaningResp {
    1: base.BaseResp base
    2: BedCleaningTaskDTO task
    3: BedDTO bed
}

struct BedOccupancyDTO {
    1: string occupancy_id
    2: string encounter_no
    3: string bed_id
    4: i64 started_at_ms
    5: i64 ended_at_ms
    6: string reason
    7: string actor_id
    8: string request_id
}

struct ListBedOccupancyHistoryReq {
    1: string bed_id
    2: string encounter_no
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedOccupancyHistoryResp {
    1: base.BaseResp base
    2: list<BedOccupancyDTO> occupancies
}

struct NurseStationDTO {
    1: string nurse_station_id
    2: string ward_id
    3: string name
    4: bool enabled
    5: bool demo
    6: i64 created_at_ms
    7: i64 updated_at_ms
}

struct CreateNurseStationReq {
    1: string ward_id
    2: string name
    3: bool demo
    4: string request_id
    5: string operator_id
}

struct CreateNurseStationResp {
    1: base.BaseResp base
    2: NurseStationDTO nurse_station
}

struct ListNurseStationsReq {
    1: string ward_id
    2: bool include_disabled
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListNurseStationsResp {
    1: base.BaseResp base
    2: list<NurseStationDTO> nurse_stations
}

struct AssignBedNurseStationReq {
    1: string bed_id
    2: string nurse_station_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct AssignBedNurseStationResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct StaffCredentialDTO {
    1: string credential_id
    2: string staff_id
    3: string staff_kind
    4: string job_role
    5: string professional_title
    6: string nursing_level
    7: string status
    8: list<string> permissions
    9: i64 valid_from_ms
    10: i64 valid_until_ms
    11: i64 version
    12: string reason
    13: i64 updated_at_ms
}

struct UpsertStaffCredentialReq {
    1: string target_staff_id
    2: string staff_kind
    3: string job_role
    4: string professional_title
    5: string nursing_level
    6: string status
    7: list<string> permissions
    8: i64 valid_from_ms
    9: i64 valid_until_ms
    10: string reason
    11: string request_id
    12: string operator_id
}

struct UpsertStaffCredentialResp {
    1: base.BaseResp base
    2: StaffCredentialDTO credential
}

struct GetStaffAuthorizationReq {
    1: string target_staff_id
    2: string staff_kind
    3: string ward_id
    4: string action
    5: i64 at_ms
    6: string operator_id
}

struct GetStaffAuthorizationResp {
    1: base.BaseResp base
    2: bool allowed
    3: list<string> reasons
    4: StaffCredentialDTO credential
}

struct CoverageAssignmentDTO {
    1: string coverage_id
    2: string staff_id
    3: string staff_kind
    4: string ward_id
    5: string nurse_station_id
    6: string coverage_role
    7: list<string> scopes
    8: i64 valid_from_ms
    9: i64 valid_until_ms
    10: string status
    11: string reason
    12: i64 version
    13: i64 updated_at_ms
}

struct CreateCoverageAssignmentReq {
    1: string staff_id
    2: string staff_kind
    3: string ward_id
    4: string nurse_station_id
    5: string coverage_role
    6: list<string> scopes
    7: i64 valid_from_ms
    8: i64 valid_until_ms
    9: string reason
    10: string request_id
    11: string operator_id
}

struct CreateCoverageAssignmentResp {
    1: base.BaseResp base
    2: CoverageAssignmentDTO coverage
}

struct CancelCoverageAssignmentReq {
    1: string coverage_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct CancelCoverageAssignmentResp {
    1: base.BaseResp base
    2: CoverageAssignmentDTO coverage
}

struct ListCoverageAssignmentsReq {
    1: string staff_id
    2: string ward_id
    3: string status
    4: string operator_id
    5: i32 limit
    6: i32 offset
}

struct ListCoverageAssignmentsResp {
    1: base.BaseResp base
    2: list<CoverageAssignmentDTO> assignments
}

struct WardStandardDTO {
    1: string standard_id
    2: string ward_id
    3: i64 standard_version
    4: string ward_type
    5: string status
    6: list<string> supported_care_levels
    7: string config_json
    8: i64 effective_from_ms
    9: i64 effective_until_ms
    10: string published_by
    11: i64 published_at_ms
    12: i64 version
    13: string reason
    14: i64 updated_at_ms
}

struct CreateWardStandardReq {
    1: string ward_id
    2: string ward_type
    3: list<string> supported_care_levels
    4: string config_json
    5: i64 effective_from_ms
    6: string reason
    7: string request_id
    8: string operator_id
}

struct CreateWardStandardResp {
    1: base.BaseResp base
    2: WardStandardDTO standard
}

struct PublishWardStandardReq {
    1: string standard_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct PublishWardStandardResp {
    1: base.BaseResp base
    2: WardStandardDTO standard
}

struct ListWardStandardsReq {
    1: string ward_id
    2: string status
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListWardStandardsResp {
    1: base.BaseResp base
    2: list<WardStandardDTO> standards
}

struct WardStandardImpactDTO {
    1: string standard_id
    2: string ward_id
    3: i32 active_encounters
    4: i32 active_nursing_tasks
    5: i32 active_charges
    6: i64 estimated_impact_amount_cents
    7: string impact_json
}

struct PreviewWardStandardImpactReq {
    1: string standard_id
    2: string operator_id
}

struct PreviewWardStandardImpactResp {
    1: base.BaseResp base
    2: WardStandardImpactDTO impact
}

struct MigrateInpatientWardStandardReq {
    1: string encounter_no
    2: string standard_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct MigrateInpatientWardStandardResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct NursingLevelDTO {
    1: string level_order_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nursing_level
    6: string basis
    7: i64 effective_from_ms
    8: i64 effective_until_ms
    9: string standard_id
    10: string ordered_by
    11: i64 version
    12: i64 created_at_ms
}

struct SetPatientNursingLevelReq {
    1: string encounter_no
    2: string nursing_level
    3: string basis
    4: i64 effective_from_ms
    5: i64 expected_version
    6: string reason
    7: string request_id
    8: string doctor_id
}

struct SetPatientNursingLevelResp {
    1: base.BaseResp base
    2: NursingLevelDTO level
}

struct ListPatientNursingLevelsReq {
    1: string encounter_no
    2: bool include_history
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListPatientNursingLevelsResp {
    1: base.BaseResp base
    2: list<NursingLevelDTO> levels
}

struct NursingTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string task_type
    7: string title
    8: string requirements
    9: string priority
    10: i64 planned_at_ms
    11: i64 due_at_ms
    12: string assigned_staff_id
    13: string status
    14: string result_json
    15: bool abnormal
    16: bool double_check_required
    17: string primary_staff_id
    18: string checker_staff_id
    19: i64 completed_at_ms
    20: i64 version
    21: bool demo
    22: string source_type
    23: string source_id
    24: i64 source_version
}

struct CreateNursingTaskReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string task_type
    4: string title
    5: string requirements
    6: string priority
    7: i64 planned_at_ms
    8: i64 due_at_ms
    9: string assigned_staff_id
    10: bool double_check_required
    11: bool demo
    12: string request_id
    13: string doctor_id
}

struct CreateNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct AssignNursingTaskReq {
    1: string task_id
    2: string assigned_staff_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct AssignNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct CompleteNursingTaskReq {
    1: string task_id
    2: string outcome
    3: string result_json
    4: bool abnormal
    5: bool double_check_required
    6: string checker_staff_id
    7: i64 expected_version
    8: string reason
    9: string request_id
    10: string doctor_id
}

struct CompleteNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct ListNursingTasksReq {
    1: string encounter_no
    2: string ward_id
    3: string nurse_station_id
    4: string assigned_staff_id
    5: string status
    6: string task_type
    7: string doctor_id
    8: i32 limit
    9: i32 offset
}

struct ListNursingTasksResp {
    1: base.BaseResp base
    2: list<NursingTaskDTO> tasks
}

struct ClinicalHandoverDTO {
    1: string handover_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string shift_code
    7: string from_staff_id
    8: string to_staff_id
    9: string status
    10: string snapshot_json
    11: string handover_note
    12: i64 acknowledged_at_ms
    13: i64 version
    14: i64 created_at_ms
}

struct CreateClinicalHandoverReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string shift_code
    4: string to_staff_id
    5: string handover_note
    6: string request_id
    7: string doctor_id
}

struct CreateClinicalHandoverResp {
    1: base.BaseResp base
    2: ClinicalHandoverDTO handover
}

struct AcknowledgeClinicalHandoverReq {
    1: string handover_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct AcknowledgeClinicalHandoverResp {
    1: base.BaseResp base
    2: ClinicalHandoverDTO handover
}

struct ListClinicalHandoversReq {
    1: string encounter_no
    2: string ward_id
    3: string nurse_station_id
    4: string to_staff_id
    5: string status
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct ListClinicalHandoversResp {
    1: base.BaseResp base
    2: list<ClinicalHandoverDTO> handovers
}

struct WardShiftDTO {
    1: string shift_id
    2: string ward_id
    3: string shift_type
    4: string coverage_scope
    5: string primary_staff_id
    6: string backup_staff_id
    7: string escalation_staff_id
    8: i64 starts_at_ms
    9: i64 ends_at_ms
    10: string status
    11: i64 version
    12: string reason
    13: i64 created_at_ms
}

struct CreateWardShiftReq {
    1: string ward_id
    2: string shift_type
    3: string coverage_scope
    4: string primary_staff_id
    5: string backup_staff_id
    6: string escalation_staff_id
    7: i64 starts_at_ms
    8: i64 ends_at_ms
    9: string reason
    10: string request_id
    11: string operator_id
}

struct CreateWardShiftResp {
    1: base.BaseResp base
    2: WardShiftDTO shift
}

struct SetWardShiftPublishedReq {
    1: string shift_id
    2: bool published
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct SetWardShiftPublishedResp {
    1: base.BaseResp base
    2: WardShiftDTO shift
}

struct ListWardShiftsReq {
    1: string ward_id
    2: string status
    3: i64 from_ms
    4: i64 to_ms
    5: string operator_id
    6: i32 limit
    7: i32 offset
}

struct ListWardShiftsResp {
    1: base.BaseResp base
    2: list<WardShiftDTO> shifts
}

struct AttendingDoctorChangeDTO {
    1: string change_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string from_doctor_id
    6: string to_doctor_id
    7: i64 effective_at_ms
    8: string reason
    9: string pending_items_json
    10: string status
    11: i64 accepted_at_ms
    12: i64 version
}

struct ChangeAttendingDoctorReq {
    1: string encounter_no
    2: string to_doctor_id
    3: i64 effective_at_ms
    4: string pending_items_json
    5: string reason
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct ChangeAttendingDoctorResp {
    1: base.BaseResp base
    2: AttendingDoctorChangeDTO change
    3: EncounterDTO encounter
}

struct AcceptAttendingDoctorChangeReq {
    1: string change_id
    2: i64 expected_version
    3: string request_id
    4: string doctor_id
}

struct AcceptAttendingDoctorChangeResp {
    1: base.BaseResp base
    2: AttendingDoctorChangeDTO change
}

struct NurseStationPatientDTO {
    1: string encounter_no
    2: string patient_id
    3: string display_name
    4: string gender
    5: i32 age
    6: string ward_id
    7: string bed_id
    8: string nurse_station_id
    9: string attending_doctor_id
    10: string nursing_level
    11: i64 admitted_at_ms
    12: string isolation_kind
    13: list<string> risk_summary
}

struct NurseStationBoardDTO {
    1: string nurse_station_id
    2: string ward_id
    3: i64 generated_at_ms
    4: list<NurseStationPatientDTO> patients
    5: list<BedDTO> beds
    6: list<NursingTaskDTO> tasks
    7: list<ClinicalHandoverDTO> handovers
    8: list<string> alerts
}

struct GetNurseStationBoardReq {
    1: string nurse_station_id
    2: string operator_id
    3: i32 task_limit
}

struct GetNurseStationBoardResp {
    1: base.BaseResp base
    2: NurseStationBoardDTO board
}

struct InpatientRecordDTO {
    1: string record_id
    2: string resource_type
    3: string business_no
    4: string encounter_no
    5: string patient_id
    6: string ward_id
    7: string status
    8: i64 version
    9: string priority
    10: string source_type
    11: string source_id
    12: i64 effective_at_ms
    13: i64 amount_cents
    14: string data_json
    15: i64 created_at_ms
    16: i64 updated_at_ms
}

struct CreateInpatientRecordReq {
    1: string resource_type
    2: string business_no
    3: string encounter_no
    4: string priority
    5: string source_type
    6: string source_id
    7: i64 effective_at_ms
    8: i64 amount_cents
    9: string data_json
    10: string request_id
    11: string doctor_id
}

struct CreateInpatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct TransitionInpatientRecordReq {
    1: string record_id
    2: string action
    3: i64 expected_version
    4: string reason
    5: string data_json
    6: string secondary_actor_id
    7: i64 effective_at_ms
    8: string request_id
    9: string doctor_id
}

struct TransitionInpatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct ListInpatientRecordsReq {
    1: string encounter_no
    2: string patient_id
    3: string ward_id
    4: string resource_type
    5: string status
    6: string doctor_id
    7: i32 limit
    8: i32 offset
}

struct ListInpatientRecordsResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct InpatientObservationDTO {
    1: string observation_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string category
    7: string code
    8: double numeric_value
    9: bool has_numeric_value
    10: string unit
    11: i64 measured_at_ms
    12: i64 recorded_at_ms
    13: bool abnormal
    14: string risk_level
    15: string data_json
    16: string recorded_by
}

struct RecordInpatientObservationReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string category
    4: string code
    5: double numeric_value
    6: bool has_numeric_value
    7: string unit
    8: i64 measured_at_ms
    9: bool abnormal
    10: string risk_level
    11: string data_json
    12: string request_id
    13: string doctor_id
}

struct RecordInpatientObservationResp {
    1: base.BaseResp base
    2: InpatientObservationDTO observation
}

struct InpatientObservationInput {
    1: string category
    2: string code
    3: double numeric_value
    4: bool has_numeric_value
    5: string unit
    6: i64 measured_at_ms
    7: bool abnormal
    8: string risk_level
    9: string data_json
}

struct RecordInpatientObservationBatchReq {
    1: string encounter_no
    2: string nurse_station_id
    3: list<InpatientObservationInput> observations
    4: string request_id
    5: string doctor_id
}

struct RecordInpatientObservationBatchResp {
    1: base.BaseResp base
    2: list<InpatientObservationDTO> observations
}

struct ListInpatientObservationsReq {
    1: string encounter_no
    2: string category
    3: string code
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListInpatientObservationsResp {
    1: base.BaseResp base
    2: list<InpatientObservationDTO> observations
}

struct GetInpatientFluidBalanceReq {
    1: string encounter_no
    2: i64 from_ms
    3: i64 to_ms
    4: string doctor_id
}

struct GetInpatientFluidBalanceResp {
    1: base.BaseResp base
    2: i64 intake_ml
    3: i64 output_ml
    4: i64 balance_ml
    5: i32 entry_count
    6: bool truncated
    7: string daily_json
}

struct CalculateInpatientEarlyWarningScoreReq {
    1: string encounter_no
    2: i64 at_ms
    3: string request_id
    4: string doctor_id
}

struct CalculateInpatientEarlyWarningScoreResp {
    1: base.BaseResp base
    2: i32 total_score
    3: string risk_level
    4: string components_json
    5: string task_id
}

struct PatientInpatientPortalDTO {
    1: string patient_id
    2: optional EncounterDTO active_encounter
    3: list<EncounterDTO> encounters
    4: list<PreAdmissionDTO> pre_admissions
    5: list<NursingLevelDTO> nursing_levels
    6: list<InpatientRecordDTO> records
    7: list<InpatientObservationDTO> observations
    8: i64 generated_at_ms
    9: list<ClinicalResultDTO> clinical_results
}

struct GetPatientInpatientPortalReq {
    1: string patient_id
}

struct GetPatientInpatientPortalResp {
    1: base.BaseResp base
    2: PatientInpatientPortalDTO portal
}

struct ListPatientInpatientRecordsReq {
    1: string patient_id
    2: string encounter_no
    3: string resource_type
    4: i32 limit
    5: i32 offset
}

struct ListPatientInpatientRecordsResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct RespondPatientRecordReq {
    1: string patient_id
    2: string record_id
    3: string action
    4: string reason
    5: string request_id
}

struct RespondPatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct SubmitPatientRequestReq {
    1: string patient_id
    2: string encounter_no
    3: string request_type
    4: string title
    5: string data_json
    6: string request_id
}

struct SubmitPatientRequestResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct DualControlApprovalDTO {
    1: string approval_id
    2: string action
    3: string resource_type
    4: string resource_id
    5: string payload_hash
    6: string status
    7: string requested_by
    8: string decided_by
    9: string request_reason
    10: string decision_reason
    11: i64 version
    12: i64 created_at_ms
    13: i64 decided_at_ms
    14: i64 applied_at_ms
    15: i64 expires_at_ms
    16: string application_request_id
    17: string ward_id
}

struct CreateDualControlApprovalReq {
    1: string action
    2: string resource_type
    3: string resource_id
    4: string payload_json
    5: string reason
    6: string request_id
    7: string operator_id
    8: string ward_id
}

struct CreateDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct DecideDualControlApprovalReq {
    1: string approval_id
    2: i64 expected_version
    3: string decision
    4: string reason
    5: string request_id
    6: string operator_id
}

struct DecideDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct VerifyDualControlApprovalReq {
    1: string approval_id
    2: string action
    3: string resource_type
    4: string resource_id
    5: string payload_json
    6: string operator_id
    7: string request_id
}

struct VerifyDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct MarkDualControlApprovalAppliedReq {
    1: string approval_id
    2: string request_id
    3: string operator_id
}

struct MarkDualControlApprovalAppliedResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct InpatientPriceRuleDTO {
    1: string price_record_id
    2: string item_code
    3: string category
    4: string billing_mode
    5: i64 unit_price_cents
    6: string charge_trigger
    7: string department
    8: string ward_id
    9: string bed_class
    10: string nursing_level
    11: string doctor_title
    12: i64 effective_from_ms
    13: i64 effective_until_ms
    14: string status
    15: i64 version
    16: string created_by
    17: i64 created_at_ms
    18: string approved_by
    19: list<string> included_item_codes
    20: bool admission_day_charge
    21: bool discharge_day_charge
    22: bool transfer_day_charge
    23: string partial_day_mode
    24: bool auto_bill
}

struct CreateInpatientPriceRuleReq {
    1: string item_code
    2: string category
    3: string billing_mode
    4: i64 unit_price_cents
    5: string charge_trigger
    6: string department
    7: string ward_id
    8: string bed_class
    9: string nursing_level
    10: string doctor_title
    11: i64 effective_from_ms
    12: i64 effective_until_ms
    13: string request_id
    14: string operator_id
    15: string approved_by
    16: list<string> included_item_codes
    17: string approval_id
    18: bool admission_day_charge
    19: bool discharge_day_charge
    20: bool transfer_day_charge
    21: string partial_day_mode
    22: bool auto_bill
}

struct CreateInpatientPriceRuleResp {
    1: base.BaseResp base
    2: InpatientPriceRuleDTO rule
}

struct InpatientChargeDTO {
    1: string charge_id
    2: string encounter_no
    3: string patient_id
    4: string source_type
    5: string source_id
    6: string item_code
    7: string category
    8: string billing_mode
    9: i64 quantity
    10: i64 unit_price_cents
    11: i64 amount_cents
    12: string price_record_id
    13: i64 price_version
    14: string charge_trigger
    15: string status
    16: i64 effective_at_ms
    17: string created_by
    18: i64 created_at_ms
}

struct CreateInpatientChargeReq {
    1: string encounter_no
    2: string source_type
    3: string source_id
    4: string item_code
    5: string charge_trigger
    6: i32 quantity
    7: i64 effective_at_ms
    8: string request_id
    9: string operator_id
}

struct CreateInpatientChargeResp {
    1: base.BaseResp base
    2: InpatientChargeDTO charge
}

struct InpatientSettlementDTO {
    1: string settlement_id
    2: string encounter_no
    3: string patient_id
    4: i64 version
    5: i64 total_charge_cents
    6: i64 paid_cents
    7: i64 refunded_cents
    8: i64 net_due_cents
    9: string status
    10: string billing_order_no
    11: string snapshot_json
    12: i64 created_at_ms
    13: i64 updated_at_ms
}

struct InpatientBillingOrderDTO {
    1: string order_no
    2: string session_id
    3: i64 total_amount_cents
    4: i64 balance_paid_cents
    5: i64 channel_paid_cents
    6: string status
    7: i64 paid_at_ms
    8: i64 created_at_ms
    9: string order_type
    10: string external_ref
}

struct ListInpatientBillingReq {
    1: string patient_id
    2: string encounter_no
    3: i32 limit
    4: i32 offset
}

struct InpatientChargeAdjustmentDTO {
    1: string adjustment_id
    2: string encounter_no
    3: string patient_id
    4: string charge_id
    5: string adjustment_type
    6: i64 adjustment_value
    7: i64 original_amount_cents
    8: i64 adjustment_cents
    9: i64 final_amount_cents
    10: string status
    11: string reason
    12: string evidence_json
    13: string approval_id
    14: string requested_by
    15: string approved_by
    16: i64 created_at_ms
}

struct CreateInpatientChargeAdjustmentReq {
    1: string encounter_no
    2: string charge_id
    3: string adjustment_type
    4: i64 adjustment_value
    5: string reason
    6: string evidence_json
    7: string approval_id
    8: string request_id
    9: string operator_id
}

struct CreateInpatientChargeAdjustmentResp {
    1: base.BaseResp base
    2: InpatientChargeAdjustmentDTO adjustment
}

struct ListInpatientBillingResp {
    1: base.BaseResp base
    2: list<InpatientChargeDTO> charges
    3: list<InpatientSettlementDTO> settlements
    4: list<InpatientBillingOrderDTO> orders
    5: list<InpatientChargeAdjustmentDTO> adjustments
}

struct ClinicalResultDTO {
    1: string result_id
    2: string result_no
    3: i32 report_version
    4: string encounter_no
    5: string patient_id
    6: string request_record_id
    7: string request_business_no
    8: string result_kind
    9: string status
    10: string source_system
    11: string source_result_id
    12: string source_version
    13: string summary
    14: string content_json
    15: bool critical
    16: string critical_record_id
    17: i64 published_at_ms
    18: i64 created_at_ms
}

struct PublishClinicalResultReq {
    1: string result_no
    2: string request_record_id
    3: string result_kind
    4: string source_system
    5: string source_result_id
    6: string source_version
    7: string summary
    8: string content_json
    9: bool critical
    10: i64 published_at_ms
    11: string request_id
    12: string operator_id
}

struct PublishClinicalResultResp {
    1: base.BaseResp base
    2: ClinicalResultDTO clinical_result
}

struct ListClinicalResultsReq {
    1: string encounter_no
    2: string request_record_id
    3: bool include_superseded
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListClinicalResultsResp {
    1: base.BaseResp base
    2: list<ClinicalResultDTO> results
}

struct DispenseInpatientMedicationReq {
    1: string order_record_id
    2: string request_id
    3: string operator_id
}

struct DispenseInpatientMedicationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO dispense
}

struct ResolveInpatientPriceReq {
    1: string encounter_no
    2: string item_code
    3: string charge_trigger
    4: i32 quantity
    5: i64 at_ms
    6: string operator_id
}

struct ResolveInpatientPriceResp {
    1: base.BaseResp base
    2: string price_record_id
    3: string item_code
    4: string category
    5: string billing_mode
    6: i64 unit_price_cents
    7: i64 total_price_cents
    8: string explanation_json
}

struct CreateAutomaticInpatientChargeReq {
    1: string encounter_no
    2: string source_type
    3: string source_id
    4: string item_code
    5: string charge_trigger
    6: i32 quantity
    7: i64 effective_at_ms
    8: string request_id
    9: string operator_id
}

struct CreateAutomaticInpatientChargeResp {
    1: base.BaseResp base
    2: InpatientRecordDTO charge
}

struct CreateInpatientSettlementReq {
    1: string encounter_no
    2: string request_id
    3: string operator_id
    4: bool disable_auto_deduct = false
}

struct CreateInpatientSettlementResp {
    1: base.BaseResp base
    2: InpatientRecordDTO settlement
    3: InpatientSettlementDTO detail
}

struct CreateInpatientFinancialTransactionReq {
    1: string source_record_id
    2: string transaction_type
    3: i64 amount_cents
    4: string channel
    5: string reason
    6: string external_transaction_id
    7: string secondary_actor_id
    8: string request_id
    9: string operator_id
}

struct CreateInpatientFinancialTransactionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transaction
}

struct CompleteInpatientFinancialTransactionReq {
    1: string transaction_record_id
    2: string action
    3: string external_transaction_id
    4: string reason
    5: string request_id
    6: string operator_id
}

struct CompleteInpatientFinancialTransactionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transaction
}

struct RefundInpatientBillingOrderReq {
    1: string billing_order_no
    2: string patient_id
    3: string encounter_no
    4: string reason
    5: string secondary_actor_id
    6: string request_id
    7: string operator_id
    8: string approval_id
}

struct RefundInpatientBillingOrderResp {
    1: base.BaseResp base
    2: string billing_order_no
    3: string status
    4: i64 refunded_cents
    5: i64 current_balance_cents
}

struct CreateInpatientVerbalOrderReq {
    1: string encounter_no
    2: string ordered_doctor_id
    3: string urgency
    4: string reason
    5: i64 confirmation_due_at_ms
    6: string data_json
    7: string request_id
    8: string doctor_id
}

struct CreateInpatientVerbalOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO order
}

struct ConfirmInpatientVerbalOrderReq {
    1: string record_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ConfirmInpatientVerbalOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO order
}

struct CreateInpatientMedicationReconciliationReq {
    1: string encounter_no
    2: string items_json
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CreateInpatientMedicationReconciliationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO reconciliation
}

struct ConfirmInpatientMedicationReconciliationReq {
    1: string record_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ConfirmInpatientMedicationReconciliationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO reconciliation
}

struct ReviewInpatientMedicationOrderReq {
    1: string order_record_id
    2: string decision
    3: string opinion
    4: string reason
    5: string request_id
    6: string operator_id
}

struct ReviewInpatientMedicationOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO review
    3: InpatientRecordDTO order
}

struct ReturnInpatientMedicationReq {
    1: string dispense_record_id
    2: i32 quantity
    3: string reason
    4: string data_json
    5: string request_id
    6: string operator_id
}

struct ReturnInpatientMedicationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO return_record
}

struct CreateInpatientOrderSetTemplateReq {
    1: string name
    2: string items_json
    3: string request_id
    4: string doctor_id
}

struct CreateInpatientOrderSetTemplateResp {
    1: base.BaseResp base
    2: InpatientRecordDTO template
}

struct ApplyInpatientOrderSetReq {
    1: string encounter_no
    2: string template_record_id
    3: string request_id
    4: string doctor_id
}

struct ApplyInpatientOrderSetResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct ListConsumableUsageReq {
    1: string patient_id
    2: string batch_no
    3: string serial_no
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListConsumableUsageResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> usages
}

struct RecallConsumableBatchReq {
    1: string batch_no
    2: string reason
    3: string request_id
    4: string operator_id
}

struct RecallConsumableBatchResp {
    1: base.BaseResp base
    2: i32 affected_count
    3: list<string> follow_up_record_ids
}

struct InpatientWorkloadRowDTO {
    1: string staff_id
    2: string role
    3: string ward_id
    4: string nurse_station_id
    5: string shift_type
    6: string metric
    7: string dataset
    8: i64 event_count
    9: i64 total_minutes
    10: list<string> source_ids
}

struct QueryInpatientWorkloadReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct QueryInpatientWorkloadResp {
    1: base.BaseResp base
    2: list<InpatientWorkloadRowDTO> rows
    3: i64 generated_at_ms
}

struct CreateInpatientWorkloadSnapshotReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string request_id
    7: string operator_id
}

struct InpatientWorkloadSnapshotDTO {
    1: string snapshot_id
    2: i64 from_ms
    3: i64 to_ms
    4: string dataset
    5: string ward_id
    6: string staff_id
    7: string rule_version
    8: string rows_json
    9: i64 source_event_count
    10: string snapshot_hash
    11: i64 generated_at_ms
}

struct CreateInpatientWorkloadSnapshotResp {
    1: base.BaseResp base
    2: InpatientWorkloadSnapshotDTO snapshot
}

struct ListInpatientWorkloadSnapshotsReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string dataset
    5: string operator_id
    6: i32 limit
    7: i32 offset
}

struct ListInpatientWorkloadSnapshotsResp {
    1: base.BaseResp base
    2: list<InpatientWorkloadSnapshotDTO> snapshots
}

struct ExportInpatientWorkloadCsvReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string operator_id
}

struct ExportInpatientWorkloadCsvResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: string content
}

struct ReportInpatientSafetyIncidentReq {
    1: string incident_type
    2: string encounter_no
    3: string category
    4: string severity
    5: i64 occurred_at_ms
    6: i64 discovered_at_ms
    7: string reporter_id
    8: string description
    9: string immediate_action
    10: string related_record_id
    11: string request_id
    12: string operator_id
}

struct ReportInpatientSafetyIncidentResp {
    1: base.BaseResp base
    2: InpatientRecordDTO incident
}

struct InvestigateInpatientSafetyIncidentReq {
    1: string record_id
    2: string investigation
    3: string root_cause
    4: list<string> corrective_actions
    5: i64 due_at_ms
    6: string secondary_actor_id
    7: string request_id
    8: string operator_id
}

struct InvestigateInpatientSafetyIncidentResp {
    1: base.BaseResp base
    2: InpatientRecordDTO incident
    3: list<string> follow_up_record_ids
}

struct InpatientNotificationDTO {
    1: string notification_id
    2: string recipient_id
    3: string recipient_role
    4: string ward_id
    5: string encounter_no
    6: string patient_id
    7: string source_type
    8: string source_id
    9: string title
    10: string severity
    11: string status
    12: i64 due_at_ms
    13: string data_json
    14: i64 version
    15: i64 created_at_ms
    16: i64 acknowledged_at_ms
}

struct ListInpatientNotificationsReq {
    1: string ward_id
    2: string status
    3: string actor_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientNotificationsResp {
    1: base.BaseResp base
    2: list<InpatientNotificationDTO> notifications
}

struct AcknowledgeInpatientNotificationReq {
    1: string notification_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string actor_id
}

struct AcknowledgeInpatientNotificationResp {
    1: base.BaseResp base
    2: InpatientNotificationDTO notification
}

struct CreateInpatientConsultationReq {
    1: string encounter_no
    2: string target_department
    3: string target_doctor_id
    4: string purpose
    5: string urgency
    6: string patient_summary
    7: string key_results_json
    8: i64 expected_due_at_ms
    9: string request_id
    10: string doctor_id
}

struct CreateInpatientConsultationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO consultation
}

struct TransitionInpatientConsultationReq {
    1: string record_id
    2: string action
    3: string assigned_doctor_id
    4: string opinion
    5: string reason
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct TransitionInpatientConsultationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO consultation
}

struct CreateInpatientMDTReq {
    1: string encounter_no
    2: string team_name
    3: list<string> member_ids
    4: string purpose
    5: string patient_summary
    6: i64 planned_at_ms
    7: string request_id
    8: string doctor_id
}

struct CreateInpatientMDTResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct AppendInpatientMDTOpinionReq {
    1: string record_id
    2: string opinion
    3: string recommendation
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct AppendInpatientMDTOpinionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct CloseInpatientMDTReq {
    1: string record_id
    2: string common_opinion
    3: list<string> followup_items
    4: string reason
    5: i64 expected_version
    6: string request_id
    7: string doctor_id
}

struct CloseInpatientMDTResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct CreateInpatientSurgeryReq {
    1: string encounter_no
    2: string procedure_name
    3: string site
    4: string side
    5: string lead_surgeon_id
    6: list<string> assistant_ids
    7: string anesthesia_method
    8: string urgency
    9: i64 planned_at_ms
    10: string preparation_json
    11: string reason
    12: string request_id
    13: string doctor_id
}

struct CreateInpatientSurgeryResp {
    1: base.BaseResp base
    2: InpatientRecordDTO surgery
}

struct TransitionInpatientSurgeryReq {
    1: string record_id
    2: string action
    3: i64 planned_at_ms
    4: string reason
    5: string data_json
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
    9: string secondary_actor_id
}

struct TransitionInpatientSurgeryResp {
    1: base.BaseResp base
    2: InpatientRecordDTO surgery
}

struct CreateInpatientTransfusionReq {
    1: string encounter_no
    2: string blood_type
    3: string product_type
    4: i32 quantity
    5: bool crossmatch_required
    6: string urgency
    7: string indication
    8: i64 expected_due_at_ms
    9: string request_id
    10: string doctor_id
}

struct CreateInpatientTransfusionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct TransitionInpatientTransfusionReq {
    1: string record_id
    2: string action
    3: string blood_bag_no
    4: i32 quantity
    5: string data_json
    6: string reason
    7: i64 expected_version
    8: string request_id
    9: string doctor_id
    10: string secondary_actor_id
}

struct TransitionInpatientTransfusionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct AppendInpatientTransfusionProcessReq {
    1: string record_id
    2: i64 observed_at_ms
    3: double infusion_rate_ml_min
    4: string vital_signs_json
    5: double remaining_volume_ml
    6: string content
    7: i64 expected_version
    8: string request_id
    9: string doctor_id
}

struct AppendInpatientTransfusionProcessResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct EmitInpatientDemoAdapterEventReq {
    1: string event_kind
    2: string record_id
    3: string source_delivery_id
    4: i64 occurred_at_ms
    5: i64 expected_version
    6: string payload_json
    7: string request_id
    8: string operator_id
}

struct EmitInpatientDemoAdapterEventResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
    3: ClinicalResultDTO clinical_result
    4: bool demo
    5: string evidence_boundary
}

struct InpatientScaleRuleDTO {
    1: string rule_id
    2: string scale_type
    3: string version
    4: string status
    5: string config_json
    6: string config_hash
    7: string created_by
    8: i64 created_at_ms
    9: string retired_by
    10: i64 retired_at_ms
}

struct CreateInpatientScaleRuleReq {
    1: string scale_type
    2: string version
    3: string config_json
    4: string request_id
    5: string operator_id
}

struct CreateInpatientScaleRuleResp {
    1: base.BaseResp base
    2: InpatientScaleRuleDTO rule
}

struct RetireInpatientScaleRuleReq {
    1: string rule_id
    2: string reason
    3: string request_id
    4: string operator_id
}

struct RetireInpatientScaleRuleResp {
    1: base.BaseResp base
    2: InpatientScaleRuleDTO rule
}

struct ListInpatientScaleRulesReq {
    1: string scale_type
    2: bool include_retired
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientScaleRulesResp {
    1: base.BaseResp base
    2: list<InpatientScaleRuleDTO> rules
}

struct InpatientAuditEventDTO {
    1: string audit_id
    2: string actor_id
    3: string action
    4: string resource_type
    5: string resource_id
    6: string request_id
    7: string details_json
    8: i64 created_at_ms
}

struct ListInpatientAuditReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string action
    4: string resource_type
    5: string resource_id
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct ListInpatientAuditResp {
    1: base.BaseResp base
    2: list<InpatientAuditEventDTO> events
}

struct CaseRevisionDTO {
    1: string revision_id
    2: string case_no
    3: i64 version
    4: string source_type
    5: string actor_id
    6: string reason
    7: list<string> changed_fields
    8: string before_json
    9: string after_json
    10: string request_id
    11: i64 created_at_ms
}

struct ListCaseRevisionsReq {
    1: string case_no
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListCaseRevisionsResp {
    1: base.BaseResp base
    2: list<CaseRevisionDTO> revisions
}

struct CalculateInpatientRiskScaleReq {
    1: string encounter_no
    2: string scale_type
    3: string scale_version
    4: string answers_json
    5: i64 measured_at_ms
    6: string request_id
    7: string doctor_id
}

struct CalculateInpatientRiskScaleResp {
    1: base.BaseResp base
    2: InpatientObservationDTO observation
    3: string total_score
    4: string risk_level
    5: list<string> task_ids
}

struct InpatientCareDeviceDTO {
    1: string device_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string device_type
    7: string device_identifier
    8: string status
    9: i64 placed_at_ms
    10: string placed_by
    11: i64 last_reviewed_at_ms
    12: string last_reviewed_by
    13: i64 review_due_at_ms
    14: i64 removed_at_ms
    15: string removed_by
    16: string removal_reason
    17: i64 version
    18: string data_json
    19: i64 created_at_ms
    20: i64 updated_at_ms
}

struct PlaceInpatientCareDeviceReq {
    1: string encounter_no
    2: string device_type
    3: string device_identifier
    4: i64 placed_at_ms
    5: i64 review_due_at_ms
    6: string data_json
    7: string request_id
    8: string doctor_id
}

struct PlaceInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
    3: string task_id
}

struct ReviewInpatientCareDeviceReq {
    1: string device_id
    2: i64 expected_version
    3: i64 next_review_due_at_ms
    4: string data_json
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ReviewInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
    3: string task_id
}

struct RemoveInpatientCareDeviceReq {
    1: string device_id
    2: i64 expected_version
    3: string reason
    4: string data_json
    5: string request_id
    6: string doctor_id
}

struct RemoveInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
}

struct ListInpatientCareDevicesReq {
    1: string encounter_no
    2: string status
    3: string device_type
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListInpatientCareDevicesResp {
    1: base.BaseResp base
    2: list<InpatientCareDeviceDTO> devices
}

struct TerminateInpatientStayReq {
    1: string encounter_no
    2: string termination_type
    3: i64 occurred_at_ms
    4: string reason
    5: string summary_json
    6: string notification_evidence_json
    7: string receiver_confirmation
    8: string secondary_actor_id
    9: string request_id
    10: string doctor_id
}

struct TerminateInpatientStayResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
    3: InpatientRecordDTO record
}

struct CreateInpatientCorrectionReq {
    1: string encounter_no
    2: string correction_type
    3: string target_record_id
    4: string reason
    5: string before_json
    6: string after_json
    7: string evidence_json
    8: string secondary_actor_id
    9: string request_id
    10: string operator_id
}

struct CreateInpatientCorrectionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO correction
    3: EncounterDTO encounter
}

struct CreateInpatientRescueReq {
    1: string encounter_no
    2: string reason
    3: list<string> team_ids
    4: i64 started_at_ms
    5: string initial_json
    6: string request_id
    7: string doctor_id
}

struct CreateInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct AppendInpatientRescueReq {
    1: string record_id
    2: i64 occurred_at_ms
    3: list<string> participant_ids
    4: string content_json
    5: i64 expected_version
    6: string request_id
    7: string doctor_id
}

struct AppendInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct CompleteInpatientRescueReq {
    1: string record_id
    2: i64 ended_at_ms
    3: string outcome
    4: string summary
    5: list<string> reviewer_ids
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct CompleteInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct InpatientCarePlanDTO {
    1: string care_plan_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nursing_diagnosis
    6: string goals_json
    7: string interventions_json
    8: string status
    9: i64 effective_from_ms
    10: i64 effective_until_ms
    11: i64 version
    12: string created_by
    13: i64 created_at_ms
    14: i64 updated_at_ms
}

struct CreateInpatientCarePlanReq {
    1: string encounter_no
    2: string nursing_diagnosis
    3: string goals_json
    4: string interventions_json
    5: i64 effective_from_ms
    6: string request_id
    7: string doctor_id
}

struct CreateInpatientCarePlanResp {
    1: base.BaseResp base
    2: InpatientCarePlanDTO plan
}

struct CompleteInpatientCarePlanReq {
    1: string care_plan_id
    2: string status
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct CompleteInpatientCarePlanResp {
    1: base.BaseResp base
    2: InpatientCarePlanDTO plan
}

struct ListInpatientCarePlansReq {
    1: string encounter_no
    2: bool include_ended
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientCarePlansResp {
    1: base.BaseResp base
    2: list<InpatientCarePlanDTO> plans
}

struct InpatientEducationDTO {
    1: string education_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string topic
    6: string content_json
    7: string delivered_by
    8: i64 delivered_at_ms
    9: string understanding_level
    10: string patient_response_json
    11: i64 next_review_at_ms
    12: i64 created_at_ms
}

struct RecordInpatientEducationReq {
    1: string encounter_no
    2: string topic
    3: string content_json
    4: i64 delivered_at_ms
    5: string understanding_level
    6: string patient_response_json
    7: i64 next_review_at_ms
    8: string request_id
    9: string doctor_id
}

struct RecordInpatientEducationResp {
    1: base.BaseResp base
    2: InpatientEducationDTO education
}

struct ListInpatientEducationReq {
    1: string encounter_no
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListInpatientEducationResp {
    1: base.BaseResp base
    2: list<InpatientEducationDTO> records
}

struct AgentCapabilityReq {
    1: string grant_id
    2: string task_id
    3: string delegation_id
    4: string authorization_id
    5: string capability_id
    6: i32 capability_version
    7: string actor_id
    8: string actor_role
    9: string actor_hospital_id
    10: string actor_department_id
    11: string actor_ward_id
    12: string object_type
    13: string object_id
    14: i64 expected_version
    15: string plan_hash
    16: string idempotency_key
    17: i64 issued_at_ms
    18: i64 expires_at_ms
    19: string signature
    20: string input_json
    21: i64 authorization_version
    22: string nurse_station_id
    23: string assigned_staff_id
    24: string responsible_department
    25: string campus_id
    26: string shift_id
    27: string governance_id
    28: i64 governance_version
    29: string model_name
    30: string prompt_version
    31: string catalog_version
    32: string policy_version
}

struct AgentCapabilityResp {
    1: base.BaseResp base
    2: string outcome
    3: bool authoritative
    4: bool retryable
    5: string result_json
    6: string evidence_json
    7: string object_type
    8: string object_id
    9: i64 object_version
}

struct AgentCapabilityDefinitionDTO {
    1: string capability_id
    2: i32 capability_version
    3: string display_name
    4: string description
    5: list<string> actor_roles
    6: string risk_level
    7: bool reversible
    8: bool default_review_required
    9: string idempotency_scope
    10: bool enabled
    11: string input_schema_json
    12: string output_schema_json
    13: string preconditions_json
    14: string risk_rules_json
    15: string unavailable_reason
    16: string review_id
    17: string reviewed_by
    18: i64 reviewed_at_ms
    19: string published_by
    20: i64 published_at_ms
    21: i64 effective_from_ms
    22: i64 effective_until_ms
    23: string change_reason
    24: i64 row_version
    25: string governance_id
    26: i64 governance_version
}

struct ListAgentCapabilitiesReq {
    1: string actor_role
}

struct ListAgentCapabilitiesResp {
    1: base.BaseResp base
    2: list<AgentCapabilityDefinitionDTO> capabilities
}

struct AgentGovernanceApprovalDTO {
    1: string governance_id
    2: string domain
    3: string reviewer_id
    4: string decision
    5: string evidence_hash
    6: string reason
    7: string request_id
    8: i64 reviewed_at_ms
    9: i64 version
}

struct AgentCapabilityGovernanceDTO {
    1: string governance_id
    2: string capability_id
    3: i64 capability_version
    4: string hospital_id
    5: string campus_id
    6: string department_id
    7: string ward_id
    8: string nurse_station_id
    9: string shift_scope
    10: list<string> data_fields
    11: string model_name
    12: string prompt_version
    13: string catalog_version
    14: string policy_version
    15: string risk_level
    16: string state
    17: string responsible_actor_id
    18: string created_by
    19: i64 effective_from_ms
    20: i64 expires_at_ms
    21: i64 review_at_ms
    22: string metrics_json
    23: string stop_thresholds_json
    24: string request_id
    25: i64 created_at_ms
    26: i64 updated_at_ms
    27: i64 version
    28: list<AgentGovernanceApprovalDTO> approvals
}

struct CreateAgentGovernanceReq {
    1: string actor_id
    2: string governance_id
    3: string capability_id
    4: i64 capability_version
    5: string hospital_id
    6: string campus_id
    7: string department_id
    8: string ward_id
    9: string nurse_station_id
    10: string shift_scope
    11: list<string> data_fields
    12: string model_name
    13: string prompt_version
    14: string catalog_version
    15: string policy_version
    16: string risk_level
    17: string responsible_actor_id
    18: i64 effective_from_ms
    19: i64 expires_at_ms
    20: i64 review_at_ms
    21: string metrics_json
    22: string stop_thresholds_json
    23: string request_id
}

struct CreateAgentGovernanceResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct DecideAgentGovernanceApprovalReq {
    1: string reviewer_id
    2: string governance_id
    3: string domain
    4: string decision
    5: string evidence_hash
    6: string reason
    7: string request_id
}

struct DecideAgentGovernanceApprovalResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct SetAgentGovernanceStateReq {
    1: string actor_id
    2: string governance_id
    3: i64 expected_version
    4: string action
    5: string reason
    6: string request_id
}

struct SetAgentGovernanceStateResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct GetAgentGovernanceReq {
    1: string governance_id
}

struct GetAgentGovernanceResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct ListAgentGovernanceReq {
    1: string capability_id
    2: string hospital_id
    3: string state
    4: i32 limit
    5: i32 offset
}

struct ListAgentGovernanceResp {
    1: base.BaseResp base
    2: list<AgentCapabilityGovernanceDTO> records
}

struct ResolveAgentGovernedCapabilityReq {
    1: string capability_id
    2: i64 capability_version
    3: string actor_role
    4: string hospital_id
    5: string campus_id
    6: string department_id
    7: string ward_id
    8: string nurse_station_id
    9: string shift_id
    10: string model_name
    11: string prompt_version
    12: string catalog_version
    13: string policy_version
    14: i64 at_ms
}

struct ResolveAgentGovernedCapabilityResp {
    1: base.BaseResp base
    2: AgentCapabilityDefinitionDTO capability
    3: AgentCapabilityGovernanceDTO governance
}

struct InpatientAdapterStatusDTO {
    1: string domain
    2: string state
    3: string version
    4: string evidence_boundary
    5: string reason
}

struct ListInpatientAdapterStatusesReq {}

struct ListInpatientAdapterStatusesResp {
    1: base.BaseResp base
    2: list<InpatientAdapterStatusDTO> adapters
}

service MedicalRecordAssistantService {
    CreateCaseResp CreateCase(1: CreateCaseReq req)
    GetCaseResp GetCase(1: GetCaseReq req)
    ListCasesResp ListCases(1: ListCasesReq req)
    UpdateCaseResp UpdateCase(1: UpdateCaseReq req)
    CreateImportCandidateResp CreateImportCandidate(1: CreateImportCandidateReq req)
    GetImportCandidateResp GetImportCandidate(1: GetImportCandidateReq req)
    AcceptImportCandidateResp AcceptImportCandidate(1: AcceptImportCandidateReq req)
    DiscardImportCandidateResp DiscardImportCandidate(1: DiscardImportCandidateReq req)
    CreatePatientMergeCandidateResp CreatePatientMergeCandidate(1: CreatePatientMergeCandidateReq req)
    DecidePatientMergeCandidateResp DecidePatientMergeCandidate(1: DecidePatientMergeCandidateReq req)
    ListPatientMergeCandidatesResp ListPatientMergeCandidates(1: ListPatientMergeCandidatesReq req)

    CreateWardResp CreateWard(1: CreateWardReq req)
    ListWardsResp ListWards(1: ListWardsReq req)
    CreateCampusResp CreateCampus(1: CreateCampusReq req)
    ListCampusesResp ListCampuses(1: ListCampusesReq req)
    CreateDepartmentResp CreateDepartment(1: CreateDepartmentReq req)
    SetDepartmentDisabledResp SetDepartmentDisabled(1: SetDepartmentDisabledReq req)
    ListDepartmentsResp ListDepartments(1: ListDepartmentsReq req)
    CreateBedResp CreateBed(1: CreateBedReq req)
    ListBedsResp ListBeds(1: ListBedsReq req)
    UpdateBedStatusResp UpdateBedStatus(1: UpdateBedStatusReq req)
    AdmitPatientResp AdmitPatient(1: AdmitPatientReq req)
    GetEncounterResp GetEncounter(1: GetEncounterReq req)
    ListEncountersResp ListEncounters(1: ListEncountersReq req)
    UpdateEncounterResp UpdateEncounter(1: UpdateEncounterReq req)
    TransferBedResp TransferBed(1: TransferBedReq req)
    DischargeEncounterResp DischargeEncounter(1: DischargeEncounterReq req)
    ListEncounterEventsResp ListEncounterEvents(1: ListEncounterEventsReq req)
    CreatePreAdmissionResp CreatePreAdmission(1: CreatePreAdmissionReq req)
    GetPreAdmissionResp GetPreAdmission(1: GetPreAdmissionReq req)
    ListPreAdmissionsResp ListPreAdmissions(1: ListPreAdmissionsReq req)
    ReservePreAdmissionBedResp ReservePreAdmissionBed(1: ReservePreAdmissionBedReq req)
    CancelPreAdmissionResp CancelPreAdmission(1: CancelPreAdmissionReq req)
    AdmitPreAdmissionResp AdmitPreAdmission(1: AdmitPreAdmissionReq req)
    ListBedWaitlistResp ListBedWaitlist(1: ListBedWaitlistReq req)
    ListBedCleaningTasksResp ListBedCleaningTasks(1: ListBedCleaningTasksReq req)
    CompleteBedCleaningResp CompleteBedCleaning(1: CompleteBedCleaningReq req)
    ListBedOccupancyHistoryResp ListBedOccupancyHistory(1: ListBedOccupancyHistoryReq req)
    CreateNurseStationResp CreateNurseStation(1: CreateNurseStationReq req)
    ListNurseStationsResp ListNurseStations(1: ListNurseStationsReq req)
    AssignBedNurseStationResp AssignBedNurseStation(1: AssignBedNurseStationReq req)
    UpsertStaffCredentialResp UpsertStaffCredential(1: UpsertStaffCredentialReq req)
    GetStaffAuthorizationResp GetStaffAuthorization(1: GetStaffAuthorizationReq req)
    CreateCoverageAssignmentResp CreateCoverageAssignment(1: CreateCoverageAssignmentReq req)
    CancelCoverageAssignmentResp CancelCoverageAssignment(1: CancelCoverageAssignmentReq req)
    ListCoverageAssignmentsResp ListCoverageAssignments(1: ListCoverageAssignmentsReq req)
    CreateWardStandardResp CreateWardStandard(1: CreateWardStandardReq req)
    PublishWardStandardResp PublishWardStandard(1: PublishWardStandardReq req)
    ListWardStandardsResp ListWardStandards(1: ListWardStandardsReq req)
    PreviewWardStandardImpactResp PreviewWardStandardImpact(1: PreviewWardStandardImpactReq req)
    MigrateInpatientWardStandardResp MigrateInpatientWardStandard(1: MigrateInpatientWardStandardReq req)
    SetPatientNursingLevelResp SetPatientNursingLevel(1: SetPatientNursingLevelReq req)
    ListPatientNursingLevelsResp ListPatientNursingLevels(1: ListPatientNursingLevelsReq req)
    CreateNursingTaskResp CreateNursingTask(1: CreateNursingTaskReq req)
    AssignNursingTaskResp AssignNursingTask(1: AssignNursingTaskReq req)
    CompleteNursingTaskResp CompleteNursingTask(1: CompleteNursingTaskReq req)
    ListNursingTasksResp ListNursingTasks(1: ListNursingTasksReq req)
    CreateClinicalHandoverResp CreateClinicalHandover(1: CreateClinicalHandoverReq req)
    AcknowledgeClinicalHandoverResp AcknowledgeClinicalHandover(1: AcknowledgeClinicalHandoverReq req)
    ListClinicalHandoversResp ListClinicalHandovers(1: ListClinicalHandoversReq req)
    CreateWardShiftResp CreateWardShift(1: CreateWardShiftReq req)
    SetWardShiftPublishedResp SetWardShiftPublished(1: SetWardShiftPublishedReq req)
    ListWardShiftsResp ListWardShifts(1: ListWardShiftsReq req)
    ChangeAttendingDoctorResp ChangeAttendingDoctor(1: ChangeAttendingDoctorReq req)
    AcceptAttendingDoctorChangeResp AcceptAttendingDoctorChange(1: AcceptAttendingDoctorChangeReq req)
    GetNurseStationBoardResp GetNurseStationBoard(1: GetNurseStationBoardReq req)
    CreateInpatientRecordResp CreateInpatientRecord(1: CreateInpatientRecordReq req)
    TransitionInpatientRecordResp TransitionInpatientRecord(1: TransitionInpatientRecordReq req)
    ListInpatientRecordsResp ListInpatientRecords(1: ListInpatientRecordsReq req)
    RecordInpatientObservationResp RecordInpatientObservation(1: RecordInpatientObservationReq req)
    RecordInpatientObservationBatchResp RecordInpatientObservationBatch(1: RecordInpatientObservationBatchReq req)
    ListInpatientObservationsResp ListInpatientObservations(1: ListInpatientObservationsReq req)
    GetInpatientFluidBalanceResp GetInpatientFluidBalance(1: GetInpatientFluidBalanceReq req)
    CalculateInpatientEarlyWarningScoreResp CalculateInpatientEarlyWarningScore(1: CalculateInpatientEarlyWarningScoreReq req)
    GetPatientInpatientPortalResp GetPatientInpatientPortal(1: GetPatientInpatientPortalReq req)
    ListPatientInpatientRecordsResp ListPatientInpatientRecords(1: ListPatientInpatientRecordsReq req)
    RespondPatientRecordResp RespondPatientRecord(1: RespondPatientRecordReq req)
    SubmitPatientRequestResp SubmitPatientRequest(1: SubmitPatientRequestReq req)
    PublishClinicalResultResp PublishClinicalResultVersion(1: PublishClinicalResultReq req)
    ListClinicalResultsResp ListClinicalResults(1: ListClinicalResultsReq req)
    DispenseInpatientMedicationResp DispenseInpatientMedication(1: DispenseInpatientMedicationReq req)
    CreateInpatientPriceRuleResp CreateInpatientPriceRule(1: CreateInpatientPriceRuleReq req)
    ResolveInpatientPriceResp ResolveInpatientPrice(1: ResolveInpatientPriceReq req)
    CreateInpatientChargeResp CreateInpatientCharge(1: CreateInpatientChargeReq req)
    CreateAutomaticInpatientChargeResp CreateAutomaticInpatientCharge(1: CreateAutomaticInpatientChargeReq req)
    CreateInpatientSettlementResp CreateInpatientSettlement(1: CreateInpatientSettlementReq req)
    ListInpatientBillingResp ListInpatientBilling(1: ListInpatientBillingReq req)
    CreateInpatientFinancialTransactionResp CreateInpatientFinancialTransaction(1: CreateInpatientFinancialTransactionReq req)
    CompleteInpatientFinancialTransactionResp CompleteInpatientFinancialTransaction(1: CompleteInpatientFinancialTransactionReq req)
    RefundInpatientBillingOrderResp RefundInpatientBillingOrder(1: RefundInpatientBillingOrderReq req)
    CreateInpatientVerbalOrderResp CreateInpatientVerbalOrder(1: CreateInpatientVerbalOrderReq req)
    ConfirmInpatientVerbalOrderResp ConfirmInpatientVerbalOrder(1: ConfirmInpatientVerbalOrderReq req)
    CreateInpatientMedicationReconciliationResp CreateInpatientMedicationReconciliation(1: CreateInpatientMedicationReconciliationReq req)
    ConfirmInpatientMedicationReconciliationResp ConfirmInpatientMedicationReconciliation(1: ConfirmInpatientMedicationReconciliationReq req)
    ReviewInpatientMedicationOrderResp ReviewInpatientMedicationOrder(1: ReviewInpatientMedicationOrderReq req)
    ReturnInpatientMedicationResp ReturnInpatientMedication(1: ReturnInpatientMedicationReq req)
    CreateInpatientOrderSetTemplateResp CreateInpatientOrderSetTemplate(1: CreateInpatientOrderSetTemplateReq req)
    ApplyInpatientOrderSetResp ApplyInpatientOrderSet(1: ApplyInpatientOrderSetReq req)
    ListConsumableUsageResp ListConsumableUsage(1: ListConsumableUsageReq req)
    RecallConsumableBatchResp RecallConsumableBatch(1: RecallConsumableBatchReq req)
    QueryInpatientWorkloadResp QueryInpatientWorkload(1: QueryInpatientWorkloadReq req)
    CreateInpatientWorkloadSnapshotResp CreateInpatientWorkloadSnapshot(1: CreateInpatientWorkloadSnapshotReq req)
    ListInpatientWorkloadSnapshotsResp ListInpatientWorkloadSnapshots(1: ListInpatientWorkloadSnapshotsReq req)
    ExportInpatientWorkloadCsvResp ExportInpatientWorkloadCsv(1: ExportInpatientWorkloadCsvReq req)
    ReportInpatientSafetyIncidentResp ReportInpatientSafetyIncident(1: ReportInpatientSafetyIncidentReq req)
    InvestigateInpatientSafetyIncidentResp InvestigateInpatientSafetyIncident(1: InvestigateInpatientSafetyIncidentReq req)
    ListInpatientNotificationsResp ListInpatientNotifications(1: ListInpatientNotificationsReq req)
    AcknowledgeInpatientNotificationResp AcknowledgeInpatientNotification(1: AcknowledgeInpatientNotificationReq req)
    CreateInpatientConsultationResp CreateInpatientConsultation(1: CreateInpatientConsultationReq req)
    TransitionInpatientConsultationResp TransitionInpatientConsultation(1: TransitionInpatientConsultationReq req)
    CreateInpatientMDTResp CreateInpatientMDT(1: CreateInpatientMDTReq req)
    AppendInpatientMDTOpinionResp AppendInpatientMDTOpinion(1: AppendInpatientMDTOpinionReq req)
    CloseInpatientMDTResp CloseInpatientMDT(1: CloseInpatientMDTReq req)
    CreateInpatientSurgeryResp CreateInpatientSurgery(1: CreateInpatientSurgeryReq req)
    TransitionInpatientSurgeryResp TransitionInpatientSurgery(1: TransitionInpatientSurgeryReq req)
    CreateInpatientTransfusionResp CreateInpatientTransfusion(1: CreateInpatientTransfusionReq req)
    TransitionInpatientTransfusionResp TransitionInpatientTransfusion(1: TransitionInpatientTransfusionReq req)
    AppendInpatientTransfusionProcessResp AppendInpatientTransfusionProcess(1: AppendInpatientTransfusionProcessReq req)
    EmitInpatientDemoAdapterEventResp EmitInpatientDemoAdapterEvent(1: EmitInpatientDemoAdapterEventReq req)
    CreateInpatientScaleRuleResp CreateInpatientScaleRule(1: CreateInpatientScaleRuleReq req)
    RetireInpatientScaleRuleResp RetireInpatientScaleRule(1: RetireInpatientScaleRuleReq req)
    ListInpatientScaleRulesResp ListInpatientScaleRules(1: ListInpatientScaleRulesReq req)
    ListInpatientAuditResp ListInpatientAudit(1: ListInpatientAuditReq req)
    ListCaseRevisionsResp ListCaseRevisions(1: ListCaseRevisionsReq req)
    CalculateInpatientRiskScaleResp CalculateInpatientRiskScale(1: CalculateInpatientRiskScaleReq req)
    PlaceInpatientCareDeviceResp PlaceInpatientCareDevice(1: PlaceInpatientCareDeviceReq req)
    ReviewInpatientCareDeviceResp ReviewInpatientCareDevice(1: ReviewInpatientCareDeviceReq req)
    RemoveInpatientCareDeviceResp RemoveInpatientCareDevice(1: RemoveInpatientCareDeviceReq req)
    ListInpatientCareDevicesResp ListInpatientCareDevices(1: ListInpatientCareDevicesReq req)
    TerminateInpatientStayResp TerminateInpatientStay(1: TerminateInpatientStayReq req)
    CreateInpatientCorrectionResp CreateInpatientCorrection(1: CreateInpatientCorrectionReq req)
    CreateInpatientRescueResp CreateInpatientRescue(1: CreateInpatientRescueReq req)
    AppendInpatientRescueResp AppendInpatientRescue(1: AppendInpatientRescueReq req)
    CompleteInpatientRescueResp CompleteInpatientRescue(1: CompleteInpatientRescueReq req)
    CreateInpatientCarePlanResp CreateInpatientCarePlan(1: CreateInpatientCarePlanReq req)
    CompleteInpatientCarePlanResp CompleteInpatientCarePlan(1: CompleteInpatientCarePlanReq req)
    ListInpatientCarePlansResp ListInpatientCarePlans(1: ListInpatientCarePlansReq req)
    RecordInpatientEducationResp RecordInpatientEducation(1: RecordInpatientEducationReq req)
    ListInpatientEducationResp ListInpatientEducation(1: ListInpatientEducationReq req)

    CreateCareSourceResp CreateCareSource(1: CreateCareSourceReq req)
    UpdateCareSourceResp UpdateCareSource(1: UpdateCareSourceReq req)
    ListCareSourcesResp ListCareSources(1: ListCareSourcesReq req)
    CreateCareTaskResp CreateCareTask(1: CreateCareTaskReq req)
    ConfirmCareTaskResp ConfirmCareTask(1: ConfirmCareTaskReq req)
    ListCareTasksResp ListCareTasks(1: ListCareTasksReq req)

    CreateDocumentTemplateResp CreateDocumentTemplate(1: CreateDocumentTemplateReq req)
    ListDocumentTemplatesResp ListDocumentTemplates(1: ListDocumentTemplatesReq req)
    SetDocumentTemplatePublishedResp SetDocumentTemplatePublished(1: SetDocumentTemplatePublishedReq req)
    RollbackDocumentTemplateResp RollbackDocumentTemplate(1: RollbackDocumentTemplateReq req)
    CreateDocumentDraftResp CreateDocumentDraft(1: CreateDocumentDraftReq req)
    GetDocumentResp GetDocument(1: GetDocumentReq req)
    ListDocumentsResp ListDocuments(1: ListDocumentsReq req)
    UpdateDocumentVersionResp UpdateDocumentVersion(1: UpdateDocumentVersionReq req)
    SubmitDocumentResp SubmitDocument(1: SubmitDocumentReq req)
    SignDocumentResp SignDocument(1: SignDocumentReq req)
    ReviseDocumentResp ReviseDocument(1: ReviseDocumentReq req)
    ListDocumentVersionsResp ListDocumentVersions(1: ListDocumentVersionsReq req)
    ListDocumentDeadlinesResp ListDocumentDeadlines(1: ListDocumentDeadlinesReq req)

    CreateDocumentGenerationTaskResp CreateDocumentGenerationTask(1: CreateDocumentGenerationTaskReq req)
    GetDocumentGenerationTaskResp GetDocumentGenerationTask(1: GetDocumentGenerationTaskReq req)

    CreateQualityRunResp CreateQualityRun(1: CreateQualityRunReq req)
    GetQualityRunResp GetQualityRun(1: GetQualityRunReq req)
    ListQualityDefectsResp ListQualityDefects(1: ListQualityDefectsReq req)
    SubmitDefectRemediationResp SubmitDefectRemediation(1: SubmitDefectRemediationReq req)
    AdjudicateQualityDefectResp AdjudicateQualityDefect(1: AdjudicateQualityDefectReq req)

    GetHomepageResp GetHomepage(1: GetHomepageReq req)
    RefreshHomepageResp RefreshHomepage(1: RefreshHomepageReq req)
    UpdateHomepageResp UpdateHomepage(1: UpdateHomepageReq req)
    ConfirmHomepageResp ConfirmHomepage(1: ConfirmHomepageReq req)
    SuggestIcdMappingsResp SuggestIcdMappings(1: SuggestIcdMappingsReq req)
    ConfirmIcdMappingResp ConfirmIcdMapping(1: ConfirmIcdMappingReq req)
    ImportStandardPackageResp ImportStandardPackage(1: ImportStandardPackageReq req)
    ListStandardPackagesResp ListStandardPackages(1: ListStandardPackagesReq req)
    SuggestTerminologyResp SuggestTerminology(1: SuggestTerminologyReq req)

    CreateArchiveResp CreateArchive(1: CreateArchiveReq req)
    GetArchiveResp GetArchive(1: GetArchiveReq req)
    SearchArchivesResp SearchArchives(1: SearchArchivesReq req)
    CreateExportTaskResp CreateExportTask(1: CreateExportTaskReq req)
    GetExportTaskResp GetExportTask(1: GetExportTaskReq req)
    GetExportContentResp GetExportContent(1: GetExportContentReq req)
    GetStatisticsResp GetStatistics(1: GetStatisticsReq req)
    GetStatisticsCsvResp GetStatisticsCsv(1: GetStatisticsReq req)

    UpsertDoctorWardAssignmentResp UpsertDoctorWardAssignment(1: UpsertDoctorWardAssignmentReq req)
    UpsertDoctorPatientGrantResp UpsertDoctorPatientGrant(1: UpsertDoctorPatientGrantReq req)
    ListPatientArchivesResp ListPatientArchives(1: ListPatientArchivesReq req)
    RebuildArchiveSearchIndexResp RebuildArchiveSearchIndex(1: RebuildArchiveSearchIndexReq req)

    CreateDualControlApprovalResp CreateDualControlApproval(1: CreateDualControlApprovalReq req)
    DecideDualControlApprovalResp DecideDualControlApproval(1: DecideDualControlApprovalReq req)
    VerifyDualControlApprovalResp VerifyDualControlApproval(1: VerifyDualControlApprovalReq req)
    MarkDualControlApprovalAppliedResp MarkDualControlApprovalApplied(1: MarkDualControlApprovalAppliedReq req)
    CreateInpatientChargeAdjustmentResp CreateInpatientChargeAdjustment(1: CreateInpatientChargeAdjustmentReq req)
    AgentCapabilityResp InvokeAgentCapability(1: AgentCapabilityReq req)
    ListAgentCapabilitiesResp ListAgentCapabilities(1: ListAgentCapabilitiesReq req)
    CreateAgentGovernanceResp CreateAgentGovernance(1: CreateAgentGovernanceReq req)
    DecideAgentGovernanceApprovalResp DecideAgentGovernanceApproval(
        1: DecideAgentGovernanceApprovalReq req
    )
    SetAgentGovernanceStateResp SetAgentGovernanceState(
        1: SetAgentGovernanceStateReq req
    )
    GetAgentGovernanceResp GetAgentGovernance(1: GetAgentGovernanceReq req)
    ListAgentGovernanceResp ListAgentGovernance(1: ListAgentGovernanceReq req)
    ResolveAgentGovernedCapabilityResp ResolveAgentGovernedCapability(
        1: ResolveAgentGovernedCapabilityReq req
    )
    ListInpatientAdapterStatusesResp ListInpatientAdapterStatuses(
        1: ListInpatientAdapterStatusesReq req
    )
}
```

### 3.7 `idl/medicalrecordagent.thrift`（独立病历助手执行层）

```thrift
include "base.thrift"

namespace go medicalrecordagent

struct ActorContext {
    1: string actor_id
    2: string role
    3: string hospital_id
    4: string department_id
    5: string ward_id
    6: string shift_id
    7: string request_id
}

struct CreateTaskReq {
    1: ActorContext actor
    2: string task_kind
    3: string patient_id
    4: string encounter_no
    5: string goal
    6: string idempotency_key
    7: i64 expires_at_ms
    8: string ward_id
    9: string nurse_station_id
    10: i64 from_ms
    11: i64 to_ms
    12: string input_json
}

struct TaskDTO {
    1: string task_id
    2: string task_kind
    3: string state
    4: string goal
    5: string actor_id
    6: string actor_role
    7: string patient_id
    8: string encounter_no
    9: string authorization_id
    10: i64 authorization_version
    11: string plan_hash
    12: string result_json
    13: string result_status
    14: string error_code
    15: bool stop_requested
    16: i64 created_at_ms
    17: i64 updated_at_ms
    18: i64 version
    19: string steps_json
}

struct CreateTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct GetTaskReq {
    1: ActorContext actor
    2: string task_id
}

struct GetTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct ListTasksReq {
    1: ActorContext actor
    2: string state
    3: i32 limit
    4: i32 offset
    5: string authorization_id
    6: string patient_id
    7: string ward_id
    8: string responsible_actor_id
}

struct ListTasksResp {
    1: base.BaseResp base
    2: list<TaskDTO> tasks
}

struct ControlTaskReq {
    1: ActorContext actor
    2: string task_id
    3: string action
    4: string reason
    5: string request_id
}

struct ControlTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct ConfirmL3ActionReq {
    1: ActorContext actor
    2: string task_id
    3: i64 expected_version
    4: string plan_hash
    5: string decision
    6: string reason
    7: string evidence_hash
    8: string request_id
}

struct ConfirmL3ActionResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct EmergencyStopDTO {
    1: string stop_id
    2: string scope_type
    3: string scope_id
    4: string hospital_id
    5: string capability_id
    6: string authorization_id
    7: string task_id
    8: string state
    9: string reason
    10: string set_by
    11: i64 set_at_ms
    12: string cleared_by
    13: i64 cleared_at_ms
    14: string request_id
    15: i64 version
}

struct SetEmergencyStopReq {
    1: ActorContext actor
    2: string scope_type
    3: string scope_id
    4: string hospital_id
    5: string capability_id
    6: string authorization_id
    7: string task_id
    8: string action
    9: string reason
    10: string request_id
}

struct SetEmergencyStopResp {
    1: base.BaseResp base
    2: list<EmergencyStopDTO> stops
    3: list<TaskDTO> affected_tasks
}

struct ExportPilotAuditReq {
    1: ActorContext actor
    2: string governance_id
    3: string hospital_id
    4: string ward_id
    5: string capability_id
    6: i64 from_ms
    7: i64 to_ms
    8: i32 sample_size
}

struct ExportPilotAuditResp {
    1: base.BaseResp base
    2: string export_json
}

struct CompareAgentShadowReq {
    1: ActorContext actor
    2: string task_id
    3: bool human_eligible
    4: string human_fact_hash
    5: string reason
    6: string request_id
}

struct CompareAgentShadowResp {
    1: base.BaseResp base
    2: string task_id
    3: string governance_id
    4: bool shadow_eligible
    5: bool human_eligible
    6: bool matched
    7: string human_fact_hash
    8: i64 compared_at_ms
}

struct CreateAuthorizedActionReq {
    1: ActorContext actor
    2: string authorization_id
    3: i64 expected_authorization_version
    4: string capability_id
    5: string target_type
    6: string target_id
    7: i64 expected_version
    8: string input_json
    9: string goal
    10: string idempotency_key
    11: string request_id
    12: string model_name
    13: string prompt_version
    14: string policy_version
}

struct CreateAuthorizedActionResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct CreateContinuousAuthorizationReq {
    1: ActorContext actor
    2: string function_kind
    3: string hospital_id
    4: string department_id
    5: string ward_id
    6: string nurse_station_id
    7: string assigned_staff_id
    8: string responsible_department
    9: i32 max_actions_per_batch
    10: i64 valid_from_ms
    11: i64 valid_until_ms
    12: string request_id
    13: list<string> allowed_nurse_station_ids
}

struct ContinuousAuthorizationDTO {
    1: string authorization_id
    2: string function_kind
    3: string state
    4: string hospital_id
    5: string department_id
    6: string ward_id
    7: string nurse_station_id
    8: string assigned_staff_id
    9: string responsible_department
    10: string responsible_actor_id
    11: string created_by
    12: i32 max_actions_per_batch
    13: i64 valid_from_ms
    14: i64 valid_until_ms
    15: i64 last_run_at_ms
    16: i64 created_at_ms
    17: i64 updated_at_ms
    18: i64 version
    19: list<string> allowed_nurse_station_ids
}

struct CreateContinuousAuthorizationResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

struct GetContinuousAuthorizationReq {
    1: ActorContext actor
    2: string authorization_id
}

struct GetContinuousAuthorizationResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

struct ListContinuousAuthorizationsReq {
    1: ActorContext actor
    2: string state
    3: i32 limit
    4: i32 offset
    5: string ward_id
    6: string responsible_actor_id
}

struct ListContinuousAuthorizationsResp {
    1: base.BaseResp base
    2: list<ContinuousAuthorizationDTO> authorizations
}

struct SetContinuousAuthorizationStateReq {
    1: ActorContext actor
    2: string authorization_id
    3: i64 expected_version
    4: string action
    5: string reason
    6: string request_id
}

struct SetContinuousAuthorizationStateResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

service MedicalRecordAgentService {
    CreateTaskResp CreateTask(1: CreateTaskReq req)
    CreateAuthorizedActionResp CreateAuthorizedAction(1: CreateAuthorizedActionReq req)
    GetTaskResp GetTask(1: GetTaskReq req)
    ListTasksResp ListTasks(1: ListTasksReq req)
    ControlTaskResp ControlTask(1: ControlTaskReq req)
    ConfirmL3ActionResp ConfirmL3Action(1: ConfirmL3ActionReq req)
    SetEmergencyStopResp SetEmergencyStop(1: SetEmergencyStopReq req)
    ExportPilotAuditResp ExportPilotAudit(1: ExportPilotAuditReq req)
    CompareAgentShadowResp CompareAgentShadow(1: CompareAgentShadowReq req)
    CreateContinuousAuthorizationResp CreateContinuousAuthorization(
        1: CreateContinuousAuthorizationReq req
    )
    GetContinuousAuthorizationResp GetContinuousAuthorization(
        1: GetContinuousAuthorizationReq req
    )
    ListContinuousAuthorizationsResp ListContinuousAuthorizations(
        1: ListContinuousAuthorizationsReq req
    )
    SetContinuousAuthorizationStateResp SetContinuousAuthorizationState(
        1: SetContinuousAuthorizationStateReq req
    )
}
```

## 4. 异步 Kafka 事件契约（`consult.events` 唯一协议）

### 4.1 消费幂等与跨进程乱序防护铁律
1. **事务入口判重**：`record` 在单事务入口先写 `processed_events (event_id PK)` 判重（`Duplicate entry` 直接返回 `nil`）；`consult_messages.event_id` 仅建普通索引。
2. **全事件 `UPSERT` + 终态单调不倒退**：处理全部 6 类事件写 `consult_sessions` 一律使用 `INSERT ... ON DUPLICATE KEY UPDATE`（禁建物理外键），已处终态（`S5_PAID_DISPENSED / S4_COMPLETED / S_EMERGENCY`）时禁止回退覆盖 `fsm_state`。
3. **成功后统一投递**：`consult` 仅在本轮成功保存快照（或终态完结）后统一发出事件；真人模式 `StartSession` 首轮入队即发出 `SESSION_TURN (turn_no=1, chief_complaint)`，确保患者随后另开新会话时能立刻读到该次就诊记录。

### 4.2 强类型 Go Payload 定义（`pkg/contract/events.go`）

```go
package contract

// 1. SESSION_TURN (consult -> record，AI 与真人坐诊共用)
type ToolCallAudit struct {
    ToolName      string `json:"tool_name"`
    ArgumentsJSON string `json:"arguments_json"`
    ResultJSON    string `json:"result_json,omitempty"`
}

type SessionTurnPayload struct {
    TurnNo         int32           `json:"turn_no"`                  // StartSession 固定从 1 开始递增
    ConsultMode    string          `json:"consult_mode,omitempty"`   // "AI" / "HUMAN"
    DoctorID       string          `json:"doctor_id,omitempty"`      // HUMAN 模式接诊医生 ID
    DoctorName     string          `json:"doctor_name,omitempty"`
    ChiefComplaint string          `json:"chief_complaint,omitempty"` // turn_no==1 时必填落入 consult_sessions
    FSMState       string          `json:"fsm_state"`
    ActionKind     string          `json:"action_kind"`
    UserMsg        string          `json:"user_msg"`
    MediaIDs       []string        `json:"media_ids,omitempty"`
    AssistantReply string          `json:"assistant_reply"`          // AI 或真人医生的回复文本
    ToolCalls      []ToolCallAudit `json:"tool_calls,omitempty"`
}

// 2. EXAM_UPLOADED / 3. EXAM_ADVISED / 4. PRESCRIPTION_ISSUED / 5. SESSION_CLOSED / 6. ORDER_STATUS_CHANGED
// （结构体字段与 v3.5 完全一致，保持向后兼容）
type ExamItemPayload struct {
    ExamName   string `json:"exam_name"`
    Summary    string `json:"summary"`
    ReportedAt string `json:"reported_at"`
}
type ExamUploadedPayload struct {
    TurnNo   int32             `json:"turn_no"`
    Exams    []ExamItemPayload `json:"exams,omitempty"`
    MediaIDs []string          `json:"media_ids,omitempty"`
}
type ExamAdvicePayload struct {
    PreliminaryJudgment string   `json:"preliminary_judgment"`
    SuggestedExams      []string `json:"suggested_exams"`
    Advice              string   `json:"advice"`
}
type ExamAdvisedPayload struct {
    ExamAdvice   ExamAdvicePayload `json:"exam_advice"`
    SnapshotJSON string            `json:"snapshot_json"`
}
type PrescriptionItemPayload struct {
    DrugID         int64  `json:"drug_id"`
    DrugName       string `json:"drug_name"`
    Spec           string `json:"spec"`
    Boxes          int32  `json:"boxes"`
    UnitPriceCents int64  `json:"unit_price_cents"`
    Dosage         string `json:"dosage"`
    Frequency      string `json:"frequency"`
    Duration       string `json:"duration"`
}
type PrescriptionPayload struct {
    PrescriptionID      string                    `json:"prescription_id"`
    Diagnosis           string                    `json:"diagnosis"`
    Basis               string                    `json:"basis"`
    Items               []PrescriptionItemPayload `json:"items"`
    Advice              string                    `json:"advice"`
    PayOrderNo          string                    `json:"pay_order_no"`
    TotalAmountCents    int64                     `json:"total_amount_cents"`
    PayStatus           string                    `json:"pay_status"`
    BalancePaidCents    int64                     `json:"balance_paid_cents"`
    CurrentBalanceCents int64                     `json:"current_balance_cents"`
    PickupCode          string                    `json:"pickup_code,omitempty"`
}
type PrescriptionIssuedPayload struct {
    Prescription PrescriptionPayload `json:"prescription"`
}
type SessionClosedPayload struct {
    FinalState     string `json:"final_state"`
    Diagnosis      string `json:"diagnosis,omitempty"`
    Advice         string `json:"advice,omitempty"`
    OrderNo        string `json:"order_no,omitempty"`
    PrescriptionID string `json:"prescription_id,omitempty"`
    PickupCode     string `json:"pickup_code,omitempty"`
}
type OrderStatusChangedPayload struct {
    OrderNo        string `json:"order_no"`
    PrescriptionID string `json:"prescription_id"`
    OrderStatus    string `json:"order_status"` // "PICKED_UP" / "REFUNDED"
    PickupCode     string `json:"pickup_code,omitempty"`
}
```

---

### 4.4 基础住院事件（`inpatient.events`）

住院域在本地短事务中写入 `inpatient_outbox_events`，事务提交后由独立 worker 发布到 `inpatient.events`。主题登记如下：

```go
const InpatientEventsTopic = "inpatient.events"

type InpatientEventEnvelope struct {
    EventID       string          `json:"event_id"`
    AggregateType string          `json:"aggregate_type"`
    AggregateID   string          `json:"aggregate_id"`
    EventType     string          `json:"event_type"`
    OccurredAtMs  int64           `json:"occurred_at_ms"`
    PublishedAtMs int64           `json:"published_at_ms"`
    Payload       json.RawMessage `json:"payload"`
}
```

- 事件键为 `aggregate_id`，消费者必须以 `event_id` 幂等并拒绝聚合状态倒退；
- 当前登记事件包括 `CHARGE_CREATED`、`CHARGE_*`、`CLINICAL_RESULT_PUBLISHED`、`CRITICAL_VALUE_OPENED`；
- Outbox 领取使用租约和 `SKIP LOCKED`，发布调用始终在数据库事务外；
- 失败按 1、2、4、8、16、32 秒退避并记录错误；达到最大尝试次数进入 `DEAD`，同时写入 `work_dead_letters`、输出 `ALERT [MEDICALRECORDASSISTANT_DLQ]` 并增加死信指标；
- 未配置或无法连接发布器时必须保持 `PENDING`，不得显示为已发布。

## 5. 架构组注入接口、同源药典与测试账号画像

### 5.1 架构组注入给业务组的 Go 公共契约（`pkg/errno`、`pkg/idgen`、`pkg/contract`）

```go
// [pkg/errno] 统一错误码类型（实现 error 接口，并提供 ToBaseResp / OkBaseResp / CodeOf）
// [pkg/idgen] NewPatientID("P..."), NewDoctorID("DOC_..."), NewSessionID("SES_..."),
//             NewPrescriptionID("RX_..."), NewOrderNo("ORD_..."), NewEventID("EVT_..."),
//             NewReportID("RPT_..."), NewMediaID("IMG_..."), NewLedgerID("LDG_..."),
//             NewWithdrawID("WDR_..."), NewPickupCode("PICK-xxxxxx")

var ErrSessionNotFound = errors.New("session not found in cache")

type SessionSnapshot struct {
    SessionID            string          `json:"session_id"`
    PatientID            string          `json:"patient_id"`
    ConsultMode          string          `json:"consult_mode"`          // "AI" / "HUMAN"（创建后不可变）
    DoctorID             string          `json:"doctor_id,omitempty"`
    DoctorName           string          `json:"doctor_name,omitempty"`
    ChiefComplaint       string          `json:"chief_complaint"`
    FSMState             string          `json:"fsm_state"`
    TurnCount            int32           `json:"turn_count"`
    PatientRecordSummary json.RawMessage `json:"patient_record_summary"`
    ExamResults          json.RawMessage `json:"exam_results,omitempty"`
    VerifiedDrugs        json.RawMessage `json:"verified_drugs,omitempty"`
    Transcript           json.RawMessage `json:"transcript"`
    UpdatedAtMs          int64           `json:"updated_at_ms"`
}

// 1. 注入给业务模块 1 (service/consult) —— 彻底屏蔽 Redis 会话、锁、媒体卷与医生活跃队列
type SessionStore interface {
    Load(ctx context.Context, sessionID string) (*SessionSnapshot, error)
    Save(ctx context.Context, snap *SessionSnapshot) error // AI模式TTL=30m，HUMAN模式TTL=2h
}

type SessionLocker interface {
    TryLock(ctx context.Context, sessionID string) (unlock func(), err error)
}

type DoctorQueueStore interface {
    // 维护 Redis ZSet hospital:doctor:active:{doctor_id}（S_WAIT_EXAM 挂起或终态完结时 Remove 释放空闲名额）
    AddActiveSession(ctx context.Context, doctorID, sessionID string, updatedAtMs int64) error
    RemoveActiveSession(ctx context.Context, doctorID, sessionID string) error
    ListActiveSessionIDs(ctx context.Context, doctorID string) ([]string, error)
    CountActiveByDoctors(ctx context.Context, doctorIDs []string) (map[string]int32, error) // Pipeline O(1) 统计实时并发在诊数
}

type MediaReader interface {
    LoadImage(ctx context.Context, mediaID string) (mimeType string, data []byte, err error)
}

// 2. 注入给业务模块 1 (consult) 与业务模块 3 (billing)
type EventPublisher interface {
    PublishConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}

// 3. 注入给业务模块 2 (pharmacy 写侧)：DrugCacheSyncer { RecordOutboxInTx, SyncAfterCommit }
// 4. 业务模块 4 (record) 实现：ConsultEventHandler { HandleConsultEvent }
```

### 5.2 全组固定联调测试患者与医生 Seed 画像（默认登录密码统一 `123456`）

- **测试患者（`cmd/seed-records` + `cmd/seed-billing`）**：
  - `patient` -> **`P10001`**：已初始化档案（青霉素过敏 + 2型糖尿病 + 血常规报告），预存 **`¥500.00`**（`auto_deduct=true`）；
  - `patient_li` -> **`P10002`**：已初始化普通档案（无过敏），预存 **`¥10.00`**（演示补差价/直付）；
  - 新注册任意账号：未初始化档案（`is_initialized=false`，触发首次 1 次提醒 + 手动保存）。
- **测试坐诊医生（`cmd/seed-records` 写入 `doctors` 表，含同专业双医生供演示空闲度分流）**：
  - `doc_zhang` -> **`DOC_001`**：张文远 · 主任医师 · **全科/呼吸内科** · 主攻 `["发热","咳嗽","咽痛","上呼吸道感染","常见病综合诊疗","慢病管理"]`（默认在线）
  - `doc_li` -> **`DOC_002`**：李舒雅 · 副主任医师 · **皮肤科** · 主攻 `["皮疹","湿疹","荨麻疹","皮肤瘙痒","过敏性皮炎"]`（默认在线）
  - `doc_zhao` -> **`DOC_003`**：赵明哲 · 主治医师 · **皮肤科** · 主攻 `["皮疹","皮肤感染","接触性皮炎","湿疹","外伤红肿"]`（默认在线，当 `DOC_002` 在诊人数变多时，新皮疹病人自动按空闲度分流至 `DOC_003`！）
  - `doc_wang` -> **`DOC_004`**：王建国 · 副主任医师 · **消化内科** · 主攻 `["腹痛","腹泻","胃炎","消化不良","恶心呕吐"]`（默认在线）

---

## 6. 统一错误码（`pkg/errno`）与第 7 节标准枚举

- 错误码保持 10 个核心常量不变：`0(OK)`、`40001(ErrInvalidParam)`、`40101(ErrUnauthorized)`、`40401(ErrNotFound)`、`40901(ErrSessionBusy)`、`40902(ErrInsufficientStock)`、`42901(ErrRateLimited)`、`50001(ErrInternal)`、`50301(ErrCacheUnavailable)`、`50401(ErrUpstreamTimeout)`。
- 标准枚举：
  - **`consult_mode`**：`AI`、`HUMAN`
  - **`fsm_state`**：`S0_LOAD_RECORD`、`S1_CONSULTING`、`S_WAIT_DOCTOR`、`S_WAIT_EXAM`、`S2_QUERY_DRUG`、`S3_PRESCRIBE`、`S4_WAIT_PAY`、`S4_COMPLETED`、`S5_PAID_DISPENSED`、`S_BUSY`、`S_EMERGENCY`
  - **`action_kind`**：`ASK`、`ADVISE_EXAM`、`PRESCRIBE`、`ADVICE_ONLY`、`WAIT_DOCTOR`、`BUSY`、`EMERGENCY`
  - **`doctor.load_level`**：`IDLE`、`NORMAL`、`BUSY`
  - **`billing.status`**：`UNPAID`、`PAYING`、`PAID`、`PICKED_UP`、`DISPENSE_PENDING`、`REFUNDING`、`REFUNDED`、`FAILED`
  - **`pharmacy.dispense_status`**：`READY`、`PICKED_UP`、`CANCELLED`

---

## 8. 外部 HTTP 契约（双端独立登录网关 `:8080` & 管理口 `:8090`）

> 正式前端见 [API 接入指南](api/README.md)。以下为速查，字段和响应以 [OpenAPI](api/openapi.yaml) 为准。

### 8.1 鉴权域
1. **公开认证域（`/v1/auth/*`）**：免 Token，登录/注册成功后返回 JWT。
2. **患者域（`/v1/media/*`、`/v1/consult/*`、`/v1/ai-triage` 患者路由、`/v1/billing/*`、`/v1/records/*`、`/v1/doctors`）**：请求头 `Authorization: Bearer <patient_jwt>`（网关校验 `role == "PATIENT"`，前端存 `localStorage["patient_token"]`）。
3. **医生工作台域（`/v1/doctor/*`、`/v1/ai-triage/doctor/*`）**：请求头 `Authorization: Bearer <doctor_jwt>`（网关校验 `role == "DOCTOR"`，前端存 `localStorage["doctor_token"]`）。
4. **药房运维域（`:8090 /admin/*`）**：请求头 `Authorization: Bearer <ADMIN_TOKEN>`。
5. **排班业务试点域（`:8080 /v1/admin/*`）**：请求头 `Authorization: Bearer <schedule_admin_jwt>`（网关校验 `role == "SCHEDULE_ADMIN"` 及配置的账号编号）。

### 8.2 网关 HTTP 端点全集

| 鉴权域 | Method & Path | 核心入参 / 说明 | 下游动作 / 返回 `data` |
|---|---|---|---|
| **公开认证** | `POST /v1/auth/patient/register` | `{"username":"...","password":"..."}` | `record.RegisterPatient` + 签发 `patient_token` |
| **公开认证** | `POST /v1/auth/patient/login` | `{"username":"patient","password":"123456"}` | `record.AuthPatient` + 签发 `patient_token` |
| **公开认证** | `POST /v1/auth/doctor/login` | `{"username":"doc_li","password":"123456"}` | `record.AuthDoctor` + 签发 `doctor_token` |
| **公开认证** | `POST /v1/auth/schedule-admin/login` | 排班试点账号和密码 | 网关签发排班 `admin_token` |
| **排班管理员** | `GET /v1/admin/doctors` | 统一医生目录 | `record.ListDoctors` |
| **排班管理员** | `GET /v1/admin/schedules` | `week_start`，可选 `department` | `ai-triage` 查询周总表或科室周表 |
| **排班管理员** | `GET /v1/admin/schedules/analytics` | `week_start`、可选 `history_weeks`（1–12，默认 4） | `ai-triage` 基于历史号源、预约、取消和到诊记录返回需求分析、医生负载与调班建议 |
| **排班管理员** | `POST /v1/admin/schedules/draft` / `PUT /v1/admin/schedules/draft` | 生成规则或调整班次，更新时传 `revision` | `ai-triage` 约束求解、验证与保存 |
| **排班管理员** | `POST /v1/admin/schedules/combined/draft` | 联合规则；可传 `history_aware`、`history_weeks` | `ai-triage` 在自然语言硬约束内按历史需求补强高峰并均衡医生实际接诊负载 |
| **排班管理员** | `GET /v1/admin/schedules/revisions` / `GET /v1/admin/schedules/revisions/{revision}` | 按周和科室列出版本或读取一个版本快照 | `ai-triage` 读取不可变草稿修订 |
| **排班管理员** | `GET /v1/admin/schedules/diff` | 周、科室、`from_revision`、`to_revision` | `ai-triage` 返回新增、移除和变更班次 |
| **排班管理员** | `POST /v1/admin/schedules/restore` | `source_revision` 和当前 `revision` | `ai-triage` 复制历史内容并创建新草稿版本 |
| **排班管理员** | `POST /v1/admin/schedules/publish` | 周、科室和 `revision` | `ai-triage` 发布患者预约时段 |
| **患者端** | `POST /v1/media/images` / `GET /v1/media/images/:id` | `multipart/form-data` (<=5MB) / 读图 | 患者上传；本人或当前接诊医生可凭各自令牌读取 |
| **患者端** | `GET /v1/records/profile` / `PUT /v1/records/profile` | 查档案(`is_initialized`) / 点击手动保存按钮时上传 | `record.GetPatientProfile` / `UpsertPatientProfile` |
| **患者端** | `GET /v1/doctors` | `?online_only=true` | `record.ListDoctors` |
| **患者端** | `GET /v1/ai-triage/slots` | 可选医生、科室和日期，默认 14 天 | `ai-triage` 查询已发布且有余号的时段 |
| **患者端** | `POST /v1/ai-triage/messages` / `POST /v1/ai-triage/confirm` | 症状与会话编号 / 会话编号和所选号源 | `ai-triage` 多轮导诊、查号及确认预约 |
| **患者端** | `POST /v1/ai-triage/appointments` / `GET /v1/ai-triage/appointments` | 手动预约或查询本人记录 | `ai-triage` 创建并返回预约 / 分页查询 |
| **患者端** | `GET /v1/ai-triage/appointments/{id}` / `POST /v1/ai-triage/appointments/{id}/cancel` | 本人预约编号 | `ai-triage` 查询详情 / 取消并释放时段余号 |
| **患者端** | `POST /v1/ai-triage/appointments/{id}/check-in` | 本人预约编号 | `ai-triage` 当日报到 |
| **患者端** | `GET /v1/ai-triage/outpatient-records` / `GET /v1/ai-triage/outpatient-records/{id}` | 分页或病历编号 | `ai-triage` 本人门诊病历，包含已签记录和标记样例 |
| **医生端** | `GET /v1/ai-triage/doctor/appointments` / `POST /v1/ai-triage/doctor/appointments/{id}/start` | 预约范围或预约编号 | `ai-triage` 查询本人预约 / 开始或恢复接诊 |
| **医生端** | `GET /v1/ai-triage/doctor/encounters/{id}` / `GET .../chart` | 门诊就诊编号 | `ai-triage` 查询就诊详情 / 网关授权后读患者档案 |
| **医生端** | `PUT /v1/ai-triage/doctor/encounters/{id}/draft` / `POST .../sign` | 当前版本与整份病历 | `ai-triage` 保存草稿 / 签署并完成就诊 |
| **患者端** | `POST /v1/consult/triage` | `{"chief_complaint":"手背红疹很痒","media_ids":["IMG_1"]}` | `consult.TriageRecommend`（主攻领域+空闲度推荐列表） |
| **患者端** | `POST /v1/consult/sessions` | `{"chief_complaint":"...","media_ids":[],"consult_mode":"AI"或"HUMAN","doctor_id":"DOC_002"}` | `consult.StartSession`（`HUMAN` 立即入队返 `S_WAIT_DOCTOR`） |
| **患者端** | `GET /v1/consult/sessions/:id/live` | —（`S_WAIT_DOCTOR` 期间每 2~3s 轮询） | `consult.GetLiveSession`（纯读 Redis，0 DB QPS） |
| **患者端** | `POST /v1/consult/sessions/:id/chat` | `{"message":"...","media_ids":[]}` | `consult.Chat` |
| **患者端** | `POST /v1/consult/sessions/:id/exam-results` | `{"exam_results":[],"media_ids":["IMG_2"]}` | `consult.SubmitExamResult` |
| **患者端** | `GET /v1/billing/account` / `PUT .../settings` | 查余额流水 / 切换 `{"auto_deduct":true}` | `billing.GetAccount` / `UpdateAccountSettings` |
| **患者端** | `POST /v1/billing/account/recharge` / `.../withdraw` | 预存充值 / 前端手动退预存余额 | `billing.RechargeAccount` / `WithdrawAccount` |
| **患者端** | `POST /v1/billing/orders/:no/pay` | `{"channel":"mockpay","use_balance":true}` | `billing.PayOrder`（补差价或直付） |
| **患者端** | `POST /v1/billing/orders/:no/pickup` / `.../refund` | 模拟发药机取药(`PICKED_UP`) / 未取药退单退钱（检查退款授权仅由网关内部核实） | `billing.PickupOrder` / `RefundOrder` |
| **患者端** | `GET /v1/billing/orders` | 分页查询本人药费订单，可按在线会话或门诊就诊编号过滤 | `billing.ListOrders` |
| **患者端** | `GET /v1/billing/orders/:no` | 查缴费单详情 | `billing.GetOrder` |
| **患者端** | `GET /v1/consult/sessions/:id` / `GET /v1/records/me` | 查归档详情 / 查历史记录列表 | `record.GetSessionDetail` / `ListPatientRecords` |
| **医生工作台** | `GET /v1/doctor/me` / `PUT /v1/doctor/me/status` | 查医生信息 / 切换 `{"online_status":1或0}` | `record.UpdateDoctorStatus` |
| **医生工作台** | `GET /v1/doctor/sessions` | 拉取当前多病人并发在诊列表（🔴待回复置顶） | `consult.ListDoctorSessions`（纯读 Redis） |
| **医生工作台** | `GET /v1/doctor/sessions/:id` | 点开某病人窗口（实时图文 + 过敏史 + 过往就诊摘要） | `consult.GetDoctorSessionView` |
| **医生工作台** | `GET /v1/doctor/patients/:pid/sessions/:id` | 穿透查阅当前接诊患者的某次历史就诊完整图文详情 | `record.GetSessionDetail(by_doctor=true)` |
| **医生工作台** | `GET /v1/doctor/drugs/specs` | `?names=阿莫西林胶囊,布洛芬缓释胶囊；选药支持 `?names=amxl&match=fuzzy`，默认精确匹配` | `pharmacy.QueryDrugSpecs`（纯读 Redis，0 DB QPS） |
| **医生工作台** | `POST /v1/doctor/sessions/:id/assist` | 医生确认后获取参考建议，不保存、不发送给患者 | 网关调用 `consult.GetDoctorSessionView` 核对归属、待回复状态和档案，向门诊服务 `POST /internal/online/assist` 发送主诉、最近至多 6 条文字对话（合计至多 2000 字）、过敏史、慢病和待开药品。服务凭据及请求编号同其他门诊调用，`X-Patient-ID` 仅用于身份信息遮蔽。网关返回前复查会话，无图片及历史病历传给模型 |
| **医生工作台** | `POST /v1/doctor/sessions/:id/decide` | 医生点击 4 大按钮提交 `ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY` | `consult.DoctorDecide`（走同一 Guard + 自动扣预存出码） |
| **取药端（`DISPENSER_TOKEN`）** | `POST /v1/dispenser/preview` / `POST /v1/dispenser/confirm` | `{"pickup_code":"PICK-xxxxxx"}` | `pharmacy.RedeemPickup`（预览将 `READY` 映射为 `PAID`，不含 `pickup_code`）；确认核销后立即返回并异步调 `billing.MarkOrderPickedUp` 收敛总账状态 |
| **药房工作台（`PHARMACY_TOKEN`）** | `GET /v1/pharmacy/queue` / `POST /v1/pharmacy/confirm` | `?limit=&offset=` / `{"order_no":"...","pickup_code":"..."}` | `pharmacy.ListPickupQueue`（直读药房 `dispense_orders` 待取队列）/ `pharmacy.RedeemPickup` + 异步 `billing.MarkOrderPickedUp` |
| **运维管理口（`:8090`）** | `GET /admin/drugs` | `?limit=&offset=`，省略 `limit` 默认 20、最大 100，按 `drug_id` 升序 | `pharmacy.ListDrugs`：直接读 `hospital_pharmacy.drugs` 库存、价格、状态、版本与更新时间，仅供管理端展示；不改变公共读链路的纯 Redis 路径 |
| **运维管理口（`:8090`）** | `POST /admin/drugs` | 必填 `name`、`spec`、`unit_price_cents`、`stock`、`status`；可选 `drug_id`（`0` 或省略自动分配 `MAX(drug_id)+1`） | `pharmacy.CreateDrug`：新建药品（初始 `data_version=1`）并经 Outbox + Lua CAS 同步至 Redis 镜像；名称或编号冲突返 `40901`，参数非法返 `40001` |
| **运维管理口（`:8090`）** | `PUT /admin/drugs/:drug_id` | JSON 至少含 `name`、`spec`、`unit_price_cents`、`stock`、`status` 中一个；可选 `data_version` 乐观锁；`drug_id` 只取路径 | `pharmacy.UpdateDrug`：按需更新并递增 `data_version`，改名时经 Lua CAS 原子清理旧 `name_idx` 并写入新映射；不存在返 `40401`，重名或版本冲突返 `40901` |
| **运维管理口（`:8090`）** | `PUT /admin/drugs/:drug_id/stock` / `POST /admin/cache/warmup` | 补货上下架 / 手动触发限流预热 | `pharmacy.UpdateDrugStock` / `TriggerWarmup` |
| **运维管理口（`:8090`）** | `POST /admin/doctors` | 必填 `username`、`password`、`name`、`department`、`title`；可传 `specialties`、`bio`、`max_concurrent`、`online_status` | `record.CreateDoctor`：创建可登录医生档案，bcrypt 存密码，返回不含账号/密码哈希的医生资料；重复 `username` 返 `40001` |
| **运维管理口（`:8090`）** | `PUT /admin/doctors/:doctor_id` | JSON 至少含 `name`、`department`、`title`、`specialties`、`bio`、`max_concurrent`、`online_status` 中一个；`doctor_id` 只取路径 | `record.UpdateDoctor`：仅更新所给字段（可传空 `specialties` 清空标签），不存在返 `40401`；不接收/不改账号密码 |
