# 组员上手指南：业务 CRUD 与 AI 看病流程（Go 后端）

本指南面向负责**剩余业务 CRUD** 与 **AI 看病调用（`consult`）** 的小组成员。高并发底层底座（连接池、短事务重试、脱敏 JSON 日志、OTel 追踪、Prometheus 指标、网关鉴权/限流、药房 Redis 镜像、Kafka DLQ 与自动门禁）已全部就位，**组员无需改动基础设施，按模块边界直接上手即可**。

---

## 0. 环境准备、目录边界与默认账号

### 0.1 本地一键验通（不启 Docker 也能开发）
```bash
# 首次安装 golangci-lint v2（与 CI 同版本）
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

# 1. 跑全量静态门禁 + 离线单测（无需启动 MySQL / Redis / Kafka）
make lint && make test

# 2. 需要本地联调全栈时启动容器
make up
```

> 仅调试 Go 6 个核心服务且不想首次构建 Java `ai-triage` 镜像时，可直接用基础编排命令起 Go 服务：
> `make build && docker compose --env-file deploy/.env.local -f deploy/docker-compose.yml up -d --wait mysql redis kafka gateway consult pharmacy billing record pay-mock`

### 0.2 默认演示账号（`make up` 自动 Seed，密码均为 `123456`）
| 角色 | 用户名 | ID | 预置数据说明 |
|---|---|---|---|
| 患者 | `patient_zhang` | `P10001` | 预存余额 ¥500（开启自动扣款）、过敏史：`青霉素`、慢病：`2型糖尿病`、历史血常规报告 |
| 患者 | `patient_li` | `P10002` | 预存余额 ¥10（用于测余额不足补差价/手动直付）、无过敏史 |
| 医生 | `doc_zhang` | `DOC_001` | 全科/呼吸内科（主任医师） |
| 医生 | `doc_li` / `doc_zhao` | `DOC_002` / `DOC_003` | 皮肤科（用于测同专业空闲度排序） |
| 医生 | `doc_wang` | `DOC_004` | 消化内科 |

### 0.3 基础设施边界（一般不需要碰的目录）
- `service/pharmacy/cache/`（药房纯 Redis 读镜像与熔断）
- `internal/bootstrap/`、`internal/consultevents/`、`pkg/`（统一 RPC 启动、Kafka DLQ、观测与公共库）
- `service/ai-triage/`、`frontend/`（其他联调小组维护）

---

## 1. 一分钟看懂完整「看病主流程」

全链路统一走 `gateway (:8080)`，内部通过 Kitex RPC 串起 4 个 Go 微服务（详见 [cross-service-interface-spec.md](./cross-service-interface-spec.md)）：

```text
1. 登录鉴权
   POST /v1/auth/patient/login (或 /register)     ──► record.AuthPatient  → 签发 Patient JWT
   POST /v1/auth/doctor/login                     ──► record.AuthDoctor   → 签发 Doctor JWT
   GET/PUT /v1/records/profile                    ──► record.*            → 读写过敏史/慢病史

2. 上传症状图 / 化验单（可选）
   POST /v1/media/images                          ──► gateway 存共享卷    → 返回 media_id

3. 诊前分诊（可选）
   POST /v1/consult/triage                        ──► consult.TriageRecommend
                                                      (拉在线医生 + Redis 在诊负载 + 模型专业匹配)

4. 开诊与多轮推进（两条线共用同一校验内核 ApplyDecision）
   POST /v1/consult/sessions                      ──► consult.StartSession (consult_mode: "AI" 或 "HUMAN")
   POST /v1/consult/sessions/:id/chat             ──► consult.Chat
   POST /v1/consult/sessions/:id/exam-results     ──► consult.SubmitExamResult_
   [AI 线]    consult 自动跑 FSM (S0预读病历 → S1追问/建议检查 → S2查药房Redis → S3开方建单)
   [真人线]   医生 GET /v1/doctor/sessions → GET /v1/doctor/sessions/:id → POST /v1/doctor/sessions/:id/decide
              患者端轮询 GET /v1/consult/sessions/:id/live

5. 开方结算、取药与退款（均通过 billing + pharmacy）
   - 预存余额足且开启自动扣款：开方当场扣余额 + pharmacy.DispenseDrugs → 直接返回取药码 PICK-xxxxxx (S5_PAID_DISPENSED)
   - 余额不足或关自动扣款：生成 UNPAID 账单 (S4_WAIT_PAY) → 患者 POST /v1/billing/orders/:no/pay (支持余额补差价或渠道直付)
   - 模拟发药机取药：POST /v1/billing/orders/:no/pickup
   - 未取药退单回库：POST /v1/billing/orders/:no/refund；钱包余额提现：POST /v1/billing/account/withdraw

6. 病历异步归档与复诊预读
   consult / billing 发 Kafka consult.events ──► record 幂等归档（毒丸/超重试自动进 consult.events.dlq 报警）
   患者查历史：GET /v1/records/me、GET /v1/consult/sessions/:id（下次开诊自动带入上下文）
```

---

## 2. 新增一个 CRUD 接口的标准 5 步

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

## 3. AI 看病调用模块（`service/consult`）上手与调优指南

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
4. **不修改冻结的 `idl/consult.thrift`**（如确需加字段，按第 2 节第 2 步同步改规范并 `make generate`）。

---

## 4. 当前可直接认领的任务清单（AI 实测调优）

| 归属服务 | 待办任务 | 建议接口 / 入口 | 备注 |
|---|---|---|---|
| `consult` | AI 看病真实大模型实测、Prompt 临床调优、多模态看图/化验单适配与模型切换 | `service/consult/{openaicompat,engine,biz}/`、`cmd/llm-smoke`、`test/llm_eval_test.go` | 离线健壮性加固已完成；先跑 `cmd/llm-smoke` 与 `TestLiveConsultEval` 验证真实模型效果 |

> 已完成并移出认领清单：
> - `billing` 患者订单历史分页（`GET /v1/billing/orders`）；
> - `record` 管理端新增/编辑医生档案与主攻标签（`POST /admin/doctors`、`PUT /admin/doctors/:doctor_id`）；
> - `pharmacy` 管理端药品库存分页（`GET /admin/drugs`，直查 DB）及新增/编辑药品基础信息（`POST /admin/drugs`、`PUT /admin/drugs/:drug_id`），药品改名缓存一致性已通过 Lua CAS 原子清理旧 `name_idx` 与 `Warmup` 孤儿索引剪枝彻底解决（见 [modules/pharmacy.md](./modules/pharmacy.md)）；
> - `consult` 离线安全与稳定性加固：`engine` 异常工具名/参数 JSON 解析统一包装为 `ErrInvalidToolOutput` 及 `Media` 空指针防护、`TriageRecommend` 基于 `SelfFixLimit` 的有界自纠重试、以及高危急症确定性前置护栏（含分句否定词过滤）。契约与验收见各模块手册及 OpenAPI。

---

## 5. 自动门禁速查（踩到时 CI 会直接报红）

| 门禁 | 检查内容 | 怎么修 |
|---|---|---|
| `test/short_tx_test.go` | 数据库事务内禁止 RPC/HTTP/Redis/Kafka | 事务只做本地 SQL；网络调用放 `Commit()` 之后或改用租约状态机 |
| `test/idl_test.go` | `idl/*.thrift` 与 `kitex_gen/` 必须一致 | 改完 IDL 运行 `make generate` |
| `.golangci.yml` (`depguard`) | 禁止 `service/A` 直接 `import service/B` | 跨服务一律走 `kitex_gen/` 或 Kafka 事件 |
| `.golangci.yml` (`forbidigo`) | `billing` / `pharmacy` 禁止 `float32`/`float64` | 金额一律用 `int64`（分），数量用 `int32` |
| `.golangci.yml` (`noctx`) | SQL/HTTP/Listen 必须传 `context.Context` | 用 `ExecContext`/`QueryContext`/`NewRequestWithContext` |
| `test/compose_test.go` | 校验 `deploy/docker-compose.yml` 最小权限环境变量 | 若新增容器环境变量，需同步更新 `test/compose_test.go` 与 `deploy/.env.example` |
