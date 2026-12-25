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
数据中共有 77 个场所、354 个节点、710 条有向边和 5929 条成本记录（含对角线）。
楼层高度为 0、6、11 米。沿用此前 B → A 交付的门洞点或通行落点，将边上的落点拆为可路由节点，并复核两张矩阵。
data/navigation/ 保留原三份 JSON，用于现阶段离线联调。心电图室等仅地图标注的地点等待实际通路接入后再纳入成本。

边的基础时间按步行 1.2、楼梯 0.65、电梯 1.5 米/秒计算。时间路线每次进电梯加 25 秒，其中候梯 20 秒、进出 5 秒。
距离矩阵与时间矩阵分别求最小值。path 响应的距离和时间应反映实际返回的同一条路径。
路线时间用于演示，不计入检查、排队或实时拥堵。通道或估时规则变化后，应在同一事务内发布完整的新成本快照。
不可达先记录为成本表缺项，输出矩阵时用 null。快照种子可重复导入，覆盖同 ID 演示记录并启用演示边，请使用演示库。

## 接口

四个 `/v1/ai-triage/navigation/` 路径已接入 Java 服务和联合网关，并使用患者 JWT 与统一响应包体。路径请求支持 `TIME`、`DISTANCE` 两种目标。导航演示数据以幂等 SQL 种子写入 `hospital_triage`。

检查队列响应中的 `queue.location_id` 可直接作为导航终点。当前演示 CT 房间编号为 `ct`，门诊大厅编号为 `lobby`。导航坐标及路径属于虚构演示地图。
