include "base.thrift"
namespace go consult

struct ExamItemResult {
    1: string exam_name
    2: string summary
    3: string reported_at           // YYYY-MM-DD
}

struct PrescriptionItemDTO {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct PrescriptionDTO {
    1: string prescription_id       // RX_xxx
    2: string diagnosis
    3: string basis
    4: list<PrescriptionItemDTO> items
    5: string advice
    6: string pay_order_no          // ORD_xxx
    7: i64 total_amount_cents
    8: string pay_status            // "PAID" / "UNPAID"
    9: i64 balance_paid_cents
    10: i64 current_balance_cents
    11: string pickup_code          // pay_status == "PAID" 时当轮直接返回 "PICK-xxxxxx"
}

struct ExamAdviceDTO {
    1: string preliminary_judgment
    2: list<string> suggested_exams
    3: string advice
}

// --- AI 智能分诊推荐（主攻领域 70% + 实时空闲度 30%） ---
struct RecommendedDoctorDTO {
    1: string doctor_id
    2: string name
    3: string department
    4: string title
    5: list<string> specialties     // 主攻领域标签
    6: i32 active_count             // 当前同时在诊活跃病人数（纯读 Redis）
    7: i32 max_concurrent           // 建议并发上限（如 5）
    8: string load_level            // "IDLE"（空闲） / "NORMAL"（适中） / "BUSY"（繁忙）
    9: string match_reason          // AI 生成的一句话专业与空闲推荐理由
    10: i32 final_score             // 综合评分 (0~100)
    11: bool recommended            // Top 1 首推标记
}

struct TriageRecommendReq {
    1: string patient_id
    2: string chief_complaint       // 患者初步说明哪里不舒服（必填非空）
    3: list<string> media_ids       // 可选患处图片 ID 列表
}

struct TriageRecommendResp {
    1: base.BaseResp base
    2: string triage_department     // 建议就诊科室
    3: string triage_summary        // AI 初步分诊说明
    4: list<RecommendedDoctorDTO> doctors // 按 final_score 降序排列的在线医生列表
}

// --- 患者侧会话推进 ---
struct StartSessionReq {
    1: string patient_id
    2: string chief_complaint       // 必填非空（<= 2000 字符）；分诊后接入真人医生时直接透传无需重输
    3: list<ExamItemResult> initial_exams
    4: list<string> media_ids       // 可选（IMG_xxx，最多 3 张）
    5: string consult_mode          // "AI"（默认） / "HUMAN"（创建后会话模式永久锁定，绝不中途互转）
    6: string doctor_id             // HUMAN 模式：传选定的在线医生 ID；若为空则自动按 TriageRecommend Top 1 分配
}

struct ChatReq {
    1: string session_id
    2: string patient_id
    3: string message               // 与 media_ids 至少一项非空；仅 S1_CONSULTING 允许调用
    4: list<string> media_ids
}

struct SubmitExamResultReq {
    1: string session_id
    2: string patient_id
    3: list<ExamItemResult> exam_results // 与 media_ids 至少一项非空（支持纯拍化验单图）
    4: list<string> media_ids
}

struct GetLiveSessionReq {
    1: string session_id
    2: string patient_id
}

struct ConsultStepResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state             // 含 S_WAIT_DOCTOR（等待真人医生点击决策）
    4: string action_kind           // ASK / ADVISE_EXAM / PRESCRIBE / ADVICE_ONLY / WAIT_DOCTOR / BUSY / EMERGENCY
    5: string reply_text
    6: optional PrescriptionDTO prescription
    7: optional ExamAdviceDTO exam_advice
    8: string consult_mode          // "AI" / "HUMAN"
    9: string doctor_id             // HUMAN 模式接诊医生 ID
    10: string doctor_name          // HUMAN 模式接诊医生姓名与职称
}

// --- 真人医生 1 对 N 多病人并发工作台 ---
struct DoctorSessionBrief {
    1: string session_id
    2: string patient_id
    3: string chief_complaint
    4: string fsm_state             // S_WAIT_DOCTOR（🔴待医生回复置顶） / S1_CONSULTING（💬等病人打字）
    5: string last_message
    6: bool has_images
    7: i64 updated_at_ms
}

struct ListDoctorSessionsReq {
    1: string doctor_id
}

struct ListDoctorSessionsResp {
    1: base.BaseResp base
    2: i32 active_count
    3: list<DoctorSessionBrief> sessions
}

struct DoctorSessionMessage {
    1: string role                  // "patient" / "assistant" / "exam_upload"
    2: string content
    3: list<string> media_ids
    4: i64 created_at_ms
}

struct GetDoctorSessionViewReq {
    1: string doctor_id             // 校验该会话归属本医生（不符返 40101）
    2: string session_id
}

struct GetDoctorSessionViewResp {
    1: base.BaseResp base
    2: string session_id
    3: string patient_id
    4: string fsm_state
    5: string chief_complaint
    6: list<DoctorSessionMessage> messages
    7: string patient_record_json   // S0 预读的 MedicalRecordSummary JSON（含过敏史/慢病/past_visits 过往就诊记录）
}

struct DoctorPrescribeItem {
    1: i64 drug_id
    2: i32 boxes
    3: string dosage
    4: string frequency
    5: string duration
}

struct DoctorDecideReq {
    1: string doctor_id             // 校验会话归属本医生且当前处于 S_WAIT_DOCTOR（否则返 40101/40001）
    2: string session_id
    3: string action_kind           // 枚举: "ASK" | "ADVISE_EXAM" | "PRESCRIBE" | "ADVICE_ONLY"
    4: string question              // action_kind == "ASK" 时必填
    5: optional ExamAdviceDTO exam_advice // action_kind == "ADVISE_EXAM" 时必填
    6: string diagnosis             // action_kind == "PRESCRIBE" 或 "ADVICE_ONLY" 时必填
    7: string basis                 // 诊断依据
    8: string advice                // 医嘱（必填）
    9: list<DoctorPrescribeItem> rx_items // action_kind == "PRESCRIBE" 时必填（复用同一 S3 过敏/库存 Guard + 自动扣预存）
}

service ConsultService {
    TriageRecommendResp TriageRecommend(1: TriageRecommendReq req)
    ConsultStepResp StartSession(1: StartSessionReq req)
    ConsultStepResp Chat(1: ChatReq req)
    ConsultStepResp SubmitExamResult(1: SubmitExamResultReq req)
    ConsultStepResp GetLiveSession(1: GetLiveSessionReq req)
    ListDoctorSessionsResp ListDoctorSessions(1: ListDoctorSessionsReq req)
    GetDoctorSessionViewResp GetDoctorSessionView(1: GetDoctorSessionViewReq req)
    ConsultStepResp DoctorDecide(1: DoctorDecideReq req)
}
