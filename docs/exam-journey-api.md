# 检查导航公共 API 契约

本文描述当前默认 Go 网关模式的实际接口，供前端独立开发使用。前端无需阅读 Java/Go 实现或数据库结构。部署、建表和种子准备另见 [接入说明](exam-journey-integration.md)，A 的原始调度及内部同步接口见 [A 调度 API](exam-scheduling-api.md)。

## 1. 边界与通用约定

客户端只访问统一网关，不直连检查微服务 8891。基础地址由部署配置提供，下面路径均相对于该地址。

- 时间为 Unix 毫秒；时长为秒；距离及地图坐标为米；楼层为整数。
- `patient_id`、`task_id`、`exam_item_id`、`room_id`、`plan_id` 都是不可拆解的标识字符串。`room_id` 是导航场所 ID。
- 前端页面路由由前端维护；后端返回业务状态、目标 ID 和路径，不返回 Vue 页面地址。
- 前端不得提交 `X-Patient-Id` 或内部令牌。患者身份由网关校验 Bearer token 后注入；客户端不能通过更改 patient_id 查询他人进度。
- 接口有业务错误时不应根据 `msg` 文本做状态判断；通过 code、HTTP 状态和 Journey.status 分支，msg 仅用于提示。

公共响应：

```json
{"code":0,"msg":"ok","request_id":"exam-123","data":{}}
```

业务成功 `code=0`。失败的 `data` 可以为 null。网关维护公共 request_id；仅跟踪问题，不表示服务已实现按请求编号持久化去重。

检查接口请求头：

```http
Authorization: Bearer <patient_token>
Content-Type: application/json
X-Request-ID: exam-123
```

所有写入请求均需 `X-Request-ID`；建议使用 1～64 位字母、数字、下划线或连字符。重试同一操作沿用原编号。完成操作还通过原方案、版本、任务归属与任务终态实现任务级幂等，不能把重试转换成下一项的完成请求。

正式门诊检查任务由缴费后的 outbox 同步进入检查调度，固定使用 `source_system=outpatient`、`task_id=exam_id=EXAM_...`，来源单号和报到编号分别为 `encounter_id`、`appointment_id`。`CBC`、`URINE`、`GLU`、`CRP`、`LIVER`、`RENAL` 的 `exam_item_id` 保持目录代码，`CT` 映射为 `ct`，`US` 映射为 `ultrasound`；队列地点对应 `ct`、`ultrasound`，其余检验任务进入 `blood`。患者可使用正式任务规划路线并登记到达；正式任务登记到达后等待检验科完成采样，再经内部同步结束导航任务和候检队列，报告状态独立维护。`source_system=demo` 的任务仍保留演示完成流程。

## 2. 小程序统一登录

原登录页 `/pages/auth/index` 登录一次，检查页面复用该患者身份，不另建检查登录页面。原页面模板和样式不改；`api/patient.ts` 在默认部署下调用 Go 网关适配器，原 auth store 继续保存共享 patient_token。

账号表单使用 username/password 调用下列 login 接口；微信 code 调用 wechat 接口。原页面读取患者资料时由协议边界适配 GET /v1/records/profile 与 GET /v1/ai-triage/profile，保留服务端 patient_id 原值，不能将 P10001 等标识转换成数字。保存昵称/头像通过 PUT /v1/ai-triage/profile；头像上传 POST /v1/media/images、鉴权下载 GET /v1/media/images/{media_id}。内部凭据不进入客户端。显式启用旧后端模式时才保留 /api/patient/*，两种令牌仍不可互换。

| 方法和路径 | 请求体 | 成功 data |
| --- | --- | --- |
| POST /v1/auth/patient/login | `{"username":"患者账号","password":"密码"}` | 至少包含 patient_token、patient_id |
| POST /v1/auth/patient/wechat | `{"code":"uni.login取得的一次性code"}` | 至少包含 patient_token、patient_id |

以上为已有网关认证接口。微信登录需要服务端配置微信凭证及患者关联；不能将本地演示账号或客户端传入的患者编号当作微信绑定。任务必须属于登录返回的 patient_id。更换患者后清空前一患者页面数据，重新读取 Journey。

## 3. 接口清单

下面检查业务接口均以 `/v1/ai-triage` 为前缀。

| 方法和路径 | 输入 | 成功 data |
| --- | --- | --- |
| GET /journey | 无 body | Journey |
| GET /journey/view | query `appointment_id`：当前预约 ID，检查页使用 | Journey + 后端展示字段与地点目录，见第9节 |
| GET /navigation/locations | 无 body | locations 与 navigation_cost_version |
| POST /journey/start | `{"current_location":"lobby"}` | Journey |
| POST /journey/arrivals | StepRequest | Journey |
| POST /journey/completions | StepRequest | Journey；仅演示任务允许患者确认完成；正式任务拒绝患者完成请求 |
| POST /journey/replan | 无业务 body | Journey |
| POST /journey/restart | 无业务 body；写请求头同上 | Journey；随后读取 /journey/view |
| GET /navigation/path | 查询参数 from、to，可选 navigation_cost_version、travel_mode（auto/elevator/stairs，默认 auto） | Route |
| GET /exam-rooms/{location_id}/queue | 场所 ID | Queue |

`start` 使用服务端已有待检查任务，包括已同步的正式门诊任务，不接受客户端任意指定检查单。重复进入页面先读取 Journey，不能每次进入都重新 start。患者登记真实到达后加入队列，检验科完成采样后退出队列并进入下一项导航；下一项到达报到后才入队。

`StepRequest`：

```json
{"plan_id":"PLAN_example","revision":2,"task_id":"EXAM_example"}
```

这些字段直接取自最新 Journey 的 plan 和 current_task。后端校验当前任务、方案版本及患者归属，不能通过改 task_id 跳项。

## 4. Journey：检查流程视图

```json
{
  "status":"ACTIVE",
  "current_location":"lobby",
  "plan":{
    "plan_id":"PLAN_example","revision":2,"patient_id":"P_example",
    "current_location":"lobby","navigation_cost_version":"nav-v1",
    "status":"ACTIVE","generated_at_ms":1790000000000,
    "total_wait_s":300,"total_walk_s":null,"total_exam_s":600,"objective_value":null,
  "exam_sequence":[{
      "order":1,"task_id":"EXAM_example","exam_item_id":"ct","room_id":"ct",
      "estimated_arrival_at_ms":1790000060000,"estimated_wait_s":300,
      "estimated_service_s":600,"distance_from_previous_m":null,
      "travel_time_from_previous_s":null,"arrived_at_ms":null
    }]
  },
  "current_task":{
    "order":1,"task_id":"EXAM_example","exam_item_id":"ct","room_id":"ct",
    "estimated_arrival_at_ms":1790000060000,"estimated_wait_s":300,
    "estimated_service_s":600,"distance_from_previous_m":null,
    "travel_time_from_previous_s":null,"arrived_at_ms":null
  },
  "tasks":[{"task_id":"EXAM_example","exam_item_id":"ct","status":"PENDING"}],
  "queue":null
}
```

示例 ID、时间和版本均为占位值，不是生产固定值；实际 ACTIVE 流程通常附带 Queue。

| 字段 | 类型、含义 |
| --- | --- |
| status | EMPTY / ACTIVE / REPLAN_REQUIRED / COMPLETED |
| current_location | string 或 null，最后确认的场所；EMPTY 时可以为空 |
| plan | Plan 或 null，方案与 revision；不把 Plan.status 当作 Journey.status |
| current_task | PlanItem 或 null，当前可操作任务 |
| tasks | Task[]，项目状态 PENDING / COMPLETED / CANCELLED |
| queue | Queue 或 null，当前目标检查室的队列快照 |

Plan.exam_sequence 按 order 排列，前端不得另用局部最短路算法重排检查顺序。PlanItem.arrived_at_ms 非 null 仅代表登记到达，不代表检查完成。

历史查询中 total_walk_s、objective_value、每段距离和通行时长可能为 null。显示“暂无估计”或隐藏该指标，不能把 null 显示为 0。预计等待是计划生成时的预测，不是实时叫号承诺。

### 各状态下的前端行为

| 状态 | 展示和允许操作 |
| --- | --- |
| EMPTY | 保留地图；tasks 无待检项目时显示暂无检查，有待检项目时允许选择真实起点并 start |
| ACTIVE，未到达 | 获取当前路段；路线演示可选；患者实际到达后手动提交 arrivals |
| ACTIVE，已到达 | 地图保留，展示本人候检位置；等待检验科完成采样，同步更新队列并导航至下一项 |
| REPLAN_REQUIRED | 完成状态已保存，保留地图与进度，允许 replan 重试；不能再次完成其他项 |
| COMPLETED | 保留地图，显示本次全部完成及返回首页入口 |

模拟播放结束只改变前端演示提示，**不得自动调用 arrivals 或 completions**。正式任务不显示患者手动完成按钮，不能把模拟播放当成检查完成。

## 5. 完成、重调度与恢复

### 重新开始入口

`GET /journey/view` 新增 `can_restart: boolean`。前端仅在该能力为 true 时于检查信息底部显示小号“重新开始”，点击后二次确认，不展示技术用途说明。此能力只在服务端 `app.demo-enabled=true` 且当前患者所有任务均为 `source_system=demo`、任务非空时开放；混入真实任务或关闭开关都会拒绝。前端不判断来源、患者ID，也不能绕过后端资格校验。

`POST /journey/restart` 仅在短事务中重置当前患者的预置任务为 PENDING、清空完成时间并移除本人的队列条目，将 ACTIVE/COMPLETED 旧计划标记 SUPERSEDED。保留旧计划及其到达历史，不删除其他患者和背景队列。返回 EMPTY 后由患者重新选择起点再 start，不自动推进检查、改变正式检查结果或调用上游业务。刷新依然只读取状态，不执行重置。

1. 登记到达：arrivals 只登记当前任务到达并更新检查室队列摘要，不代表完成检查。
2. 完成本项：正式任务由检验科 perform 完成采样后，事务内写入任务和队列完成 outbox，提交后同步到调度服务并重新规划剩余任务。患者 completions 不允许完成正式任务，演示任务仍保留原限制。
3. 有剩余任务时返回最新 Journey，客户端以返回的 plan/revision/current_task 替换当前操作上下文，再读取下一段 Route。
4. 无剩余任务时返回 COMPLETED，不再调用零任务优化。
5. 完成已提交而重调度无法生成时，可能成功返回 REPLAN_REQUIRED；这表示检查已完成、下一段尚未生成，不应恢复成未完成。
6. 网络超时后先 GET /journey 确认实际进度。重试完成时沿用原 StepRequest，不能拿已更新的 current_task 去重放前一个完成动作。

刷新、重进页面、从常规导航返回均通过 GET /journey 恢复；前端缓存不是完成状态的权威来源。

## 6. Route：当前分段路径

```http
GET /v1/ai-triage/navigation/path?from=lobby&to=ct&navigation_cost_version=nav-v1
```

from/to 为场所 ID，不是坐标或数据库节点 ID。检查导航传入 Plan.navigation_cost_version，常规导航传入地点目录版本；不匹配当前版本时后端拒绝过期导航。

可选 `travel_mode=auto|elevator|stairs`，默认 auto。elevator 保留步行与电梯、排除楼梯；stairs 保留步行与楼梯、排除电梯。方式限制后无路则返回冲突，不静默换成另一方式。该参数仅影响本次路径查询，不改写 A 的成本矩阵或检查顺序。

```json
{
  "points":[{"id":"NODE_A","floor":1,"x":2.5,"z":4.0},{"id":"NODE_B","floor":1,"x":8.5,"z":4.0}],
  "steps":[{"kind":"walk","from":1,"to":1,"name":"CT检查室","distance":6.0,"endIndex":1}],
  "walking":6.0,"distance_m":6.0,"estimated_time_s":6.0,"navigation_cost_version":"nav-v1"
}
```

- points：按行走方向排列；floor 为楼层，x/z 为地图平面坐标，id 为节点标识。三维渲染以楼层数据换算高度。
- steps：kind 为 walk / stairs / elevator；from、to 为楼层，name 为显示指引名称，distance 为段距离，endIndex 指向 points 的末端索引。
- walking：walk 段距离；distance_m：该路径总距离，包含跨层段；estimated_time_s：同一路径的预计总秒数。
- 只负责当前一段空间路线，不改变 A 给出的检查顺序。from=to 时允许零距离路径。

示例只用于字段说明，不表示 lobby 与 ct 的实际位置或真实耗时。

## 7. Queue：检查室候检摘要与演示入口

```json
{
  "location_id":"ct","waiting_count":30,"in_service_count":1,"my_position":12,
  "entries":[{"ticket":"Q001","status":"IN_SERVICE","is_me":false}],
  "updated_at_ms":1790000000000
}
```

- waiting_count：候检记录数，本人到达入队后计入。
- in_service_count：检查中的记录数。
- my_position：本人在 WAITING 中的排名，从 1 开始；未入队或不处于候检时为 null。前方候检人数为 my_position-1，不含正在检查的人。
- entries：兼容字段，当前后端仍返回全部有效记录，状态 WAITING / IN_SERVICE，**尚无分页**。ticket 是快照显示编号，不是稳定的医院叫号凭证。
- updated_at_ms：快照读取时刻。

当前患者界面只显示人数与本人位置，不渲染 entries 列表。不展示其他患者身份。大量记录时服务端分页或摘要接口仍是后续优化项，不把 UI 隐藏列表描述为后端已经分页。本接口属于检查行程的演示候检摘要；正式门诊叫号使用 `GET /v1/ai-triage/appointments/{id}/queue`，检验科叫号通过 Exam DTO 的 `called_at_ms` 展示，两者都不能由患者修改。

## 8. 错误与限制

| HTTP/code | 含义、客户端处理 |
| --- | --- |
| 400 / 40001 | 参数错误、缺少有效请求编号；纠正输入 |
| 401 / 40101（以网关为准） | 患者登录无效；清除当前患者页面上下文，回统一登录入口 |
| 409 / 40901 | 方案版本变化、未到达、当前任务变化或路径不可行；先刷新 Journey |
| 404 / 40401 | 资源不存在；显示提示并重新读取 |
| 500 / 50001 | 服务内部错误；显示提示，重新读取进度确认操作是否已提交 |
| 503、504（以网关错误码为准） | 上游不可用、超时；不要擅自推进检查状态 |

演示写入关闭时微服务返回 HTTP 403，当前异常处理器的业务 code 是 40001；不要误写成已实现专用 403xx 码。当前编排仅承诺单实例演示，不承诺多副本调度发布。

正式检查任务不依赖 `app.demo-enabled` 或演示种子。旧 `GET /exam-queue`、`POST /exam-queue/{task_id}/join` 以及演示地图队列只用于虚构任务；它们不能替代缴费后的正式任务同步、检验科 `perform` 或正式 Journey。诊室导航目标由叫号队列返回，存在映射时使用 `target=<location_id>` 进入 `/pages/exam-journey/index?mode=normal&target=...`，无匹配时后端返回 `null`。

## 9. 当前解耦程度及契约缺口

### 当前展示元数据接口

新增 `GET /v1/ai-triage/journey/view` 作为检查页面的读取入口。它保留 Journey 原字段，另提供以下数据；所有名称、楼层、坐标均从后端导航及项目关联数据读取，前端不能再维护 ID 对照表。

检查页必须传入当前业务上下文的 `appointment_id`，后端以登录患者 ID 与 `source_registration_id` 精确匹配，仅返回 `PENDING`、`COMPLETED` 有效任务，排除已取消/作废项。行程方案和当前任务也限制在该预约范围；缺少预约 ID 或该预约无有效任务时返回 `EMPTY`、空任务列表及空方案、空当前任务，不根据最新检查记录或日期回退到其他预约。历史检查通过检查单/报告入口查阅。

| 位置 | 新增字段 |
| --- | --- |
| 顶层 | `locations: [{id,name,floor,x,z}]`、`current_location_name: string|null`、`navigation_cost_version: string|null` |
| tasks 每项 | `exam_name: string` |
| current_task 非空时 | `exam_name: string`、`room_name: string`、`floor: number|null` |
| queue 非空时 | `location_name: string` |

`GET /v1/ai-triage/navigation/locations` 单独返回 `{locations:[{id,name,floor,x,z}],navigation_cost_version}`，可用于场所选择。id 是 location_id，x/z 与后端路径坐标同为米制。目录本身不决定患者当前位置，选择起点仍需患者确认。当前导航成本为空时目录版本为 null；混合多个成本版本时拒绝响应并要求后台发布完整快照。

地点记录增量提供 `aliases: string[]`，供导航语音目的地匹配使用，无配置时为空数组；旧客户端可以忽略，前端兼容旧响应缺少该字段。别名来自导航模块 `navigation-voice.aliases.<location_id>` 配置，只附加到数据库实际返回的地点，不创建地点或改变路线。多个地点可以共享别名，例如“厕所”，客户端必须展示候选供确认，不按默认楼层或模拟位置猜测。

地点记录还可提供 `corrections: string[]`，列出人工确认的语音转写错词，缺省为空数组。该字段与正常别名分开维护，客户端只能据此显示待确认候选，不自动设置目的地。配置为 `navigation-voice.corrections.<location_id>`，不会创建新地点，不存储患者录音或自动收集转写历史。

原 start、arrivals、completions、replan 写入响应保持兼容 Journey；正式任务支持 start、arrivals 和重新规划；completions 仅保留演示用途。操作后读取 `/journey/view` 获取展示元数据，不从旧响应或本地字典猜测名称。原 `GET /journey` 保留给已有客户端。

现有数据库没有独立的检查项目显示名称字段。后端按 `source_system + exam_item_id` 从 `exam-display.items` 配置取得 `exam_name`；`room_name` 单独读取所选地点名称。未配置项目名称时返回“未配置检查项目”，不再采用地点名称回退。正式来源须配置自身项目名称；内置 demo 配置不适用于其他来源。

元数据接口沿用患者网关身份与服务端内部令牌校验；不新增数据库表或修改 A 的 DTO/调度算法。原地图模型与静态建筑几何仍由前端渲染，不属于业务名称映射。

可导航地点标签和可选地点直接来自目录的 `id/name/floor/x/z`，不要求地点ID与前端模型中的房间ID一致，不把业务名称写回共享静态模型。坐标使用该建筑模型的X/Z平面、单位为米，`floor`对应模型楼层；目录和路径须使用同一坐标系。房间轮廓只作为显示和点击区域，区域内有多个目录地点时不猜测业务ID，须点击地点标签或从列表选择。前端模型已有但目录未收录的房间名称可作为仅供显示的地图注记，不进入起终点列表、不创建路径，不得用房间中心替换门口导航坐标。更换建筑仍需提供匹配的几何资源与坐标；当前接口不提供建筑模型下载或模型版本协商。

导航转写接口只返回 `{text}`。名称、别名、错词和拼音候选匹配暂由客户端负责，候选规则详见[导航模块说明](modules/navigation.md)；后端始终校验实际路线请求的地点ID。它不依赖客户端的组件名、页面模式或选点草稿。

检查页面运行时通过以上 API 获取业务状态、检查顺序、队列、路径；不导入后端代码、不查数据库、不持有内部令牌。地图模型、渲染、交互和普通导航可保留前端实现。

旧版本的检查页面存在本地场所字典及演示项目名称映射；本轮已提供上述真实的目录和展示视图接口，用于替换这些业务映射。建筑模型与地图静态几何仍属于前端资源，不能把业务元数据解耦描述为连模型也全部来自 API。

## 10. 可选旧系统适配

仅 VITE_LEGACY_BACKEND_ENABLED=true 时使用 /api/exam-journey 前缀与旧 Java 网关，响应成功码为 200，复用旧小程序 patient_token。默认 Go 模式成功码为 0，二者不能混用。

旧模式通过服务器验证旧患者后构造 YN_<原ID> 规范身份，任务同步必须使用相同 ID；不按姓名或手机号自动合并两系统患者。前端使用独立 API adapter 隔离此差异，业务页面不应依赖 Java 实现。

## 业务边界与成本版本传递

部署仍为同一个 Spring Boot 应用，通过原 Go 网关暴露接口，无新增微服务、端口或数据库表。

- `com.neu.hospital.navigation`：地点目录 `/navigation/locations`、路网与 `/navigation/path`，不依赖检查流程。
- `com.neu.hospital.scheduling`：A 的调度、任务同步及原契约；算法和既定六表不改。`catalog.ExamItemCatalog` 仅补充展示名称。
- `com.neu.hospital.journey`：协调调度与检查状态，组合供页面使用的视图；通过 NavigationDirectory 获取导航地点。

`exam_name` 是检查项目名称，`room_name` 是地点名称，两者不得互相替代。由于交接表没有检查项目名称字段，本阶段使用后端 `application.yml` 的 `exam-display.items` 配置，以 `source-system + exam-item-id` 识别项目。内置条目仅属于 demo 来源；正式来源需配置自身名称。未配置返回“未配置检查项目”，不会猜测或用房间名称代替；不修改 A 的任务同步请求契约。

检查路线调用 `/navigation/path` 时，`navigation_cost_version` 优先取 `journey.plan.navigation_cost_version`，无方案版本时才取视图目录版本。常规导航使用 `/navigation/locations` 返回的版本。版本不一致按现有 HTTP 409 拒绝，客户端提示刷新，不悄悄改用最新路线或本地 Mock。

A 从 `ai_triage_navigation_costs` 读取 AUTO 模式预计算时间；B 从同一交接数据的 enabled 边，以 `base_time_s` 求最短时间路线，每次进入电梯加 25 秒，连续电梯边不重复计费。基础速度为步行 1.2、楼梯 0.65、电梯 1.5 米/秒。交接成本保留两位小数，与路线浮点时间允许 0.006 秒误差。成本表距离为独立最短距离，路径接口距离为实际时间最优路径长度，二者不能强行等同。

前端正式请求统一由 `features/indoor-navigation/api.ts` 发起，契约类型在 `types.ts`；旧寻路在 `mock/routing.ts`，仅旧测试使用。静态模型标注/轮廓在 `mock/`，用于几何呈现，不作为正式可选地点和业务名称字典，不作为接口失败兜底。模型布局变更仍需更新渲染资源。
