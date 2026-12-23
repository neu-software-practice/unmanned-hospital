package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant/caseassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type caseAssistantCalls struct {
	caseassistantservice.Client
	create          *ca.CreateCaseReq
	bedUpdate       *ca.UpdateBedStatusReq
	sourceUpdate    *ca.UpdateCareSourceReq
	generation      *ca.CreateDocumentGenerationTaskReq
	packageImport   *ca.ImportStandardPackageReq
	wardAssignment  *ca.UpsertDoctorWardAssignmentReq
	patientArchives *ca.ListPatientArchivesReq
}

func (c *caseAssistantCalls) UpsertDoctorWardAssignment(
	_ context.Context, req *ca.UpsertDoctorWardAssignmentReq, _ ...callopt.Option,
) (*ca.UpsertDoctorWardAssignmentResp, error) {
	c.wardAssignment = req
	return &ca.UpsertDoctorWardAssignmentResp{
		Base: errno.OkBaseResp(),
		Assignment: &ca.DoctorWardAssignmentDTO{
			AssignmentId: "DWA_1", DoctorId: req.TargetDoctorId, WardId: req.WardId,
			AssignmentRole: req.AssignmentRole, Active: req.Active,
		},
	}, nil
}

func (c *caseAssistantCalls) ListPatientArchives(
	_ context.Context, req *ca.ListPatientArchivesReq, _ ...callopt.Option,
) (*ca.ListPatientArchivesResp, error) {
	c.patientArchives = req
	return &ca.ListPatientArchivesResp{
		Base: errno.OkBaseResp(), Archives: []*ca.ArchiveDTO{},
	}, nil
}

func (c *caseAssistantCalls) ImportStandardPackage(
	_ context.Context, req *ca.ImportStandardPackageReq, _ ...callopt.Option,
) (*ca.ImportStandardPackageResp, error) {
	c.packageImport = req
	return &ca.ImportStandardPackageResp{
		Base: errno.OkBaseResp(),
		Package: &ca.StandardPackageDTO{
			PackageId: "PKG_1", PackageKind: req.PackageKind, Version: req.Version,
		},
	}, nil
}

func (c *caseAssistantCalls) UpdateBedStatus(
	_ context.Context, req *ca.UpdateBedStatusReq, _ ...callopt.Option,
) (*ca.UpdateBedStatusResp, error) {
	c.bedUpdate = req
	return &ca.UpdateBedStatusResp{Base: errno.OkBaseResp(), Bed: &ca.BedDTO{BedId: req.BedId, Status: req.Status}}, nil
}

func (c *caseAssistantCalls) UpdateCareSource(
	_ context.Context, req *ca.UpdateCareSourceReq, _ ...callopt.Option,
) (*ca.UpdateCareSourceResp, error) {
	c.sourceUpdate = req
	return &ca.UpdateCareSourceResp{
		Base: errno.OkBaseResp(),
		Source: &ca.CareSourceDTO{
			SourceId: req.SourceId, Name: req.Name, Enabled: req.Enabled,
		},
	}, nil
}

func (c *caseAssistantCalls) CreateDocumentGenerationTask(
	_ context.Context, req *ca.CreateDocumentGenerationTaskReq, _ ...callopt.Option,
) (*ca.CreateDocumentGenerationTaskResp, error) {
	c.generation = req
	return &ca.CreateDocumentGenerationTaskResp{
		Base: errno.OkBaseResp(),
		Task: &ca.DocumentGenerationTaskDTO{TaskId: "GEN_1", Status: "PENDING"},
	}, nil
}

func (c *caseAssistantCalls) CreateCase(
	_ context.Context, req *ca.CreateCaseReq, _ ...callopt.Option,
) (*ca.CreateCaseResp, error) {
	c.create = req
	return &ca.CreateCaseResp{
		Base:          errno.OkBaseResp(),
		InpatientCase: &ca.InpatientCaseDTO{CaseNo: "CASE_1", PatientId: req.PatientId, Version: 1},
	}, nil
}

func (c *caseAssistantCalls) GetCase(
	context.Context, *ca.GetCaseReq, ...callopt.Option,
) (*ca.GetCaseResp, error) {
	return &ca.GetCaseResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
}

func TestCaseAssistantRoutesInjectDoctorAndMapErrors(t *testing.T) {
	calls := &caseAssistantCalls{}
	cfg := config.GatewayConfig{
		JWTSecret: "test-case-secret", AdminToken: "admin-secret", MediaDir: t.TempDir(),
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{}, CaseAssistant: calls,
	})
	h := g.Public(":8080")
	token, err := g.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"patient_id":"P1","doctor_id":"DOC_FORGED","profile":{"patient_id":"P1","display_name":"患者"},"reason":"建档"}`
	resp := send(h, "POST", "/v1/case-assistant/cases", token, body)
	if resp.Code != 200 ||
		calls.create == nil ||
		calls.create.DoctorId != "DOC_1" ||
		calls.create.RequestId != "req1" {
		t.Fatalf("response=%s request=%+v", resp.Body.String(), calls.create)
	}
	packageBody := `{"package_kind":"ICD10","name":"测试词表","version":"V1","source":"test","content_json":"{}"}`
	doctorImport := send(h, "POST", "/v1/case-assistant/standard-packages", token, packageBody)
	if doctorImport.Code != 401 {
		t.Fatalf("doctor standard package import = %s, want 401", doctorImport.Body.String())
	}
	adminImport := send(h, "POST", "/v1/case-assistant/standard-packages", "admin-secret", packageBody)
	if adminImport.Code != 200 || calls.packageImport == nil ||
		calls.packageImport.DoctorId != "TECH_ADMIN" || calls.packageImport.Version != "V1" {
		t.Fatalf("admin import response=%s request=%+v", adminImport.Body.String(), calls.packageImport)
	}
	patientToken, err := g.sign(rolePatient, "P_PATIENT")
	if err != nil {
		t.Fatal(err)
	}
	patientArchives := send(h, "GET", "/v1/patient/case-assistant/archives?limit=5", patientToken, "")
	if patientArchives.Code != 200 || calls.patientArchives == nil || calls.patientArchives.Limit != 5 {
		t.Fatalf("patient archives response=%s request=%+v", patientArchives.Body.String(), calls.patientArchives)
	}
	doctorAdmin := send(h, "POST", "/admin/case-assistant/doctor-ward-assignments", token,
		`{"target_doctor_id":"DOC_2","ward_id":"WARD_1","assignment_role":"COVERING","active":true,"reason":"测试"}`)
	if doctorAdmin.Code != 401 {
		t.Fatalf("doctor admin assignment response=%s", doctorAdmin.Body.String())
	}
	adminAssignment := send(h, "POST", "/admin/case-assistant/doctor-ward-assignments", "admin-secret",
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

	missing := send(h, "GET", "/v1/case-assistant/cases/missing", token, "")
	if missing.Code != 404 {
		t.Fatalf("missing response = %s", missing.Body.String())
	}
	bed := send(
		h,
		"PATCH",
		"/v1/case-assistant/beds/BED_1/status",
		token,
		`{"status":"MAINTENANCE","expected_version":2,"reason":"检修"}`,
	)
	if bed.Code != 200 || calls.bedUpdate == nil ||
		calls.bedUpdate.BedId != "BED_1" ||
		calls.bedUpdate.DoctorId != "DOC_1" ||
		calls.bedUpdate.RequestId != "req1" {
		t.Fatalf("bed update response=%s request=%+v", bed.Body.String(), calls.bedUpdate)
	}
	source := send(
		h,
		"PATCH",
		"/v1/case-assistant/care-sources/CARE_1",
		token,
		`{"name":"设备","task_categories":["VITAL_SIGNS"],"enabled":false,"reason":"停用"}`,
	)
	if source.Code != 200 || calls.sourceUpdate == nil ||
		calls.sourceUpdate.SourceId != "CARE_1" ||
		calls.sourceUpdate.DoctorId != "DOC_1" ||
		calls.sourceUpdate.RequestId != "req1" {
		t.Fatalf("source update response=%s request=%+v", source.Body.String(), calls.sourceUpdate)
	}
	generation := send(
		h,
		"POST",
		"/v1/case-assistant/document-generation-tasks",
		token,
		`{"encounter_no":"ENC_1","doc_type":"ADMISSION_RECORD","clinician_notes":"胸闷两天"}`,
	)
	if generation.Code != 200 || calls.generation == nil ||
		calls.generation.DoctorId != "DOC_1" ||
		calls.generation.RequestId != "req1" {
		t.Fatalf("generation response=%s request=%+v", generation.Body.String(), calls.generation)
	}
}
