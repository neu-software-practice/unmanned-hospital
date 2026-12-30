package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type medicalRecordAssistantCalls struct {
	medicalrecordassistantservice.Client
	create          *mra.CreateCaseReq
	bedUpdate       *mra.UpdateBedStatusReq
	charge          *mra.CreateInpatientChargeReq
	generation      *mra.CreateDocumentGenerationTaskReq
	qualityRuns     *mra.ListDocumentQualityRunsReq
	deleteDraft     *mra.DeleteDocumentDraftReq
	deleteFailCode  int32
	deleteFailMsg   string
	packageImport   *mra.ImportStandardPackageReq
	wardAssignment  *mra.UpsertDoctorWardAssignmentReq
	patientGrant    *mra.UpsertDoctorPatientGrantReq
	patientArchives *mra.ListPatientArchivesReq
	preAdmission    *mra.CreatePreAdmissionReq
	wardDoctor      string
	grantDoctor     string
	createDoctor    string
	wardDenied      bool
	nurseStation    *mra.CreateNurseStationReq
	nurseBoard      *mra.GetNurseStationBoardReq
	patientPortal   *mra.GetPatientInpatientPortalReq
	chat            *mra.DoctorAssistantChatReq
	chatFailureCode int32
	chatFailureMsg  string
	remediation     *mra.SubmitDefectRemediationReq
	adjudication    *mra.AdjudicateQualityDefectReq
}

func (c *medicalRecordAssistantCalls) SubmitDefectRemediation(
	_ context.Context, req *mra.SubmitDefectRemediationReq, _ ...callopt.Option,
) (*mra.SubmitDefectRemediationResp, error) {
	c.remediation = req
	return &mra.SubmitDefectRemediationResp{
		Base:   errno.OkBaseResp(),
		Defect: &mra.QualityDefectDTO{DefectId: req.DefectId, Status: "REMEDIATION_SUBMITTED"},
	}, nil
}

func (c *medicalRecordAssistantCalls) AdjudicateQualityDefect(
	_ context.Context, req *mra.AdjudicateQualityDefectReq, _ ...callopt.Option,
) (*mra.AdjudicateQualityDefectResp, error) {
	c.adjudication = req
	return &mra.AdjudicateQualityDefectResp{
		Base:   errno.OkBaseResp(),
		Defect: &mra.QualityDefectDTO{DefectId: req.DefectId, DoctorDecision: req.Decision},
	}, nil
}

func contextDoctorID(ctx context.Context) string {
	id, _ := metainfo.GetPersistentValue(ctx, "x-doctor-id")
	if id == "" {
		id, _ = metainfo.GetValue(ctx, "x-doctor-id")
	}
	return id
}

func (c *medicalRecordAssistantCalls) ListWards(
	ctx context.Context, req *mra.ListWardsReq, _ ...callopt.Option,
) (*mra.ListWardsResp, error) {
	c.wardDoctor = contextDoctorID(ctx)
	wards := []*mra.WardDTO{{
		WardId: "WARD_1", Department: "内科", Enabled: req.IncludeDisabled,
	}}
	if !req.IncludeDisabled {
		wards[0].Enabled = true
	}
	if c.wardDenied {
		wards = []*mra.WardDTO{}
	}
	return &mra.ListWardsResp{Base: errno.OkBaseResp(), Wards: wards}, nil
}

func (c *medicalRecordAssistantCalls) UpsertDoctorPatientGrant(
	ctx context.Context, req *mra.UpsertDoctorPatientGrantReq, _ ...callopt.Option,
) (*mra.UpsertDoctorPatientGrantResp, error) {
	c.grantDoctor = contextDoctorID(ctx)
	c.patientGrant = req
	return &mra.UpsertDoctorPatientGrantResp{
		Base: errno.OkBaseResp(), TargetDoctorId: req.TargetDoctorId,
		PatientId: req.PatientId, Active: req.Active,
	}, nil
}

func (c *medicalRecordAssistantCalls) UpsertDoctorWardAssignment(
	_ context.Context, req *mra.UpsertDoctorWardAssignmentReq, _ ...callopt.Option,
) (*mra.UpsertDoctorWardAssignmentResp, error) {
	c.wardAssignment = req
	return &mra.UpsertDoctorWardAssignmentResp{
		Base: errno.OkBaseResp(),
		Assignment: &mra.DoctorWardAssignmentDTO{
			AssignmentId: "DWA_1", DoctorId: req.TargetDoctorId, WardId: req.WardId,
			AssignmentRole: req.AssignmentRole, Active: req.Active,
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) ListPatientArchives(
	_ context.Context, req *mra.ListPatientArchivesReq, _ ...callopt.Option,
) (*mra.ListPatientArchivesResp, error) {
	c.patientArchives = req
	return &mra.ListPatientArchivesResp{
		Base: errno.OkBaseResp(), Archives: []*mra.ArchiveDTO{},
	}, nil
}

func (c *medicalRecordAssistantCalls) ImportStandardPackage(
	_ context.Context, req *mra.ImportStandardPackageReq, _ ...callopt.Option,
) (*mra.ImportStandardPackageResp, error) {
	c.packageImport = req
	return &mra.ImportStandardPackageResp{
		Base: errno.OkBaseResp(),
		Package: &mra.StandardPackageDTO{
			PackageId: "PKG_1", PackageKind: req.PackageKind, Version: req.Version,
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) UpdateBedStatus(
	_ context.Context, req *mra.UpdateBedStatusReq, _ ...callopt.Option,
) (*mra.UpdateBedStatusResp, error) {
	c.bedUpdate = req
	return &mra.UpdateBedStatusResp{Base: errno.OkBaseResp(), Bed: &mra.BedDTO{BedId: req.BedId, Status: req.Status}}, nil
}

func (c *medicalRecordAssistantCalls) CreateInpatientCharge(
	_ context.Context, req *mra.CreateInpatientChargeReq, _ ...callopt.Option,
) (*mra.CreateInpatientChargeResp, error) {
	c.charge = req
	return &mra.CreateInpatientChargeResp{
		Base:   errno.OkBaseResp(),
		Charge: &mra.InpatientChargeDTO{ChargeId: "ICHG_1", Status: "ACTIVE"},
	}, nil
}

func (c *medicalRecordAssistantCalls) CreateDocumentGenerationTask(
	_ context.Context, req *mra.CreateDocumentGenerationTaskReq, _ ...callopt.Option,
) (*mra.CreateDocumentGenerationTaskResp, error) {
	c.generation = req
	return &mra.CreateDocumentGenerationTaskResp{
		Base: errno.OkBaseResp(),
		Task: &mra.DocumentGenerationTaskDTO{TaskId: "GEN_1", Status: "PENDING"},
	}, nil
}

func (c *medicalRecordAssistantCalls) ListDocumentQualityRuns(
	_ context.Context, req *mra.ListDocumentQualityRunsReq, _ ...callopt.Option,
) (*mra.ListDocumentQualityRunsResp, error) {
	c.qualityRuns = req
	return &mra.ListDocumentQualityRunsResp{
		Base: errno.OkBaseResp(),
		Runs: []*mra.QualityRunDTO{{
			RunId: "QRUN_1", DocumentId: req.DocumentId, DocumentVersionId: "VER_1",
			DocumentVersion: 1, DeterministicStatus: "PASS", AiStatus: "FAILED",
			BlockerCount: 1, DefectCount: 2, AiErrorCode: "MODEL_DISABLED",
			AiErrorMessage: "quality model is disabled", CreatedAtMs: 1000,
		}},
	}, nil
}

func (c *medicalRecordAssistantCalls) DeleteDocumentDraft(
	_ context.Context, req *mra.DeleteDocumentDraftReq, _ ...callopt.Option,
) (*mra.DeleteDocumentDraftResp, error) {
	c.deleteDraft = req
	if c.deleteFailCode != 0 {
		return &mra.DeleteDocumentDraftResp{
			Base: &base.BaseResp{Code: c.deleteFailCode, Msg: c.deleteFailMsg},
		}, nil
	}
	return &mra.DeleteDocumentDraftResp{
		Base:       errno.OkBaseResp(),
		DocumentId: req.DocumentId, DeletedVersion: int32(req.ExpectedVersion),
	}, nil
}

func (c *medicalRecordAssistantCalls) CreateCase(
	ctx context.Context, req *mra.CreateCaseReq, _ ...callopt.Option,
) (*mra.CreateCaseResp, error) {
	c.createDoctor = contextDoctorID(ctx)
	c.create = req
	return &mra.CreateCaseResp{
		Base:          errno.OkBaseResp(),
		InpatientCase: &mra.InpatientCaseDTO{CaseNo: "CASE_1", PatientId: req.PatientId, Version: 1},
	}, nil
}

func (c *medicalRecordAssistantCalls) CreatePreAdmission(
	_ context.Context, req *mra.CreatePreAdmissionReq, _ ...callopt.Option,
) (*mra.CreatePreAdmissionResp, error) {
	c.preAdmission = req
	return &mra.CreatePreAdmissionResp{
		Base: errno.OkBaseResp(),
		PreAdmission: &mra.PreAdmissionDTO{
			PreAdmissionNo: "PRE_1", CaseNo: req.CaseNo, Source: req.Source,
			Status: "WAITING", Version: 1,
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) CreateNurseStation(
	_ context.Context, req *mra.CreateNurseStationReq, _ ...callopt.Option,
) (*mra.CreateNurseStationResp, error) {
	c.nurseStation = req
	return &mra.CreateNurseStationResp{
		Base: errno.OkBaseResp(),
		NurseStation: &mra.NurseStationDTO{
			NurseStationId: "NS_1", WardId: req.WardId, Name: req.Name, Enabled: true,
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) GetNurseStationBoard(
	_ context.Context, req *mra.GetNurseStationBoardReq, _ ...callopt.Option,
) (*mra.GetNurseStationBoardResp, error) {
	c.nurseBoard = req
	return &mra.GetNurseStationBoardResp{
		Base: errno.OkBaseResp(),
		Board: &mra.NurseStationBoardDTO{
			NurseStationId: req.NurseStationId, WardId: "WARD_1",
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) GetPatientInpatientPortal(
	_ context.Context, req *mra.GetPatientInpatientPortalReq, _ ...callopt.Option,
) (*mra.GetPatientInpatientPortalResp, error) {
	c.patientPortal = req
	return &mra.GetPatientInpatientPortalResp{
		Base: errno.OkBaseResp(),
		Portal: &mra.PatientInpatientPortalDTO{
			PatientId: req.PatientId, GeneratedAtMs: 1,
		},
	}, nil
}

func (c *medicalRecordAssistantCalls) GetCase(
	context.Context, *mra.GetCaseReq, ...callopt.Option,
) (*mra.GetCaseResp, error) {
	return &mra.GetCaseResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
}

func (c *medicalRecordAssistantCalls) DoctorAssistantChat(
	_ context.Context, req *mra.DoctorAssistantChatReq, _ ...callopt.Option,
) (*mra.DoctorAssistantChatResp, error) {
	c.chat = req
	if c.chatFailureCode != 0 {
		return &mra.DoctorAssistantChatResp{
			Base: &base.BaseResp{Code: c.chatFailureCode, Msg: c.chatFailureMsg},
		}, nil
	}
	return &mra.DoctorAssistantChatResp{
		Base:  errno.OkBaseResp(),
		Reply: "好的，我可以调用「汇总住院资料」帮你处理，请先确认下面的参数后再继续。",
		Proposals: []*mra.DoctorAssistantToolProposal{{
			ProposalId: "PROP_1", ActionKey: "summary",
			TaskKind:    "DOCTOR_INPATIENT_SUMMARY",
			DisplayName: "汇总住院资料",
			Summary:     "只查看本次住院资料并生成摘要，不会修改病历",
			Goal:        "汇总本次住院的临床资料，供医生快速了解病情",
			InputJson:   `{"limit":20}`,
			ParamsJson:  `{"encounter_no":"ENC_1","patient_id":"P1","goal":"汇总本次住院的临床资料，供医生快速了解病情","input_json":"{\"limit\":20}"}`,
		}},
		ContextVersion: 7,
		Model:          "doc-model",
		PromptVersion:  "medicalrecordassistant.doctor_assistant.chat.zh-CN.v1",
		Suggestions: []string{
			"帮我汇总这个患者的住院资料",
			"帮我写一份日常病程记录初稿",
		},
	}, nil
}

func TestMedicalRecordAssistantRoutesInjectDoctorAndMapErrors(t *testing.T) {
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", AdminToken: "admin-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{}, MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	admin := g.Admin(":8090")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"patient_id":"P1","doctor_id":"DOC_FORGED","profile":{"patient_id":"P1","display_name":"患者"},"reason":"建档"}`
	resp := send(h, "POST", "/v1/medical-record-assistant/cases", token, body)
	if resp.Code != 200 ||
		calls.create == nil ||
		calls.create.DoctorId != "DOC_1" ||
		calls.create.RequestId != "req1" {
		t.Fatalf("response=%s request=%+v", resp.Body.String(), calls.create)
	}
	packageBody := `{"package_kind":"ICD10","name":"测试词表","version":"V1","source":"test","content_json":"{}"}`
	doctorImport := send(h, "POST", "/v1/medical-record-assistant/standard-packages", token, packageBody)
	if doctorImport.Code != 401 {
		t.Fatalf("doctor standard package import = %s, want 401", doctorImport.Body.String())
	}
	adminImport := send(h, "POST", "/v1/medical-record-assistant/standard-packages", "admin-secret", packageBody)
	if adminImport.Code != 200 || calls.packageImport == nil ||
		calls.packageImport.DoctorId != "TECH_ADMIN" || calls.packageImport.Version != "V1" {
		t.Fatalf("admin import response=%s request=%+v", adminImport.Body.String(), calls.packageImport)
	}
	patientToken, err := g.sign(rolePatient, "P_PATIENT")
	if err != nil {
		t.Fatal(err)
	}
	patientArchives := send(h, "GET", "/v1/patient/medical-record-assistant/archives?limit=5", patientToken, "")
	if patientArchives.Code != 200 || calls.patientArchives == nil || calls.patientArchives.Limit != 5 {
		t.Fatalf("patient archives response=%s request=%+v", patientArchives.Body.String(), calls.patientArchives)
	}
	patientPortal := send(h, "GET", "/v1/patient/inpatient/portal?patient_id=P_FORGED", patientToken, "")
	if patientPortal.Code != 200 || calls.patientPortal == nil ||
		calls.patientPortal.PatientId != "P_PATIENT" {
		t.Fatalf("patient portal response=%s request=%+v", patientPortal.Body.String(), calls.patientPortal)
	}
	doctorAdmin := send(h, "POST", "/admin/medical-record-assistant/doctor-ward-assignments", token,
		`{"target_doctor_id":"DOC_2","ward_id":"WARD_1","assignment_role":"COVERING","active":true,"reason":"测试"}`)
	if doctorAdmin.Code != 401 {
		t.Fatalf("doctor admin assignment response=%s", doctorAdmin.Body.String())
	}
	adminAssignment := send(h, "POST", "/admin/medical-record-assistant/doctor-ward-assignments", "admin-secret",
		`{"target_doctor_id":"DOC_2","ward_id":"WARD_1","assignment_role":"COVERING","active":true,"reason":"测试"}`)
	if adminAssignment.Code != 200 || calls.wardAssignment == nil ||
		calls.wardAssignment.DoctorId != "TECH_ADMIN" {
		t.Fatalf("admin assignment response=%s request=%+v", adminAssignment.Body.String(), calls.wardAssignment)
	}
	var decoded struct {
		Data struct {
			InpatientCase struct {
				CaseNo string `json:"case_no"`
			} `json:"inpatient_case"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &decoded); err != nil || decoded.Data.InpatientCase.CaseNo != "CASE_1" {
		t.Fatalf("decode response: %v %s", err, resp.Body.String())
	}

	missing := send(h, "GET", "/v1/medical-record-assistant/cases/missing", token, "")
	if missing.Code != 404 {
		t.Fatalf("missing response = %s", missing.Body.String())
	}
	bed := send(
		h,
		"PATCH",
		"/v1/medical-record-assistant/beds/BED_1/status",
		token,
		`{"status":"MAINTENANCE","expected_version":2,"reason":"检修"}`,
	)
	if bed.Code != 200 || calls.bedUpdate == nil ||
		calls.bedUpdate.BedId != "BED_1" ||
		calls.bedUpdate.DoctorId != "DOC_1" ||
		calls.bedUpdate.RequestId != "req1" {
		t.Fatalf("bed update response=%s request=%+v", bed.Body.String(), calls.bedUpdate)
	}
	preAdmission := send(
		h,
		"POST",
		"/v1/medical-record-assistant/pre-admissions",
		token,
		`{"case_no":"CASE_1","source":"DIRECT","department":"内科","ward_id":"WARD_1","admission_reason":"择期治疗","priority":"NORMAL","doctor_id":"DOC_FORGED"}`,
	)
	if preAdmission.Code != 200 || calls.preAdmission == nil ||
		calls.preAdmission.DoctorId != "DOC_1" || calls.preAdmission.RequestId != "req1" ||
		calls.preAdmission.BedId != "" {
		t.Fatalf("pre-admission response=%s request=%+v", preAdmission.Body.String(), calls.preAdmission)
	}
	nurseStation := send(
		admin,
		"POST",
		"/v1/inpatient/admin/nurse-stations",
		"admin-secret",
		`{"ward_id":"WARD_1","name":"一站"}`,
	)
	if nurseStation.Code != 200 || calls.nurseStation == nil ||
		calls.nurseStation.OperatorId != "TECH_ADMIN" || calls.nurseStation.RequestId != "req1" {
		t.Fatalf("nurse station response=%s request=%+v", nurseStation.Body.String(), calls.nurseStation)
	}
	staffToken, err := g.sign(roleStaff, "NURSE_1")
	if err != nil {
		t.Fatal(err)
	}
	board := send(
		h,
		"GET",
		"/v1/inpatient/staff/nurse-stations/NS_1/board?task_limit=25",
		staffToken,
		"",
	)
	if board.Code != 200 || calls.nurseBoard == nil ||
		calls.nurseBoard.OperatorId != "NURSE_1" || calls.nurseBoard.TaskLimit != 25 {
		t.Fatalf("nurse board response=%s request=%+v", board.Body.String(), calls.nurseBoard)
	}
	charge := send(
		h,
		"POST",
		"/v1/inpatient/staff/charges",
		staffToken,
		`{"encounter_no":"ENC_1","source_type":"ORDER","source_id":"ORDER_1","item_code":"BED_FEE","charge_trigger":"MANUAL","quantity":1,"effective_at_ms":1}`,
	)
	if charge.Code != 200 || calls.charge == nil ||
		calls.charge.OperatorId != "NURSE_1" ||
		calls.charge.RequestId != "req1" {
		t.Fatalf("charge response=%s request=%+v", charge.Body.String(), calls.charge)
	}
	generation := send(
		h,
		"POST",
		"/v1/medical-record-assistant/document-generation-tasks",
		token,
		`{"encounter_no":"ENC_1","doc_type":"ADMISSION_RECORD","clinician_notes":"胸闷两天"}`,
	)
	if generation.Code != 200 || calls.generation == nil ||
		calls.generation.DoctorId != "DOC_1" ||
		calls.generation.RequestId != "req1" ||
		calls.generation.CreateNewDocument != nil {
		t.Fatalf("generation response=%s request=%+v", generation.Body.String(), calls.generation)
	}
	deletePath := "/v1/medical-record-assistant/documents/DOC_1/delete-draft"
	deleteBody := `{"expected_version":2,"reason":"删除误建草稿","doctor_id":"DOC_FORGED"}`
	deleted := send(h, "POST", deletePath, token, deleteBody)
	if deleted.Code != 200 || calls.deleteDraft == nil ||
		calls.deleteDraft.DocumentId != "DOC_1" ||
		calls.deleteDraft.DoctorId != "DOC_1" ||
		calls.deleteDraft.RequestId != "req1" ||
		calls.deleteDraft.ExpectedVersion != 2 ||
		calls.deleteDraft.Reason != "删除误建草稿" {
		t.Fatalf("delete draft response=%s request=%+v", deleted.Body.String(), calls.deleteDraft)
	}
	var deleteDecoded struct {
		Code int `json:"code"`
		Data struct {
			DocumentId     string `json:"document_id"`
			DeletedVersion int32  `json:"deleted_version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(deleted.Body.Bytes(), &deleteDecoded); err != nil ||
		deleteDecoded.Code != 0 || deleteDecoded.Data.DocumentId != "DOC_1" ||
		deleteDecoded.Data.DeletedVersion != 2 {
		t.Fatalf("decode delete response: %v %s", err, deleted.Body.String())
	}
	calls.deleteDraft = nil
	missingRequestID := ut.PerformRequest(
		h.Engine, http.MethodPost, deletePath,
		&ut.Body{Body: strings.NewReader(deleteBody), Len: len(deleteBody)},
		ut.Header{Key: "Authorization", Value: "Bearer " + token},
	)
	if missingRequestID.Code != 400 || calls.deleteDraft != nil {
		t.Fatalf("missing request id response=%s request=%+v",
			missingRequestID.Body.String(), calls.deleteDraft)
	}
	calls.deleteFailCode = errno.ErrInvalidParam.Code
	calls.deleteFailMsg = "signed or archived document cannot be deleted; revise instead"
	failed := send(h, "POST", deletePath, token, deleteBody)
	if failed.Code != 400 || calls.deleteDraft == nil ||
		!strings.Contains(failed.Body.String(), calls.deleteFailMsg) {
		t.Fatalf("delete error response=%s", failed.Body.String())
	}
}

func TestMedicalRecordAssistantCreateNewDocumentAndListQualityRuns(t *testing.T) {
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", AdminToken: "admin-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{}, MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	newGeneration := send(
		h,
		"POST",
		"/v1/medical-record-assistant/document-generation-tasks",
		token,
		`{"encounter_no":"ENC_1","doc_type":"ADMISSION_RECORD","clinician_notes":"胸闷两天","create_new_document":true}`,
	)
	if newGeneration.Code != 200 || calls.generation == nil ||
		calls.generation.DoctorId != "DOC_1" ||
		calls.generation.RequestId != "req1" ||
		calls.generation.DocumentId != "" ||
		calls.generation.CreateNewDocument == nil ||
		!calls.generation.GetCreateNewDocument() {
		t.Fatalf("new generation response=%s request=%+v", newGeneration.Body.String(), calls.generation)
	}
	qualityRuns := send(
		h,
		"GET",
		"/v1/medical-record-assistant/documents/DOC_1/quality-runs?limit=5&offset=2",
		token,
		"",
	)
	if qualityRuns.Code != 200 || calls.qualityRuns == nil ||
		calls.qualityRuns.DocumentId != "DOC_1" ||
		calls.qualityRuns.GetDoctorId() != "DOC_1" ||
		calls.qualityRuns.GetLimit() != 5 ||
		calls.qualityRuns.GetOffset() != 2 {
		t.Fatalf("quality runs response=%s request=%+v",
			qualityRuns.Body.String(), calls.qualityRuns)
	}
	var qualityDecoded struct {
		Code int `json:"code"`
		Data struct {
			Runs []struct {
				RunId               string `json:"run_id"`
				DocumentId          string `json:"document_id"`
				DocumentVersionId   string `json:"document_version_id"`
				DocumentVersion     int32  `json:"document_version"`
				DeterministicStatus string `json:"deterministic_status"`
				AiStatus            string `json:"ai_status"`
				BlockerCount        int32  `json:"blocker_count"`
				DefectCount         int32  `json:"defect_count"`
				AiErrorCode         string `json:"ai_error_code"`
				AiErrorMessage      string `json:"ai_error_message"`
			} `json:"runs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(qualityRuns.Body.Bytes(), &qualityDecoded); err != nil ||
		qualityDecoded.Code != 0 || len(qualityDecoded.Data.Runs) != 1 ||
		qualityDecoded.Data.Runs[0].RunId != "QRUN_1" ||
		qualityDecoded.Data.Runs[0].DocumentId != "DOC_1" ||
		qualityDecoded.Data.Runs[0].DocumentVersionId != "VER_1" ||
		qualityDecoded.Data.Runs[0].DocumentVersion != 1 ||
		qualityDecoded.Data.Runs[0].DeterministicStatus != "PASS" ||
		qualityDecoded.Data.Runs[0].AiStatus != "FAILED" ||
		qualityDecoded.Data.Runs[0].BlockerCount != 1 ||
		qualityDecoded.Data.Runs[0].DefectCount != 2 ||
		qualityDecoded.Data.Runs[0].AiErrorCode != "MODEL_DISABLED" ||
		qualityDecoded.Data.Runs[0].AiErrorMessage != "quality model is disabled" {
		t.Fatalf("decode quality runs response: %v %s", err, qualityRuns.Body.String())
	}
	calls.qualityRuns = nil
	invalidQualityRuns := send(
		h,
		"GET",
		"/v1/medical-record-assistant/documents/DOC_1/quality-runs?limit=bad",
		token,
		"",
	)
	if invalidQualityRuns.Code != 400 || calls.qualityRuns != nil {
		t.Fatalf("invalid quality runs response=%s request=%+v",
			invalidQualityRuns.Body.String(), calls.qualityRuns)
	}
}

func TestPreAdmissionFromSignedOutpatientEncounterCreatesCaseAndPreservesSource(t *testing.T) {
	triage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai-triage/doctor/encounters/ENC_VISIT" ||
			r.Header.Get("X-Doctor-ID") != "DOC_1" ||
			r.Header.Get("X-Triage-Token") != "triage-secret" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"encounter_id":"ENC_VISIT","doctor_id":"DOC_1","patient_id":"P1","status":"COMPLETED","version":2}}`))
	}))
	defer triage.Close()

	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", TriageHTTPURL: triage.URL,
		TriageInternalToken: "triage-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"source":"OUTPATIENT","source_encounter_id":"ENC_VISIT","department":"内科","ward_id":"WARD_1","admission_reason":"需要住院治疗","priority":"NORMAL"}`
	resp := send(h, http.MethodPost, "/v1/medical-record-assistant/pre-admissions", token, body)
	if resp.Code != http.StatusOK {
		t.Fatalf("conversion response=%s", resp.Body.String())
	}
	if calls.patientGrant == nil || calls.patientGrant.TargetDoctorId != "DOC_1" ||
		calls.patientGrant.PatientId != "P1" || calls.patientGrant.DoctorId != "TECH_ADMIN" {
		t.Fatalf("patient grant=%+v", calls.patientGrant)
	}
	if calls.wardDoctor != "DOC_1" || calls.grantDoctor != "TECH_ADMIN" ||
		calls.createDoctor != "DOC_1" {
		t.Fatalf("conversion actor metainfo ward=%q grant=%q case=%q",
			calls.wardDoctor, calls.grantDoctor, calls.createDoctor)
	}
	if calls.create == nil || calls.create.PatientId != "P1" || calls.create.DoctorId != "DOC_1" {
		t.Fatalf("create case=%+v", calls.create)
	}
	if calls.preAdmission == nil || calls.preAdmission.CaseNo != "CASE_1" ||
		calls.preAdmission.SourceEncounterId != "ENC_VISIT" ||
		calls.preAdmission.DoctorId != "DOC_1" {
		t.Fatalf("pre-admission=%+v", calls.preAdmission)
	}
}

func TestOutpatientConversionDoesNotWriteBeforeWardAuthorization(t *testing.T) {
	triage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"encounter_id":"ENC_VISIT","doctor_id":"DOC_1","patient_id":"P1","status":"COMPLETED","version":2}}`))
	}))
	defer triage.Close()

	calls := &medicalRecordAssistantCalls{wardDenied: true}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", TriageHTTPURL: triage.URL,
		TriageInternalToken: "triage-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	response := send(
		h, http.MethodPost, "/v1/medical-record-assistant/pre-admissions", token,
		`{"source":"OUTPATIENT","source_encounter_id":"ENC_VISIT","department":"内科","ward_id":"WARD_1","admission_reason":"需要住院治疗","priority":"NORMAL"}`,
	)
	if response.Code == http.StatusOK {
		t.Fatalf("conversion without ward authorization succeeded: %s", response.Body.String())
	}
	if calls.patientGrant != nil || calls.create != nil || calls.preAdmission != nil {
		t.Fatalf("unauthorized conversion wrote data: grant=%+v case=%+v pre=%+v",
			calls.patientGrant, calls.create, calls.preAdmission)
	}
}

func TestRegistrarStaffCanUseExistingPreAdmissionRoutes(t *testing.T) {
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleStaff, "REGISTRAR_1")
	if err != nil {
		t.Fatal(err)
	}
	response := send(
		h, http.MethodPost, "/v1/medical-record-assistant/pre-admissions", token,
		`{"case_no":"CASE_1","source":"DIRECT","department":"内科","ward_id":"WARD_1","admission_reason":"住院登记","priority":"NORMAL"}`,
	)
	if response.Code != http.StatusOK || calls.preAdmission == nil ||
		calls.preAdmission.DoctorId != "REGISTRAR_1" {
		t.Fatalf("staff pre-admission response=%s request=%+v",
			response.Body.String(), calls.preAdmission)
	}
}

func TestOutpatientConversionRequiresAuthenticatedDoctorIdentity(t *testing.T) {
	triageCalls := 0
	triage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		triageCalls++
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"encounter_id":"ENC_VISIT","doctor_id":"REGISTRAR_1","patient_id":"P1","status":"COMPLETED","version":2}}`))
	}))
	defer triage.Close()
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", TriageHTTPURL: triage.URL,
		TriageInternalToken: "triage-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleStaff, "REGISTRAR_1")
	if err != nil {
		t.Fatal(err)
	}
	response := send(
		h, http.MethodPost, "/v1/medical-record-assistant/pre-admissions", token,
		`{"source":"OUTPATIENT","source_encounter_id":"ENC_VISIT","department":"内科","ward_id":"WARD_1","admission_reason":"需要住院治疗","priority":"NORMAL"}`,
	)
	if response.Code == http.StatusOK || triageCalls != 0 ||
		calls.patientGrant != nil || calls.create != nil {
		t.Fatalf("staff outpatient conversion response=%s triage=%d grant=%+v case=%+v",
			response.Body.String(), triageCalls, calls.patientGrant, calls.create)
	}
}

func TestMedicalRecordAssistantDoctorChatRoute(t *testing.T) {
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", AdminToken: "admin-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	const chatPath = "/v1/medical-record-assistant/assistant/chat"
	body := `{
		"encounter_no":"ENC_1","patient_id":"P1","message":"帮我汇总患者情况",
		"doctor_id":"DOC_FORGED",
		"history":[
			{"role":"user","content":"患者今天怎么样"},
			{"role":"assistant","content":"总体平稳"}
		]
	}`
	resp := send(h, "POST", chatPath, token, body)
	if resp.Code != 200 || calls.chat == nil {
		t.Fatalf("chat response=%s request=%+v", resp.Body.String(), calls.chat)
	}
	if calls.chat.DoctorId == nil || *calls.chat.DoctorId != "DOC_1" ||
		calls.chat.RequestId != "req1" ||
		calls.chat.EncounterNo != "ENC_1" ||
		calls.chat.Message != "帮我汇总患者情况" ||
		calls.chat.PatientId == nil || *calls.chat.PatientId != "P1" ||
		len(calls.chat.History) != 2 ||
		calls.chat.History[0].Role != "user" ||
		calls.chat.History[1].Role != "assistant" {
		t.Fatalf("chat request = %+v", calls.chat)
	}
	var decoded struct {
		Code int `json:"code"`
		Data struct {
			Reply          string   `json:"reply"`
			ContextVersion int64    `json:"context_version"`
			Model          string   `json:"model"`
			PromptVersion  string   `json:"prompt_version"`
			Suggestions    []string `json:"suggestions"`
			Proposals      []struct {
				ProposalId  string `json:"proposal_id"`
				ActionKey   string `json:"action_key"`
				TaskKind    string `json:"task_kind"`
				DisplayName string `json:"display_name"`
				Summary     string `json:"summary"`
				Goal        string `json:"goal"`
				InputJson   string `json:"input_json"`
				ParamsJson  string `json:"params_json"`
			} `json:"proposals"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &decoded); err != nil ||
		decoded.Code != 0 ||
		decoded.Data.Reply == "" ||
		decoded.Data.ContextVersion != 7 ||
		decoded.Data.Model != "doc-model" ||
		decoded.Data.PromptVersion != "medicalrecordassistant.doctor_assistant.chat.zh-CN.v1" ||
		len(decoded.Data.Suggestions) != 2 ||
		decoded.Data.Suggestions[0] != "帮我汇总这个患者的住院资料" ||
		decoded.Data.Suggestions[1] != "帮我写一份日常病程记录初稿" ||
		len(decoded.Data.Proposals) != 1 ||
		decoded.Data.Proposals[0].ProposalId != "PROP_1" ||
		decoded.Data.Proposals[0].ActionKey != "summary" ||
		decoded.Data.Proposals[0].TaskKind != "DOCTOR_INPATIENT_SUMMARY" ||
		decoded.Data.Proposals[0].DisplayName != "汇总住院资料" ||
		decoded.Data.Proposals[0].Goal == "" ||
		decoded.Data.Proposals[0].InputJson != `{"limit":20}` ||
		decoded.Data.Proposals[0].ParamsJson == "" {
		t.Fatalf("decode chat response: %v %s", err, resp.Body.String())
	}

	calls.chat = nil
	missingRequestID := ut.PerformRequest(
		h.Engine, http.MethodPost, chatPath,
		&ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Authorization", Value: "Bearer " + token},
	)
	if missingRequestID.Code != 400 || calls.chat != nil {
		t.Fatalf("missing request id response=%s request=%+v",
			missingRequestID.Body.String(), calls.chat)
	}

	mismatched := send(
		h, "POST", chatPath, token,
		`{"encounter_no":"ENC_1","message":"帮我汇总","request_id":"other"}`,
	)
	if mismatched.Code != 400 || calls.chat != nil {
		t.Fatalf("mismatched request id response=%s request=%+v",
			mismatched.Body.String(), calls.chat)
	}

	missingMessage := send(
		h, "POST", chatPath, token, `{"encounter_no":"ENC_1"}`,
	)
	if missingMessage.Code != 400 || calls.chat != nil {
		t.Fatalf("missing message response=%s request=%+v",
			missingMessage.Body.String(), calls.chat)
	}

	patientToken, err := g.sign(rolePatient, "P_PATIENT")
	if err != nil {
		t.Fatal(err)
	}
	patientDenied := send(h, "POST", chatPath, patientToken, body)
	if patientDenied.Code != 401 || calls.chat != nil {
		t.Fatalf("patient chat response=%s request=%+v",
			patientDenied.Body.String(), calls.chat)
	}

	calls.chatFailureCode = errno.ErrCacheUnavailable.Code
	calls.chatFailureMsg = "assistant chat model is disabled or not configured"
	failed := send(h, "POST", chatPath, token, body)
	if failed.Code != 503 ||
		!strings.Contains(failed.Body.String(), calls.chatFailureMsg) ||
		calls.chat == nil {
		t.Fatalf("chat model failure response=%s request=%+v",
			failed.Body.String(), calls.chat)
	}
}

func TestMedicalRecordAssistantQualityDefectOptionalDecisionFields(t *testing.T) {
	calls := &medicalRecordAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", AdminToken: "admin-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	const remediationPath = "/v1/medical-record-assistant/quality-defects/DEF_1/remediation"
	const adjudicatePath = "/v1/medical-record-assistant/quality-defects/DEF_1/adjudicate"

	// Both evidence and reason are optional; an empty JSON object is a valid remediation step.
	emptyRemediation := send(h, "POST", remediationPath, token, `{}`)
	if emptyRemediation.Code != http.StatusOK || calls.remediation == nil ||
		calls.remediation.DefectId != "DEF_1" ||
		calls.remediation.DoctorId != "DOC_1" ||
		calls.remediation.RequestId != "req1" ||
		calls.remediation.Evidence != "" || calls.remediation.Reason != "" {
		t.Fatalf("empty remediation response=%s request=%+v",
			emptyRemediation.Body.String(), calls.remediation)
	}

	calls.remediation = nil
	partialRemediation := send(h, "POST", remediationPath, token, `{"evidence":"已补充鉴别诊断"}`)
	if partialRemediation.Code != http.StatusOK || calls.remediation == nil ||
		calls.remediation.Evidence != "已补充鉴别诊断" || calls.remediation.Reason != "" {
		t.Fatalf("partial remediation response=%s request=%+v",
			partialRemediation.Body.String(), calls.remediation)
	}

	// Adjudication still requires decision, but reason may be omitted.
	calls.adjudication = nil
	ignoreWithoutReason := send(h, "POST", adjudicatePath, token, `{"decision":"DISMISS"}`)
	if ignoreWithoutReason.Code != http.StatusOK || calls.adjudication == nil ||
		calls.adjudication.Decision != "DISMISS" ||
		calls.adjudication.DefectId != "DEF_1" ||
		calls.adjudication.DoctorId != "DOC_1" ||
		calls.adjudication.RequestId != "req1" ||
		calls.adjudication.Reason != "" {
		t.Fatalf("ignore without reason response=%s request=%+v",
			ignoreWithoutReason.Body.String(), calls.adjudication)
	}

	calls.adjudication = nil
	missingDecision := send(h, "POST", adjudicatePath, token, `{"reason":"补充理由"}`)
	if missingDecision.Code != http.StatusBadRequest || calls.adjudication != nil {
		t.Fatalf("missing decision response=%s request=%+v",
			missingDecision.Body.String(), calls.adjudication)
	}
}
