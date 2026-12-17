# 高并发压测与混沌演练验收规范（`test/load` & `test/chaos`）

> **归属角色**：架构组（队长在 M2 阶段主导执行并输出量化验收报告）
> **关联文档**：[全局架构总纲](../architecture.md) · [单体网关与流量治理](./gateway-and-resilience.md) · [药房 Redis 缓存一致性](./pharmacy-redis-cache.md)

---

## 1. 五大核心压测与混沌演练矩阵

| 编号 | 演练场景 | 流量与故障注入方式 | 硬性量化验收指标 |
|---|---|---|---|
| **C-01** | **高频查药纯缓存吞吐压测** | k6 持续高并发压测 `pharmacy.QueryDrugSpecs` 读链路 | 错误率 `0.00%`，P99 低延迟稳定，**MySQL `SELECT` QPS 严格等于 `0`** |
| **C-02** | **Redis 强杀熔断与零回源演练** | 压测途中执行 `docker stop redis`（或 `pkg/fault` 注入连接故障） | 5s 内熔断器切入 `OPEN`；**MySQL QPS 严格保持为 `0`**；网关微秒级返回 HTTP `503`（`code=50301`）；`consult` 立即返回 `data.fsm_state="S_BUSY"`，绝不让 LLM 编造药品，且不破坏原会话快照 |
| **C-03** | **Redis 空库重启冷启动自愈演练** | 清空并重启空 Redis 实例恢复网络连通 | `cache_ready` 哨兵拦截生效（期间返回 `50301`，**绝不误判为“全院无药”**）；全集群仅 1 个实例限流分页 Lua 预热；预热完毕自动置 `cache_ready=1` 无损恢复 `0.00%` 错误率 |
| **C-04** | **百人抢购防超卖与防乱序演练** | 100 并发同时调用 `PayOrder` 抢购最后 5 盒库存 + 后台并发调 `:8090` 补货 | MySQL 库存精确归 `0`（无负数、零超卖）；成功 5 单出取药码、其余 95 单准确返回 `40902` 并完成原路退款（`REFUNDED`）；停止流量 2s 内 Redis `stock` 与 `data_version` 100% 等于 MySQL 最新值 |
| **C-05** | **会话连点防重与慢 LLM 舱壁隔离** | 同 `session_id` 10 并发连点 `Chat` + 注入 LLM `10s` 慢响应打满 `consult` 信号量（或通过 `POST /admin/mockpay/mode` 注入慢支付） | 同会话并发 9 个准确返回 `40901`、仅 1 个推进；`consult` 慢池打满返 `42901` 期间，`GET /v1/billing/orders/:no` 与 `GET /v1/records/me` 快接口 P99 延迟无劣化 |

---

## 2. 观测与取证口径

1. **Prometheus / Metrics（`:6060 ~ :6064/metrics`）**：
   - 采集网关按路由维度的 QPS、HTTP 状态码分布、业务 `code` 分布、P50/P95/P99 延迟直方图；
   - 采集 `pkg/breaker` 状态切换计数（`closed -> open -> half_open`）与 `pharmacy` 后台预热耗时；
   - 采集 MySQL 连接池活跃连接数与 SQL 执行计数（直接证明 `C-01` / `C-02` 期间 `hospital_pharmacy` 读库 QPS 为 `0`）。
2. **Jaeger 分布式链路追踪**：
   - 验证从 `gateway` → `consult` → `record` / `pharmacy` / `billing` → `pharmacy` 全链路共享同一个 `trace_id`，直观展示慢 LLM 调用与快 RPC 调用耗时分布。
