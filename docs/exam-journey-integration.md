# 检查调度与三维导航接入

前端独立联调请以 [检查导航公共 API 契约](exam-journey-api.md) 为准，包含请求、响应、字段类型、状态流转、错误处理和当前契约缺口。本文保留部署、数据准备与运行验收说明。

## 前端接入要点

患者统一通过 Go 网关登录并携带 `patient_token`，不调用已移除的 `/api/patient/test-login`。检查页读取 `GET /v1/ai-triage/journey/view` 返回的 `exam_name`、`room_name`、`floor`、`locations` 与 `location_name`，常规导航通过 `navigation/locations` 和 `navigation/path` 读取场所与路径，支持 `travel_mode=auto/elevator/stairs`。检查项目名称以接口返回为准，建筑模型只提供渲染资源。

医生叫号接口返回诊室映射时，患者端使用 `target=<location_id>` 进入导航页；没有映射时不构造诊室目标。本地映射为 `DOC_001 → demo-1-10`（呼吸内科诊室）、`DOC_004 → demo-1-11`（消化内科诊室）、`DOC_DEMO_021 → demo-1-17`（肾内科诊室）。诊室导航复用检查导航页面，不另建叫号屏。

## 数据结构依据

使用用户提供的 ai-triage-navigation-scheduling-handoff.zip 中既定结构：4 张导航表 + A 已有的 6 张检查调度表。不新增表或字段。

- db/handoff/navigation-schema.sql：原样复制交接包 schema/navigation-schema.sql。
- db/handoff/navigation-demo-data.sql：原样复制交接包 data/navigation-demo-data.sql。
- db/handoff/navigation.md：原样复制交接包 api/navigation.md，保留字段与通行时间约定。
- db/migration/V1__exam_scheduling.sql：A 原有六表，和交接包 schema/exam-scheduling-schema.sql 的文本一致（仅行尾差异），保持未修改。

实现不依赖旧草案中的 `V0__navigation.sql`、`V2__exam_journey.sql` 或 `navigation-seed.sql`，也不使用 `ai_triage_exam_journeys`、`ai_triage_exam_completions`。

## 表如何支撑功能

| 既定表 | 本模块用途 |
| --- | --- |
| ai_triage_navigation_nodes | 路径节点、楼层和三维坐标 |
| ai_triage_navigation_locations | 场所与节点映射；坐标通过 node_id 连接节点表获取 |
| ai_triage_navigation_edges | 可通行有向边；只走 enabled 边 |
| ai_triage_navigation_costs | A 的检查顺序优化使用既定成本快照 |
| ai_triage_exam_tasks | 待检查/已完成状态，完成时间与任务归属 |
| ai_triage_exam_room_configs | 检查室开放状态与服务台数 |
| ai_triage_exam_item_locations | 检查项目、房间及服务时长 |
| ai_triage_exam_queue_entries | 入队、候检、检查中与完成记录 |
| ai_triage_exam_plans | 起点、方案版本、ACTIVE/COMPLETED 等状态 |
| ai_triage_exam_plan_items | 检查顺序、目标室、预计耗时及实际到达时间 |

流程状态由已有方案、任务完成状态和到达记录推导。完成已提交但下一段生成失败时，从旧方案中的已完成任务恢复当前检查室，显示 REPLAN_REQUIRED；最后一项完成后将方案标记 COMPLETED。无需另建会话表。

重复完成以患者归属、原方案/版本/任务、到达记录和任务终态校验，实现任务级幂等；X-Request-ID 用于链路关联，不再宣称持久化请求编号去重账本。重试不能推进另一任务。

正式门诊检查任务由患者完成统一计费的检查费支付后的本地 outbox 同步，不依赖演示种子：`source_system=outpatient`、`task_id=exam_id=EXAM_...`，`source_order_id=encounter_id`、`source_registration_id=appointment_id`，患者使用原始 `patient_id`。`CBC`、`URINE`、`GLU`、`CRP`、`LIVER`、`RENAL` 保持项目代码，`CT` 映射为 `ct`、`US` 映射为 `ultrasound`，队列地点分别使用 `ct`、`ultrasound`，其余检验任务进入 `blood`。任务按来源和明细编号幂等，事务提交后再投递内部接口。检查费以 `EXAMINATION` 订单进入统一计费，支付状态经网关异步回执后才进入待同步状态；仅检验科受理前可退款，退款后撤销检查并同步任务 `CANCELLED`。

正式任务可以进入 Journey 规划并登记到达，但不能由患者提交 completions。检验科 `perform` 在同一本地事务记录 `performed_at_ms` 并写入任务和队列 `COMPLETED` outbox，提交后同步调度服务；患者只读取进度。`source_system=demo` 且 `app.demo-enabled=true` 时才允许演示完成和重新开始；该开关默认关闭，不影响正式任务同步。

## 数据准备

在已初始化的 hospital_triage 数据库中操作，保持原导诊、排班和报告表不变。相对 service/exam-scheduling/src/main/resources：

1. 容器方式由 navigation-db-init 执行 db/handoff/navigation-schema.sql，再由 exam-scheduling-db-init 执行 db/migration/V1__exam_scheduling.sql。两个入口只执行 CREATE TABLE IF NOT EXISTS 并核对既有字段，不删除、截断或自动改写已有表；已有兼容的表直接复用。
2. 默认 demo profile 下，ai-triage 每次启动会幂等 upsert 完整导航演示数据和成本快照，当前为 122 场所、579 节点、1932 有向边、14884 条成本记录。独立 navigation-demo-seed 容器的 `auto` 模式仅在地点表为空时执行；已有数据时跳过。非 demo profile 如需更新演示图，可将 `EXAM_INIT_NAVIGATION_DEMO=true` 强制 upsert，`false` 关闭独立容器。SQL 不含 DROP、TRUNCATE 或 DELETE，也不会导入患者检查任务。
3. 非容器运行仍可按导航 schema → A 六表的顺序手工执行同一 SQL。
4. `db/demo-exams.sql` 不随 `make up` 执行。仅演示需要时手工导入，先将 @demo_patient 改为 Go 网关登录返回的专用演示患者 patient_id。

重复演示使用 db/demo-reset.sql，替换其中 demo-patient 为同一个专用演示患者；该脚本清理该患者的演示记录，不能在业务患者上运行。db/demo-queue-change.sql 仅改变演示 CT 队列，用于观察完成检查后的剩余顺序变化。

demo-exams.sql 还准备12条专用背景队列：采血处2人候检+1人检查中、CT 4人候检+1人检查中、B超3人候检+1人检查中。本人到达入队后计入该室候检人数，并标出本人位置。背景记录只用固定 QUEUE_* / DEMO_Q_* 标识，不包含真实患者资料。重复执行会刷新这些背景队列的状态和时刻，保留 DEMO_BLOOD/CT/US 患者任务的进度；demo-reset.sql 仍为显式清空流程，不能混用。

队列为演示快照，不会自动叫号或随时间删除候检记录。db/demo-queue-change.sql 可取消四条 CT 背景候检记录以演示队列变化；下一次完成检查时 A 使用最新队列重新调度。旧计划中的预计等待属于原生成时刻的预测，不随补入背景数据自动改写。

`CREATE TABLE IF NOT EXISTS` 不是结构迁移工具。若数据库曾执行旧版 V0/V2，应先比较实际表结构再人工处理；初始化器不会自动删除或改写已有表。

## 容器自动初始化

沿用原 ai-triage 的两层流程：MySQL 的 deploy/init-ai-triage.sql 准备 hospital_triage 数据库和 triage 账号；应用侧使用 Spring 的 SQL 脚本执行器加载模块表结构。新模块将后一步放在独立的一次性容器中，原 ai-triage 启动方式不变，也不需要清空已有 MySQL 数据卷。

navigation-db-init、exam-scheduling-db-init 与检查服务共用同一 Java 镜像。两个独立入口各自只执行本域 SQL，共用字段检查和 SQL 执行代码。启动顺序为 MySQL 健康 → 原 ai-triage 健康 → navigation-db-init 成功退出 → navigation-demo-seed 成功退出 → exam-scheduling-db-init 成功退出 → exam-scheduling 健康 → 网关启动。任一初始化失败都会阻止后续服务启动；不引入 Flyway 或额外表。

初始化前根据两份既定 schema 核对已有表的必需字段：类型、VARCHAR 长度、UNSIGNED 属性和 ascii_bin 排序规则。不兼容时失败退出，不执行 ALTER、DROP 或自动补字段。这是字段兼容检查，不是完整迁移工具，也不会自动修复已有索引或约束。

默认 `make up` 已包含检查调度 overlay，会在原基础服务、迁移和 Seed 之后构建并启动检查调度服务，不需要另起一套数据库或清空数据卷。默认启动的是检查服务，不是演示检查流程；`demo-exams.sql` 不会自动执行。需要单独重建检查链路时，沿用原 env-file 和两个 Compose 文件：

```powershell
docker compose --env-file deploy/.env.local --env-file deploy/.env.local.triage -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml up -d --build navigation-db-init navigation-demo-seed exam-scheduling-db-init exam-scheduling gateway
docker compose --env-file deploy/.env.local --env-file deploy/.env.local.triage -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml logs navigation-db-init navigation-demo-seed exam-scheduling-db-init
```

Compose 的独立导航 seed 容器默认 `EXAM_INIT_NAVIGATION_DEMO=auto`，因此空库首次启动会导入导航场所和成本，已有导航数据则跳过。默认 demo profile 的 ai-triage 启动仍会幂等更新演示图；非 demo profile 可在 `deploy/.env` 中显式关闭或强制刷新独立 seed：

```dotenv
EXAM_INIT_NAVIGATION_DEMO=false
# 需要强制 upsert 演示数据时改为 true。
```

该显式值不会被 Makefile 覆盖。需要在未变更配置的情况下强制重新检查表结构时，可在上述 up 命令加入 `--force-recreate`。演示检查任务仍按上节绑定专用患者后手工导入；`demo-reset.sql` 永不自动执行。

## 微服务接入

患者端 → Go 网关 → 独立 exam-scheduling:8891。A 的检查调度和 B 的导航/检查流程在同一 Spring Boot 服务中，原 ai-triage:8890 保留。

本机要求 JDK 21、Maven、MySQL 8.0.19+。设置 SPRING_DATASOURCE_URL、SPRING_DATASOURCE_USERNAME、SPRING_DATASOURCE_PASSWORD 覆盖数据源；设置 TRIAGE_INTERNAL_TOKEN 后执行 mvn spring-boot:run。正式检查任务不依赖 APP_DEMO_ENABLED。

网关和 ai-triage 都设置 EXAM_SCHEDULING_HTTP_URL 与 EXAM_SCHEDULING_INTERNAL_TOKEN。容器内地址默认为 http://exam-scheduling:8891，在 deploy/.env 将其显式设为空可关闭新增路由；令牌默认复用 TRIAGE_INTERNAL_TOKEN，也可通过 EXAM_SCHEDULING_INTERNAL_TOKEN 统一覆盖，检查服务会收到同一个有效值。内部令牌仅后端持有，患者身份由网关从有效 JWT 注入。

Docker overlay 为 deploy/docker-compose.exam.yml，默认 Makefile 与原 deploy/docker-compose.yml 和 env-file 参数一同使用。检查服务及初始化容器只在 Compose 内部网络提供访问，不发布 8891；生产环境将 EXAM_INIT_NAVIGATION_DEMO 设为 false。

检查服务镜像使用 Maven 3.9.9 与 Eclipse Temurin 21 的官方多架构标签，运行阶段为 `eclipse-temurin:21-jre`。Dockerfile 不固定 `--platform`，ARM64 主机直接构建和运行 ARM64 镜像，AMD64 主机使用 AMD64 镜像；初始化入口与服务共用 0.1.0 可执行包。

前端位于独立仓库。患者首页完成网关登录后进入“检查导航”无需再次登录；H5 的 `/v1` 代理及小程序 `VITE_EXAM_API_BASE_URL` 配置沿用前端仓库约定。

## API 与交互

公共前缀 /v1/ai-triage，响应 {code,msg,request_id,data}，code=0 成功。请求使用网关患者 Bearer token；写入提供 X-Request-ID。

| 接口 | 用途 |
| --- | --- |
| GET /journey | 从已有表读取并恢复流程 |
| POST /journey/start | body {current_location}，生成初始检查计划 |
| POST /journey/arrivals | body {plan_id,revision,task_id}，登记当前任务到达并入队 |
| POST /journey/completions | 同上，仅演示任务完成当前任务；正式任务拒绝，等待检验科 `perform` 同步 |
| POST /journey/replan | 完成成功但下一段生成失败后的重试 |
| GET /navigation/path?from=...&to=... | 从交接包既定导航表计算当前路段 |
| GET /exam-rooms/{location}/queue | 检查室队列与本人位置 |

journey 保持返回 status、current_location、plan、current_task、tasks、queue；状态 EMPTY、ACTIVE、REPLAN_REQUIRED、COMPLETED。前端无需感知流程状态来自哪张表。

到达不代表检查完成。演示完成事务只做本地 SQL；提交后读取最新队列，调用 A 对剩余任务优化，再展示下一段。正式检查的完成由检验科采样写入任务 `COMPLETED` 后再触发重新规划。保留 A 的算法与原六表定义，所有网络调用均在事务外执行。

### 正式门诊、报到叫号与诊室导航

- 患者预约当天号源后必须先报到，未报到时不能查询叫号队列。报到成功进入医生队列，状态为 `WAITING`。
- 医生使用 `POST /v1/ai-triage/doctor/call-next` 叫下一位；同一 `X-Request-ID` 重试不会重复叫号或改变叫号时间。`POST /v1/ai-triage/doctor/appointments/{appointment_id}/call` 用于重呼，同一医生队列同时至多保留一名 `CALLED` 患者。
- 医生过号调用 `/skip`，患者变为 `SKIPPED` 且不再占据当前叫号位；随后调用 `/requeue` 恢复为 `WAITING`，排在全部候诊患者末尾。再次叫号并 `/start` 后进入 `IN_PROGRESS` 接诊。
- 接诊开出的正式检查单在检查费订单支付成功并回执后生成正式 Journey 任务；检查单的 `order_no`、`billing_status` 异步绑定，临床状态独立。`CBC`、`URINE`、`GLU`、`CRP`、`LIVER`、`RENAL` 进入 `blood`，`CT` 进入 `ct`，`US` 进入 `ultrasound`。
- 正式任务允许患者规划路线、登记到达和查看队列；`POST /journey/completions` 只允许 `source_system=demo`，正式任务必须拒绝患者自行完成。

检验科流程与检查状态相互独立推进：`/call` 只记录叫号时间，检查单仍为 `PAID`；`/accept` 后为 `ACCEPTED`；只有 `/perform` 实际完成采样后才写入 `performed_at_ms`、变为 `PERFORMED`，并同步 Journey 完成该任务。报告 `/publish` 是后续独立动作，变为 `PUBLISHED`，不能用发布报告代替实际采样完成。

## 统一流程运行验收

本地演示环境执行 `make up` 后，可运行 `test/joint_workflow.py`。脚本要求提供 `GATEWAY_PORT` 与 `LAB_TOKEN`，不自动读取 `.env`，也不会输出凭据；本地 `LAB_TOKEN` 位于 `deploy/.env`。`DOCTOR_USERNAME`、`DOCTOR_PASSWORD` 可选且必须成对提供，未提供时依次尝试本地演示医生。

```bash
export GATEWAY_PORT=8080
export LAB_TOKEN="<从 deploy/.env 读取，勿输出>"
python3 test/joint_workflow.py
```

脚本会新建患者并预约当天号源，覆盖预约、报到、叫号幂等、重呼、过号与重排、接诊、正式 `CBC` 检查开单缴费、Journey 导航与到达、拒绝患者自行完成、检验科叫号/受理/实际采样、Journey 完成、报告发布、医生阅报告和病历签署。成功预约会占用一个号源并留下业务记录，只应在本地演示环境执行。

## 边界

演示编排仍是单实例能力，不承诺多副本并发发布。A 的优化计算保留原事务结构；历史方案部分步行指标可能为 `null`，前端不能当作零。正式任务同步不依赖 `demo` 开关；旧 `/exam-queue` 入队入口只用于虚构演示任务，不能用于正式检查完成。检查费统一走计费，历史 `SIM_` 收据只读，不再生成新模拟收据。演示队列是快照，不会自动叫号或随时间删除候检记录。
