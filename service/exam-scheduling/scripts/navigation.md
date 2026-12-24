# 导航接入

导航完全读取交接包约定的四张表：nodes 保存楼层与米制坐标，locations 通过 node_id 关联节点，edges 提供有向通路和基础时间，costs 提供当前完整快照版本。初始化请按 db/handoff 中原包 schema 和 seed 执行，不生成第二套导航表或成本数据。

GET /v1/ai-triage/navigation/path?from=clinic3&to=ct&navigation_cost_version=当前版本

from/to 为 location_id；可选版本参数与当前成本版本不同则拒绝过期导航。必须经网关提供可信 X-Patient-Id 和 X-Internal-Token。

实现使用边 base_time_s 求时间最短路，每次进入 ELEVATOR 加25秒，连续电梯边不重复加罚；停用边不参与。响应 distance_m 和 estimated_time_s 对应返回的同一路径，不能把独立的最短距离矩阵拼到时间最优路线。points/steps/walking 保持患者端三维渲染形状，点ID为节点ID，终点由场所的node_id决定。

四表在只读REPEATABLE_READ短事务中读取，路由计算在事务结束后进行。若成本为空或混合多个版本会明确报错。修改图与发布成本必须遵守交接约定在同一事务中完成。
