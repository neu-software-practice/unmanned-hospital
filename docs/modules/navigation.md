# 院内导航数据与联调约定

在现有 MySQL hospital_triage 库追加导航表。现有导诊、预约、排班与报告表和接口保持原契约。
对已初始化的本地开发库，先执行 schema/navigation-schema.sql，需要演示数据时再执行 data/navigation-demo-data.sql。
初始化脚本沿用原包。MySQL 要求 8.0.19 及以上以执行约束。

| 表 | 作用 |
| --- | --- |
| ai_triage_navigation_nodes | 真实项目导航图的楼层和 X/Y/Z 坐标，统一以米为单位 |
| ai_triage_navigation_locations | 场所 ID 关联节点。查询场所坐标时按 node_id 连接节点表 |
| ai_triage_navigation_edges | 有向通道。同一通道的反向连接单独入库 |
| ai_triage_navigation_costs | AUTO 模式的成对预计算数据，含版本和毫秒更新时间 |

department 与排班字段同为 VARCHAR(100)，演示数据保留 NULL，等双方统一科室字典后填充。
zone_code 对应场景分区，location_id 保留当前前端 ID，例如 ct、ultrasound、blood 和 demo-1-05。
数据中共有 122 个场所、579 个节点、1932 条有向边和 14884 条成本记录（含对角线）。同楼层同坐标的入口路由点双向连通，1F 门诊大厅横向通行纳入图中，经过大厅的路线按实际边长度计算。
楼层高度为 0、6、11 米。沿用此前 B → A 交付的门洞点或通行落点，将边上的落点拆为可路由节点，并复核两张矩阵。
导航资源目录保留场所、距离矩阵和时间矩阵 JSON，用于离线联调。v2 补接 41 个模型门洞入口，包括饮水间、儿童营养门诊和心电图室；v3 再补接咨询服务台、轮椅借用处、便民服务点的外侧通路；其余未接通地点继续仅显示位置。新增路径保存在 `navigation/model-connections.json`，普通房间终点为门洞，公共服务台可采用可达的外侧参考点，不直接穿墙连到房间中心。

边的基础时间按步行 1.2、楼梯 0.65、电梯 1.5 米/秒计算。时间路线每次进电梯加 25 秒，其中候梯 20 秒、进出 5 秒。
距离矩阵与时间矩阵分别求最小值。path 响应的距离和时间应反映实际返回的同一条路径。
路线时间用于演示，不计入检查、排队或实时拥堵。通道或估时规则变化后，应在同一事务内发布完整的新成本快照。
不可达先记录为成本表缺项，输出矩阵时用 null。快照种子可重复导入，覆盖同 ID 演示记录并启用演示边，请使用演示库。

补接模型地点的离线工具位于 `scripts/`，需要 Python 的 numpy、scipy、shapely。生成器保留既有连接，新连接按 0.18 米网格搜索，并检查墙体、窗、柱和模型空间范围；门前路径至少保留 0.06 米几何间隙。该间隙仅用于模型碰撞检查，不是无障碍通行宽度标准。示例：

```powershell
python scripts/generate-navigation-connections.py --frontend-root ../yunnao-medical-v2/patient-frontend --output connections.json
python scripts/publish-navigation-connections.py --frontend-root ../yunnao-medical-v2/patient-frontend --connections connections.json
python scripts/generate-navigation-places.py --frontend-root ../yunnao-medical-v2/patient-frontend
python scripts/verify-navigation-connections.py --frontend-root ../yunnao-medical-v2/patient-frontend
```

上述工具只生成或核验文件，不直接写入数据库。导入演示 SQL 时整批提交图与 v3 成本快照。已运行的库不会因替换资源文件自动覆盖导航数据，需要显式执行新种子；新地点的介绍可优先通过 `navigation-place-upgrade.sql` 从同名 `model:地点ID` 记录复制，保留管理员编辑内容。

## 接口

四个 `/v1/ai-triage/navigation/` 路径已接入 Java 服务和联合网关，并使用患者 JWT 与统一响应包体。路径请求支持 `TIME`、`DISTANCE` 两种目标。导航演示数据以幂等 SQL 种子写入 `hospital_triage`。

检查队列响应中的 `queue.location_id` 可直接作为导航终点。当前演示 CT 房间编号为 `ct`，门诊大厅编号为 `lobby`。导航坐标及路径属于虚构演示地图。

## 语音确认起点和目的地

### 地图地点介绍

地点用途存储在独立表 `ai_triage_navigation_places` 的 `description VARCHAR(1000)` 中，包含地点编号、名称、楼层和编辑版本，不增加导航节点、边或检查室映射。由 ai-triage 提供 `GET /v1/ai-triage/navigation/place-descriptions`（患者）及 `GET /v1/admin/navigation-places`、`PUT /v1/admin/navigation-places`（排班管理员）。写入正文为 `{id, description, version}`；旧版本返回409，未知地点404，介绍最长1000字。管理员保存后患者重新进入导航页可读取。

编号兼容导航目录原ID、`model:原模型房间ID` 和 `area:楼层:功能区ID`。这些预览编号仅用于显示内容，不作为路线终点。开放时间继续来自关联相同编号的已发布医院知识库条目。

`navigation-place-schema.sql` 为可重复执行的新增表脚本；演示配置加载 `navigation-place-demo-data.sql`，共331条基于演示地图房间名称编写的通用用途说明，不承诺实际医院服务或开放时间。初始化使用不覆盖更新的插入，保留管理员修改。生成器为 `scripts/generate-navigation-places.py --frontend-root ../yunnao-medical-v2/patient-frontend`。

现有本机数据库可依次执行上述建表、演示数据SQL（选择 `hospital_triage`），再部署更新后的 ai-triage 和网关；无需 ALTER 原导航地点表或重新生成路径成本。新增功能不修改冻结Thrift接口。

### 语音说明

当前检查行程导航目录由 `service/exam-scheduling` 的导航模块提供，完整契约见 [检查导航公共 API 契约](../exam-journey-api.md)。目录地点可附带 `aliases: string[]`，由该服务 `application.yml` 的 `navigation-voice.aliases` 配置维护。更换演示地图时，应同步调整地点 ID 对应的别名；未出现在实时目录的 ID 不会作为候选返回。

患者微信小程序调用导航专用 `POST /v1/ai-triage/navigation/transcriptions`，松手后将转写文字与实时地点目录匹配。唯一明确名称或别名可自动填入地点；同名、部分名称和近音表达需确认，否定及多个目的地表达要求重说。常规导航支持一次说出起终点或分次补充，核对后点击“确认并规划路线”才请求路径，不推断症状应就诊的科室，不改变检查任务和到达状态。

检查导航默认只确认当前位置：未安排路线时填入现有起点选择，由患者点击“安排检查路线”；已有未到达任务时，只查询从确认位置到既定检查目的地的步行路线，不改检查顺序或任务。明确说出要去的地点时使用常规导航；明确说出起终点时，确认后切换常规导航并规划。成功规划后页面滚动到地图，请求失败时保留错误反馈。

导航识别代码位于 `com.neu.hospital.navigation`，独立于 `service/ai-triage` 的原转写接口。识别调用不使用数据库事务；不改变检查顺序、任务、队列或到达状态。录音和文字不新增日志或持久化。微信真机需配置录音隐私声明及 HTTPS request/uploadFile 合法域名。路线播报、语义模型和多轮交互不属于本期。

### 导航语音部署

导航服务读取 `NAVIGATION_STT_URL`、`NAVIGATION_STT_API_KEY`、`NAVIGATION_STT_MODEL`。可选 `deploy/docker-compose.navigation-voice.yml` 仅给 `exam-scheduling` 注入这些变量，兼容从本机已填写的 `TRIAGE_STT_*` 值读取；不更新或重建 AI 导诊服务。默认部署不启用识别时，地点和路径功能仍可独立使用。

支持OpenAI兼容multipart、Cloudflare旧版Whisper二进制与Whisper Large V3 Turbo JSON三种请求格式。旧模型 `@cf/openai/whisper` 保持原行为；`@cf/openai/whisper-large-v3-turbo` 发送Base64音频、`language=zh`、`task=transcribe`、`condition_on_previous_text=false`及 `initial_prompt`，读取 `success/result.text`。不得把聊天模型地址当作转写地址，密钥只保存在服务器。

Cloudflare 配置示例（真实值保存在不提交的 `deploy/.env`）：

```dotenv
NAVIGATION_STT_URL=https://api.cloudflare.com/client/v4/accounts/你的AccountID/ai/run/@cf/openai/whisper-large-v3-turbo
NAVIGATION_STT_API_KEY=你的WorkersAI密钥
NAVIGATION_STT_MODEL=@cf/openai/whisper-large-v3-turbo
```

在已初始化的本机环境，打包导航服务并构建其镜像后，仅更新导航所在容器：

```powershell
docker compose --env-file deploy/.env -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml -f deploy/docker-compose.navigation-voice.yml up -d --no-deps --no-build exam-scheduling
```

若原部署使用 `.env.local` 等文件，请沿用原有环境文件及顺序。初次接入还需部署包含导航上传路由的网关程序，`bin/gateway` 更新后重启网关。不运行初始化容器、不删除卷、不重新创建其他业务服务。导航上传路由单独保留 multipart boundary，原有行程 JSON 和 AI 导诊上传转发保持不变。

### 验证与鉴权排查

前端显示404说明导航路由或导航服务未更新；503说明配置、上游权限或连接不可用。Cloudflare 密钥验证为 active 不等于可以调用模型：授权账户必须与 URL 中的 Account ID 一致，令牌应具备 Workers AI Read、Edit 权限，可从 Workers AI → Use REST API 模板创建。参考 [Cloudflare 官方接入说明](https://developers.cloudflare.com/workers-ai/get-started/rest-api/)。

开发者工具与微信真机均可录音识别。部分开发者工具将WebM内容写入.mp3文件；导航按音频内容识别MP3或WebM，不按扩展名拒绝，兼容接口上传时同步使用正确MIME与文件名。两者均限制2 MiB，不接受任意文件。电脑可先验收转写文字、地点匹配和常规导航切换，正式移动端体验仍需真机验证；单元测试或空参数权限探测不代表完整语音验收。

### 错词与拼音候选

目录的 `aliases` 是正常口语别名；`corrections` 是人工确认的识别错词，两者分开。现有配置 `navigation-voice.corrections.blood: [裁许处]` 来自已观察到的误识别。新增错词时只补充该地点的列表，重建导航镜像并更新导航容器即可，不新增管理页面或数据表，不自动采集患者输入。

前端先匹配正常名称和别名，未命中后才检查错词与拼音。错词或近音结果始终要求点击候选确认，原转写文字不覆盖。拼音不计声调，两字词要求读音相同，三字及以上仅允许总计一个拼音字母差异，限定相同字数；最多展示三个候选。明确楼层继续过滤，CT/MRI、数字房间号不做拼音模糊匹配，否定或复合表达不进入近音兜底。候选只来自后端实时地点目录，无法明确召回时继续提示重说或手动选择。

### Turbo识别场景提示

新模型只改名称不够，URL末尾也必须是 `@cf/openai/whisper-large-v3-turbo`，并更新导航镜像与容器。每次识别前读取当前导航目录，把真实地点名和正常别名去重后组成不超过360字符的简短上下文，优先列出有口语别名的常用地点，附普通话、简体中文场景说明；已确认错词不加入识别提示，以免反向强化错误。目录读取在识别网络请求之前结束，不在数据库事务中访问外部服务。

`initial_prompt` 是识别上下文，并非强制热词词典或准确率保证。仍需用不同患者、噪声和口音录音检验；不自动用词表替换整句文字、不更改模糊匹配确认规则、不把提示词当成真实识别结果。正式地点发生变更后，下一次识别自动读取新的目录，无需维护另一份识别词表。
