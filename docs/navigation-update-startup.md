# 本轮更新：旧数据库升级、重建与启动说明

适用：后端 `unmanned-hospital` 与配套前端 `yunnao-medical-v2` 同时更新后的本地联合开发环境。请拉取两边配套的分支/提交；只更新前端、只重启容器或继续使用旧镜像，都可能导致地点介绍缺失或地点无法设为目的地。

新库和已有本地演示库均按第二节自动启动，无需常规手工导入 SQL，也无需删除数据库或 Docker 数据卷。

Docker 镜像包含应用、建表脚本和初始种子，不包含某位开发者电脑里正在使用的患者、候检或检查计划数据。MySQL 实际数据保存在独立数据卷；`git pull` 和镜像更新不会把别人的数据卷复制过来。当前项目使用 `make up` 完成 Go 编译、镜像构建和启动初始化，不能只拉取代码或执行容器重启来代替整套更新流程。

## 一、本轮数据库和功能变化

| 内容 | 当前实现 / 升级要求 |
| --- | --- |
| 地点介绍 | 新增 `hospital_triage.ai_triage_navigation_places` 表，字段为 `place_id`、`name`、`floor`、`description VARCHAR(1000)`、`version BIGINT`；独立于导航图和医院知识库 |
| 地点介绍初始数据 | 演示种子包含 375 条介绍，覆盖 122 个可导航地点、模型标注和楼层分区；重复执行种子保留管理员已编辑的内容 |
| 导航数据 | 现有四张导航表的字段不变，增加节点、场所和边；必须同时发布完整成本快照，不能只补一条地点记录 |
| 当前导航快照 | `west-riverside-demo-v5-hall-obstacles`：122 个场所、579 个节点、1932 条有向边、14884 条成本记录（含自身到自身） |
| 导航能力 | 相比原 77 个地点，共补接 45 个。包括饮水间、儿童营养门诊，以及咨询服务台、轮椅借用处、便民服务点的外侧通路；未接通地点仍仅显示位置 |
| 管理员编辑 | 管理端新增“地点资料”；通过 `GET/PUT /v1/admin/navigation-places` 编辑，保存须带当前 `version`，旧版本返回 409 |
| 患者展示 | `GET /v1/ai-triage/navigation/place-descriptions` 提供用途介绍；开放时间选择性复用已维护的医院知识库，不凭地点名称生成开放时间 |
| 本次就诊卡片 | 按当前预约和接诊编号关联检查、账单、病历与随访；本轮该修复不增加业务表字段，也不需要手动清除患者历史记录 |

涉及的 SQL 都在后端仓库：

1. `service/ai-triage/src/main/resources/navigation-schema.sql`：原四张导航表的建表脚本。
2. `service/ai-triage/src/main/resources/navigation-place-schema.sql`：新地点介绍表。
3. `service/exam-scheduling/src/main/resources/db/handoff/navigation-demo-data.sql`：完整 v3 导航图及成本快照；与 ai-triage 下的同名种子保持一致，二选一导入即可。
4. `service/ai-triage/src/main/resources/navigation-place-upgrade.sql`：把已有 `model:地点ID` 的介绍复制给新增可导航地点，仅补缺失记录，保留原介绍和版本。
5. `service/ai-triage/src/main/resources/navigation-place-demo-data.sql`：补齐缺少的初始介绍，不覆盖已有介绍。

本说明中的导航种子用于项目自带演示地图。已自行维护真实医院图的数据库，应按自己的图发布完整快照，不能直接用演示种子覆盖同 ID 的地点、节点和边。

## 二、标准流程：新库初始化与已有库升级

正常安装无需手工导入 SQL。新环境和已有环境都使用以下入口，已有环境先备份数据库并保留本机配置，不删除数据卷。

### 环境要求与配置

- Docker Desktop / Docker Compose、Go、GNU Make、OpenSSL、Maven 和可编译 Java 17 的 JDK。检查调度镜像内部使用 Java 21。
- Windows 推荐从 Git Bash 执行根目录 Makefile；其中构建、迁移和 seed 已提供 PowerShell 分支，但生成本机凭据等步骤仍包含 Bash 命令。
- 保留 `deploy/.env.local`、`deploy/.env.local.triage`、`deploy/.env`。新环境首次启动会生成本机凭据；可参考 `deploy/.env.example` 配置端口和管理员账号。
- 默认本地联合演示使用 `TRIAGE_SPRING_PROFILES=demo`。不要覆盖为其他 profile 后仍期待自动导入演示数据。

### 在后端仓库根目录启动

```bash
make up
```

该入口按顺序启动基础组件、创建业务库、执行各模块迁移、编译 Go 与 ai-triage JAR、构建应用镜像、启动服务并预热缓存。合并后的 ai-triage Dockerfile 直接复制 `target/ai-triage.jar`，所以仅运行 `docker compose build` 可能找不到 JAR，或装入旧 JAR；应通过 `make up` 完成编译与启动。

导诊服务自动初始化顺序：

1. 执行 schema，包括新增 `navigation-place-schema.sql`。
2. 在 demo profile 下导入完整 v3 导航图及成本快照。
3. 执行 `navigation-place-upgrade.sql`，复用已有模型介绍，保留已存在的导航地点介绍。
4. 执行 `navigation-place-demo-data.sql`，补齐缺失介绍。
5. 导航初始化、检查调度初始化完成后启动检查服务和网关。

新库自动得到 122 个地点及 375 条介绍。默认 demo profile 下，ai-triage 每次随 `make up` 重建启动都会幂等 upsert 导航演示种子和完整成本快照，所以推送更新后重新执行 `make up` 就会更新已有演示库，无需手工导入。管理员已编辑的地点介绍由升级和种子规则保留。该演示导航种子会更新同 ID 的模型节点与成本，不适用于覆盖自建医院图。其他业务 demo seed 按其各自规则执行，不能把 demo profile 视为生产数据库的通用迁移器。

`navigation-demo-seed` 容器的 `EXAM_INIT_NAVIGATION_DEMO=auto` 只在空导航表时加载，`false` 跳过、`true` 强制加载；它不控制 ai-triage 的 demo profile 种子。仅修改该开关不能关闭导诊服务自己的 demo 数据初始化。

### 前后端更新

两个仓库使用配套版本。后端执行完 `make up` 后，按下一节重新安装依赖并启动/构建正式前端。微信开发者工具重新编译并退出导航页重进，以重新获取地点目录。

已有检查计划可能仍记录旧成本版本：未报到的旧计划会提示重新规划；已报到者保留候检状态，不应手工把历史计划版本改成 v3，也不需要清空检查单。

## 三、正式前端安装、编译和启动

正式前端位于另一个仓库 `yunnao-medical-v2`，不是本后端仓库的 `frontend/`。患者、医生和管理员端都应更新。各工程执行一次 `npm ci`，然后重新启动开发服务或重新构建发布包。

### 患者端

`patient-frontend/.env.local`：

```dotenv
VITE_PATIENT_API_MODE=unified
VITE_API_BASE_URL=http://127.0.0.1:8080
```

```bash
cd patient-frontend
npm ci
npm run dev:h5
# 微信小程序改为运行：npm run dev:mp-weixin
# 微信开发者工具导入 dist/dev/mp-weixin
```

发布包使用 `npm run build:h5` 或 `npm run build:mp-weixin`。真机的地址须能访问开发电脑，不能使用手机自身的 `127.0.0.1`。修改环境变量后必须重启编译；更新后退出导航页再进入，以重新获取地点目录与成本版本。

### 医生端

`doctor-frontend/.env.local` 设置 `VITE_DOCTOR_API_MODE=unified` 和同一个 `VITE_API_BASE_URL`。在该目录执行 `npm ci`，然后 `npm run dev -- --port 5178`，访问 `/doctor/`。发布时执行 `npm run build`。

### 管理员端

`admin-frontend/.env.local`：

```dotenv
VITE_GATEWAY_URL=http://127.0.0.1:8080
VITE_ADMIN_GATEWAY_URL=http://127.0.0.1:8090
```

在该目录执行 `npm ci`、`npm run dev`；发布时执行 `npm run build`。默认入口 `http://127.0.0.1:5174/schedules`，“地点资料”路径为 `/navigation-places`。使用本机后端配置的排班管理员账号登录；账号由 `SCHEDULE_ADMIN_USERNAME`、`SCHEDULE_ADMIN_PASSWORD_HASH` 配置，没有统一的默认明文密码。

也可在正式前端仓库根目录运行 `bash scripts/dev-clinic.sh` 启动患者、医生、检验、药房、自助机五端；该脚本不包含管理员端，管理员端需另外启动。

## 四、升级完成后的检查

在后端仓库根目录的 PowerShell 7（pwsh）会话中，先构造参数，再查询：

```powershell
$composeArgs = @()
foreach ($envFile in @('deploy/.env.local', 'deploy/.env.local.triage', 'deploy/.env')) {
    if (Test-Path -LiteralPath $envFile) { $composeArgs += @('--env-file', $envFile) }
}
$composeArgs += @('-f', 'deploy/docker-compose.yml', '-f', 'deploy/docker-compose.exam.yml', '-f', 'deploy/docker-compose.navigation-voice.yml')
$mysqlContainer = docker compose @composeArgs ps -q mysql
docker compose @composeArgs ps
docker exec $mysqlContainer sh -ec 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --default-character-set=utf8mb4 -uroot hospital_triage -e "SELECT COUNT(*) AS locations FROM ai_triage_navigation_locations; SELECT COUNT(*) AS nodes FROM ai_triage_navigation_nodes; SELECT COUNT(*) AS edges FROM ai_triage_navigation_edges; SELECT calculation_version,COUNT(*) AS costs FROM ai_triage_navigation_costs GROUP BY calculation_version; SELECT COUNT(*) AS descriptions FROM ai_triage_navigation_places; SELECT COUNT(*) AS missing_descriptions FROM ai_triage_navigation_locations l LEFT JOIN ai_triage_navigation_places p ON p.place_id=l.location_id WHERE p.place_id IS NULL;"'
```

标准演示库预期：地点 122、节点 579、有向边 1932、成本仅一个版本 `west-riverside-demo-v5-hall-obstacles` 且 14884 条、介绍 375 条、缺少介绍的可导航地点 0 个。自建或保留额外介绍的数据库可能有更多介绍记录，不应为了凑数量删记录。

人工验收：

1. 患者打开普通院内导航，点击咨询服务台、轮椅借用处、便民服务点、饮水间、儿童营养门诊，卡片应有“设为目的地”；先预览，确认按钮后才更改终点。
2. 选择起点并规划，咨询服务台等服务点路线停在可达外侧参考点，普通房间按已有门洞路线到达。没有接通的地点仍只有“仅显示位置”。
3. 管理员打开“地点资料”，搜索咨询服务台，编辑类别为“导航目录”的记录（`demo-1-07`）。同名“地图标注”记录供尚未接入目录的模型预览使用，属于另一条资料。患者退出导航页再进入，应能看到新内容。开放时间仍以医院知识库中实际维护的信息为准。
4. 医生按真实门诊流程接诊并开检查，患者缴费后查看本次检查；首页本次就诊卡片不应混入其他预约/接诊的历史项目。无需重新导入旧演示检查或手工修改患者状态。

常见问题：

| 现象 | 检查项 |
| --- | --- |
| 地点介绍 404 或管理端无菜单 | 网关二进制、ai-triage 镜像、管理员前端是否都已更新 |
| 数据表不存在 | 确认连接的是同一个 `hospital_triage` 库，执行新 schema，而不是只导入 data |
| 咨询服务台仍仅显示位置 | 目录是否已是 122 个地点；网关是否连接 exam-scheduling；退出导航页重进 |
| 成本混合版本 / 路线提示版本变化 | 未完整导入快照或页面持有旧版本；先核对唯一版本，再重进页面。不要单独改几条成本 |
| 普通导航可选、检查导航不能改终点 | 检查内嵌导航终点由检查安排确定，属于既定行为 |
| 旧检查计划携带 v1、导航已是 v3，路径请求 409 | 数据已升级，旧计划仍保留原成本版本。更新前后端后，尚未报到的旧计划会提示重新规划；已报到者保留原候检位置，不再请求“当前检查室 → 同一检查室”的步行路线，无需清库或改写历史计划版本 |
| 管理员保存返回 409 | 资料已被其他窗口更新，重新加载后再保存，不要清空版本号 |
| 管理端 401 / 登录失败 | 核对本机排班管理员配置、登录态及网关端口，不要把内部令牌放入前端 |

若 SQL 执行失败，保留报错并停止后续步骤。导航快照导入本身有事务保护；介绍升级和种子可重复执行。需要回退数据库时，应停止相关应用写入，由维护者用升级前的完整备份恢复到匹配版本；不要通过删除患者病历或检查单来修复导航。

## 五、可重复的新库验证

```powershell
mvn -f service/ai-triage/pom.xml -DskipTests package
pwsh -NoProfile -File scripts/verify-fresh-navigation.ps1
```

验证脚本使用独立网络、临时 MySQL 容器和内存数据目录，不连接现有业务库；挂载刚编译的 JAR 到本机已有 ai-triage 运行镜像。验证空库自动建表及 demo seed、导航数量、介绍 API，以及重启后管理员介绍与版本保留。完成后移除本次创建的容器和网络。

本轮已在独立空白 MySQL 中执行通过：自动初始化得到 121 个地点、14641 条成本和 375 条介绍；介绍 API 成功，修改介绍及版本后重启仍保留。临时容器与网络已清理，现有业务库未参与测试。

此项验证覆盖导诊与导航数据库初始化，不等同于全量 `make up`、Go 服务、支付、Kafka、检查调度初始化容器和所有前端的整栈验收。首次运行需要本机已有 `mysql:8.4` 和 ai-triage 镜像，或者能从镜像仓库下载；镜像代理返回 403 属于镜像下载问题，与导航路径接口的版本冲突 409 不同。

## 附录：自动初始化失败时的人工排查

正常路径不执行手工 SQL。若关闭了 demo profile、使用外部数据库或启动配置特殊，先检查服务日志与数据库连接；需要维护者人工修复时，备份后依次执行第一节列出的五份 SQL。必须保持完整图和成本同一事务发布，不能只导入 locations 或部分成本。该流程只适用于本项目演示图。
