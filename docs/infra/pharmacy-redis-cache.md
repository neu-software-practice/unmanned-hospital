# 药房 Redis 缓存与高并发一致性堡垒设计（`service/pharmacy/cache`）

> **归属角色**：架构组（队长全权实现读链路、Lua 同步、Outbox 后台补偿与冷启动预热；业务包 2 仅在写库时调用注入的 `DrugCacheSyncer`）
> **关联文档**：[全局架构总纲](../architecture.md) · [跨服务接口契约（SSOT）](../cross-service-interface-spec.md) · [业务包 2：药房写侧手册](../modules/pharmacy.md)

---

## 1. 架构选型：为什么不用 `Cache-Aside`（写后删缓存）？

常规 `先写 DB、再 DEL 缓存、读未命中回源 DB` 在本项目存在两大死穴：
1. **违背“绝不回源 DB（MySQL 读 QPS = 0）”红线**：热门药每次售出都被 `DEL`，并发 AI 查药立刻穿透回 MySQL，Redis 故障或重启瞬间洪峰直接打死数据库。
2. **增量扣缓存（`HINCRBY`）怕超时重试双扣**：一旦网络抖动重放一次扣减，Redis 库存就会与 MySQL 永久漂移。

**本方案核心范式**：
> **MySQL 唯一写权威 + 单调递增版本号（`data_version`）+ 全量无 TTL 驻留镜像 + Lua 版本号 CAS 原子覆盖 + 同库本地事务 Outbox 兜底**。

---

## 2. Redis Key 结构与防误淘汰铁律

### 2.1 部署级硬约束（防静默驱逐）
1. **`maxmemory-policy volatile-lru`**：由于 `pharmacy` 药品缓存（**永不过期**）与 `consult` 会话快照（**`30m` TTL**）共用同一 Redis 实例，**严禁配置 `allkeys-lru`**。`volatile-lru` 确保内存紧张时**仅淘汰带 TTL 的会话 Key**，物理禁止淘汰无 TTL 的药品数据与 `cache_ready` 哨兵（否则部分药品被驱逐而 `cache_ready` 仍为 `1`，会误判为“院内无此药”）。
2. **药名不可变约束**：`drugs.name`（标准通用名）入库后不可改名，药品停用统一通过 `UpdateDrugStock` 置 `status = 0`，避免 `hospital:drug:name_idx` 残留旧名脏索引。

### 2.2 Key 字典

| Key 命名 | 类型 | 存储字段与值 | TTL | 设计意图 |
|---|---|---|---|---|
| `hospital:pharmacy:cache_ready` | `String` | `"1"` | 无 TTL | **冷启动哨兵**，区分“真无此药”与“Redis 刚重启空库” |
| `hospital:drug:name_idx` | `Hash` | `field = 标准通用名`, `value = drug_id` | 无 TTL | AI 按标准通用名批量查药时 O(1) 映射至 `drug_id` |
| `hospital:drug:name_revision` | `String` | 药名目录版本 | 无 TTL | 新增、改名与预热完成后更新，库存或价格变化不触发拼音重建 |
| `hospital:drug:{drug_id}` | `Hash` | `drug_id`, `name`, `spec`, `unit_price_cents`, `stock`, `status`, `data_version` | 无 TTL | 单药品完整 7 字段实时快照 |
| `lock:pharmacy:warmup` | `String` | `<instance_id>` | `EX 60` | 保证全集群同一时刻仅 1 个实例执行后台限流预热 |

---

## 3. 写路径一致性闭环（同事务 Outbox + 快慢双通道 Lua）

所有药品变更（付款扣库存 `DispenseDrugs`、管理端补货/上下架 `UpdateDrugStock`）均通过 `DrugCacheSyncer` 闭环：

```mermaid
sequenceDiagram
    participant Caller as billing(结算成功) / 管理端(:8090)
    participant Writer as pharmacy DrugWriter (包2)
    participant DB as MySQL (hospital_pharmacy)
    participant Syncer as DrugCacheSyncer (架构组)
    participant Redis as Redis 8

    Caller->>Writer: DispenseDrugs 或 UpdateDrugStock
    Writer->>DB: 开启事务: (Dispense先INSERT dispense_orders抢唯一键锁)
    Writer->>DB: UPDATE drugs SET stock=..., data_version=data_version+1
    Writer->>DB: SELECT 查回变更药品最新完整 7 字段构造 DrugSnapshot
    Writer->>Syncer: RecordOutboxInTx(ctx, tx, snap)
    Syncer->>DB: 同事务 INSERT outbox_events (biz_key="drug_id:new_version", status='PENDING')
    DB-->>Writer: tx.Commit() 提交成功
    Writer->>Syncer: SyncAfterCommit(ctx, snap) [快通道 50ms 超时]
    Syncer->>Redis: 执行版本号 CAS Lua 脚本 (new_version > cur_version 才覆盖)
    alt 快通道直推成功 (99.99% 场景，<1ms)
        Syncer->>DB: 标记对应 outbox_events 为 SENT
    else 快通道超时或进程崩溃 (慢通道兜底)
        Syncer->>Redis: 进程内 Outbox 轮询协程 (每 1s) 重放同一 Lua 脚本直至成功并标 SENT
    end
```

### 版本号 CAS Lua 脚本（防高并发乱序覆盖 & 天然幂等）
```lua
-- KEYS[1]: hospital:drug:{drug_id}
-- KEYS[2]: hospital:drug:name_idx
-- ARGV[1]: new_version, ARGV[2]: drug_id, ARGV[3]: name, ARGV[4]: spec,
-- ARGV[5]: unit_price_cents, ARGV[6]: stock, ARGV[7]: status
local cur_ver = tonumber(redis.call('HGET', KEYS[1], 'data_version') or '-1')
local new_ver = tonumber(ARGV[1])
if cur_ver >= new_ver then
    return 0 -- 原子丢弃并发乱序到达的旧版本事件，或幂等跳过重复重放
end
redis.call('HSET', KEYS[1],
    'drug_id', ARGV[2], 'name', ARGV[3], 'spec', ARGV[4],
    'unit_price_cents', ARGV[5], 'stock', ARGV[6], 'status', ARGV[7],
    'data_version', ARGV[1])
redis.call('HSET', KEYS[2], ARGV[3], ARGV[2])
return 1
```

> **无需额外 Kafka Topic**：`outbox_events` 与 `drugs` 同处 `hospital_pharmacy` 库，`pharmacy` 进程内直接起轻量轮询协程（每 `1s` 扫一次未完成记录重放上述 Lua）即可完成最终一致闭环，比绕行 Kafka 少一层外部故障依赖。

---

## 4. 读路径 4 层 Fail-Fast 防击穿闭环与冷启动自愈

> [!CAUTION]
医生选药显式启用模糊匹配时，药房进程按 `name_revision` 复用药名与拼音索引。冷启动或版本变化时读取 `HKEYS hospital:drug:name_idx` 重建。旧缓存缺少版本时每次重新读取，部署后可执行 `make warmup` 发布版本。按匹配度选出的最多 20 个通用名仍走下述 Redis 读路径，库存和价格不进入本地索引。默认精确匹配无需读取目录版本。

> **系统铁律**：`QueryDrugSpecs` 任何情况下严禁查询 MySQL。遇 Redis 宕机、超时、熔断打开或未预热完成，一律微秒/毫秒级快速失败返回 `50301 (ErrCacheUnavailable)`。

```mermaid
flowchart TD
    Req["RPC: QueryDrugSpecs(drug_names)"] --> CB{"L3: 进程内熔断器检查"}
    CB -->|"OPEN (熔断中)"| FailFast["本地内存直接拒绝 50301"]
    CB -->|"CLOSED / HALF-OPEN"| Pipe1["L2: Pipeline 1 (50ms, 0重试): GET cache_ready + HMGET name_idx"]
    Pipe1 -->|"IO 超时 / 连接拒绝"| RecordErr["上报熔断器失败计数"] --> FailFast
    Pipe1 -->|"正常返回"| CheckReady{"L4: cache_ready == '1' ?"}
    CheckReady -->|"否 (Redis刚重启空库)"| TriggerWarmup["非阻塞发信号触发后台限流预热"] --> FailFast
    CheckReady -->|"是"| Pipe2["Pipeline 2: 对命中 drug_id 批量 HGETALL"] --> Success["返回真实规格/单价/库存 (含 stock=0 或 status=0 项)"]
```

1. **L1 编译期物理隔离**：`service/pharmacy/biz/reader.go` 的 `DrugReader` **仅注入 `cache.DrugCache`，不持有 `*sqlx.DB` 字段**，从编译期根绝回源。
2. **L2 极短超时零重试客户端**：读专用 `go-redis` 实例设置 `DialTimeout=100ms, ReadTimeout=50ms, WriteTimeout=50ms, PoolTimeout=50ms, MaxRetries=0`。
3. **L3 进程内三态熔断器（`pkg/breaker`）**：
   - `CLOSED -> OPEN`：5s 窗口内请求 ≥ 20 且失败率 ≥ 30%（或连续 10 次 Redis IO 错误）；
   - `OPEN` 持续 `10s`：零网络 IO 直接返 `50301`；
   - `HALF-OPEN`：放行 3 个探针请求，全成功回 `CLOSED`，任一失败立即退回 `OPEN`。
4. **L4 冷启动无损限流预热**：
   - 发现 `cache_ready != "1"` 时立即返 `50301` 并唤醒后台预热协程；
   - 预热协程抢 `SET lock:pharmacy:warmup <id> NX EX 60`，按 `WHERE drug_id > ? ORDER BY drug_id ASC LIMIT 200` 游标分页读库（每批间隔 `50ms`，对 DB 峰值仅 ~40 QPS）；
   - **每条记录同样通过 §3 的版本号 Lua 脚本刷入 Redis**（防止预热期间并发发生的新补货/扣减版本被预热旧快照倒退覆盖）；
   - 全部批次 100% 无错刷完后，最后一步执行 `SET hospital:pharmacy:cache_ready "1"` 自动恢复对外读服务。

---

## 5. 极端并发与故障一致性核验矩阵

| 场景 | 一致性保障机制与结果 |
|---|---|
| **并发写乱序到达 Redis**（`ver=102` 先到，`ver=101` 后到） | Lua 校验 `cur_ver(102) >= new_ver(101)` 直接丢弃旧事件，Redis 恒保最新态 |
| **单药多字段并发读写撕裂** | 单药 7 字段在单次 Lua 中原子 `HSET`，读侧单次 `HGETALL` 绝不会读到“新价格+旧库存”撕裂行 |
| **MySQL `Commit` 后进程瞬间 `kill -9`** | 同事务 `outbox_events` 已持久化，重启后后台 `1s` 轮询重放 Lua 自动补齐，零永久脏缓存 |
| **Redis 空库重启期间并发发生扣库存/补货** | 未完成预热前读请求全返 `50301`；写路径与预热路径均走版本号 Lua 写入，高版本恒胜出，全部就绪后才置 `cache_ready="1"` |
| **100 人同时读到 Redis 剩最后 1 盒药并开方付款** | Redis 仅承担高频读挡板与 AI 开方参考；最终扣库由 MySQL `WHERE stock >= boxes` 行锁裁决，仅第 1 人拿取药码（并立刻将 Redis 刷为 `0`），其余 99 人返 `40902` 触发 `billing` 自动原路退款，**绝对零超卖** |
