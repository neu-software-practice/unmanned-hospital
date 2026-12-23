include "base.thrift"

namespace go caseassistant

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

struct WardDTO {
    1: string ward_id
    2: string name
    3: string department
    4: bool enabled
    5: bool demo
    6: i64 created_at_ms
}

struct CreateWardReq {
    1: string name
    2: string department
    3: bool demo
    4: string request_id
    5: string doctor_id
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
    2: HomepageDTO homepage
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

service CaseAssistantService {
    CreateCaseResp CreateCase(1: CreateCaseReq req)
    GetCaseResp GetCase(1: GetCaseReq req)
    ListCasesResp ListCases(1: ListCasesReq req)
    UpdateCaseResp UpdateCase(1: UpdateCaseReq req)
    CreateImportCandidateResp CreateImportCandidate(1: CreateImportCandidateReq req)
    GetImportCandidateResp GetImportCandidate(1: GetImportCandidateReq req)
    AcceptImportCandidateResp AcceptImportCandidate(1: AcceptImportCandidateReq req)
    DiscardImportCandidateResp DiscardImportCandidate(1: DiscardImportCandidateReq req)

    CreateWardResp CreateWard(1: CreateWardReq req)
    ListWardsResp ListWards(1: ListWardsReq req)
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
}
