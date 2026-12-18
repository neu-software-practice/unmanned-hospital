# 业务模块 1：AI 诊疗大脑、智能分诊与真人坐诊编排引擎（`service/consult`）

> **一句话职责**：统一编排 **AI 极速无人诊疗** 与 **真人医生 1 对 N 并发线上坐诊** 两条决策源——患者先说症状后提供 **AI“主攻领域 × 实时空闲度”智能分诊推荐**；开诊必预读历史档案与过往就诊记录（自动注入 AI 上下文或供医生浏览）；抽象公共推进内核 **`ApplyDecision()`**，让 AI Tool Call 与真人医生工作台 4 大功能按钮无缝共用同一套过敏/库存硬校验、药房纯 Redis 查药、预存自动扣款出取药码及 Kafka 异步归档闭环。
> **必读唯一接口契约（SSOT）**：[cross-service-interface-spec.md](../cross-service-interface-spec.md)（重点阅读 `§1~§2`、`§3.4 consult.thrift`、`§4`、`§5`）
> **双端交互对照**：[frontend-user-flow.md](../frontend-user-flow.md)

---

## 1. 职责边界（你管什么 vs 不用管什么）

- **你的代码领地**：`service/consult/{openaicompat,engine,fsm,biz,handler}`、`cmd/consult/`（切勿修改架构组的 `service/consult/store/`）。
- **零 MySQL 表、零底层 Redis 代码**：会话存储（`SessionStore`）、会话锁（`SessionLocker`）、**医生活跃并发队列（`DoctorQueueStore`）**、共享卷读图（`MediaReader`）与 Kafka 投递（`EventPublisher`）全部由架构组通过接口注入，单测 100% 内存 Mock。

---

## 2. 核心架构抽象：`ApplyDecision()` 双决策源零分叉替换

将“产出诊疗动作”与“执行状态校验与下游联动”彻底解耦：

1. **`consult_mode == "AI"`（默认无人模式）**：`患者输入 -> LLMEngine.Step() 同步产出动作 -> ApplyDecision()`；
2. **`consult_mode == "HUMAN"`（真人坐诊模式，创建后永久锁定绝不转交给 AI）**：
   - 患者调 `StartSession / Chat / SubmitExamResult` → 追加图文消息、置 `fsm_state = "S_WAIT_DOCTOR"`、调 `DoctorQueueStore.AddActiveSession` 入该医生活跃池 → 毫秒级返回；
   - 医生在 `/doctor` 工作台点击 **4 大功能按钮**（`ASK` 追问 / `ADVISE_EXAM` 检查建议 / `PRESCRIBE` 签发处方 / `ADVICE_ONLY` 仅出医嘱）调 `DoctorDecide` → **直接调用同一个 `ApplyDecision()` 内核**！
   - *效果*：真人医生手误给青霉素过敏患者开阿莫西林胶囊，同样会被 `ApplyDecision()` 内的过敏原 Guard 确定性拦截弹窗报错；审核通过同样自动扣患者预存出取药码 `PICK-xxxxxx`。

---

## 3. AI“主攻领域（70%）× 实时空闲度（30%）”智能分诊（`TriageRecommend`）

1. 拉取 `record.ListDoctors(online_only=true)` 获取所有在线医生的科室 `department`、主攻领域数组 `specialties` 与 `max_concurrent`（默认 `5`）；
2. 调注入的 `DoctorQueueStore.CountActiveByDoctors`（纯 Redis O(1)）查出每位医生当前同时在诊的活跃会话数 `active_count`，标记 `load_level`（`0~1` 为 `IDLE` 空闲，`2~3` 为 `NORMAL` 适中，`>=4` 为 `BUSY` 繁忙）；
3. 调大模型轻量单工具 `evaluate_doctor_match` 对患者初步主诉（及图片）与各医生 `specialties` 评估专业契合分 `specialty_score (0~100)` 与一句话推荐理由；
4. 计算综合分排序：
   - `idle_score = max(0, 100 - active_count * 100 / max_concurrent)`
   - 专业相关或全科兜底（`specialty_score >= 40`）时：`final_score = specialty_score * 0.7 + idle_score * 0.3`（专业无关不倒挂；**同专业多位医生中空闲者必排第 1**；专科医生严重满载时高空闲全科医生自动上浮兜底）；
   - 按 `final_score` 降序返回，第 1 名置 `recommended = true`。

---

## 4. 统一状态机（FSM）与医生活跃负载精细释放规则

```mermaid
stateDiagram-v2
    [*] --> S0_LOAD_RECORD: 开诊 (预读过敏/慢病 + past_visits 过往就诊记录)
    S0_LOAD_RECORD --> S1_CONSULTING: mode == AI (past_visits 注入模型上下文, 同步推理)
    S0_LOAD_RECORD --> S_WAIT_DOCTOR: mode == HUMAN (入医生活跃队列 AddActiveSession)

    S1_CONSULTING --> S1_CONSULTING: [AI] ask_patient(<=8轮)
    S_WAIT_DOCTOR --> S1_CONSULTING: [HUMAN] 医生点 [发送追问] -> 轮到患者回复
    S1_CONSULTING --> S_WAIT_DOCTOR: [HUMAN] 患者发回复/图片 -> 重新亮红点待医生回复

    S1_CONSULTING --> S_WAIT_EXAM: [AI] advise_exam
    S_WAIT_DOCTOR --> S_WAIT_EXAM: [HUMAN] 医生点 [建议检查] -> RemoveActiveSession 暂时释放医生实时负载!
    S_WAIT_EXAM --> S1_CONSULTING: [AI] 患者传化验单唤醒 (+2轮核实配额)
    S_WAIT_EXAM --> S_WAIT_DOCTOR: [HUMAN] 患者传化验单唤醒 -> AddActiveSession 重回该医生红点待办!

    S1_CONSULTING --> S2_QUERY_DRUG: [AI] ready_to_prescribe
    S2_QUERY_DRUG --> S_BUSY: pharmacy 返 50301 (不覆写原快照)
    S2_QUERY_DRUG --> S3_PRESCRIBE: 查回真实规格库存

    S3_PRESCRIBE --> S5_PAID_DISPENSED: [AI] 处方通过校验 + 自动扣预存出码
    S3_PRESCRIBE --> S4_WAIT_PAY: [AI] 处方通过校验 + 待患者补差价/直付
    S_WAIT_DOCTOR --> S5_PAID_DISPENSED: [HUMAN] 医生点 [签发处方] 通过同一校验 + 自动扣预存 + RemoveActiveSession
    S_WAIT_DOCTOR --> S4_WAIT_PAY: [HUMAN] 医生点 [签发处方] 通过校验 + 待付 + RemoveActiveSession

    S1_CONSULTING --> S4_COMPLETED: [AI] finish_advice_only
    S_WAIT_DOCTOR --> S4_COMPLETED: [HUMAN] 医生点 [仅出医嘱] + RemoveActiveSession
    S1_CONSULTING --> S_EMERGENCY: [AI] 急症守护命中
```

### 4 条关键工程护栏
1. **过往就诊记录自动带入**：`S0_LOAD_RECORD` 拿到的 `MedicalRecordSummary.past_visits`（含既往及刚开启未完结会话的主诉、接诊医生、诊断）在 AI 模式下格式化拼入 System Prompt；在真人模式下存入快照并在 `GetDoctorSessionView` 中直接返回给医生工作台浏览。
2. **诊中新存过敏史实时合并**：无论 AI 还是真人医生签发处方，进入过敏 Guard 校验前均调一次 `record.GetPatientProfile` 合并最新 `allergies`，对照 `pkg/drugcatalog` 禁忌标签做确定性拦截。
3. **自动扣款撞上刚售罄（`40902`）处理**：AI 模式喂回 `S3` 让模型当轮自动换药（≤2 次）；真人模式向医生工作台返回 `40902` 提示医生调整药品后重签。
4. **负载不泄漏**：会话进入 `S_WAIT_EXAM`（线下做检查耗时数小时）或任何终态（`S4_WAIT_PAY / S5_PAID_DISPENSED / S4_COMPLETED`）时，立即调 `DoctorQueueStore.RemoveActiveSession` 释放该医生的并发在诊计数。

---

## 5. 需交付的 8 个 RPC 接口清单（`idl/consult.thrift`）

- **患者侧（5 个）**：`TriageRecommend`、`StartSession`、`Chat`、`SubmitExamResult`、`GetLiveSession`（纯读 Redis `SessionStore` 供等待真人医生时轻量轮询）。
- **医生多会话工作台侧（3 个）**：
  - `ListDoctorSessions`：按 `DoctorQueueStore` 批量拉取快照，**将 `S_WAIT_DOCTOR`（🔴待我回复）置顶、`S1_CONSULTING`（💬等病人回复）排次席**，支撑 1 对 N 多窗口并发切换；
  - `GetDoctorSessionView`：校验 `snap.DoctorID == req.DoctorId`（不符返 `40101`），返回实时图文对话与患者完整档案/`past_visits`；
  - `DoctorDecide`：校验归属权且当前为 `S_WAIT_DOCTOR`；若为 `PRESCRIBE` 先调 `pharmacy.QueryDrugSpecs`（或按 `drug_id` 核验规格单价库存）再过 `ApplyDecision()` 过敏/库存 Guard 与 `billing.CreateAndSettleOrder`。
