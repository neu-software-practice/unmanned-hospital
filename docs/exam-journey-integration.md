# 检查调度与三维导航接入

前端独立联调请以 [检查导航公共 API 契约](exam-journey-api.md) 为准，包含请求、响应、字段类型、状态流转、错误处理和当前契约缺口。本文保留部署与数据准备说明。

## 原登录页与展示数据解耦修复

保留原登录页模板和样式，默认将原账号表单适配到 POST /v1/auth/patient/login；不再请求已不存在的 /api/patient/test-login。资料、昵称和头像也适配已有 Go 网关协议，patient_id 原值直接作为身份，不做数字转换或前端姓名匹配。微信登录沿用 /v1/auth/patient/wechat，仍需服务端微信凭据和绑定配置。

检查页读取 GET /v1/ai-triage/journey/view 的 exam_name、room_name、floor、locations 与 location_name。常规导航也通过 navigation/locations 和 navigation/path 读取场所和路径，支持 travel_mode=auto/elevator/stairs。前端不再维护检查项目ID到名称的对照表；建筑模型仍属于渲染资源，地图上的业务标签由接口覆盖，不把模型注释作为业务名称来源。

本轮验证：前端129项测试通过，检查服务标准Maven32项测试通过，Go网关专项测试通过；原登录页模板无修改。已更新本地网关二进制及检查容器。真实网关验证演示账号 patient_zhang 返回 P10001、目录77项，三种跨层路径均 code=0，错误密码返回HTTP401；未改变患者检查进度。

Go全量测试尚未通过：未修改的billing测试出现SQLite INDEX语法错误，IDL冻结校验失败。前端全量类型检查仍被原sse.test.ts、storeCoverage.test.ts的测试类型错误阻塞，本轮页面新增类型错误已修正。未宣称整仓库所有门禁通过。

## 数据结构依据

使用用户提供的 ai-triage-navigation-scheduling-handoff.zip 中既定结构：4 张导航表 + A 已有的 6 张检查调度表。不新增表或字段。

- db/handoff/navigation-schema.sql：原样复制交接包 schema/navigation-schema.sql。
- db/handoff/navigation-demo-data.sql：原样复制交接包 data/navigation-demo-data.sql。
- db/handoff/navigation.md：原样复制交接包 api/navigation.md，保留字段与通行时间约定。
- db/migration/V1__exam_scheduling.sql：A 原有六表，和交接包 schema/exam-scheduling-schema.sql 的文本一致（仅行尾差异），保持未修改。

撤销本轮自行设计的 V0__navigation.sql、V2__exam_journey.sql，以及自生成的 navigation-seed.sql；实现不再依赖 ai_triage_exam_journeys 或 ai_triage_exam_completions。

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

## 数据准备

在已初始化的 hospital_triage 数据库中操作，保持原导诊、排班和报告表不变。相对 service/exam-scheduling/src/main/resources：

1. 容器方式由 navigation-db-init 执行 db/handoff/navigation-schema.sql，再由 exam-scheduling-db-init 执行 db/migration/V1__exam_scheduling.sql。已有兼容的表直接复用，不新增表或字段。
2. 演示库需要导航数据时显式设置 EXAM_INIT_NAVIGATION_DEMO=true，仅由 navigation-db-init 执行 db/handoff/navigation-demo-data.sql；默认 false。包内数据为 77 场所、354 节点、710 有向边、5929 成本记录。该种子会更新同 ID 记录，仅在明确准备导航演示数据时开启。
3. 非容器运行仍可按导航 schema → A 六表的顺序手工执行同一 SQL。
4. 仅演示需要时执行 db/demo-exams.sql。先将 @demo_patient 改为 Go 网关登录返回的专用演示患者 patient_id。

重复演示使用 db/demo-reset.sql，替换其中 demo-patient 为同一个专用演示患者；该脚本清理该患者的演示记录，不能在业务患者上运行。db/demo-queue-change.sql 仅改变演示 CT 队列，用于观察完成检查后的剩余顺序变化。

demo-exams.sql 还准备12条专用背景队列：采血处2人候检+1人检查中、CT 4人候检+1人检查中、B超3人候检+1人检查中。本人到达入队后计入该室候检人数，并标出本人位置。背景记录只用固定 QUEUE_* / DEMO_Q_* 标识，不包含真实患者资料。重复执行会刷新这些背景队列的状态和时刻，保留 DEMO_BLOOD/CT/US 患者任务的进度；demo-reset.sql 仍为显式清空流程，不能混用。

队列为演示快照，不会自动叫号或随时间删除候检记录。db/demo-queue-change.sql 可取消四条 CT 背景候检记录以演示队列变化；下一次完成检查时 A 使用最新队列重新调度。旧计划中的预计等待属于原生成时刻的预测，不随补入背景数据自动改写。

本轮尚未连接数据库执行建表、删表或数据导入。如果此前自行执行过旧版 V0/V2，不要把 CREATE IF NOT EXISTS 当作结构迁移；先比较实际表结构，再人工决定如何处理。初始化器不会自动删除数据库中的表。

## 容器自动初始化

沿用原 ai-triage 的两层流程：MySQL 的 deploy/init-ai-triage.sql 准备 hospital_triage 数据库和 triage 账号；应用侧使用 Spring 的 SQL 脚本执行器加载模块表结构。新模块将后一步放在独立的一次性容器中，原 ai-triage 启动方式不变，也不需要清空已有 MySQL 数据卷。

navigation-db-init、exam-scheduling-db-init 与检查服务共用同一 Java 镜像。两个独立入口各自只执行本域 SQL，共用字段检查和 SQL 执行代码。启动顺序为 MySQL 健康 → navigation-db-init 成功退出 → exam-scheduling-db-init 成功退出 → exam-scheduling 启动 → 网关启动。任一初始化失败都会阻止后续服务启动；不引入 Flyway 或额外表。

初始化前根据两份既定 schema 核对已有表的必需字段：类型、VARCHAR 长度、UNSIGNED 属性和 ascii_bin 排序规则。不兼容时失败退出，不执行 ALTER、DROP 或自动补字段。这是字段兼容检查，不是完整迁移工具，也不会自动修复已有索引或约束。

先按原项目流程准备基础服务、数据库账号和 Go 网关二进制。沿用原 env-file，再启动模块：

```powershell
docker compose --env-file deploy/.env.local --env-file deploy/.env.local.triage -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml up -d --build navigation-db-init exam-scheduling-db-init exam-scheduling gateway
docker compose --env-file deploy/.env.local --env-file deploy/.env.local.triage -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml logs navigation-db-init exam-scheduling-db-init
```

首次准备导航演示数据时，在执行同一启动命令前设置：

```powershell
$env:EXAM_INIT_NAVIGATION_DEMO = 'true'
```

后续不需要再次导入时移除该变量或设为 false。需要在未变更配置的情况下强制重新检查表结构时，可在上述 up 命令加入 --force-recreate。演示检查任务仍按上节绑定专用患者后手工导入；demo-reset.sql 永不自动执行。

## 微服务接入

患者端 → Go 网关 → 独立 exam-scheduling:8891。A 的检查调度和 B 的导航/检查流程在同一 Spring Boot 服务中，原 ai-triage:8890 保留。

本机要求 JDK 21、Maven、MySQL 8.0.19+。设置 SPRING_DATASOURCE_URL、SPRING_DATASOURCE_USERNAME、SPRING_DATASOURCE_PASSWORD 覆盖数据源；设置 TRIAGE_INTERNAL_TOKEN 和 APP_DEMO_ENABLED=true，执行 mvn spring-boot:run。

网关设置 EXAM_SCHEDULING_HTTP_URL=http://127.0.0.1:8891、EXAM_SCHEDULING_INTERNAL_TOKEN（与 Java 内部令牌一致）。不配置时不注册新增路由。内部令牌仅后端持有，患者身份由网关从有效 JWT 注入。

可选 Docker overlay 为 deploy/docker-compose.exam.yml，与原 deploy/docker-compose.yml 和原 env-file 参数一同使用。先按原流程构建 Go 网关，再启动新增 Java 服务。overlay 不对外暴露 8891；生产环境关闭演示写入开关。

前端位于 yunnao-medical-v2/patient-frontend。首页统一完成患者登录，使用 patient_token；进入“检查导航”无需再次登录。默认 Go 网关模式使用已有微信绑定或账号登录，H5 的 /v1 代理及小程序 VITE_EXAM_API_BASE_URL 配置保留。旧后端模式只在显式开启时使用 Java 身份适配，不混用两种令牌。详见前端 docs/exam-journey-login.md。

## API 与交互

公共前缀 /v1/ai-triage，响应 {code,msg,request_id,data}，code=0 成功。请求使用网关患者 Bearer token；写入提供 X-Request-ID。

| 接口 | 用途 |
| --- | --- |
| GET /journey | 从已有表读取并恢复流程 |
| POST /journey/start | body {current_location}，生成初始检查计划 |
| POST /journey/arrivals | body {plan_id,revision,task_id}，登记当前任务到达并入队 |
| POST /journey/completions | 同上，完成当前任务并按最新队列重新调度 |
| POST /journey/replan | 完成成功但下一段生成失败后的重试 |
| GET /navigation/path?from=...&to=... | 从交接包既定导航表计算当前路段 |
| GET /exam-rooms/{location}/queue | 检查室队列与本人位置 |

journey 保持返回 status、current_location、plan、current_task、tasks、queue；状态 EMPTY、ACTIVE、REPLAN_REQUIRED、COMPLETED。前端无需感知流程状态来自哪张表。

到达不代表检查完成。完成事务只做本地 SQL；提交后读取最新队列，调用 A 对剩余任务优化，再展示下一段。保留 A 的算法与原六表定义，不在数据库事务中增加网络调用。模拟完成仅限演示；真实检查完成仍应由检查业务确认。

## 验证和边界

验收：初始计划 → 当前路段 → 到达/入队 → 改变演示队列 → 点击完成 → 新 revision 和下一路段 → 全部完成。测试重复完成、伪造或过期方案、刷新/重启恢复、重调度失败重试、关闭通道和跨层路线。

本模块仍是单实例演示编排，不承诺多副本并发发布。A 的优化计算仍保留原事务结构；历史方案部分步行指标为 null，前端不能当作零。真实数据库和网关端到端验收须在运行环境完成。

本轮调整后，使用 JBR 21 与本机缓存依赖编译全部 Java 主代码和测试代码通过；10 项流程测试和 5 项导航测试通过。原包三份复制文件已校验 SHA-256 一致，A 六表定义未改。标准 Maven 生命周期和真实 MySQL 联调仍受此前环境限制，尚未完成。

按域拆分后，初始化相关 8 项测试通过，包括 5 项字段兼容检查、导航入口只建四表、调度入口只建六表，以及导航种子显式导入且不写检查任务。全部 Java 主代码和测试代码使用 JBR 21 编译通过。docker compose config 校验通过，确认 MySQL 健康 → 导航初始化成功 → 调度初始化成功 → 检查服务启动的依赖链，且仅导航入口具备导航数据开关，默认不导入。当前会话访问 Docker 引擎被拒绝，尚未实际启动初始化容器或执行 MySQL SQL。


当前前端默认使用原患者端首页，检查导航与院内导航均在原便捷服务区增量接入。已移除两入口简化首页及首页外观切换包装；VITE_LEGACY_BACKEND_ENABLED 仅影响旧业务后端适配和自动请求，不影响首页外观。

## 实际联调记录

修正队列读取层对 MySQL INT UNSIGNED 的 JDBC 类型处理：getObject 默认返回 Long，不能直接强转 Integer；改用 JDBC 指定目标类型，同时保留 NULL。增加回归测试，修复前可复现 ClassCastException，修复后通过。

已在 Docker Maven 构建环境运行标准 mvn test：25 项测试通过。实际 MySQL 中 P10001 的三个演示任务已绑定；检查服务成功生成血常规 → B超 → CT 的 ACTIVE 计划，跨层路径查询返回28个点，覆盖1、2楼。仅生成计划，未替患者提交到达或完成操作。微信端地图显示及完整逐项完成流程仍需继续验证。

患者检查页面在原患者端便捷服务中接入，内部复用原3D地图组件。地图在整个检查过程中保留；模拟结束只给出提示，患者实际到达后手动确认，再在实际检查结束后确认完成。

登记到达联调修复：A 的 markArrived 查询有4个 SQL 参数但原先只传3个，漏传 patientId，已补齐并增加到达归属绑定及重复登记回归测试。Docker 标准 mvn test 共27项通过。更新运行容器后，P10001 的当前采血任务首次到达、重复到达均返回 code=0，重复操作保持同一到达时间；队列仅1条、本人第1位，任务仍为 PENDING，未代替患者确认检查完成。

随后已补入上述背景队列并实际调用三个队列 API，均返回 code=0：采血处候检3人（含P10001）、检查中1人、本人第3位；CT候检4人/检查中1人；B超候检3人/检查中1人。P10001原计划、到达时间与三个待检任务保持不变。本次只有种子与数据调整，无需重编译前端或重启容器。
