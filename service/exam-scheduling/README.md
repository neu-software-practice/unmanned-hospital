# 成员 A：患者智能检查调度服务（开发版）

本模块负责“全局检查顺序优化”，不负责 3D 场景寻路。它使用统一 `hospital_triage` MySQL 数据库，复用成员 B 的 `location_id` 和 `ai_triage_navigation_costs`，输出有序检查任务供成员 B 的 3D 导航执行。

> 这是可独立运行的 Spring Boot 开发模块，不会自动修改 GitHub 仓库。接入前必须先核对目标 `ai-triage` 分支的实际 `service/ai-triage` 目录和构建配置。当前公开 `main` README 描述 Go/CloudWeGo 架构；不要把本项目直接覆盖进 Go 服务。

## 功能范围

- 从 `ai_triage_exam_tasks` 读取患者 `PENDING` 检查任务。
- 根据 `ai_triage_exam_item_locations` 找到项目可用检查室。
- 仅选择 `ai_triage_exam_room_configs` 中 `OPEN` 且服务台数大于 0 的检查室。
- 读取 `ai_triage_navigation_costs` 的距离、通行时间和成本版本。
- 读取 `ai_triage_exam_queue_entries` 预测到达时的等待时间。
- 检查项目数不超过配置阈值时进行全排列/分支搜索；超出阈值或搜索状态上限时退化为贪心算法。
- 保存 `ai_triage_exam_plans` 与 `ai_triage_exam_plan_items`，同一患者只保留一份 `ACTIVE` 方案。
- 记录患者到达检查室的时间；不把“到达”误认为“检查完成”。
- 内部接口支持检查任务同步、队列快照更新和检查室状态更新。

## 环境要求

- JDK 21
- Maven 3.9+
- MySQL 8.0.19+
- 你们现有 `hospital_triage` 数据库及导航基础表、导航成本种子数据

## 数据库初始化

**不要新建第二个数据库。** 在已初始化的 `hospital_triage` 上执行一次：

```bash
mysql -h 127.0.0.1 -u triage -p hospital_triage < src/main/resources/db/migration/V1__exam_scheduling.sql
```

此 SQL 是交接包 `schema/exam-scheduling-schema.sql` 的原样拷贝，只新增六张检查调度表，不修改已有表。执行前确认 `ai_triage_navigation_locations` 已存在，因为新表有外键引用它。

还需要由你们组确认并录入：

1. 每个检查项目 `exam_item_id` 对应哪个 `location_id`；
2. 各检查室的 `estimated_service_s`；
3. 检查室当前是否开放及 `active_service_count`；
4. 上游检查业务如何提供任务状态和排队状态。

这些映射没有在交接包中被确认，因此本项目不会擅自插入 CT、B 超等正式项目映射。

## 本地运行

```bash
export TRIAGE_DB_URL='jdbc:mysql://127.0.0.1:3306/hospital_triage?useUnicode=true&characterEncoding=utf8&serverTimezone=Asia/Shanghai'
export TRIAGE_DB_USER='triage'
export TRIAGE_DB_PASSWORD='替换为本机数据库密码'
export TRIAGE_INTERNAL_TOKEN='替换为本机内部服务令牌'
mvn spring-boot:run
```

默认监听 `8891`。请只在本机或内部 Docker 网络开放此端口；不要将 `X-Internal-Token` 暴露给小程序或浏览器。

## 算法说明

目标函数：

`J = alpha * total_wait_s + beta * total_walk_s + gamma * total_exam_s`

默认 `alpha=1`、`beta=1`、`gamma=0`。若检查服务时长因房间不同而变化，可在请求中调整 `exam` 权重。当前硬约束接口支持 `hard_precedence`（任务先后关系），会先检测非法任务 ID 和循环依赖。空腹、设备禁忌等临床规则尚未接入，不能把本算法当作临床决策系统。

队列预测采用当前 WAITING / IN_SERVICE 快照、优先级、入队时间、检查服务秒数和房间并行服务台数估算未来等待。它是项目演示用的确定性预测，不是已验证的医院排队模型。检查完成、队列变化或检查室关闭时，由业务方触发重新调用 `/optimize`；目前未实现后台自动监听和重规划收益阈值。

## API

完整联调约定见 [`docs/exam-scheduling-api.md`](docs/exam-scheduling-api.md)。

## 当前明确不做的事情

- 不修改预约、患者主档、医生主档、问诊或检查报告原表。
- 不自行判断患者检查是否完成；检查完成状态由上游检查业务同步。
- 不在本服务内计算 A* / Dijkstra 3D 路径；路径由成员 B 的导航服务计算。
- 不直接改写仓库 `main` 分支、公共 Go 微服务、网关或 Thrift IDL。
- 不自动修改现有 `api/openapi.yaml`；先由三组确认 API 契约，再将本模块 API 增量合并进唯一 OpenAPI。

## 校验说明

交接包中的 `distance_matrix.json` 和 `time_matrix.json` 已核验为 121×121 矩阵，`locations.json` 有 121 个场所。服务运行时以数据库 `ai_triage_navigation_costs` 为准；资源目录内的 JSON 仅用于离线对照，不能在数据库快照缺失时静默替代线上成本。

历史方案表没有保存每段成本快照，因此查询历史方案时步行成本/目标值返回 `null`，生成方案当次响应会返回真实计算值。优化接口目前使用 `X-Request-ID` 做链路关联，但尚未实现请求幂等存储；重复提交可能创建新 revision。正式联调前需由三组确认是否增加幂等记录表。

## 同一应用内的业务包

服务名、端口、Docker 与网关配置保持原样。`src/main/java/com/neu/hospital/` 下：

- `scheduling/`：A 的调度与内部同步实现；保留原包路径和算法。新增 `catalog/` 提供按来源隔离的检查项目展示名称。
- `navigation/`：独立地点目录、路径规划及成本规则，不引用 journey。
- `journey/`：检查流程协调和页面视图，调用 scheduling 和 navigation。

应用启动类仍为 `com.neu.hospital.scheduling.ExamSchedulingApplication`，扫描根包 `com.neu.hospital`。通用响应封装继续复用原 ApiEnvelope，避免无意义迁移。导航与检查建表入口保持原包路径，部署无需调整。

名称配置见 `application.yml` 的 `exam-display.items`。这里只配置项目名称，不修改 A 的交接表和同步契约；同一个项目不会因更换检查室而改名。

成本回归测试 `com.neu.hospital.navigation.NavigationCostConsistencyTest` 对全部 14641 对交接 AUTO 时间与生产寻路结果进行核对，覆盖基础速度和电梯进入成本；无需引入额外版本服务。

本地两条流程验证：`python scripts/verify-navigation-flows.py`（从本目录执行）。需现有 Docker 栈及网关 localhost:8080；脚本注册独立临时患者，验证三种常规导航方式、过期版本拒绝、三项检查的安排/到达/队列/完成/重排/重新开始，最后清理其专属账号与任务，不重置现有患者进度。
