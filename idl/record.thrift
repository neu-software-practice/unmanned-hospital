include "base.thrift"
include "consult.thrift"
namespace go record

// --- 双端独立账号认证 ---
struct RegisterPatientReq {
    1: string username
    2: string password
}

struct AuthPatientReq {
    1: string username
    2: string password
}

struct AuthPatientResp {
    1: base.BaseResp base           // 账号已存在返 40001；账号密码错误返 40101
    2: string patient_id
    3: string username
    4: bool is_initialized          // 是否已手动保存过健康档案
}

struct DoctorInfoDTO {
    1: string doctor_id             // DOC_001
    2: string name
    3: string department
    4: string title
    5: list<string> specialties     // 主攻领域标签数组
    6: string bio
    7: i32 max_concurrent           // 默认 5
    8: i32 online_status            // 1=在线接诊, 0=暂停接诊
}

struct AuthDoctorReq {
    1: string username
    2: string password
}

struct AuthDoctorResp {
    1: base.BaseResp base           // 账号密码错误返 40101
    2: DoctorInfoDTO doctor
}

struct ListDoctorsReq {
    1: bool online_only
}

struct ListDoctorsResp {
    1: base.BaseResp base
    2: list<DoctorInfoDTO> doctors
}

struct UpdateDoctorStatusReq {
    1: string doctor_id
    2: i32 online_status            // 1=在线, 0=暂停
}

struct UpdateDoctorStatusResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

// --- 过往就诊记录与档案预读（自动注入 AI 上下文或供医生工作台浏览） ---
struct PastVisitSummary {
    1: string session_id
    2: string consult_mode          // "AI" / "HUMAN"
    3: string doctor_name           // AI模式为 "AI诊疗引擎"，真人模式为接诊医生名
    4: string chief_complaint       // 当次主诉（含近期未完结会话已提交主诉）
    5: string fsm_state
    6: string diagnosis             // 已确诊病名（未完结时可为空）
    7: string advice
    8: i64 created_at_ms
}

struct MedicalRecordSummary {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
    6: list<string> past_diagnoses  // 最近最多 5 条非空历史诊断
    7: list<consult.ExamItemResult> recent_exams // 最近最多 10 条检查报告
    8: list<PastVisitSummary> past_visits        // 最近最多 10 次过往就诊记录（AI上下文与医生端共用）
}

struct GetPatientMedicalRecordReq {
    1: string patient_id
}

struct GetPatientMedicalRecordResp {
    1: base.BaseResp base
    2: MedicalRecordSummary record
}

// --- 病历助手住院病案只读导入 ---
struct ImportTextField {
    1: string value
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportNumberField {
    1: i32 value
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportStringListField {
    1: list<string> values
    2: string state                 // AVAILABLE / KNOWN_NONE / NOT_PROVIDED
}

struct ImportPastVisit {
    1: string session_id
    2: string consult_mode
    3: string doctor_name
    4: string chief_complaint
    5: string diagnosis
    6: string advice
    7: i64 created_at_ms
}

struct GetInpatientCaseImportSourceReq {
    1: string patient_id
}

struct GetInpatientCaseImportSourceResp {
    1: base.BaseResp base
    2: string source_snapshot_id
    3: string source_version
    4: i64 fetched_at_ms
    5: ImportTextField display_name
    6: ImportTextField gender
    7: ImportNumberField age
    8: ImportTextField identity_no
    9: ImportTextField contact
    10: ImportStringListField allergies
    11: ImportStringListField chronic_diseases
    12: ImportTextField past_history
    13: ImportTextField personal_history
    14: ImportTextField family_history
    15: ImportStringListField immunizations
    16: ImportTextField history_summary
    17: list<ImportPastVisit> past_visits
}

struct PatientProfileDTO {
    1: string patient_id
    2: bool is_initialized          // false=从未点击过“保存档案”（触发前端首次 1 次弹窗提醒）
    3: i32 age
    4: string gender
    5: list<string> allergies
    6: list<string> chronic_diseases
    7: i64 updated_at_ms
}

struct GetPatientProfileReq {
    1: string patient_id
}

struct GetPatientProfileResp {
    1: base.BaseResp base
    2: PatientProfileDTO profile
}

struct UpsertPatientProfileReq {
    1: string patient_id
    2: i32 age
    3: string gender
    4: list<string> allergies
    5: list<string> chronic_diseases
}

struct UpsertPatientProfileResp {
    1: base.BaseResp base
    2: PatientProfileDTO profile
}

struct MessageItem {
    1: i32 turn_no
    2: string role
    3: string fsm_state
    4: string content
    5: string tool_call_json
    6: i64 created_at_ms
    7: list<string> media_ids
}

struct GetSessionDetailReq {
    1: string session_id
    2: string patient_id            // 患者查自己时校验归属；医生穿透查阅接诊患者过往记录时传该患者 ID 并置 by_doctor=true
    3: bool by_doctor
}

struct GetSessionDetailResp {
    1: base.BaseResp base
    2: string session_id
    3: string final_state
    4: list<MessageItem> messages
    5: optional consult.PrescriptionDTO prescription
    6: optional consult.ExamAdviceDTO exam_advice
    7: optional string diagnosis
    8: optional string advice
    9: optional string pickup_code
    10: optional string order_status
    11: string consult_mode
    12: string doctor_name
}

struct SessionBrief {
    1: string session_id
    2: string consult_mode
    3: string doctor_name
    4: string chief_complaint
    5: string final_state
    6: string diagnosis_summary
    7: i64 created_at_ms
}

struct ListPatientRecordsReq {
    1: string patient_id
    2: i32 limit
    3: i32 offset
}

struct ListPatientRecordsResp {
    1: base.BaseResp base
    2: list<SessionBrief> sessions
}

struct GetSessionSnapshotReq {
    1: string session_id
    2: string patient_id
}

struct GetSessionSnapshotResp {
    1: base.BaseResp base
    2: string session_id
    3: string fsm_state
    4: string snapshot_json
}

struct CreateDoctorReq {
    1: string username              // 医生登录账号，全局唯一
    2: string password              // 明文仅用于本次请求，服务端只保存 bcrypt 哈希
    3: string name
    4: string department
    5: string title
    6: list<string> specialties     // 主攻领域标签，可传空数组
    7: string bio
    8: optional i32 max_concurrent  // 省略时默认 5
    9: optional i32 online_status   // 省略时默认 1；0=暂停, 1=在线
}

struct CreateDoctorResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

struct UpdateDoctorReq {
    1: string doctor_id             // 仅由网关从路径注入
    2: optional string name
    3: optional string department
    4: optional string title
    5: optional list<string> specialties
    6: optional string bio
    7: optional i32 max_concurrent
    8: optional i32 online_status
}

struct UpdateDoctorResp {
    1: base.BaseResp base
    2: DoctorInfoDTO doctor
}

service RecordService {
    AuthPatientResp RegisterPatient(1: RegisterPatientReq req)
    AuthPatientResp AuthPatient(1: AuthPatientReq req)
    AuthDoctorResp AuthDoctor(1: AuthDoctorReq req)
    ListDoctorsResp ListDoctors(1: ListDoctorsReq req)
    UpdateDoctorStatusResp UpdateDoctorStatus(1: UpdateDoctorStatusReq req)
    GetPatientMedicalRecordResp GetPatientMedicalRecord(1: GetPatientMedicalRecordReq req)
    GetInpatientCaseImportSourceResp GetInpatientCaseImportSource(1: GetInpatientCaseImportSourceReq req)
    GetPatientProfileResp GetPatientProfile(1: GetPatientProfileReq req)
    UpsertPatientProfileResp UpsertPatientProfile(1: UpsertPatientProfileReq req)
    GetSessionDetailResp GetSessionDetail(1: GetSessionDetailReq req)
    ListPatientRecordsResp ListPatientRecords(1: ListPatientRecordsReq req)
    GetSessionSnapshotResp GetSessionSnapshot(1: GetSessionSnapshotReq req)
    CreateDoctorResp CreateDoctor(1: CreateDoctorReq req)
    UpdateDoctorResp UpdateDoctor(1: UpdateDoctorReq req)
}
