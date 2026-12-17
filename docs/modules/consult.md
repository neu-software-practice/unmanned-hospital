# 业务模块 1：AI 无人诊疗大脑与 FSM 决策引擎（`service/consult`）

> **一句话职责**：患者发来主诉后，先自动调出其历史病历塞给大模型，再用**有限状态机（FSM）**动态锁死大模型每一步允许调用的工具——规范追问、给线下检查建议挂起、读回传报告续诊、按真实药房规格开处方并去收费处立待缴账单。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4 consult.thrift`、`§4.3~§4.4`、`§5~§7`）
> **工作量建议**：核心主业务（项目 AI 创意性担当），建议能力最强的 **1 名同学独担**。

---

## 1. 职责边界（你管什么 vs 不用管什么）

- **你的代码领地（仅修改以下目录）**：
  - `service/consult/{openaicompat,engine,fsm,biz,handler}`
  - `cmd/consult/`
  - *(注：**切勿修改** `service/consult/store/`，该目录由架构组封装 Redis 会话读写与熔断)*
- **你完全不用操心的部分**：
  - **零 MySQL 表**：本服务无任何数据库表，不用写一句 SQL；
  - **不碰中间件客户端**：网关限流/舱壁、Redis 序列化与分布式锁、Kafka 生产者均由架构组通过构造函数接口（`SessionStore`、`SessionLocker`、`EventPublisher`）注入给你，单测直接传内存 Mock。

---

## 2. `medAgent` 代码复用与无状态改造清单

参考底座：[medAgent](https://github.com/neu-software-practice/medAgent)

| `medAgent` 原模块 | 本模块落点 | 改造要求 |
|---|---|---|
| `internal/openaicompat/` | `service/consult/openaicompat/` | **直接复用**：零依赖 OpenAI 兼容 Function Calling 客户端（支持 `tool_choice="required"`） |
| `internal/ai/llm_fake.go`、`compact.go` | `service/consult/engine/` | **直接复用**：离线确定性 Fake LLM（支撑无网单测）与超 60% 上下文自动压缩 |
| `internal/ai/agent_loop.go` | `service/consult/engine/` | **核心改造**：升级 `Engine.Step(ctx, transcript, allowedTools)`，由 FSM 按当前态动态传入合法工具集 |
| `internal/ai/tools.go` | `service/consult/engine/` | **裁剪收敛**：移除 `order_test`/`purchase_drug`，收敛为下方 6 个无人医院标准工具 |
| `internal/ai/agent_guardian.go` | `service/consult/engine/` | **可选开关**：并发急症守护做成配置开关（演示开、纯吞吐压测关），命中急症短路转 `S_EMERGENCY` |
| `agent/session.go`、`consultlog/file.go` | **废弃替换** | 彻底移除进程内 `map + sync.Mutex` 与本地文件日志，改走注入的 `SessionStore`、`SessionLocker`、`EventPublisher` |

---

## 3. 有限状态机（FSM）与 Tool Call 强约束规范

```mermaid
stateDiagram-v2
    [*] --> S0_LOAD_RECORD
    S0_LOAD_RECORD --> S1_CONSULTING: 后端确定性预读历史病历与已有检查报告
    S1_CONSULTING --> S1_CONSULTING: 调 ask_patient 追问 (最多8轮) / 患者诊中补充检查报告
    S1_CONSULTING --> S_WAIT_EXAM: 调 advise_exam (不出检查单, 仅给线下检查建议挂起)
    S_WAIT_EXAM --> S1_CONSULTING: 患者线下检查后调 SubmitExamResult 唤醒续诊
    S1_CONSULTING --> S2_QUERY_DRUG: 调 ready_to_prescribe (信息足够且需开药)
    S1_CONSULTING --> S4_COMPLETED: 调 finish_advice_only (仅需居家医嘱完结)
    S2_QUERY_DRUG --> S3_PRESCRIBE: 后端直调 pharmacy.QueryDrugSpecs 查回真实规格与库存
    S2_QUERY_DRUG --> S_BUSY: pharmacy 返回 50301 (当轮返 S_BUSY, 不覆写原 S1 快照)
    S3_PRESCRIBE --> S4_WAIT_PAY: 调 prescribe_and_finish 通过校验 + 调 billing.CreateOrder 建单
    S3_PRESCRIBE --> S4_COMPLETED: 目标药缺货/停售且无替代药 调 finish_advice_only
    S1_CONSULTING --> S_EMERGENCY: 并发 Guardian 命中急症 (可配置开关)
    S_BUSY --> [*]
    S_EMERGENCY --> [*]
    S4_WAIT_PAY --> [*]
    S4_COMPLETED --> [*]
```

### 各状态合法 Tools 与 Guard 校验表

| 状态 | 允许注入给 LLM 的 Tools（`tool_choice="required"`） | Guard 强校验与流转规则 | 异常与边界处理 |
|---|---|---|---|
| `S0_LOAD_RECORD` | **不调 LLM（后端确定性执行）** | 必调 `record.GetPatientMedicalRecord(patient_id)` 拉取过敏史、慢病史、近 5 条历史诊断与近 10 条检查报告注入上下文 | 新患者返回空档案（`code=0`）正常继续 |
| `S1_CONSULTING` | 1. `ask_patient(question)`<br>2. `advise_exam(preliminary_judgment, suggested_exams, advice)`<br>3. `ready_to_prescribe(diagnosis, basis, candidate_drug_names)`<br>4. `finish_advice_only(diagnosis, basis, advice)` | · System Prompt 必须从同源 `pkg/drugcatalog` 渲染院内常备药标准通用名白名单；<br>· `ask_patient` 一次仅问 1 个问题（累计满 8 轮后从 `allowedTools` 剔除，强制收敛至后 3 个处置工具）；<br>· **物理禁止在此状态直接开处方** | 参数非法走 `SchemaRetryMax` 自纠 |
| `S2_QUERY_DRUG` | **不调 LLM（后端确定性执行，省一轮 LLM 耗时）** | 取 `S1` 输出的 `candidate_drug_names` 直调 `pharmacy.QueryDrugSpecs` 获取每盒规格、单价、库存与状态（含 `stock=0` 或 `status=0` 记录） | **红线：若收到 `50301`（Redis 熔断/未预热），立刻中断返回 `code=50301` + `ConsultStepResp{FsmState:"S_BUSY", ActionKind:"BUSY"}`，严禁覆写原 `S1` 快照，严禁让 LLM 编造药品** |
| `S3_PRESCRIBE` | 1. `prescribe_and_finish(diagnosis, basis, items[drug_id, boxes, dosage, frequency, duration], advice)`<br>2. `query_drug_spec(drug_names)`（可选换替代药）<br>3. `finish_advice_only(diagnosis, basis, advice)` | **处方 3 重硬校验**：<br>1. 每个 `drug_id` 必须在已查回记录中且 `status==1`（可售），且无重复 `drug_id`；<br>2. 盒数 `1 <= boxes <= stock`；<br>3. 对照患者 `allergies` 与 `pkg/drugcatalog` 禁忌过敏原标签做确定性拦截（如青霉素过敏禁开阿莫西林胶囊）。<br>通过后汇总 `total_amount_cents` 调 `billing.CreateOrder` 拿 `order_no` 转 `S4_WAIT_PAY` | 药品非法/越界/撞过敏触发包内自纠（≤ 2 次）；若目标药缺货可换替代药或转 `finish_advice_only`；若 `billing.CreateOrder` 失败则**不保存快照**并透传错误码，方便患者重发上一句重试 |

---

## 4. 需交付的 3 个 RPC 实现要点（`idl/consult.thrift`）

> **入口通用铁律（3 个接口必做）**：
> 1. 首行绑定 `ctx, cancel := context.WithTimeout(ctx, 14*time.Second)` 硬超时（严格小于网关 `15s` 与会话锁 `25s` TTL）；
> 2. 调 `SessionLocker.TryLock(ctx, sessionID)` 抢非阻塞会话锁（抢锁失败返 `40901`，Redis 故障返 `50301`）；
> 3. **事件延迟统一投递**：单轮产生的事件（`EXAM_UPLOADED`、`SESSION_TURN`、`EXAM_ADVISED`、`PRESCRIPTION_ISSUED`、`SESSION_CLOSED`）先在内存暂存，**仅当本轮完整执行成功且 `SessionStore.Save` 成功后**，才统一调 `EventPublisher.PublishConsultEvent` 发出（失败中断轮次不发任何事件）。

1. **`StartSession(ctx, req)`**：
   - 校验 `chief_complaint` 非空且 `<= 2000` 字符（否则返 `40001`）；用 `idgen.NewSessionID()` 生成 `SES_...`；
   - 执行 `S0_LOAD_RECORD` → `S1_CONSULTING`（首轮 `turn_no = 1`；若携带 `initial_exams` 则在本轮成功后同步补发 `EXAM_UPLOADED`）。
2. **`Chat(ctx, req)`**：
   - 调 `SessionStore.Load`（返回 `ErrSessionNotFound` 直接返 `40401`，**严禁调 `record` 防穿透**）；
   - 校验 `req.PatientId == snap.PatientID`（不符返 `40101`）且 `snap.FSMState == "S1_CONSULTING"`（否则返 `40001`）。
3. **`SubmitExamResult(ctx, req)`**：
   - 校验 `exam_results` 非空（否则返 `40001`）；
   - 调 `SessionStore.Load`：**若返回 `ErrSessionNotFound`（Redis 正常但 30m TTL 已过期），调 `record.GetSessionSnapshot` 恢复挂起态快照**，并强校验返回的 `fsm_state == "S_WAIT_EXAM"`（否则返 `40001`；若 Redis 报 `50301` 则直接返 `50301` 禁调 `record`）；
   - 校验 `patient_id` 归属权，且当前状态必须为 `S1_CONSULTING` 或 `S_WAIT_EXAM`；注入新检查结果后切回 `S1_CONSULTING` 推进一轮推理。

---

## 5. 构造函数依赖与单测验收标准

- **标准构造依赖**：`RecordClient`（`GetPatientMedicalRecord`、`GetSessionSnapshot`）、`PharmacyClient`（`QueryDrugSpecs`）、`BillingClient`（`CreateOrder`）、`contract.SessionStore`、`contract.SessionLocker`、`contract.EventPublisher`、`LLMClient`。
- **离线单测验收（`go test ./service/consult/... -race`）**：
  1. 开诊必调 `GetPatientMedicalRecord` 注入病历上下文；
  2. 问诊超 8 轮自动剔除 `ask_patient` 强制收敛；
  3. `advise_exam` 挂起为 `S_WAIT_EXAM` → 模拟 Redis 过期后 `SubmitExamResult` 通过 `GetSessionSnapshot` 跨小时恢复续诊；
  4. `P10001`（青霉素过敏）开阿莫西林胶囊被 Guard 确定性拦截并触发自纠换药；
  5. `pharmacy.QueryDrugSpecs` 返回 `50301` 时立刻返回 `code=50301 + S_BUSY`，且原 `S1_CONSULTING` 快照完好无损。
