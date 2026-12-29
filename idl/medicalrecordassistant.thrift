include "base.thrift"

namespace go medicalrecordassistant

struct CaseProfile {
    1: string patient_id
    2: string display_name
    3: string gender
    4: i32 age
    5: string identity_no
    6: string contact
    7: list<string> allergies
    8: list<string> chronic_diseases
    9: string past_history
    10: string personal_history
    11: string family_history
    12: list<string> immunizations
    13: string history_summary
}

struct InpatientCaseDTO {
    1: string case_no
    2: string patient_id
    3: CaseProfile profile
    4: map<string, string> field_states
    5: i64 version
    6: bool demo
    7: i64 created_at_ms
    8: i64 updated_at_ms
    9: list<CasePastVisitDTO> past_visits
}

struct CasePastVisitDTO {
    1: string past_visit_id
    2: string session_id
    3: string consult_mode
    4: string doctor_name
    5: string chief_complaint
    6: string diagnosis
    7: string advice
    8: i64 created_at_ms
    9: string source_snapshot_id
    10: string source_version
}

struct CreateCaseReq {
    1: string patient_id
    2: CaseProfile profile
    3: string reason
    4: string request_id
    5: string doctor_id
    6: map<string, string> field_states
}

struct CreateCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct GetCaseReq {
    1: string case_no
    2: string doctor_id
}

struct GetCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct ListCasesReq {
    1: string patient_id
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListCasesResp {
    1: base.BaseResp base
    2: list<InpatientCaseDTO> cases
}

struct UpdateCaseReq {
    1: string case_no
    2: i64 expected_version
    3: CaseProfile profile
    4: list<string> changed_fields
    5: string reason
    6: string request_id
    7: string doctor_id
    8: map<string, string> field_states
}

struct UpdateCaseResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct ImportCandidateDTO {
    1: string candidate_id
    2: string patient_id
    3: string case_no
    4: string source_snapshot_id
    5: string source_version
    6: i64 fetched_at_ms
    7: CaseProfile profile
    8: map<string, string> field_states
    9: map<string, string> current_values
    10: map<string, string> diff_fields
    11: string status
    12: i64 created_at_ms
    13: i64 accepted_at_ms
    14: list<CasePastVisitDTO> past_visits
}

struct CreateImportCandidateReq {
    1: string patient_id
    2: string request_id
    3: string doctor_id
}

struct CreateImportCandidateResp {
    1: base.BaseResp base
    2: ImportCandidateDTO candidate
}

struct GetImportCandidateReq {
    1: string candidate_id
    2: string doctor_id
}

struct GetImportCandidateResp {
    1: base.BaseResp base
    2: ImportCandidateDTO candidate
}

struct AcceptImportCandidateReq {
    1: string candidate_id
    2: string case_no
    3: list<string> selected_fields
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct AcceptImportCandidateResp {
    1: base.BaseResp base
    2: InpatientCaseDTO inpatient_case
}

struct DiscardImportCandidateReq {
    1: string candidate_id
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct DiscardImportCandidateResp {
    1: base.BaseResp base
    2: string candidate_id
    3: string status
}

struct PatientMergeCandidateDTO {
    1: string candidate_id
    2: string source_patient_id
    3: string target_patient_id
    4: string reason
    5: string evidence_json
    6: string status
    7: i64 version
    8: string decision_reason
    9: string secondary_actor_id
    10: string decided_by
    11: i64 decided_at_ms
    12: string created_by
    13: i64 created_at_ms
}

struct CreatePatientMergeCandidateReq {
    1: string source_patient_id
    2: string target_patient_id
    3: string reason
    4: string evidence_json
    5: string request_id
    6: string operator_id
}

struct CreatePatientMergeCandidateResp {
    1: base.BaseResp base
    2: PatientMergeCandidateDTO candidate
}

struct DecidePatientMergeCandidateReq {
    1: string candidate_id
    2: string action
    3: i64 expected_version
    4: string reason
    5: string secondary_actor_id
    6: string request_id
    7: string operator_id
}

struct DecidePatientMergeCandidateResp {
    1: base.BaseResp base
    2: PatientMergeCandidateDTO candidate
}

struct ListPatientMergeCandidatesReq {
    1: string status
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListPatientMergeCandidatesResp {
    1: base.BaseResp base
    2: list<PatientMergeCandidateDTO> candidates
}

struct WardDTO {
    1: string ward_id
    2: string name
    3: string department
    4: bool enabled
    5: bool demo
    6: i64 created_at_ms
    7: string campus_id
    8: string department_id
}

struct CreateWardReq {
    1: string name
    2: string department
    3: bool demo
    4: string request_id
    5: string doctor_id
    6: string campus_id
    7: string department_id
}

struct CreateWardResp {
    1: base.BaseResp base
    2: WardDTO ward
}

struct ListWardsReq {
    1: bool include_disabled
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListWardsResp {
    1: base.BaseResp base
    2: list<WardDTO> wards
}

struct CampusDTO {
    1: string campus_id
    2: string name
    3: string status
    4: i64 version
    5: i64 created_at_ms
    6: i64 updated_at_ms
}

struct CreateCampusReq {
    1: string name
    2: string request_id
    3: string operator_id
}

struct CreateCampusResp {
    1: base.BaseResp base
    2: CampusDTO campus
}

struct ListCampusesReq {
    1: bool include_disabled
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListCampusesResp {
    1: base.BaseResp base
    2: list<CampusDTO> campuses
}

struct DepartmentDTO {
    1: string department_id
    2: string campus_id
    3: string name
    4: string status
    5: i64 version
    6: i64 created_at_ms
    7: i64 updated_at_ms
}

struct CreateDepartmentReq {
    1: string campus_id
    2: string name
    3: string request_id
    4: string operator_id
}

struct CreateDepartmentResp {
    1: base.BaseResp base
    2: DepartmentDTO department
}

struct SetDepartmentDisabledReq {
    1: string department_id
    2: bool disabled
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct SetDepartmentDisabledResp {
    1: base.BaseResp base
    2: DepartmentDTO department
}

struct ListDepartmentsReq {
    1: string campus_id
    2: bool include_disabled
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListDepartmentsResp {
    1: base.BaseResp base
    2: list<DepartmentDTO> departments
}

struct BedDTO {
    1: string bed_id
    2: string ward_id
    3: string room_no
    4: string bed_no
    5: string status
    6: string allowed_gender
    7: string isolation_kind
    8: i64 version
    9: bool demo
    10: i64 updated_at_ms
    11: string nurse_station_id
    12: string bed_class
}

struct CreateBedReq {
    1: string ward_id
    2: string room_no
    3: string bed_no
    4: string allowed_gender
    5: string isolation_kind
    6: bool demo
    7: string request_id
    8: string doctor_id
    9: string bed_class
}

struct CreateBedResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct ListBedsReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedsResp {
    1: base.BaseResp base
    2: list<BedDTO> beds
}

struct UpdateBedStatusReq {
    1: string bed_id
    2: string status
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct UpdateBedStatusResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct EncounterDTO {
    1: string encounter_no
    2: string case_no
    3: string patient_id
    4: string department
    5: string ward_id
    6: string bed_id
    7: string attending_doctor_id
    8: string responsible_nursing_resource
    9: string nursing_level
    10: string condition_level
    11: string chief_complaint
    12: string admission_diagnosis
    13: string status
    14: i64 admitted_at_ms
    15: i64 discharged_at_ms
    16: i64 recorded_at_ms
    17: i64 version
    18: bool demo
    19: i64 updated_at_ms
    20: string standard_id
}

struct AdmitPatientReq {
    1: string case_no
    2: string ward_id
    3: string bed_id
    4: string attending_doctor_id
    5: string responsible_nursing_resource
    6: string nursing_level
    7: string condition_level
    8: string chief_complaint
    9: string admission_diagnosis
    10: i64 effective_admitted_at_ms
    11: string reason
    12: string request_id
    13: string doctor_id
}

struct AdmitPatientResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct GetEncounterReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct ListEncountersReq {
    1: string case_no
    2: string ward_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListEncountersResp {
    1: base.BaseResp base
    2: list<EncounterDTO> encounters
}

struct UpdateEncounterReq {
    1: string encounter_no
    2: i64 expected_version
    3: string responsible_nursing_resource
    4: string nursing_level
    5: string condition_level
    6: string chief_complaint
    7: string admission_diagnosis
    8: string reason
    9: string request_id
    10: string doctor_id
}

struct UpdateEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct TransferBedReq {
    1: string encounter_no
    2: string bed_id
    3: string reason
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct TransferBedResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct DischargeEncounterReq {
    1: string encounter_no
    2: string reason
    3: i64 effective_discharged_at_ms
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct DischargeEncounterResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct EncounterEventDTO {
    1: string event_id
    2: string encounter_no
    3: string event_type
    4: string payload_json
    5: i64 effective_at_ms
    6: i64 recorded_at_ms
    7: string actor_id
    8: string request_id
}

struct ListEncounterEventsReq {
    1: string encounter_no
    2: string event_type
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListEncounterEventsResp {
    1: base.BaseResp base
    2: list<EncounterEventDTO> events
}

struct CareSourceDTO {
    1: string source_id
    2: string name
    3: string source_type
    4: string ward_id
    5: list<string> task_categories
    6: bool enabled
    7: bool demo
    8: i64 created_at_ms
}

struct CreateCareSourceReq {
    1: string name
    2: string source_type
    3: string ward_id
    4: list<string> task_categories
    5: bool enabled
    6: bool demo
    7: string request_id
    8: string doctor_id
}

struct CreateCareSourceResp {
    1: base.BaseResp base
    2: CareSourceDTO source
}

struct UpdateCareSourceReq {
    1: string source_id
    2: string name
    3: list<string> task_categories
    4: bool enabled
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpdateCareSourceResp {
    1: base.BaseResp base
    2: CareSourceDTO source
}

struct ListCareSourcesReq {
    1: string ward_id
    2: bool include_disabled
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListCareSourcesResp {
    1: base.BaseResp base
    2: list<CareSourceDTO> sources
}

struct CareTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string task_name
    4: string requirements
    5: string task_kind
    6: string priority
    7: i64 due_at_ms
    8: string source_id
    9: string source_name
    10: string source_type
    11: string status
    12: string dispatched_by
    13: i64 dispatched_at_ms
    14: string completed_by
    15: i64 completed_at_ms
    16: bool demo
    17: i64 version
}

struct CreateCareTaskReq {
    1: string encounter_no
    2: string task_name
    3: string requirements
    4: string task_kind
    5: string priority
    6: i64 due_at_ms
    7: string source_id
    8: string request_id
    9: string doctor_id
}

struct CreateCareTaskResp {
    1: base.BaseResp base
    2: CareTaskDTO task
}

struct ConfirmCareTaskReq {
    1: string task_id
    2: string request_id
    3: string doctor_id
}

struct ConfirmCareTaskResp {
    1: base.BaseResp base
    2: CareTaskDTO task
}

struct ListCareTasksReq {
    1: string encounter_no
    2: string status
    3: string source_id
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListCareTasksResp {
    1: base.BaseResp base
    2: list<CareTaskDTO> tasks
}

struct DocumentTemplateDTO {
    1: string template_id
    2: string doc_type
    3: string name
    4: string standard_profile
    5: i32 version
    6: list<string> sections
    7: i32 due_minutes
    8: bool published
    9: i64 created_at_ms
}

struct CreateDocumentTemplateReq {
    1: string doc_type
    2: string name
    3: list<string> sections
    4: i32 due_minutes
    5: string request_id
    6: string doctor_id
}

struct CreateDocumentTemplateResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct ListDocumentTemplatesReq {
    1: string doc_type
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListDocumentTemplatesResp {
    1: base.BaseResp base
    2: list<DocumentTemplateDTO> templates
}

struct SetDocumentTemplatePublishedReq {
    1: string template_id
    2: bool published
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SetDocumentTemplatePublishedResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct RollbackDocumentTemplateReq {
    1: string doc_type
    2: i32 target_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct RollbackDocumentTemplateResp {
    1: base.BaseResp base
    2: DocumentTemplateDTO template
}

struct DocumentCitationDTO {
    1: string evidence_id
    2: string field
    3: string quote
}

struct DocumentSignatureDTO {
    1: string signature_id
    2: string document_id
    3: string version_id
    4: string signer_id
    5: string statement
    6: string content_hash
    7: i64 signed_at_ms
}

struct DocumentVersionDTO {
    1: string version_id
    2: string document_id
    3: i32 version_no
    4: map<string, string> sections
    5: string narrative
    6: string source_type
    7: string author_id
    8: string model_provider
    9: string model_name
    10: string prompt_version
    11: string generation_task_id
    12: i32 revision_of_version
    13: string reason
    14: list<DocumentCitationDTO> citations
    15: bool signed
    16: DocumentSignatureDTO signature
    17: i64 created_at_ms
}

struct DocumentDTO {
    1: string document_id
    2: string encounter_no
    3: string case_no
    4: string patient_id
    5: string doc_type
    6: string title
    7: string template_id
    8: i32 template_version
    9: i32 current_version
    10: string status
    11: string created_by
    12: i64 created_at_ms
    13: i64 updated_at_ms
    14: DocumentVersionDTO current
    15: i32 sequence_no
    16: i64 occurred_at_ms
}

struct CreateDocumentDraftReq {
    1: string encounter_no
    2: string doc_type
    3: string title
    4: string reason
    5: string request_id
    6: string doctor_id
    7: i64 occurred_at_ms
}

struct CreateDocumentDraftResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct GetDocumentReq {
    1: string document_id
    2: string doctor_id
}

struct GetDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ListDocumentsReq {
    1: string encounter_no
    2: string doc_type
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListDocumentsResp {
    1: base.BaseResp base
    2: list<DocumentDTO> documents
}

struct UpdateDocumentVersionReq {
    1: string document_id
    2: i64 expected_version
    3: map<string, string> sections
    4: string narrative
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpdateDocumentVersionResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct SubmitDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SubmitDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct SignDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string statement
    4: string request_id
    5: string doctor_id
}

struct SignDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ReviseDocumentReq {
    1: string document_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ReviseDocumentResp {
    1: base.BaseResp base
    2: DocumentDTO document
}

struct ListDocumentVersionsReq {
    1: string document_id
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListDocumentVersionsResp {
    1: base.BaseResp base
    2: list<DocumentVersionDTO> versions
}

struct DocumentDeadlineDTO {
    1: string deadline_id
    2: string encounter_no
    3: string doc_type
    4: string template_id
    5: i32 template_version
    6: i64 due_at_ms
    7: string status
    8: i64 completed_at_ms
    9: string completed_document_id
    10: i32 completed_version
    11: i64 remaining_seconds
}

struct ListDocumentDeadlinesReq {
    1: string encounter_no
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListDocumentDeadlinesResp {
    1: base.BaseResp base
    2: list<DocumentDeadlineDTO> deadlines
}

struct DocumentGenerationTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string document_id
    4: i32 base_document_version
    5: string doc_type
    6: string template_id
    7: i32 template_version
    8: string status
    9: string prompt_version
    10: string model_provider
    11: string model_name
    12: string error_code
    13: string error_message
    14: string result_document_id
    15: string result_version_id
    16: string requested_by
    17: i64 created_at_ms
    18: i64 started_at_ms
    19: i64 completed_at_ms
}

struct CreateDocumentGenerationTaskReq {
    1: string encounter_no
    2: string document_id
    3: string doc_type
    4: string clinician_notes
    5: string request_id
    6: string doctor_id
}

struct CreateDocumentGenerationTaskResp {
    1: base.BaseResp base
    2: DocumentGenerationTaskDTO task
}

struct GetDocumentGenerationTaskReq {
    1: string task_id
    2: string doctor_id
}

struct GetDocumentGenerationTaskResp {
    1: base.BaseResp base
    2: DocumentGenerationTaskDTO task
}

struct QualityDefectDTO {
    1: string defect_id
    2: string run_id
    3: string encounter_no
    4: string document_id
    5: string document_version_id
    6: string rule_code
    7: i32 rule_version
    8: string source
    9: string category
    10: string location
    11: string severity
    12: string status
    13: bool blocking
    14: string message
    15: string suggestion
    16: string evidence_json
    17: string assigned_to
    18: i64 due_at_ms
    19: string closure_evidence
    20: string doctor_decision
    21: string doctor_reason
    22: string decided_by
    23: i64 decided_at_ms
    24: i64 created_at_ms
    25: i64 closed_at_ms
    26: i64 waiver_expires_at_ms
}

struct QualityRunDTO {
    1: string run_id
    2: string encounter_no
    3: string document_id
    4: string document_version_id
    5: i32 document_version
    6: string status
    7: string deterministic_status
    8: string ai_status
    9: string ai_task_id
    10: i32 blocker_count
    11: i32 defect_count
    12: string requested_by
    13: i64 created_at_ms
    14: i64 completed_at_ms
}

struct CreateQualityRunReq {
    1: string encounter_no
    2: string document_id
    3: string request_id
    4: string doctor_id
}

struct CreateQualityRunResp {
    1: base.BaseResp base
    2: QualityRunDTO run
}

struct GetQualityRunReq {
    1: string run_id
    2: string doctor_id
}

struct GetQualityRunResp {
    1: base.BaseResp base
    2: QualityRunDTO run
}

struct ListQualityDefectsReq {
    1: string encounter_no
    2: string document_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListQualityDefectsResp {
    1: base.BaseResp base
    2: list<QualityDefectDTO> defects
}

struct SubmitDefectRemediationReq {
    1: string defect_id
    2: string evidence
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct SubmitDefectRemediationResp {
    1: base.BaseResp base
    2: QualityDefectDTO defect
}

struct AdjudicateQualityDefectReq {
    1: string defect_id
    2: string decision
    3: string reason
    4: string request_id
    5: string doctor_id
    6: i64 waiver_expires_at_ms
}

struct AdjudicateQualityDefectResp {
    1: base.BaseResp base
    2: QualityDefectDTO defect
}

struct HomepageDTO {
    1: string encounter_no
    2: i32 version
    3: string status
    4: map<string, string> fields
    5: map<string, string> field_states
    6: list<string> diagnoses
    7: string primary_diagnosis
    8: string confirmed_by
    9: i64 confirmed_at_ms
    10: i64 generated_at_ms
    11: i64 updated_at_ms
    12: map<string, i64> field_updated_at_ms
}

struct GetHomepageReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetHomepageResp {
    1: base.BaseResp base
    2: optional HomepageDTO homepage
}

struct RefreshHomepageReq {
    1: string encounter_no
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct RefreshHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct UpdateHomepageReq {
    1: string encounter_no
    2: i32 expected_version
    3: map<string, string> fields
    4: map<string, string> field_states
    5: list<string> changed_fields
    6: string reason
    7: string request_id
    8: string doctor_id
}

struct UpdateHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct ConfirmHomepageReq {
    1: string encounter_no
    2: i32 expected_version
    3: string primary_diagnosis
    4: list<string> diagnoses
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ConfirmHomepageResp {
    1: base.BaseResp base
    2: HomepageDTO homepage
}

struct IcdSuggestionDTO {
    1: string mapping_id
    2: string encounter_no
    3: string diagnosis
    4: string diagnosis_role
    5: string code
    6: string catalog_version
    7: double confidence
    8: string source
    9: string status
    10: string evidence
    11: string confirmed_by
    12: i64 confirmed_at_ms
    13: i64 created_at_ms
}

struct SuggestIcdMappingsReq {
    1: string encounter_no
    2: string diagnosis
    3: string diagnosis_role
    4: string catalog_version
    5: string request_id
    6: string doctor_id
}

struct SuggestIcdMappingsResp {
    1: base.BaseResp base
    2: list<IcdSuggestionDTO> suggestions
}

struct ConfirmIcdMappingReq {
    1: string mapping_id
    2: string code
    3: string catalog_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct ConfirmIcdMappingResp {
    1: base.BaseResp base
    2: IcdSuggestionDTO mapping
}

struct StandardPackageDTO {
    1: string package_id
    2: string package_kind
    3: string name
    4: string version
    5: string standard_profile
    6: string source
    7: string status
    8: bool demo
    9: i64 created_at_ms
}

struct ImportStandardPackageReq {
    1: string package_kind
    2: string name
    3: string version
    4: string source
    5: string content_json
    6: bool demo
    7: string request_id
    8: string doctor_id
}

struct ImportStandardPackageResp {
    1: base.BaseResp base
    2: StandardPackageDTO package
}

struct ListStandardPackagesReq {
    1: string package_kind
    2: bool include_disabled
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListStandardPackagesResp {
    1: base.BaseResp base
    2: list<StandardPackageDTO> packages
}

struct CatalogTermDTO {
    1: string code
    2: string term
    3: list<string> synonyms
    4: string catalog_version
}

struct SuggestTerminologyReq {
    1: string term
    2: string catalog_version
    3: string doctor_id
    4: i32 limit
}

struct SuggestTerminologyResp {
    1: base.BaseResp base
    2: list<CatalogTermDTO> matches
}

struct ArchiveDTO {
    1: string archive_id
    2: string encounter_no
    3: string case_no
    4: string snapshot_hash
    5: i32 snapshot_version
    6: string status
    7: string manifest_json
    8: string created_by
    9: i64 created_at_ms
}

struct CreateArchiveReq {
    1: string encounter_no
    2: string reason
    3: string request_id
    4: string doctor_id
}

struct CreateArchiveResp {
    1: base.BaseResp base
    2: ArchiveDTO archive
}

struct GetArchiveReq {
    1: string encounter_no
    2: string doctor_id
}

struct GetArchiveResp {
    1: base.BaseResp base
    2: ArchiveDTO archive
}

struct ArchiveSearchResultDTO {
    1: string archive_id
    2: string encounter_no
    3: string case_no
    4: string patient_id
    5: string department
    6: string attending_doctor_id
    7: string match_location
    8: string snippet
    9: string snapshot_hash
    10: i64 archived_at_ms
    11: string patient_name
    12: string ward_id
    13: string ward_name
}

struct SearchArchivesReq {
    1: string query
    2: string department
    3: string doc_type
    4: i64 from_ms
    5: i64 to_ms
    6: string doctor_id
    7: i32 limit
    8: i32 offset
}

struct SearchArchivesResp {
    1: base.BaseResp base
    2: list<ArchiveSearchResultDTO> results
}

struct CreateExportTaskReq {
    1: string archive_id
    2: string export_kind
    3: string request_id
    4: string doctor_id
}

struct CreateExportTaskResp {
    1: base.BaseResp base
    2: ExportTaskDTO task
}

struct ExportTaskDTO {
    1: string task_id
    2: string archive_id
    3: string export_kind
    4: string status
    5: string file_name
    6: string content_type
    7: string content_hash
    8: i64 content_size
    9: string error_code
    10: string requested_by
    11: i64 created_at_ms
    12: i64 completed_at_ms
}

struct GetExportTaskReq {
    1: string task_id
    2: string doctor_id
}

struct GetExportTaskResp {
    1: base.BaseResp base
    2: ExportTaskDTO task
}

struct GetExportContentReq {
    1: string task_id
    2: string doctor_id
}

struct GetExportContentResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: string content_hash
    5: binary content
}

struct StatisticRowDTO {
    1: string dataset
    2: string grouping
    3: string dimension
    4: string metric
    5: i64 value
}

struct GetStatisticsReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string doctor_id
}

struct GetStatisticsResp {
    1: base.BaseResp base
    2: list<StatisticRowDTO> rows
    3: i64 generated_at_ms
}

struct GetStatisticsCsvResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: binary content
}

struct DoctorWardAssignmentDTO {
    1: string assignment_id
    2: string doctor_id
    3: string ward_id
    4: string assignment_role
    5: bool active
    6: i64 valid_from_ms
    7: i64 valid_until_ms
    8: string reason
    9: string created_by
    10: i64 created_at_ms
    11: i64 updated_at_ms
}

struct UpsertDoctorWardAssignmentReq {
    1: string target_doctor_id
    2: string ward_id
    3: string assignment_role
    4: bool active
    5: i64 valid_from_ms
    6: i64 valid_until_ms
    7: string reason
    8: string request_id
    9: string doctor_id
}

struct UpsertDoctorWardAssignmentResp {
    1: base.BaseResp base
    2: DoctorWardAssignmentDTO assignment
}

struct UpsertDoctorPatientGrantReq {
    1: string target_doctor_id
    2: string patient_id
    3: bool active
    4: i64 valid_until_ms
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct UpsertDoctorPatientGrantResp {
    1: base.BaseResp base
    2: string target_doctor_id
    3: string patient_id
    4: bool active
}

struct ListPatientArchivesReq {
    1: string patient_id
    2: i32 limit
    3: i32 offset
}

struct ListPatientArchivesResp {
    1: base.BaseResp base
    2: list<ArchiveDTO> archives
}

struct RebuildArchiveSearchIndexReq {
    1: string request_id
    2: string doctor_id
}

struct RebuildArchiveSearchIndexResp {
    1: base.BaseResp base
    2: i32 rebuilt_count
}

struct PreAdmissionDTO {
    1: string pre_admission_no
    2: string case_no
    3: string patient_id
    4: string source
    5: string department
    6: string preferred_ward_id
    7: string preferred_bed_id
    8: string reservation_no
    9: string reserved_bed_id
    10: i64 reservation_expires_at_ms
    11: string admission_reason
    12: string preliminary_diagnosis
    13: i64 expected_admitted_at_ms
    14: string priority
    15: string attention
    16: string status
    17: string encounter_no
    18: string cancellation_reason
    19: i64 cancelled_at_ms
    20: i64 version
    21: bool demo
    22: i64 created_at_ms
    23: i64 updated_at_ms
    24: string source_encounter_id
}

struct CreatePreAdmissionReq {
    1: string case_no
    2: string source
    3: string department
    4: string ward_id
    5: string bed_id
    6: string admission_reason
    7: string preliminary_diagnosis
    8: i64 expected_admitted_at_ms
    9: string priority
    10: string attention
    11: i64 reservation_expires_at_ms
    12: string request_id
    13: string doctor_id
    14: string source_encounter_id
}

struct CreatePreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct GetPreAdmissionReq {
    1: string pre_admission_no
    2: string doctor_id
}

struct GetPreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct ListPreAdmissionsReq {
    1: string patient_id
    2: string ward_id
    3: string status
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListPreAdmissionsResp {
    1: base.BaseResp base
    2: list<PreAdmissionDTO> pre_admissions
}

struct ReservePreAdmissionBedReq {
    1: string pre_admission_no
    2: string bed_id
    3: i64 expires_at_ms
    4: i64 expected_version
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ReservePreAdmissionBedResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct CancelPreAdmissionReq {
    1: string pre_admission_no
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CancelPreAdmissionResp {
    1: base.BaseResp base
    2: PreAdmissionDTO pre_admission
}

struct AdmitPreAdmissionReq {
    1: string pre_admission_no
    2: string attending_doctor_id
    3: string responsible_nursing_resource
    4: string nursing_level
    5: string condition_level
    6: string chief_complaint
    7: string admission_diagnosis
    8: i64 effective_admitted_at_ms
    9: string reason
    10: i64 expected_version
    11: string request_id
    12: string doctor_id
}

struct AdmitPreAdmissionResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
    3: PreAdmissionDTO pre_admission
}

struct BedWaitlistDTO {
    1: string waitlist_id
    2: string pre_admission_no
    3: string patient_id
    4: string ward_id
    5: string priority
    6: string status
    7: i64 enqueued_at_ms
    8: i64 expires_at_ms
    9: i64 ended_at_ms
}

struct ListBedWaitlistReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedWaitlistResp {
    1: base.BaseResp base
    2: list<BedWaitlistDTO> entries
}

struct BedCleaningTaskDTO {
    1: string task_id
    2: string bed_id
    3: string ward_id
    4: string encounter_no
    5: string status
    6: string priority
    7: string reason
    8: i64 requested_at_ms
    9: i64 due_at_ms
    10: string started_by
    11: i64 started_at_ms
    12: string completed_by
    13: i64 completed_at_ms
    14: i64 version
}

struct ListBedCleaningTasksReq {
    1: string ward_id
    2: string status
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedCleaningTasksResp {
    1: base.BaseResp base
    2: list<BedCleaningTaskDTO> tasks
}

struct CompleteBedCleaningReq {
    1: string task_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CompleteBedCleaningResp {
    1: base.BaseResp base
    2: BedCleaningTaskDTO task
    3: BedDTO bed
}

struct BedOccupancyDTO {
    1: string occupancy_id
    2: string encounter_no
    3: string bed_id
    4: i64 started_at_ms
    5: i64 ended_at_ms
    6: string reason
    7: string actor_id
    8: string request_id
}

struct ListBedOccupancyHistoryReq {
    1: string bed_id
    2: string encounter_no
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListBedOccupancyHistoryResp {
    1: base.BaseResp base
    2: list<BedOccupancyDTO> occupancies
}

struct NurseStationDTO {
    1: string nurse_station_id
    2: string ward_id
    3: string name
    4: bool enabled
    5: bool demo
    6: i64 created_at_ms
    7: i64 updated_at_ms
}

struct CreateNurseStationReq {
    1: string ward_id
    2: string name
    3: bool demo
    4: string request_id
    5: string operator_id
}

struct CreateNurseStationResp {
    1: base.BaseResp base
    2: NurseStationDTO nurse_station
}

struct ListNurseStationsReq {
    1: string ward_id
    2: bool include_disabled
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListNurseStationsResp {
    1: base.BaseResp base
    2: list<NurseStationDTO> nurse_stations
}

struct AssignBedNurseStationReq {
    1: string bed_id
    2: string nurse_station_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct AssignBedNurseStationResp {
    1: base.BaseResp base
    2: BedDTO bed
}

struct StaffCredentialDTO {
    1: string credential_id
    2: string staff_id
    3: string staff_kind
    4: string job_role
    5: string professional_title
    6: string nursing_level
    7: string status
    8: list<string> permissions
    9: i64 valid_from_ms
    10: i64 valid_until_ms
    11: i64 version
    12: string reason
    13: i64 updated_at_ms
}

struct UpsertStaffCredentialReq {
    1: string target_staff_id
    2: string staff_kind
    3: string job_role
    4: string professional_title
    5: string nursing_level
    6: string status
    7: list<string> permissions
    8: i64 valid_from_ms
    9: i64 valid_until_ms
    10: string reason
    11: string request_id
    12: string operator_id
}

struct UpsertStaffCredentialResp {
    1: base.BaseResp base
    2: StaffCredentialDTO credential
}

struct GetStaffAuthorizationReq {
    1: string target_staff_id
    2: string staff_kind
    3: string ward_id
    4: string action
    5: i64 at_ms
    6: string operator_id
}

struct GetStaffAuthorizationResp {
    1: base.BaseResp base
    2: bool allowed
    3: list<string> reasons
    4: StaffCredentialDTO credential
}

struct CoverageAssignmentDTO {
    1: string coverage_id
    2: string staff_id
    3: string staff_kind
    4: string ward_id
    5: string nurse_station_id
    6: string coverage_role
    7: list<string> scopes
    8: i64 valid_from_ms
    9: i64 valid_until_ms
    10: string status
    11: string reason
    12: i64 version
    13: i64 updated_at_ms
}

struct CreateCoverageAssignmentReq {
    1: string staff_id
    2: string staff_kind
    3: string ward_id
    4: string nurse_station_id
    5: string coverage_role
    6: list<string> scopes
    7: i64 valid_from_ms
    8: i64 valid_until_ms
    9: string reason
    10: string request_id
    11: string operator_id
}

struct CreateCoverageAssignmentResp {
    1: base.BaseResp base
    2: CoverageAssignmentDTO coverage
}

struct CancelCoverageAssignmentReq {
    1: string coverage_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct CancelCoverageAssignmentResp {
    1: base.BaseResp base
    2: CoverageAssignmentDTO coverage
}

struct ListCoverageAssignmentsReq {
    1: string staff_id
    2: string ward_id
    3: string status
    4: string operator_id
    5: i32 limit
    6: i32 offset
}

struct ListCoverageAssignmentsResp {
    1: base.BaseResp base
    2: list<CoverageAssignmentDTO> assignments
}

struct WardStandardDTO {
    1: string standard_id
    2: string ward_id
    3: i64 standard_version
    4: string ward_type
    5: string status
    6: list<string> supported_care_levels
    7: string config_json
    8: i64 effective_from_ms
    9: i64 effective_until_ms
    10: string published_by
    11: i64 published_at_ms
    12: i64 version
    13: string reason
    14: i64 updated_at_ms
}

struct CreateWardStandardReq {
    1: string ward_id
    2: string ward_type
    3: list<string> supported_care_levels
    4: string config_json
    5: i64 effective_from_ms
    6: string reason
    7: string request_id
    8: string operator_id
}

struct CreateWardStandardResp {
    1: base.BaseResp base
    2: WardStandardDTO standard
}

struct PublishWardStandardReq {
    1: string standard_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct PublishWardStandardResp {
    1: base.BaseResp base
    2: WardStandardDTO standard
}

struct ListWardStandardsReq {
    1: string ward_id
    2: string status
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListWardStandardsResp {
    1: base.BaseResp base
    2: list<WardStandardDTO> standards
}

struct WardStandardImpactDTO {
    1: string standard_id
    2: string ward_id
    3: i32 active_encounters
    4: i32 active_nursing_tasks
    5: i32 active_charges
    6: i64 estimated_impact_amount_cents
    7: string impact_json
}

struct PreviewWardStandardImpactReq {
    1: string standard_id
    2: string operator_id
}

struct PreviewWardStandardImpactResp {
    1: base.BaseResp base
    2: WardStandardImpactDTO impact
}

struct MigrateInpatientWardStandardReq {
    1: string encounter_no
    2: string standard_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct MigrateInpatientWardStandardResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
}

struct NursingLevelDTO {
    1: string level_order_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nursing_level
    6: string basis
    7: i64 effective_from_ms
    8: i64 effective_until_ms
    9: string standard_id
    10: string ordered_by
    11: i64 version
    12: i64 created_at_ms
}

struct SetPatientNursingLevelReq {
    1: string encounter_no
    2: string nursing_level
    3: string basis
    4: i64 effective_from_ms
    5: i64 expected_version
    6: string reason
    7: string request_id
    8: string doctor_id
}

struct SetPatientNursingLevelResp {
    1: base.BaseResp base
    2: NursingLevelDTO level
}

struct ListPatientNursingLevelsReq {
    1: string encounter_no
    2: bool include_history
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListPatientNursingLevelsResp {
    1: base.BaseResp base
    2: list<NursingLevelDTO> levels
}

struct NursingTaskDTO {
    1: string task_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string task_type
    7: string title
    8: string requirements
    9: string priority
    10: i64 planned_at_ms
    11: i64 due_at_ms
    12: string assigned_staff_id
    13: string status
    14: string result_json
    15: bool abnormal
    16: bool double_check_required
    17: string primary_staff_id
    18: string checker_staff_id
    19: i64 completed_at_ms
    20: i64 version
    21: bool demo
    22: string source_type
    23: string source_id
    24: i64 source_version
}

struct CreateNursingTaskReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string task_type
    4: string title
    5: string requirements
    6: string priority
    7: i64 planned_at_ms
    8: i64 due_at_ms
    9: string assigned_staff_id
    10: bool double_check_required
    11: bool demo
    12: string request_id
    13: string doctor_id
}

struct CreateNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct AssignNursingTaskReq {
    1: string task_id
    2: string assigned_staff_id
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct AssignNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct CompleteNursingTaskReq {
    1: string task_id
    2: string outcome
    3: string result_json
    4: bool abnormal
    5: bool double_check_required
    6: string checker_staff_id
    7: i64 expected_version
    8: string reason
    9: string request_id
    10: string doctor_id
}

struct CompleteNursingTaskResp {
    1: base.BaseResp base
    2: NursingTaskDTO task
}

struct ListNursingTasksReq {
    1: string encounter_no
    2: string ward_id
    3: string nurse_station_id
    4: string assigned_staff_id
    5: string status
    6: string task_type
    7: string doctor_id
    8: i32 limit
    9: i32 offset
}

struct ListNursingTasksResp {
    1: base.BaseResp base
    2: list<NursingTaskDTO> tasks
}

struct ClinicalHandoverDTO {
    1: string handover_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string shift_code
    7: string from_staff_id
    8: string to_staff_id
    9: string status
    10: string snapshot_json
    11: string handover_note
    12: i64 acknowledged_at_ms
    13: i64 version
    14: i64 created_at_ms
}

struct CreateClinicalHandoverReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string shift_code
    4: string to_staff_id
    5: string handover_note
    6: string request_id
    7: string doctor_id
}

struct CreateClinicalHandoverResp {
    1: base.BaseResp base
    2: ClinicalHandoverDTO handover
}

struct AcknowledgeClinicalHandoverReq {
    1: string handover_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string operator_id
}

struct AcknowledgeClinicalHandoverResp {
    1: base.BaseResp base
    2: ClinicalHandoverDTO handover
}

struct ListClinicalHandoversReq {
    1: string encounter_no
    2: string ward_id
    3: string nurse_station_id
    4: string to_staff_id
    5: string status
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct ListClinicalHandoversResp {
    1: base.BaseResp base
    2: list<ClinicalHandoverDTO> handovers
}

struct WardShiftDTO {
    1: string shift_id
    2: string ward_id
    3: string shift_type
    4: string coverage_scope
    5: string primary_staff_id
    6: string backup_staff_id
    7: string escalation_staff_id
    8: i64 starts_at_ms
    9: i64 ends_at_ms
    10: string status
    11: i64 version
    12: string reason
    13: i64 created_at_ms
}

struct CreateWardShiftReq {
    1: string ward_id
    2: string shift_type
    3: string coverage_scope
    4: string primary_staff_id
    5: string backup_staff_id
    6: string escalation_staff_id
    7: i64 starts_at_ms
    8: i64 ends_at_ms
    9: string reason
    10: string request_id
    11: string operator_id
}

struct CreateWardShiftResp {
    1: base.BaseResp base
    2: WardShiftDTO shift
}

struct SetWardShiftPublishedReq {
    1: string shift_id
    2: bool published
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string operator_id
}

struct SetWardShiftPublishedResp {
    1: base.BaseResp base
    2: WardShiftDTO shift
}

struct ListWardShiftsReq {
    1: string ward_id
    2: string status
    3: i64 from_ms
    4: i64 to_ms
    5: string operator_id
    6: i32 limit
    7: i32 offset
}

struct ListWardShiftsResp {
    1: base.BaseResp base
    2: list<WardShiftDTO> shifts
}

struct AttendingDoctorChangeDTO {
    1: string change_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string from_doctor_id
    6: string to_doctor_id
    7: i64 effective_at_ms
    8: string reason
    9: string pending_items_json
    10: string status
    11: i64 accepted_at_ms
    12: i64 version
}

struct ChangeAttendingDoctorReq {
    1: string encounter_no
    2: string to_doctor_id
    3: i64 effective_at_ms
    4: string pending_items_json
    5: string reason
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct ChangeAttendingDoctorResp {
    1: base.BaseResp base
    2: AttendingDoctorChangeDTO change
    3: EncounterDTO encounter
}

struct AcceptAttendingDoctorChangeReq {
    1: string change_id
    2: i64 expected_version
    3: string request_id
    4: string doctor_id
}

struct AcceptAttendingDoctorChangeResp {
    1: base.BaseResp base
    2: AttendingDoctorChangeDTO change
}

struct NurseStationPatientDTO {
    1: string encounter_no
    2: string patient_id
    3: string display_name
    4: string gender
    5: i32 age
    6: string ward_id
    7: string bed_id
    8: string nurse_station_id
    9: string attending_doctor_id
    10: string nursing_level
    11: i64 admitted_at_ms
    12: string isolation_kind
    13: list<string> risk_summary
}

struct NurseStationBoardDTO {
    1: string nurse_station_id
    2: string ward_id
    3: i64 generated_at_ms
    4: list<NurseStationPatientDTO> patients
    5: list<BedDTO> beds
    6: list<NursingTaskDTO> tasks
    7: list<ClinicalHandoverDTO> handovers
    8: list<string> alerts
}

struct GetNurseStationBoardReq {
    1: string nurse_station_id
    2: string operator_id
    3: i32 task_limit
}

struct GetNurseStationBoardResp {
    1: base.BaseResp base
    2: NurseStationBoardDTO board
}

struct InpatientRecordDTO {
    1: string record_id
    2: string resource_type
    3: string business_no
    4: string encounter_no
    5: string patient_id
    6: string ward_id
    7: string status
    8: i64 version
    9: string priority
    10: string source_type
    11: string source_id
    12: i64 effective_at_ms
    13: i64 amount_cents
    14: string data_json
    15: i64 created_at_ms
    16: i64 updated_at_ms
}

struct CreateInpatientRecordReq {
    1: string resource_type
    2: string business_no
    3: string encounter_no
    4: string priority
    5: string source_type
    6: string source_id
    7: i64 effective_at_ms
    8: i64 amount_cents
    9: string data_json
    10: string request_id
    11: string doctor_id
}

struct CreateInpatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct TransitionInpatientRecordReq {
    1: string record_id
    2: string action
    3: i64 expected_version
    4: string reason
    5: string data_json
    6: string secondary_actor_id
    7: i64 effective_at_ms
    8: string request_id
    9: string doctor_id
}

struct TransitionInpatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct ListInpatientRecordsReq {
    1: string encounter_no
    2: string patient_id
    3: string ward_id
    4: string resource_type
    5: string status
    6: string doctor_id
    7: i32 limit
    8: i32 offset
}

struct ListInpatientRecordsResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct InpatientObservationDTO {
    1: string observation_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string category
    7: string code
    8: double numeric_value
    9: bool has_numeric_value
    10: string unit
    11: i64 measured_at_ms
    12: i64 recorded_at_ms
    13: bool abnormal
    14: string risk_level
    15: string data_json
    16: string recorded_by
}

struct RecordInpatientObservationReq {
    1: string encounter_no
    2: string nurse_station_id
    3: string category
    4: string code
    5: double numeric_value
    6: bool has_numeric_value
    7: string unit
    8: i64 measured_at_ms
    9: bool abnormal
    10: string risk_level
    11: string data_json
    12: string request_id
    13: string doctor_id
}

struct RecordInpatientObservationResp {
    1: base.BaseResp base
    2: InpatientObservationDTO observation
}

struct InpatientObservationInput {
    1: string category
    2: string code
    3: double numeric_value
    4: bool has_numeric_value
    5: string unit
    6: i64 measured_at_ms
    7: bool abnormal
    8: string risk_level
    9: string data_json
}

struct RecordInpatientObservationBatchReq {
    1: string encounter_no
    2: string nurse_station_id
    3: list<InpatientObservationInput> observations
    4: string request_id
    5: string doctor_id
}

struct RecordInpatientObservationBatchResp {
    1: base.BaseResp base
    2: list<InpatientObservationDTO> observations
}

struct ListInpatientObservationsReq {
    1: string encounter_no
    2: string category
    3: string code
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListInpatientObservationsResp {
    1: base.BaseResp base
    2: list<InpatientObservationDTO> observations
}

struct GetInpatientFluidBalanceReq {
    1: string encounter_no
    2: i64 from_ms
    3: i64 to_ms
    4: string doctor_id
}

struct GetInpatientFluidBalanceResp {
    1: base.BaseResp base
    2: i64 intake_ml
    3: i64 output_ml
    4: i64 balance_ml
    5: i32 entry_count
    6: bool truncated
    7: string daily_json
}

struct CalculateInpatientEarlyWarningScoreReq {
    1: string encounter_no
    2: i64 at_ms
    3: string request_id
    4: string doctor_id
}

struct CalculateInpatientEarlyWarningScoreResp {
    1: base.BaseResp base
    2: i32 total_score
    3: string risk_level
    4: string components_json
    5: string task_id
}

struct PatientInpatientPortalDTO {
    1: string patient_id
    2: optional EncounterDTO active_encounter
    3: list<EncounterDTO> encounters
    4: list<PreAdmissionDTO> pre_admissions
    5: list<NursingLevelDTO> nursing_levels
    6: list<InpatientRecordDTO> records
    7: list<InpatientObservationDTO> observations
    8: i64 generated_at_ms
    9: list<ClinicalResultDTO> clinical_results
}

struct GetPatientInpatientPortalReq {
    1: string patient_id
}

struct GetPatientInpatientPortalResp {
    1: base.BaseResp base
    2: PatientInpatientPortalDTO portal
}

struct ListPatientInpatientRecordsReq {
    1: string patient_id
    2: string encounter_no
    3: string resource_type
    4: i32 limit
    5: i32 offset
}

struct ListPatientInpatientRecordsResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct RespondPatientRecordReq {
    1: string patient_id
    2: string record_id
    3: string action
    4: string reason
    5: string request_id
}

struct RespondPatientRecordResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct SubmitPatientRequestReq {
    1: string patient_id
    2: string encounter_no
    3: string request_type
    4: string title
    5: string data_json
    6: string request_id
}

struct SubmitPatientRequestResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
}

struct DualControlApprovalDTO {
    1: string approval_id
    2: string action
    3: string resource_type
    4: string resource_id
    5: string payload_hash
    6: string status
    7: string requested_by
    8: string decided_by
    9: string request_reason
    10: string decision_reason
    11: i64 version
    12: i64 created_at_ms
    13: i64 decided_at_ms
    14: i64 applied_at_ms
    15: i64 expires_at_ms
    16: string application_request_id
    17: string ward_id
}

struct CreateDualControlApprovalReq {
    1: string action
    2: string resource_type
    3: string resource_id
    4: string payload_json
    5: string reason
    6: string request_id
    7: string operator_id
    8: string ward_id
}

struct CreateDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct DecideDualControlApprovalReq {
    1: string approval_id
    2: i64 expected_version
    3: string decision
    4: string reason
    5: string request_id
    6: string operator_id
}

struct DecideDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct VerifyDualControlApprovalReq {
    1: string approval_id
    2: string action
    3: string resource_type
    4: string resource_id
    5: string payload_json
    6: string operator_id
    7: string request_id
}

struct VerifyDualControlApprovalResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct MarkDualControlApprovalAppliedReq {
    1: string approval_id
    2: string request_id
    3: string operator_id
}

struct MarkDualControlApprovalAppliedResp {
    1: base.BaseResp base
    2: DualControlApprovalDTO approval
}

struct InpatientPriceRuleDTO {
    1: string price_record_id
    2: string item_code
    3: string category
    4: string billing_mode
    5: i64 unit_price_cents
    6: string charge_trigger
    7: string department
    8: string ward_id
    9: string bed_class
    10: string nursing_level
    11: string doctor_title
    12: i64 effective_from_ms
    13: i64 effective_until_ms
    14: string status
    15: i64 version
    16: string created_by
    17: i64 created_at_ms
    18: string approved_by
    19: list<string> included_item_codes
    20: bool admission_day_charge
    21: bool discharge_day_charge
    22: bool transfer_day_charge
    23: string partial_day_mode
    24: bool auto_bill
}

struct CreateInpatientPriceRuleReq {
    1: string item_code
    2: string category
    3: string billing_mode
    4: i64 unit_price_cents
    5: string charge_trigger
    6: string department
    7: string ward_id
    8: string bed_class
    9: string nursing_level
    10: string doctor_title
    11: i64 effective_from_ms
    12: i64 effective_until_ms
    13: string request_id
    14: string operator_id
    15: string approved_by
    16: list<string> included_item_codes
    17: string approval_id
    18: bool admission_day_charge
    19: bool discharge_day_charge
    20: bool transfer_day_charge
    21: string partial_day_mode
    22: bool auto_bill
}

struct CreateInpatientPriceRuleResp {
    1: base.BaseResp base
    2: InpatientPriceRuleDTO rule
}

struct InpatientChargeDTO {
    1: string charge_id
    2: string encounter_no
    3: string patient_id
    4: string source_type
    5: string source_id
    6: string item_code
    7: string category
    8: string billing_mode
    9: i64 quantity
    10: i64 unit_price_cents
    11: i64 amount_cents
    12: string price_record_id
    13: i64 price_version
    14: string charge_trigger
    15: string status
    16: i64 effective_at_ms
    17: string created_by
    18: i64 created_at_ms
}

struct CreateInpatientChargeReq {
    1: string encounter_no
    2: string source_type
    3: string source_id
    4: string item_code
    5: string charge_trigger
    6: i32 quantity
    7: i64 effective_at_ms
    8: string request_id
    9: string operator_id
}

struct CreateInpatientChargeResp {
    1: base.BaseResp base
    2: InpatientChargeDTO charge
}

struct InpatientSettlementDTO {
    1: string settlement_id
    2: string encounter_no
    3: string patient_id
    4: i64 version
    5: i64 total_charge_cents
    6: i64 paid_cents
    7: i64 refunded_cents
    8: i64 net_due_cents
    9: string status
    10: string billing_order_no
    11: string snapshot_json
    12: i64 created_at_ms
    13: i64 updated_at_ms
}

struct InpatientBillingOrderDTO {
    1: string order_no
    2: string session_id
    3: i64 total_amount_cents
    4: i64 balance_paid_cents
    5: i64 channel_paid_cents
    6: string status
    7: i64 paid_at_ms
    8: i64 created_at_ms
    9: string order_type
    10: string external_ref
}

struct ListInpatientBillingReq {
    1: string patient_id
    2: string encounter_no
    3: i32 limit
    4: i32 offset
}

struct InpatientChargeAdjustmentDTO {
    1: string adjustment_id
    2: string encounter_no
    3: string patient_id
    4: string charge_id
    5: string adjustment_type
    6: i64 adjustment_value
    7: i64 original_amount_cents
    8: i64 adjustment_cents
    9: i64 final_amount_cents
    10: string status
    11: string reason
    12: string evidence_json
    13: string approval_id
    14: string requested_by
    15: string approved_by
    16: i64 created_at_ms
}

struct CreateInpatientChargeAdjustmentReq {
    1: string encounter_no
    2: string charge_id
    3: string adjustment_type
    4: i64 adjustment_value
    5: string reason
    6: string evidence_json
    7: string approval_id
    8: string request_id
    9: string operator_id
}

struct CreateInpatientChargeAdjustmentResp {
    1: base.BaseResp base
    2: InpatientChargeAdjustmentDTO adjustment
}

struct ListInpatientBillingResp {
    1: base.BaseResp base
    2: list<InpatientChargeDTO> charges
    3: list<InpatientSettlementDTO> settlements
    4: list<InpatientBillingOrderDTO> orders
    5: list<InpatientChargeAdjustmentDTO> adjustments
}

struct ClinicalResultDTO {
    1: string result_id
    2: string result_no
    3: i32 report_version
    4: string encounter_no
    5: string patient_id
    6: string request_record_id
    7: string request_business_no
    8: string result_kind
    9: string status
    10: string source_system
    11: string source_result_id
    12: string source_version
    13: string summary
    14: string content_json
    15: bool critical
    16: string critical_record_id
    17: i64 published_at_ms
    18: i64 created_at_ms
}

struct PublishClinicalResultReq {
    1: string result_no
    2: string request_record_id
    3: string result_kind
    4: string source_system
    5: string source_result_id
    6: string source_version
    7: string summary
    8: string content_json
    9: bool critical
    10: i64 published_at_ms
    11: string request_id
    12: string operator_id
}

struct PublishClinicalResultResp {
    1: base.BaseResp base
    2: ClinicalResultDTO clinical_result
}

struct ListClinicalResultsReq {
    1: string encounter_no
    2: string request_record_id
    3: bool include_superseded
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListClinicalResultsResp {
    1: base.BaseResp base
    2: list<ClinicalResultDTO> results
}

struct DispenseInpatientMedicationReq {
    1: string order_record_id
    2: string request_id
    3: string operator_id
}

struct DispenseInpatientMedicationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO dispense
}

struct ResolveInpatientPriceReq {
    1: string encounter_no
    2: string item_code
    3: string charge_trigger
    4: i32 quantity
    5: i64 at_ms
    6: string operator_id
}

struct ResolveInpatientPriceResp {
    1: base.BaseResp base
    2: string price_record_id
    3: string item_code
    4: string category
    5: string billing_mode
    6: i64 unit_price_cents
    7: i64 total_price_cents
    8: string explanation_json
}

struct CreateAutomaticInpatientChargeReq {
    1: string encounter_no
    2: string source_type
    3: string source_id
    4: string item_code
    5: string charge_trigger
    6: i32 quantity
    7: i64 effective_at_ms
    8: string request_id
    9: string operator_id
}

struct CreateAutomaticInpatientChargeResp {
    1: base.BaseResp base
    2: InpatientRecordDTO charge
}

struct CreateInpatientSettlementReq {
    1: string encounter_no
    2: string request_id
    3: string operator_id
    4: bool disable_auto_deduct = false
}

struct CreateInpatientSettlementResp {
    1: base.BaseResp base
    2: InpatientRecordDTO settlement
    3: InpatientSettlementDTO detail
}

struct CreateInpatientFinancialTransactionReq {
    1: string source_record_id
    2: string transaction_type
    3: i64 amount_cents
    4: string channel
    5: string reason
    6: string external_transaction_id
    7: string secondary_actor_id
    8: string request_id
    9: string operator_id
}

struct CreateInpatientFinancialTransactionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transaction
}

struct CompleteInpatientFinancialTransactionReq {
    1: string transaction_record_id
    2: string action
    3: string external_transaction_id
    4: string reason
    5: string request_id
    6: string operator_id
}

struct CompleteInpatientFinancialTransactionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transaction
}

struct RefundInpatientBillingOrderReq {
    1: string billing_order_no
    2: string patient_id
    3: string encounter_no
    4: string reason
    5: string secondary_actor_id
    6: string request_id
    7: string operator_id
    8: string approval_id
}

struct RefundInpatientBillingOrderResp {
    1: base.BaseResp base
    2: string billing_order_no
    3: string status
    4: i64 refunded_cents
    5: i64 current_balance_cents
}

struct CreateInpatientVerbalOrderReq {
    1: string encounter_no
    2: string ordered_doctor_id
    3: string urgency
    4: string reason
    5: i64 confirmation_due_at_ms
    6: string data_json
    7: string request_id
    8: string doctor_id
}

struct CreateInpatientVerbalOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO order
}

struct ConfirmInpatientVerbalOrderReq {
    1: string record_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ConfirmInpatientVerbalOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO order
}

struct CreateInpatientMedicationReconciliationReq {
    1: string encounter_no
    2: string items_json
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct CreateInpatientMedicationReconciliationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO reconciliation
}

struct ConfirmInpatientMedicationReconciliationReq {
    1: string record_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string doctor_id
}

struct ConfirmInpatientMedicationReconciliationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO reconciliation
}

struct ReviewInpatientMedicationOrderReq {
    1: string order_record_id
    2: string decision
    3: string opinion
    4: string reason
    5: string request_id
    6: string operator_id
}

struct ReviewInpatientMedicationOrderResp {
    1: base.BaseResp base
    2: InpatientRecordDTO review
    3: InpatientRecordDTO order
}

struct ReturnInpatientMedicationReq {
    1: string dispense_record_id
    2: i32 quantity
    3: string reason
    4: string data_json
    5: string request_id
    6: string operator_id
}

struct ReturnInpatientMedicationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO return_record
}

struct CreateInpatientOrderSetTemplateReq {
    1: string name
    2: string items_json
    3: string request_id
    4: string doctor_id
}

struct CreateInpatientOrderSetTemplateResp {
    1: base.BaseResp base
    2: InpatientRecordDTO template
}

struct ApplyInpatientOrderSetReq {
    1: string encounter_no
    2: string template_record_id
    3: string request_id
    4: string doctor_id
}

struct ApplyInpatientOrderSetResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> records
}

struct ListConsumableUsageReq {
    1: string patient_id
    2: string batch_no
    3: string serial_no
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListConsumableUsageResp {
    1: base.BaseResp base
    2: list<InpatientRecordDTO> usages
}

struct RecallConsumableBatchReq {
    1: string batch_no
    2: string reason
    3: string request_id
    4: string operator_id
}

struct RecallConsumableBatchResp {
    1: base.BaseResp base
    2: i32 affected_count
    3: list<string> follow_up_record_ids
}

struct InpatientWorkloadRowDTO {
    1: string staff_id
    2: string role
    3: string ward_id
    4: string nurse_station_id
    5: string shift_type
    6: string metric
    7: string dataset
    8: i64 event_count
    9: i64 total_minutes
    10: list<string> source_ids
}

struct QueryInpatientWorkloadReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct QueryInpatientWorkloadResp {
    1: base.BaseResp base
    2: list<InpatientWorkloadRowDTO> rows
    3: i64 generated_at_ms
}

struct CreateInpatientWorkloadSnapshotReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string request_id
    7: string operator_id
}

struct InpatientWorkloadSnapshotDTO {
    1: string snapshot_id
    2: i64 from_ms
    3: i64 to_ms
    4: string dataset
    5: string ward_id
    6: string staff_id
    7: string rule_version
    8: string rows_json
    9: i64 source_event_count
    10: string snapshot_hash
    11: i64 generated_at_ms
}

struct CreateInpatientWorkloadSnapshotResp {
    1: base.BaseResp base
    2: InpatientWorkloadSnapshotDTO snapshot
}

struct ListInpatientWorkloadSnapshotsReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string dataset
    5: string operator_id
    6: i32 limit
    7: i32 offset
}

struct ListInpatientWorkloadSnapshotsResp {
    1: base.BaseResp base
    2: list<InpatientWorkloadSnapshotDTO> snapshots
}

struct ExportInpatientWorkloadCsvReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string ward_id
    4: string staff_id
    5: string dataset
    6: string operator_id
}

struct ExportInpatientWorkloadCsvResp {
    1: base.BaseResp base
    2: string file_name
    3: string content_type
    4: string content
}

struct ReportInpatientSafetyIncidentReq {
    1: string incident_type
    2: string encounter_no
    3: string category
    4: string severity
    5: i64 occurred_at_ms
    6: i64 discovered_at_ms
    7: string reporter_id
    8: string description
    9: string immediate_action
    10: string related_record_id
    11: string request_id
    12: string operator_id
}

struct ReportInpatientSafetyIncidentResp {
    1: base.BaseResp base
    2: InpatientRecordDTO incident
}

struct InvestigateInpatientSafetyIncidentReq {
    1: string record_id
    2: string investigation
    3: string root_cause
    4: list<string> corrective_actions
    5: i64 due_at_ms
    6: string secondary_actor_id
    7: string request_id
    8: string operator_id
}

struct InvestigateInpatientSafetyIncidentResp {
    1: base.BaseResp base
    2: InpatientRecordDTO incident
    3: list<string> follow_up_record_ids
}

struct InpatientNotificationDTO {
    1: string notification_id
    2: string recipient_id
    3: string recipient_role
    4: string ward_id
    5: string encounter_no
    6: string patient_id
    7: string source_type
    8: string source_id
    9: string title
    10: string severity
    11: string status
    12: i64 due_at_ms
    13: string data_json
    14: i64 version
    15: i64 created_at_ms
    16: i64 acknowledged_at_ms
}

struct ListInpatientNotificationsReq {
    1: string ward_id
    2: string status
    3: string actor_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientNotificationsResp {
    1: base.BaseResp base
    2: list<InpatientNotificationDTO> notifications
}

struct AcknowledgeInpatientNotificationReq {
    1: string notification_id
    2: i64 expected_version
    3: string reason
    4: string request_id
    5: string actor_id
}

struct AcknowledgeInpatientNotificationResp {
    1: base.BaseResp base
    2: InpatientNotificationDTO notification
}

struct CreateInpatientConsultationReq {
    1: string encounter_no
    2: string target_department
    3: string target_doctor_id
    4: string purpose
    5: string urgency
    6: string patient_summary
    7: string key_results_json
    8: i64 expected_due_at_ms
    9: string request_id
    10: string doctor_id
}

struct CreateInpatientConsultationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO consultation
}

struct TransitionInpatientConsultationReq {
    1: string record_id
    2: string action
    3: string assigned_doctor_id
    4: string opinion
    5: string reason
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct TransitionInpatientConsultationResp {
    1: base.BaseResp base
    2: InpatientRecordDTO consultation
}

struct CreateInpatientMDTReq {
    1: string encounter_no
    2: string team_name
    3: list<string> member_ids
    4: string purpose
    5: string patient_summary
    6: i64 planned_at_ms
    7: string request_id
    8: string doctor_id
}

struct CreateInpatientMDTResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct AppendInpatientMDTOpinionReq {
    1: string record_id
    2: string opinion
    3: string recommendation
    4: i64 expected_version
    5: string request_id
    6: string doctor_id
}

struct AppendInpatientMDTOpinionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct CloseInpatientMDTReq {
    1: string record_id
    2: string common_opinion
    3: list<string> followup_items
    4: string reason
    5: i64 expected_version
    6: string request_id
    7: string doctor_id
}

struct CloseInpatientMDTResp {
    1: base.BaseResp base
    2: InpatientRecordDTO mdt
}

struct CreateInpatientSurgeryReq {
    1: string encounter_no
    2: string procedure_name
    3: string site
    4: string side
    5: string lead_surgeon_id
    6: list<string> assistant_ids
    7: string anesthesia_method
    8: string urgency
    9: i64 planned_at_ms
    10: string preparation_json
    11: string reason
    12: string request_id
    13: string doctor_id
}

struct CreateInpatientSurgeryResp {
    1: base.BaseResp base
    2: InpatientRecordDTO surgery
}

struct TransitionInpatientSurgeryReq {
    1: string record_id
    2: string action
    3: i64 planned_at_ms
    4: string reason
    5: string data_json
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
    9: string secondary_actor_id
}

struct TransitionInpatientSurgeryResp {
    1: base.BaseResp base
    2: InpatientRecordDTO surgery
}

struct CreateInpatientTransfusionReq {
    1: string encounter_no
    2: string blood_type
    3: string product_type
    4: i32 quantity
    5: bool crossmatch_required
    6: string urgency
    7: string indication
    8: i64 expected_due_at_ms
    9: string request_id
    10: string doctor_id
}

struct CreateInpatientTransfusionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct TransitionInpatientTransfusionReq {
    1: string record_id
    2: string action
    3: string blood_bag_no
    4: i32 quantity
    5: string data_json
    6: string reason
    7: i64 expected_version
    8: string request_id
    9: string doctor_id
    10: string secondary_actor_id
}

struct TransitionInpatientTransfusionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct AppendInpatientTransfusionProcessReq {
    1: string record_id
    2: i64 observed_at_ms
    3: double infusion_rate_ml_min
    4: string vital_signs_json
    5: double remaining_volume_ml
    6: string content
    7: i64 expected_version
    8: string request_id
    9: string doctor_id
}

struct AppendInpatientTransfusionProcessResp {
    1: base.BaseResp base
    2: InpatientRecordDTO transfusion
}

struct EmitInpatientDemoAdapterEventReq {
    1: string event_kind
    2: string record_id
    3: string source_delivery_id
    4: i64 occurred_at_ms
    5: i64 expected_version
    6: string payload_json
    7: string request_id
    8: string operator_id
}

struct EmitInpatientDemoAdapterEventResp {
    1: base.BaseResp base
    2: InpatientRecordDTO record
    3: ClinicalResultDTO clinical_result
    4: bool demo
    5: string evidence_boundary
}

struct InpatientScaleRuleDTO {
    1: string rule_id
    2: string scale_type
    3: string version
    4: string status
    5: string config_json
    6: string config_hash
    7: string created_by
    8: i64 created_at_ms
    9: string retired_by
    10: i64 retired_at_ms
}

struct CreateInpatientScaleRuleReq {
    1: string scale_type
    2: string version
    3: string config_json
    4: string request_id
    5: string operator_id
}

struct CreateInpatientScaleRuleResp {
    1: base.BaseResp base
    2: InpatientScaleRuleDTO rule
}

struct RetireInpatientScaleRuleReq {
    1: string rule_id
    2: string reason
    3: string request_id
    4: string operator_id
}

struct RetireInpatientScaleRuleResp {
    1: base.BaseResp base
    2: InpatientScaleRuleDTO rule
}

struct ListInpatientScaleRulesReq {
    1: string scale_type
    2: bool include_retired
    3: string operator_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientScaleRulesResp {
    1: base.BaseResp base
    2: list<InpatientScaleRuleDTO> rules
}

struct InpatientAuditEventDTO {
    1: string audit_id
    2: string actor_id
    3: string action
    4: string resource_type
    5: string resource_id
    6: string request_id
    7: string details_json
    8: i64 created_at_ms
}

struct ListInpatientAuditReq {
    1: i64 from_ms
    2: i64 to_ms
    3: string action
    4: string resource_type
    5: string resource_id
    6: string operator_id
    7: i32 limit
    8: i32 offset
}

struct ListInpatientAuditResp {
    1: base.BaseResp base
    2: list<InpatientAuditEventDTO> events
}

struct CaseRevisionDTO {
    1: string revision_id
    2: string case_no
    3: i64 version
    4: string source_type
    5: string actor_id
    6: string reason
    7: list<string> changed_fields
    8: string before_json
    9: string after_json
    10: string request_id
    11: i64 created_at_ms
}

struct ListCaseRevisionsReq {
    1: string case_no
    2: string operator_id
    3: i32 limit
    4: i32 offset
}

struct ListCaseRevisionsResp {
    1: base.BaseResp base
    2: list<CaseRevisionDTO> revisions
}

struct CalculateInpatientRiskScaleReq {
    1: string encounter_no
    2: string scale_type
    3: string scale_version
    4: string answers_json
    5: i64 measured_at_ms
    6: string request_id
    7: string doctor_id
}

struct CalculateInpatientRiskScaleResp {
    1: base.BaseResp base
    2: InpatientObservationDTO observation
    3: string total_score
    4: string risk_level
    5: list<string> task_ids
}

struct InpatientCareDeviceDTO {
    1: string device_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nurse_station_id
    6: string device_type
    7: string device_identifier
    8: string status
    9: i64 placed_at_ms
    10: string placed_by
    11: i64 last_reviewed_at_ms
    12: string last_reviewed_by
    13: i64 review_due_at_ms
    14: i64 removed_at_ms
    15: string removed_by
    16: string removal_reason
    17: i64 version
    18: string data_json
    19: i64 created_at_ms
    20: i64 updated_at_ms
}

struct PlaceInpatientCareDeviceReq {
    1: string encounter_no
    2: string device_type
    3: string device_identifier
    4: i64 placed_at_ms
    5: i64 review_due_at_ms
    6: string data_json
    7: string request_id
    8: string doctor_id
}

struct PlaceInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
    3: string task_id
}

struct ReviewInpatientCareDeviceReq {
    1: string device_id
    2: i64 expected_version
    3: i64 next_review_due_at_ms
    4: string data_json
    5: string reason
    6: string request_id
    7: string doctor_id
}

struct ReviewInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
    3: string task_id
}

struct RemoveInpatientCareDeviceReq {
    1: string device_id
    2: i64 expected_version
    3: string reason
    4: string data_json
    5: string request_id
    6: string doctor_id
}

struct RemoveInpatientCareDeviceResp {
    1: base.BaseResp base
    2: InpatientCareDeviceDTO device
}

struct ListInpatientCareDevicesReq {
    1: string encounter_no
    2: string status
    3: string device_type
    4: string doctor_id
    5: i32 limit
    6: i32 offset
}

struct ListInpatientCareDevicesResp {
    1: base.BaseResp base
    2: list<InpatientCareDeviceDTO> devices
}

struct TerminateInpatientStayReq {
    1: string encounter_no
    2: string termination_type
    3: i64 occurred_at_ms
    4: string reason
    5: string summary_json
    6: string notification_evidence_json
    7: string receiver_confirmation
    8: string secondary_actor_id
    9: string request_id
    10: string doctor_id
}

struct TerminateInpatientStayResp {
    1: base.BaseResp base
    2: EncounterDTO encounter
    3: InpatientRecordDTO record
}

struct CreateInpatientCorrectionReq {
    1: string encounter_no
    2: string correction_type
    3: string target_record_id
    4: string reason
    5: string before_json
    6: string after_json
    7: string evidence_json
    8: string secondary_actor_id
    9: string request_id
    10: string operator_id
}

struct CreateInpatientCorrectionResp {
    1: base.BaseResp base
    2: InpatientRecordDTO correction
    3: EncounterDTO encounter
}

struct CreateInpatientRescueReq {
    1: string encounter_no
    2: string reason
    3: list<string> team_ids
    4: i64 started_at_ms
    5: string initial_json
    6: string request_id
    7: string doctor_id
}

struct CreateInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct AppendInpatientRescueReq {
    1: string record_id
    2: i64 occurred_at_ms
    3: list<string> participant_ids
    4: string content_json
    5: i64 expected_version
    6: string request_id
    7: string doctor_id
}

struct AppendInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct CompleteInpatientRescueReq {
    1: string record_id
    2: i64 ended_at_ms
    3: string outcome
    4: string summary
    5: list<string> reviewer_ids
    6: i64 expected_version
    7: string request_id
    8: string doctor_id
}

struct CompleteInpatientRescueResp {
    1: base.BaseResp base
    2: InpatientRecordDTO rescue
}

struct InpatientCarePlanDTO {
    1: string care_plan_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string nursing_diagnosis
    6: string goals_json
    7: string interventions_json
    8: string status
    9: i64 effective_from_ms
    10: i64 effective_until_ms
    11: i64 version
    12: string created_by
    13: i64 created_at_ms
    14: i64 updated_at_ms
}

struct CreateInpatientCarePlanReq {
    1: string encounter_no
    2: string nursing_diagnosis
    3: string goals_json
    4: string interventions_json
    5: i64 effective_from_ms
    6: string request_id
    7: string doctor_id
}

struct CreateInpatientCarePlanResp {
    1: base.BaseResp base
    2: InpatientCarePlanDTO plan
}

struct CompleteInpatientCarePlanReq {
    1: string care_plan_id
    2: string status
    3: i64 expected_version
    4: string reason
    5: string request_id
    6: string doctor_id
}

struct CompleteInpatientCarePlanResp {
    1: base.BaseResp base
    2: InpatientCarePlanDTO plan
}

struct ListInpatientCarePlansReq {
    1: string encounter_no
    2: bool include_ended
    3: string doctor_id
    4: i32 limit
    5: i32 offset
}

struct ListInpatientCarePlansResp {
    1: base.BaseResp base
    2: list<InpatientCarePlanDTO> plans
}

struct InpatientEducationDTO {
    1: string education_id
    2: string encounter_no
    3: string patient_id
    4: string ward_id
    5: string topic
    6: string content_json
    7: string delivered_by
    8: i64 delivered_at_ms
    9: string understanding_level
    10: string patient_response_json
    11: i64 next_review_at_ms
    12: i64 created_at_ms
}

struct RecordInpatientEducationReq {
    1: string encounter_no
    2: string topic
    3: string content_json
    4: i64 delivered_at_ms
    5: string understanding_level
    6: string patient_response_json
    7: i64 next_review_at_ms
    8: string request_id
    9: string doctor_id
}

struct RecordInpatientEducationResp {
    1: base.BaseResp base
    2: InpatientEducationDTO education
}

struct ListInpatientEducationReq {
    1: string encounter_no
    2: string doctor_id
    3: i32 limit
    4: i32 offset
}

struct ListInpatientEducationResp {
    1: base.BaseResp base
    2: list<InpatientEducationDTO> records
}

struct AgentCapabilityReq {
    1: string grant_id
    2: string task_id
    3: string delegation_id
    4: string authorization_id
    5: string capability_id
    6: i32 capability_version
    7: string actor_id
    8: string actor_role
    9: string actor_hospital_id
    10: string actor_department_id
    11: string actor_ward_id
    12: string object_type
    13: string object_id
    14: i64 expected_version
    15: string plan_hash
    16: string idempotency_key
    17: i64 issued_at_ms
    18: i64 expires_at_ms
    19: string signature
    20: string input_json
    21: i64 authorization_version
    22: string nurse_station_id
    23: string assigned_staff_id
    24: string responsible_department
    25: string campus_id
    26: string shift_id
    27: string governance_id
    28: i64 governance_version
    29: string model_name
    30: string prompt_version
    31: string catalog_version
    32: string policy_version
}

struct AgentCapabilityResp {
    1: base.BaseResp base
    2: string outcome
    3: bool authoritative
    4: bool retryable
    5: string result_json
    6: string evidence_json
    7: string object_type
    8: string object_id
    9: i64 object_version
}

struct AgentCapabilityDefinitionDTO {
    1: string capability_id
    2: i32 capability_version
    3: string display_name
    4: string description
    5: list<string> actor_roles
    6: string risk_level
    7: bool reversible
    8: bool default_review_required
    9: string idempotency_scope
    10: bool enabled
    11: string input_schema_json
    12: string output_schema_json
    13: string preconditions_json
    14: string risk_rules_json
    15: string unavailable_reason
    16: string review_id
    17: string reviewed_by
    18: i64 reviewed_at_ms
    19: string published_by
    20: i64 published_at_ms
    21: i64 effective_from_ms
    22: i64 effective_until_ms
    23: string change_reason
    24: i64 row_version
    25: string governance_id
    26: i64 governance_version
}

struct ListAgentCapabilitiesReq {
    1: string actor_role
}

struct ListAgentCapabilitiesResp {
    1: base.BaseResp base
    2: list<AgentCapabilityDefinitionDTO> capabilities
}

struct AgentGovernanceApprovalDTO {
    1: string governance_id
    2: string domain
    3: string reviewer_id
    4: string decision
    5: string evidence_hash
    6: string reason
    7: string request_id
    8: i64 reviewed_at_ms
    9: i64 version
}

struct AgentCapabilityGovernanceDTO {
    1: string governance_id
    2: string capability_id
    3: i64 capability_version
    4: string hospital_id
    5: string campus_id
    6: string department_id
    7: string ward_id
    8: string nurse_station_id
    9: string shift_scope
    10: list<string> data_fields
    11: string model_name
    12: string prompt_version
    13: string catalog_version
    14: string policy_version
    15: string risk_level
    16: string state
    17: string responsible_actor_id
    18: string created_by
    19: i64 effective_from_ms
    20: i64 expires_at_ms
    21: i64 review_at_ms
    22: string metrics_json
    23: string stop_thresholds_json
    24: string request_id
    25: i64 created_at_ms
    26: i64 updated_at_ms
    27: i64 version
    28: list<AgentGovernanceApprovalDTO> approvals
}

struct CreateAgentGovernanceReq {
    1: string actor_id
    2: string governance_id
    3: string capability_id
    4: i64 capability_version
    5: string hospital_id
    6: string campus_id
    7: string department_id
    8: string ward_id
    9: string nurse_station_id
    10: string shift_scope
    11: list<string> data_fields
    12: string model_name
    13: string prompt_version
    14: string catalog_version
    15: string policy_version
    16: string risk_level
    17: string responsible_actor_id
    18: i64 effective_from_ms
    19: i64 expires_at_ms
    20: i64 review_at_ms
    21: string metrics_json
    22: string stop_thresholds_json
    23: string request_id
}

struct CreateAgentGovernanceResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct DecideAgentGovernanceApprovalReq {
    1: string reviewer_id
    2: string governance_id
    3: string domain
    4: string decision
    5: string evidence_hash
    6: string reason
    7: string request_id
}

struct DecideAgentGovernanceApprovalResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct SetAgentGovernanceStateReq {
    1: string actor_id
    2: string governance_id
    3: i64 expected_version
    4: string action
    5: string reason
    6: string request_id
}

struct SetAgentGovernanceStateResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct GetAgentGovernanceReq {
    1: string governance_id
}

struct GetAgentGovernanceResp {
    1: base.BaseResp base
    2: AgentCapabilityGovernanceDTO governance
}

struct ListAgentGovernanceReq {
    1: string capability_id
    2: string hospital_id
    3: string state
    4: i32 limit
    5: i32 offset
}

struct ListAgentGovernanceResp {
    1: base.BaseResp base
    2: list<AgentCapabilityGovernanceDTO> records
}

struct ResolveAgentGovernedCapabilityReq {
    1: string capability_id
    2: i64 capability_version
    3: string actor_role
    4: string hospital_id
    5: string campus_id
    6: string department_id
    7: string ward_id
    8: string nurse_station_id
    9: string shift_id
    10: string model_name
    11: string prompt_version
    12: string catalog_version
    13: string policy_version
    14: i64 at_ms
}

struct ResolveAgentGovernedCapabilityResp {
    1: base.BaseResp base
    2: AgentCapabilityDefinitionDTO capability
    3: AgentCapabilityGovernanceDTO governance
}

struct InpatientAdapterStatusDTO {
    1: string domain
    2: string state
    3: string version
    4: string evidence_boundary
    5: string reason
}

struct ListInpatientAdapterStatusesReq {}

struct ListInpatientAdapterStatusesResp {
    1: base.BaseResp base
    2: list<InpatientAdapterStatusDTO> adapters
}

service MedicalRecordAssistantService {
    CreateCaseResp CreateCase(1: CreateCaseReq req)
    GetCaseResp GetCase(1: GetCaseReq req)
    ListCasesResp ListCases(1: ListCasesReq req)
    UpdateCaseResp UpdateCase(1: UpdateCaseReq req)
    CreateImportCandidateResp CreateImportCandidate(1: CreateImportCandidateReq req)
    GetImportCandidateResp GetImportCandidate(1: GetImportCandidateReq req)
    AcceptImportCandidateResp AcceptImportCandidate(1: AcceptImportCandidateReq req)
    DiscardImportCandidateResp DiscardImportCandidate(1: DiscardImportCandidateReq req)
    CreatePatientMergeCandidateResp CreatePatientMergeCandidate(1: CreatePatientMergeCandidateReq req)
    DecidePatientMergeCandidateResp DecidePatientMergeCandidate(1: DecidePatientMergeCandidateReq req)
    ListPatientMergeCandidatesResp ListPatientMergeCandidates(1: ListPatientMergeCandidatesReq req)

    CreateWardResp CreateWard(1: CreateWardReq req)
    ListWardsResp ListWards(1: ListWardsReq req)
    CreateCampusResp CreateCampus(1: CreateCampusReq req)
    ListCampusesResp ListCampuses(1: ListCampusesReq req)
    CreateDepartmentResp CreateDepartment(1: CreateDepartmentReq req)
    SetDepartmentDisabledResp SetDepartmentDisabled(1: SetDepartmentDisabledReq req)
    ListDepartmentsResp ListDepartments(1: ListDepartmentsReq req)
    CreateBedResp CreateBed(1: CreateBedReq req)
    ListBedsResp ListBeds(1: ListBedsReq req)
    UpdateBedStatusResp UpdateBedStatus(1: UpdateBedStatusReq req)
    AdmitPatientResp AdmitPatient(1: AdmitPatientReq req)
    GetEncounterResp GetEncounter(1: GetEncounterReq req)
    ListEncountersResp ListEncounters(1: ListEncountersReq req)
    UpdateEncounterResp UpdateEncounter(1: UpdateEncounterReq req)
    TransferBedResp TransferBed(1: TransferBedReq req)
    DischargeEncounterResp DischargeEncounter(1: DischargeEncounterReq req)
    ListEncounterEventsResp ListEncounterEvents(1: ListEncounterEventsReq req)
    CreatePreAdmissionResp CreatePreAdmission(1: CreatePreAdmissionReq req)
    GetPreAdmissionResp GetPreAdmission(1: GetPreAdmissionReq req)
    ListPreAdmissionsResp ListPreAdmissions(1: ListPreAdmissionsReq req)
    ReservePreAdmissionBedResp ReservePreAdmissionBed(1: ReservePreAdmissionBedReq req)
    CancelPreAdmissionResp CancelPreAdmission(1: CancelPreAdmissionReq req)
    AdmitPreAdmissionResp AdmitPreAdmission(1: AdmitPreAdmissionReq req)
    ListBedWaitlistResp ListBedWaitlist(1: ListBedWaitlistReq req)
    ListBedCleaningTasksResp ListBedCleaningTasks(1: ListBedCleaningTasksReq req)
    CompleteBedCleaningResp CompleteBedCleaning(1: CompleteBedCleaningReq req)
    ListBedOccupancyHistoryResp ListBedOccupancyHistory(1: ListBedOccupancyHistoryReq req)
    CreateNurseStationResp CreateNurseStation(1: CreateNurseStationReq req)
    ListNurseStationsResp ListNurseStations(1: ListNurseStationsReq req)
    AssignBedNurseStationResp AssignBedNurseStation(1: AssignBedNurseStationReq req)
    UpsertStaffCredentialResp UpsertStaffCredential(1: UpsertStaffCredentialReq req)
    GetStaffAuthorizationResp GetStaffAuthorization(1: GetStaffAuthorizationReq req)
    CreateCoverageAssignmentResp CreateCoverageAssignment(1: CreateCoverageAssignmentReq req)
    CancelCoverageAssignmentResp CancelCoverageAssignment(1: CancelCoverageAssignmentReq req)
    ListCoverageAssignmentsResp ListCoverageAssignments(1: ListCoverageAssignmentsReq req)
    CreateWardStandardResp CreateWardStandard(1: CreateWardStandardReq req)
    PublishWardStandardResp PublishWardStandard(1: PublishWardStandardReq req)
    ListWardStandardsResp ListWardStandards(1: ListWardStandardsReq req)
    PreviewWardStandardImpactResp PreviewWardStandardImpact(1: PreviewWardStandardImpactReq req)
    MigrateInpatientWardStandardResp MigrateInpatientWardStandard(1: MigrateInpatientWardStandardReq req)
    SetPatientNursingLevelResp SetPatientNursingLevel(1: SetPatientNursingLevelReq req)
    ListPatientNursingLevelsResp ListPatientNursingLevels(1: ListPatientNursingLevelsReq req)
    CreateNursingTaskResp CreateNursingTask(1: CreateNursingTaskReq req)
    AssignNursingTaskResp AssignNursingTask(1: AssignNursingTaskReq req)
    CompleteNursingTaskResp CompleteNursingTask(1: CompleteNursingTaskReq req)
    ListNursingTasksResp ListNursingTasks(1: ListNursingTasksReq req)
    CreateClinicalHandoverResp CreateClinicalHandover(1: CreateClinicalHandoverReq req)
    AcknowledgeClinicalHandoverResp AcknowledgeClinicalHandover(1: AcknowledgeClinicalHandoverReq req)
    ListClinicalHandoversResp ListClinicalHandovers(1: ListClinicalHandoversReq req)
    CreateWardShiftResp CreateWardShift(1: CreateWardShiftReq req)
    SetWardShiftPublishedResp SetWardShiftPublished(1: SetWardShiftPublishedReq req)
    ListWardShiftsResp ListWardShifts(1: ListWardShiftsReq req)
    ChangeAttendingDoctorResp ChangeAttendingDoctor(1: ChangeAttendingDoctorReq req)
    AcceptAttendingDoctorChangeResp AcceptAttendingDoctorChange(1: AcceptAttendingDoctorChangeReq req)
    GetNurseStationBoardResp GetNurseStationBoard(1: GetNurseStationBoardReq req)
    CreateInpatientRecordResp CreateInpatientRecord(1: CreateInpatientRecordReq req)
    TransitionInpatientRecordResp TransitionInpatientRecord(1: TransitionInpatientRecordReq req)
    ListInpatientRecordsResp ListInpatientRecords(1: ListInpatientRecordsReq req)
    RecordInpatientObservationResp RecordInpatientObservation(1: RecordInpatientObservationReq req)
    RecordInpatientObservationBatchResp RecordInpatientObservationBatch(1: RecordInpatientObservationBatchReq req)
    ListInpatientObservationsResp ListInpatientObservations(1: ListInpatientObservationsReq req)
    GetInpatientFluidBalanceResp GetInpatientFluidBalance(1: GetInpatientFluidBalanceReq req)
    CalculateInpatientEarlyWarningScoreResp CalculateInpatientEarlyWarningScore(1: CalculateInpatientEarlyWarningScoreReq req)
    GetPatientInpatientPortalResp GetPatientInpatientPortal(1: GetPatientInpatientPortalReq req)
    ListPatientInpatientRecordsResp ListPatientInpatientRecords(1: ListPatientInpatientRecordsReq req)
    RespondPatientRecordResp RespondPatientRecord(1: RespondPatientRecordReq req)
    SubmitPatientRequestResp SubmitPatientRequest(1: SubmitPatientRequestReq req)
    PublishClinicalResultResp PublishClinicalResultVersion(1: PublishClinicalResultReq req)
    ListClinicalResultsResp ListClinicalResults(1: ListClinicalResultsReq req)
    DispenseInpatientMedicationResp DispenseInpatientMedication(1: DispenseInpatientMedicationReq req)
    CreateInpatientPriceRuleResp CreateInpatientPriceRule(1: CreateInpatientPriceRuleReq req)
    ResolveInpatientPriceResp ResolveInpatientPrice(1: ResolveInpatientPriceReq req)
    CreateInpatientChargeResp CreateInpatientCharge(1: CreateInpatientChargeReq req)
    CreateAutomaticInpatientChargeResp CreateAutomaticInpatientCharge(1: CreateAutomaticInpatientChargeReq req)
    CreateInpatientSettlementResp CreateInpatientSettlement(1: CreateInpatientSettlementReq req)
    ListInpatientBillingResp ListInpatientBilling(1: ListInpatientBillingReq req)
    CreateInpatientFinancialTransactionResp CreateInpatientFinancialTransaction(1: CreateInpatientFinancialTransactionReq req)
    CompleteInpatientFinancialTransactionResp CompleteInpatientFinancialTransaction(1: CompleteInpatientFinancialTransactionReq req)
    RefundInpatientBillingOrderResp RefundInpatientBillingOrder(1: RefundInpatientBillingOrderReq req)
    CreateInpatientVerbalOrderResp CreateInpatientVerbalOrder(1: CreateInpatientVerbalOrderReq req)
    ConfirmInpatientVerbalOrderResp ConfirmInpatientVerbalOrder(1: ConfirmInpatientVerbalOrderReq req)
    CreateInpatientMedicationReconciliationResp CreateInpatientMedicationReconciliation(1: CreateInpatientMedicationReconciliationReq req)
    ConfirmInpatientMedicationReconciliationResp ConfirmInpatientMedicationReconciliation(1: ConfirmInpatientMedicationReconciliationReq req)
    ReviewInpatientMedicationOrderResp ReviewInpatientMedicationOrder(1: ReviewInpatientMedicationOrderReq req)
    ReturnInpatientMedicationResp ReturnInpatientMedication(1: ReturnInpatientMedicationReq req)
    CreateInpatientOrderSetTemplateResp CreateInpatientOrderSetTemplate(1: CreateInpatientOrderSetTemplateReq req)
    ApplyInpatientOrderSetResp ApplyInpatientOrderSet(1: ApplyInpatientOrderSetReq req)
    ListConsumableUsageResp ListConsumableUsage(1: ListConsumableUsageReq req)
    RecallConsumableBatchResp RecallConsumableBatch(1: RecallConsumableBatchReq req)
    QueryInpatientWorkloadResp QueryInpatientWorkload(1: QueryInpatientWorkloadReq req)
    CreateInpatientWorkloadSnapshotResp CreateInpatientWorkloadSnapshot(1: CreateInpatientWorkloadSnapshotReq req)
    ListInpatientWorkloadSnapshotsResp ListInpatientWorkloadSnapshots(1: ListInpatientWorkloadSnapshotsReq req)
    ExportInpatientWorkloadCsvResp ExportInpatientWorkloadCsv(1: ExportInpatientWorkloadCsvReq req)
    ReportInpatientSafetyIncidentResp ReportInpatientSafetyIncident(1: ReportInpatientSafetyIncidentReq req)
    InvestigateInpatientSafetyIncidentResp InvestigateInpatientSafetyIncident(1: InvestigateInpatientSafetyIncidentReq req)
    ListInpatientNotificationsResp ListInpatientNotifications(1: ListInpatientNotificationsReq req)
    AcknowledgeInpatientNotificationResp AcknowledgeInpatientNotification(1: AcknowledgeInpatientNotificationReq req)
    CreateInpatientConsultationResp CreateInpatientConsultation(1: CreateInpatientConsultationReq req)
    TransitionInpatientConsultationResp TransitionInpatientConsultation(1: TransitionInpatientConsultationReq req)
    CreateInpatientMDTResp CreateInpatientMDT(1: CreateInpatientMDTReq req)
    AppendInpatientMDTOpinionResp AppendInpatientMDTOpinion(1: AppendInpatientMDTOpinionReq req)
    CloseInpatientMDTResp CloseInpatientMDT(1: CloseInpatientMDTReq req)
    CreateInpatientSurgeryResp CreateInpatientSurgery(1: CreateInpatientSurgeryReq req)
    TransitionInpatientSurgeryResp TransitionInpatientSurgery(1: TransitionInpatientSurgeryReq req)
    CreateInpatientTransfusionResp CreateInpatientTransfusion(1: CreateInpatientTransfusionReq req)
    TransitionInpatientTransfusionResp TransitionInpatientTransfusion(1: TransitionInpatientTransfusionReq req)
    AppendInpatientTransfusionProcessResp AppendInpatientTransfusionProcess(1: AppendInpatientTransfusionProcessReq req)
    EmitInpatientDemoAdapterEventResp EmitInpatientDemoAdapterEvent(1: EmitInpatientDemoAdapterEventReq req)
    CreateInpatientScaleRuleResp CreateInpatientScaleRule(1: CreateInpatientScaleRuleReq req)
    RetireInpatientScaleRuleResp RetireInpatientScaleRule(1: RetireInpatientScaleRuleReq req)
    ListInpatientScaleRulesResp ListInpatientScaleRules(1: ListInpatientScaleRulesReq req)
    ListInpatientAuditResp ListInpatientAudit(1: ListInpatientAuditReq req)
    ListCaseRevisionsResp ListCaseRevisions(1: ListCaseRevisionsReq req)
    CalculateInpatientRiskScaleResp CalculateInpatientRiskScale(1: CalculateInpatientRiskScaleReq req)
    PlaceInpatientCareDeviceResp PlaceInpatientCareDevice(1: PlaceInpatientCareDeviceReq req)
    ReviewInpatientCareDeviceResp ReviewInpatientCareDevice(1: ReviewInpatientCareDeviceReq req)
    RemoveInpatientCareDeviceResp RemoveInpatientCareDevice(1: RemoveInpatientCareDeviceReq req)
    ListInpatientCareDevicesResp ListInpatientCareDevices(1: ListInpatientCareDevicesReq req)
    TerminateInpatientStayResp TerminateInpatientStay(1: TerminateInpatientStayReq req)
    CreateInpatientCorrectionResp CreateInpatientCorrection(1: CreateInpatientCorrectionReq req)
    CreateInpatientRescueResp CreateInpatientRescue(1: CreateInpatientRescueReq req)
    AppendInpatientRescueResp AppendInpatientRescue(1: AppendInpatientRescueReq req)
    CompleteInpatientRescueResp CompleteInpatientRescue(1: CompleteInpatientRescueReq req)
    CreateInpatientCarePlanResp CreateInpatientCarePlan(1: CreateInpatientCarePlanReq req)
    CompleteInpatientCarePlanResp CompleteInpatientCarePlan(1: CompleteInpatientCarePlanReq req)
    ListInpatientCarePlansResp ListInpatientCarePlans(1: ListInpatientCarePlansReq req)
    RecordInpatientEducationResp RecordInpatientEducation(1: RecordInpatientEducationReq req)
    ListInpatientEducationResp ListInpatientEducation(1: ListInpatientEducationReq req)

    CreateCareSourceResp CreateCareSource(1: CreateCareSourceReq req)
    UpdateCareSourceResp UpdateCareSource(1: UpdateCareSourceReq req)
    ListCareSourcesResp ListCareSources(1: ListCareSourcesReq req)
    CreateCareTaskResp CreateCareTask(1: CreateCareTaskReq req)
    ConfirmCareTaskResp ConfirmCareTask(1: ConfirmCareTaskReq req)
    ListCareTasksResp ListCareTasks(1: ListCareTasksReq req)

    CreateDocumentTemplateResp CreateDocumentTemplate(1: CreateDocumentTemplateReq req)
    ListDocumentTemplatesResp ListDocumentTemplates(1: ListDocumentTemplatesReq req)
    SetDocumentTemplatePublishedResp SetDocumentTemplatePublished(1: SetDocumentTemplatePublishedReq req)
    RollbackDocumentTemplateResp RollbackDocumentTemplate(1: RollbackDocumentTemplateReq req)
    CreateDocumentDraftResp CreateDocumentDraft(1: CreateDocumentDraftReq req)
    GetDocumentResp GetDocument(1: GetDocumentReq req)
    ListDocumentsResp ListDocuments(1: ListDocumentsReq req)
    UpdateDocumentVersionResp UpdateDocumentVersion(1: UpdateDocumentVersionReq req)
    SubmitDocumentResp SubmitDocument(1: SubmitDocumentReq req)
    SignDocumentResp SignDocument(1: SignDocumentReq req)
    ReviseDocumentResp ReviseDocument(1: ReviseDocumentReq req)
    ListDocumentVersionsResp ListDocumentVersions(1: ListDocumentVersionsReq req)
    ListDocumentDeadlinesResp ListDocumentDeadlines(1: ListDocumentDeadlinesReq req)

    CreateDocumentGenerationTaskResp CreateDocumentGenerationTask(1: CreateDocumentGenerationTaskReq req)
    GetDocumentGenerationTaskResp GetDocumentGenerationTask(1: GetDocumentGenerationTaskReq req)

    CreateQualityRunResp CreateQualityRun(1: CreateQualityRunReq req)
    GetQualityRunResp GetQualityRun(1: GetQualityRunReq req)
    ListQualityDefectsResp ListQualityDefects(1: ListQualityDefectsReq req)
    SubmitDefectRemediationResp SubmitDefectRemediation(1: SubmitDefectRemediationReq req)
    AdjudicateQualityDefectResp AdjudicateQualityDefect(1: AdjudicateQualityDefectReq req)

    GetHomepageResp GetHomepage(1: GetHomepageReq req)
    RefreshHomepageResp RefreshHomepage(1: RefreshHomepageReq req)
    UpdateHomepageResp UpdateHomepage(1: UpdateHomepageReq req)
    ConfirmHomepageResp ConfirmHomepage(1: ConfirmHomepageReq req)
    SuggestIcdMappingsResp SuggestIcdMappings(1: SuggestIcdMappingsReq req)
    ConfirmIcdMappingResp ConfirmIcdMapping(1: ConfirmIcdMappingReq req)
    ImportStandardPackageResp ImportStandardPackage(1: ImportStandardPackageReq req)
    ListStandardPackagesResp ListStandardPackages(1: ListStandardPackagesReq req)
    SuggestTerminologyResp SuggestTerminology(1: SuggestTerminologyReq req)

    CreateArchiveResp CreateArchive(1: CreateArchiveReq req)
    GetArchiveResp GetArchive(1: GetArchiveReq req)
    SearchArchivesResp SearchArchives(1: SearchArchivesReq req)
    CreateExportTaskResp CreateExportTask(1: CreateExportTaskReq req)
    GetExportTaskResp GetExportTask(1: GetExportTaskReq req)
    GetExportContentResp GetExportContent(1: GetExportContentReq req)
    GetStatisticsResp GetStatistics(1: GetStatisticsReq req)
    GetStatisticsCsvResp GetStatisticsCsv(1: GetStatisticsReq req)

    UpsertDoctorWardAssignmentResp UpsertDoctorWardAssignment(1: UpsertDoctorWardAssignmentReq req)
    UpsertDoctorPatientGrantResp UpsertDoctorPatientGrant(1: UpsertDoctorPatientGrantReq req)
    ListPatientArchivesResp ListPatientArchives(1: ListPatientArchivesReq req)
    RebuildArchiveSearchIndexResp RebuildArchiveSearchIndex(1: RebuildArchiveSearchIndexReq req)

    CreateDualControlApprovalResp CreateDualControlApproval(1: CreateDualControlApprovalReq req)
    DecideDualControlApprovalResp DecideDualControlApproval(1: DecideDualControlApprovalReq req)
    VerifyDualControlApprovalResp VerifyDualControlApproval(1: VerifyDualControlApprovalReq req)
    MarkDualControlApprovalAppliedResp MarkDualControlApprovalApplied(1: MarkDualControlApprovalAppliedReq req)
    CreateInpatientChargeAdjustmentResp CreateInpatientChargeAdjustment(1: CreateInpatientChargeAdjustmentReq req)
    AgentCapabilityResp InvokeAgentCapability(1: AgentCapabilityReq req)
    ListAgentCapabilitiesResp ListAgentCapabilities(1: ListAgentCapabilitiesReq req)
    CreateAgentGovernanceResp CreateAgentGovernance(1: CreateAgentGovernanceReq req)
    DecideAgentGovernanceApprovalResp DecideAgentGovernanceApproval(
        1: DecideAgentGovernanceApprovalReq req
    )
    SetAgentGovernanceStateResp SetAgentGovernanceState(
        1: SetAgentGovernanceStateReq req
    )
    GetAgentGovernanceResp GetAgentGovernance(1: GetAgentGovernanceReq req)
    ListAgentGovernanceResp ListAgentGovernance(1: ListAgentGovernanceReq req)
    ResolveAgentGovernedCapabilityResp ResolveAgentGovernedCapability(
        1: ResolveAgentGovernedCapabilityReq req
    )
    ListInpatientAdapterStatusesResp ListInpatientAdapterStatuses(
        1: ListInpatientAdapterStatusesReq req
    )
}
