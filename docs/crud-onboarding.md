# 组员上手指南：业务 CRUD 与 AI 看病调用（Go 后端）

本指南面向负责**剩余业务 CRUD** 与 **AI 看病调用（`consult`）** 的小组成员。高并发底层底座（连接池、短事务重试、脱敏 JSON 日志、OTel 追踪、Prometheus 指标、网关鉴权/限流、药房 Redis 镜像、Kafka DLQ 与自动门禁）已全部就位，**组员无需改动基础设施，按模块边界直接上手即可**。

---

## 0. 基础设施边界（一般不需要碰的目录）

- `service/pharmacy/cache/`（药房纯 Redis 读镜像与熔断）
- `internal/bootstrap/`、`internal/consultevents/`、`pkg/`（统一 RPC 启动、Kafka DLQ、观测与公共库）
- `service/ai-triage/`、`frontend/`（其他联调小组维护）

---

## 1. 新增一个 CRUD 接口的标准 5 步

### 第 1 步：如有新表/新字段，追加迁移 SQL
在对应服务的迁移目录下新建递增编号文件（不要修改已有 `000001_*`）：
- `migrations/pharmacy/000003_<name>.{up,down}.sql`
- `migrations/billing/000002_<name>.{up,down}.sql`
- `migrations/record/000002_<name>.{up,down}.sql`

> 金额统一用 `BIGINT` 人民币分（`*_cents`），时间戳统一用 `BIGINT` Unix 毫秒（`*_at_ms`）；**严禁在 `billing` / `pharmacy` 使用 `float32`/`float64`**。

### 第 2 步：更新 Thrift IDL 并重新生成 `kitex_gen/`
1. 在 `idl/<service>.thrift` 增加 `Req` / `Resp` 结构体与 `service` 方法（响应必须包含 `1: required base.BaseResp base`）。
2. 同步补充 [跨业务接口规范](./cross-service-interface-spec.md)。
3. 运行代码生成并连同生成产物一起提交：
   ```bash
   make generate
   ```
   > 门禁：`test/idl_test.go` 会校验 `idl/` 与 `kitex_gen/` 同步，漏跑会直接失败。

### 第 3 步：在目标服务目录内实现业务逻辑
只在自己服务的目录下写代码（`depguard` 自动拦截跨服务直接 `import`）：

- **常规读/写（`record` / `billing` / `pharmacy`）**：
  - 所有 SQL 必须传 `ctx`（`QueryContext` / `QueryRowContext` / `ExecContext`，`noctx` 门禁强校验）。
  - 所有错误统一映射到 `pkg/errno`（`ErrInvalidParam` / `ErrNotFound` / `ErrUnauthorized` / `ErrInsufficientStock` / `ErrInternal`），通过 `errno.ToBaseResp(err)` 返回。
  - **短事务红线**：事务（`*sql.Tx` / `*sqlx.Tx` / `dbx.WithTx` / `transact`）内**严禁**发任何 RPC、HTTP、Redis 或 Kafka 网络调用（`test/short_tx_test.go` 自动 AST 拦截）。
  - 使用 `pkg/dbx.WithTx`（针对 `*sqlx.DB`）可自动获得 `READ-COMMITTED`、3s 超时与死锁（`1213`）/锁等待（`1205`）重试：
    ```go
    err := dbx.WithTx(ctx, db, func(tx *sqlx.Tx) error {
        res, err := tx.ExecContext(ctx, "UPDATE ...", args...)
        if err != nil {
            return err
        }
        return dbx.MustAffectOne(res)
    })
    ```
- **涉及药房 `drugs` 表变更的写操作（重要）**：
  - 在 `service/pharmacy/dal/write.go` + `service/pharmacy/biz/writer.go` 内实现：
    1. 每次修改 `drugs` 必须递增 `data_version = data_version + 1`；
    2. **同事务内**调用 `w.Sync.RecordOutboxInTx(ctx, tx, snap)`；
    3. **事务 `Commit()` 之后**调用 `w.Sync.SyncAfterCommit(ctx, snap)`（绝不能放进事务内！）。

### 第 4 步：在网关挂路由（5~8 行填空）
在 [service/gateway/routes.go](../service/gateway/routes.go) 的 `Public`（患者/医生端）或 `Admin`（管理端 `:8090`）添加路由：

```go
// 示例：患者查询自己的订单列表（GET + 查询参数绑定）
h.GET("/v1/billing/orders", patientRole, route(g, read, 1, func(c *app.RequestContext, q *billing.ListOrdersReq) errno.Errno {
	limit, err := parseQueryInt(c.Query("limit"))
	if err != nil {
		return errno.ErrInvalidParam
	}
	offset, err := parseQueryInt(c.Query("offset"))
	if err != nil {
		return errno.ErrInvalidParam
	}
	q.PatientId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
	return errno.OK
}, clients.Billing.ListOrders))
```

常用中间件直接复用：
- 患者接口：`patientRole`（写请求再加 `jsonLimit`）
- 医生接口：`doctorRole`（写请求再加 `jsonLimit`）
- 运维管理接口（挂在 `Admin`）：`jsonLimit, g.requireAdmin`
- 注意：身份 ID 一律从 `c.GetString("sub")` 取（来自 JWT），**绝不信任前端请求体里传的 `patient_id` / `doctor_id`**。

### 第 5 步：补离线单测并跑通本地门禁
- 参考同目录已有单测（如 `service/record/handler/handler_test.go`、`service/billing/handler/handler_test.go`、`service/pharmacy/biz/writer_test.go`、`service/gateway/http_test.go`），用 SQLite / `sqlmock` / 接口 Stub 覆盖正常路径与越权/非法参数路径。
- 提交前必须全部通过：
  ```bash
  make lint && go test -race -count=1 ./...
  ```
- 推送分支并提 PR 到 `main`，GitHub Actions（`Backend CI`）会自动运行全套 lint、单测、AST 门禁与构建校验。

---

## 2. AI 看病调用模块（`service/consult`）上手与调优指南

负责 AI 问诊/大模型调用的同学直接接管 `service/consult/`（详细设计见 [modules/consult.md](./modules/consult.md)），当前已具备可运行的基线与调试工具：

### 你负责的代码目录
| 目录 / 文件 | 职责 | 可直接修改/扩展的点 |
|---|---|---|
| `service/consult/openaicompat/` | OpenAI 兼容 HTTP 客户端（共享连接池、Usage 统计、JSONL 审计） | 接入不同厂商模型（DeepSeek / 通义千问 / OpenAI / 私有化 vLLM）、调超时/重试、扩展多模态图片输入 |
| `service/consult/engine/` | Prompt 构造、7 个 Function Calling 工具 Schema、解析为领域 `Decision` | 优化临床问诊 Prompt、细化追问/分诊/开检查/开处方策略、优化化验单与患处图理解 |
| `service/consult/fsm/` | 问诊状态机与状态→工具裁剪表 | 按需要调整状态流转与各阶段允许调用的工具集合 |
| `service/consult/biz/` | 会话编排、自纠循环（`SelfFixLimit`）、处方安全护栏与上下游 RPC 调用 | 调整自纠反馈文案、追问轮次上限、分诊打分权重（依赖已通过小接口注入，单测 100% 离线 Mock） |

### 快速联调与实测命令
在仓库根目录或 `deploy/.env` 配置 `LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`（可设 `LLM_AUDIT_DIR=./tmp/llm-audit` 落盘每次调用的 JSONL 审计日志，不含 base64 原图）：

```bash
# 1. 单独验证大模型连通性与 Tool Calling 输出（不启任何微服务）
go run ./cmd/llm-smoke "我发烧38.5度伴咳嗽两天，怎么处理？"

# 2. 运行真实大模型多轮模拟患者问诊评估（检验过敏拦截/查药/开方完整流程）
HOSPITAL_REAL_LLM=1 go test -v -run TestLiveConsultEval ./test

# 3. 跑 consult 全量离线单测（无需 API Key）
go test -race -count=1 ./service/consult/...
```

### AI 模块必须守住的 4 条安全底线
1. **不绕过状态机与校验内核**：模型只输出工具调用（`engine.Decision`），处方开立必须先查药房 Redis 确认药品在白名单、上架且库存足够，且不能命中患者过敏史。
2. **不直接碰底层存储/下游库**：通过 `biz.Service` 注入的 `Record` / `Pharmacy` / `Billing` / `SessionStore` 接口交互，不要在 `consult` 里连 MySQL。
3. **超时与限流映射**：LLM 429 映射 `errno.ErrRateLimited`（`42901`），网络超时映射 `errno.ErrUpstreamTimeout`（`50401`），不要把第三方原始报错直接吐给前端。
4. **不修改冻结的 `idl/consult.thrift`**（如确需加字段，按第 1 节第 2 步同步改规范并 `make generate`）。

---

## 3. 当前可直接认领的任务清单（CRUD + AI 实测）

核心看病-开方-预存自动扣款-发药-取药-退单-病历归档闭环已跑通。以下工作可直接按模块认领：

| 归属服务 | 待办任务 | 建议接口 / 入口 | 备注 |
|---|---|---|---|
| `consult` | AI 看病大模型实测、Prompt 临床调优、多模态看图/化验单适配与模型切换 | `service/consult/{openaicompat,engine,biz}/`、`cmd/llm-smoke`、`test/llm_eval_test.go` | 先跑 `cmd/llm-smoke` 与 `TestLiveConsultEval` 验证真实模型效果 |
| `billing` | 患者订单历史分页列表 | `GET /v1/billing/orders?limit=&offset=&status=` | 目前仅有按单号查 `GET /v1/billing/orders/:no` |
| `pharmacy` | 管理端新增 / 编辑药品基础信息（名称、规格、单价） | `POST /admin/drugs`、`PUT /admin/drugs/:drug_id` | 必须递增 `data_version` + `RecordOutboxInTx` + 事务后 `SyncAfterCommit` |
| `pharmacy` | 管理端药品库存分页列表（直查 DB 供后台展示） | `GET /admin/drugs?limit=&offset=` | 仅挂 `:8090` 管理口，不影响 `:8080` 纯 Redis 读链路 |
| `record` | 管理端新增 / 编辑医生档案与主攻标签 | `POST /admin/doctors`、`PUT /admin/doctors/:doctor_id` | 目前医生由 `cmd/seed-records` 初始化 |

---

## 4. 自动门禁速查（踩到时 CI 会直接报红）

| 门禁 | 检查内容 | 怎么修 |
|---|---|---|
| `test/short_tx_test.go` | 数据库事务内禁止 RPC/HTTP/Redis/Kafka | 事务只做本地 SQL；网络调用放 `Commit()` 之后或改用租约状态机 |
| `test/idl_test.go` | `idl/*.thrift` 与 `kitex_gen/` 必须一致 | 改完 IDL 运行 `make generate` |
| `.golangci.yml` (`depguard`) | 禁止 `service/A` 直接 `import service/B` | 跨服务一律走 `kitex_gen/` 或 Kafka 事件 |
| `.golangci.yml` (`forbidigo`) | `billing` / `pharmacy` 禁止 `float32`/`float64` | 金额一律用 `int64`（分），数量用 `int32` |
| `.golangci.yml` (`noctx`) | SQL/HTTP/Listen 必须传 `context.Context` | 用 `ExecContext`/`QueryContext`/`NewRequestWithContext` |
| `test/compose_test.go` | 校验 `deploy/docker-compose.yml` 最小权限环境变量 | 若新增容器环境变量，需同步更新 `test/compose_test.go` 与 `deploy/.env.example` |
