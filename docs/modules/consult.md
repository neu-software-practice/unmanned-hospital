# 业务模块 1：AI 无人诊疗大脑与多模态 FSM 决策引擎（`service/consult`）

> **一句话职责**：支持患者**多模态图文问诊与化验单拍照直传**，先自动调出患者历史病历塞给大模型，再用**有限状态机（FSM）**动态锁死大模型每一步允许调用的工具——规范追问、给线下检查建议挂起、读回传报告/图片续诊、按真实药房规格开处方，并联动账目中心实现**预存自动扣款当轮直出取药码（或生成待付单自由补差价）**。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4 consult.thrift`、`§4.3~§4.4`、`§5~§7`）
> **前端状态对照**：[frontend-user-flow.md](../frontend-user-flow.md)

---

## 1. 职责边界（你管什么 vs 不用管什么）

- **你的代码领地（仅修改以下目录）**：
  - `service/consult/{openaicompat,engine,fsm,biz,handler}`、`cmd/consult/`
  - *(注：**切勿修改** `service/consult/store/`，该目录由架构组封装 Redis 会话读写与熔断)*
- **你完全不用操心的部分**：
  - **零 MySQL 表**：本服务无任何数据库表，不用写一句 SQL；
  - **不接收原始图片上传**：图片上传校验与落盘由网关直接写入 Docker 共享卷，你只接收轻量 `media_ids`（`["IMG_xxx"]`）并调用注入的 `contract.MediaReader.LoadImage` 只读字节流（单测直接传内存 Mock）。

---

## 2. `medAgent` 代码复用与多模态无状态改造清单

参考底座：[medAgent](https://github.com/neu-software-practice/medAgent)

| `medAgent` 原模块 | 本模块落点 | 改造要求 |
|---|---|---|
| `internal/openaicompat/` | `service/consult/openaicompat/` | **扩展 Vision 多模态**：`Message.Content` 支持 OpenAI 兼容多模态数组（`text` + `image_url: data:<mime>;base64,...`） |
| `internal/ai/llm_fake.go`、`compact.go` | `service/consult/engine/` | **复用并防膨胀**：`llm_fake` 支持识别含 `media_ids` 的确定性离线单测；`compact` 超 60% 压缩历史轮次时仅保留文字摘要与 `media_id` 标记，不再重复重发历史大图 Base64 |
| `internal/ai/agent_loop.go` | `service/consult/engine/` | **核心改造**：升级 `Engine.Step(ctx, transcript, allowedTools)`，由 FSM 按当前态动态传入合法工具集 |
| `internal/ai/tools.go` | `service/consult/engine/` | **裁剪收敛**：收敛为 6 个标准工具（`ask_patient`、`advise_exam`、`ready_to_prescribe`、`query_drug_spec`、`prescribe_and_finish`、`finish_advice_only`） |
| `internal/ai/agent_guardian.go` | `service/consult/engine/` | **可选开关**：并发急症守护配置开关，命中急症短路转 `S_EMERGENCY` |

---

## 3. 对齐前端全流程的有限状态机（FSM）与 Tool Call 强约束

```mermaid
stateDiagram-v2
    [*] --> S0_LOAD_RECORD: 前端点 [开始看病] (必填主诉 + 可选患处图/化验单图)
    S0_LOAD_RECORD --> S1_CONSULTING: 后端预读已保存档案(过敏/慢病/旧诊断) + 装载本轮图片

    S1_CONSULTING --> S1_CONSULTING: 调 ask_patient 追问(<=8轮) [患者可打字+补传图；图模糊AI可让重拍]
    S1_CONSULTING --> S_WAIT_EXAM: 调 advise_exam [前端弹检查建议卡, 会话挂起]
    S_WAIT_EXAM --> S1_CONSULTING: 前端点 [上传检查结果] (纯拍化验单图或填指标) 唤醒 [剩余追问<2时补足2轮核实配额]

    S1_CONSULTING --> S4_COMPLETED: 调 finish_advice_only [前端弹居家医嘱绿卡完结]
    S1_CONSULTING --> S_EMERGENCY: 急症守护命中 [前端弹急症警示红卡完结]
    S1_CONSULTING --> S2_QUERY_DRUG: 调 ready_to_prescribe (拟定标准药名)

    S2_QUERY_DRUG --> S_BUSY: pharmacy 返 50301 [当轮返 S_BUSY, 不覆写原 S1 快照]
    S2_QUERY_DRUG --> S3_PRESCRIBE: 后端直调药房纯Redis查回真实规格/单价/库存

    S3_PRESCRIBE --> S3_PRESCRIBE: Guard拦截(过敏/越界) 或 自动扣款撞上刚售罄(40902) -> 包内自纠换药(<=2次)
    S3_PRESCRIBE --> S4_COMPLETED: 目标药缺货且无替代药 -> 调 finish_advice_only 转纯医嘱
    S3_PRESCRIBE --> S5_PAID_DISPENSED: [无感直通] 自动扣款=开 且 预存够 -> 当场扣预存直返取药码 PICK-xxx
    S3_PRESCRIBE --> S4_WAIT_PAY: 自动扣款=关 或 预存不足/0预存 -> 建 UNPAID 单交前端自由补差价/直付
```

### 各状态合法 Tools 与 Guard 强校验表

| 状态 | 注入给 LLM 的 Tools（`tool_choice="required"`） | Guard 强校验与前后端衔接规则 | 异常与边界处理 |
|---|---|---|---|
| `S0_LOAD_RECORD` | **不调 LLM（后端确定性执行）** | 必调 `record.GetPatientMedicalRecord(patient_id)` 拉取过敏史、慢病史、历史诊断与已有检查报告注入上下文 | 新患者返回空档案（`code=0`）正常继续 |
| `S1_CONSULTING` | 1. `ask_patient(question)`<br>2. `advise_exam(preliminary_judgment, suggested_exams, advice)`<br>3. `ready_to_prescribe(diagnosis, basis, candidate_drug_names)`<br>4. `finish_advice_only(diagnosis, basis, advice)` | · System Prompt 从 `pkg/drugcatalog` 渲染院内标准药名白名单；<br>· 若本轮带 `media_ids`，通过 `MediaReader` 读取图片拼入 Vision 消息（若图片模糊不清，LLM 可调 `ask_patient` 让患者重拍）；<br>· 累计满 8 轮剔除 `ask_patient` 强制收敛（**注：从 `S_WAIT_EXAM` 传报告唤醒时，若剩余可用追问 `< 2` 自动补足 `2` 轮核实报告配额**） | 参数非法走 `SchemaRetryMax` 自纠 |
| `S2_QUERY_DRUG` | **不调 LLM（后端确定性执行）** | 取 `S1` 的 `candidate_drug_names` 直调 `pharmacy.QueryDrugSpecs`（含 `stock=0` 或 `status=0` 记录） | **红线：收到 `50301` 立刻返回 `code=50301` + `S_BUSY`，严禁覆写原 `S1` 快照，严禁让 LLM 编造药品** |
| `S3_PRESCRIBE` | 1. `prescribe_and_finish(diagnosis, basis, items[drug_id, boxes, dosage, frequency, duration], advice)`<br>2. `query_drug_spec(drug_names)`（可选换药）<br>3. `finish_advice_only(diagnosis, basis, advice)` | **处方 4 重闭环**：<br>1. **实时同步诊中新存过敏史**：进入校验前调一次 `record.GetPatientProfile` 将最新 `allergies` 与初始快照取并集（确保患者诊中在顶栏点“保存档案”立即生效）；<br>2. 校验 `drug_id` 真实可售（`status==1`）、无重复 `drug_id`、`1 <= boxes <= stock`、按 `pkg/drugcatalog` 禁忌过敏原确定性拦截；<br>3. 汇总 `total_amount_cents` 调 `billing.CreateAndSettleOrder`：<br>  - 返回 `status == "PAID"`：填好 `pickup_code`，状态**一步直达 `S5_PAID_DISPENSED`**；<br>  - 返回 `status == "UNPAID"`：状态转 **`S4_WAIT_PAY`** | · 校验失败或 **`CreateAndSettleOrder` 返回 `40902`（扣款瞬间最后 1 盒刚售罄，`billing` 已本地回滚预存）** → 作为工具反馈喂回 `S3` 让模型当场自纠换替代药或转 `finish_advice_only`（≤ 2 次）；<br>· 若 `CreateAndSettleOrder` 超时/系统报错 → **不保存快照**并透传错误码供前端重试 |

---

## 4. 需交付的 3 个 RPC 实现要点（`idl/consult.thrift`）

> **入口通用铁律**：① 首行绑定 `context.WithTimeout(ctx, 14*time.Second)` 硬超时；② 调 `SessionLocker.TryLock` 抢锁（冲突返 `40901`）；③ `media_ids` 单次超过 `3` 张返 `40001`；④ 单轮事件在内存暂存，**仅当本轮完整执行成功且 `SessionStore.Save` 成功后统一调 `EventPublisher` 发出**。

1. **`StartSession`**：`chief_complaint` 必填非空（`<=2000` 字），`media_ids` 可选；`S0` 预读病历 → `S1` 首轮推理（`turn_no=1`）。
2. **`Chat`**：`SessionStore.Load` 返 `ErrSessionNotFound` 直接返 `40401`（禁调 `record` 防穿透）；`message` 与 `media_ids` 至少一项非空；仅允许 `S1_CONSULTING` 状态调用（已开方/已完结会话一律返 `40001`）。
3. **`SubmitExamResult`**：**`exam_results` 与 `media_ids` 至少一项非空**（支持患者纯拍化验单照片免打字！）；遇 `ErrSessionNotFound` 时调 `record.GetSessionSnapshot` 跨小时恢复并校验 `fsm_state == "S_WAIT_EXAM"`；唤醒回 `S1_CONSULTING` 时确保至少保留 2 轮追问配额。

---

## 5. 离线单测验收标准（`go test ./service/consult/... -race`）

1. 含 `media_ids` 的图文开诊与纯图片 `SubmitExamResult` 跨小时恢复续诊正常流转；
2. 问满 8 轮挂起 `S_WAIT_EXAM` 后上传模糊化验单唤醒，仍获得 2 轮 `ask_patient` 追问配额；
3. 诊中患者保存新增 `"青霉素"` 过敏史，进入 `S3` 开阿莫西林胶囊被实时拦截并自纠换药；
4. 预存充足且 `auto_deduct=true` 时，开方单轮直接返回 `S5_PAID_DISPENSED` + `pickup_code`；模拟 `CreateAndSettleOrder` 返回 `40902` 时模型自动换药成功；
5. `pharmacy.QueryDrugSpecs` 返回 `50301` 时返回 `code=50301 + S_BUSY` 且不覆写原 `S1` 快照。
