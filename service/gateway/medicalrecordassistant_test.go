package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type medicalRecordAssistantCalls struct {
	medicalrecordassistantservice.Client
	create          *mra.CreateCaseReq
	bedUpdate       *mra.UpdateBedStatusReq
	sourceUpdate    *mra.UpdateCareSourceReq
	generation      *mra.CreateDocumentGenerationTaskReq
	packageImport   *mra.ImportStandardPackageReq
	wardAssignment  *mra.UpsertDoctorWardAssignmentReq
	patientArchives *mra.ListPatientArchivesReq
	preAdmission    *mra.CreatePreAdmissionReq
	nurseStation    *mra.CreateNurseStationReq
	nurseBoard      *mra.GetNurseStationBoardReq
	patientPortal   *mra.GetPatientInpatientPortalReq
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

func (c *medicalRecordAssistantCalls) UpdateCareSource(
	_ context.Context, req *mra.UpdateCareSourceReq, _ ...callopt.Option,
) (*mra.UpdateCareSourceResp, error) {
	c.sourceUpdate = req
	return &mra.UpdateCareSourceResp{
		Base: errno.OkBaseResp(),
		Source: &mra.CareSourceDTO{
			SourceId: req.SourceId, Name: req.Name, Enabled: req.Enabled,
		},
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

func (c *medicalRecordAssistantCalls) CreateCase(
	_ context.Context, req *mra.CreateCaseReq, _ ...callopt.Option,
) (*mra.CreateCaseResp, error) {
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
		`{"case_no":"CASE_1","source":"OUTPATIENT","department":"内科","ward_id":"WARD_1","admission_reason":"择期治疗","priority":"NORMAL","doctor_id":"DOC_FORGED"}`,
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
	source := send(
		h,
		"PATCH",
		"/v1/medical-record-assistant/care-sources/CARE_1",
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
		"/v1/medical-record-assistant/document-generation-tasks",
		token,
		`{"encounter_no":"ENC_1","doc_type":"ADMISSION_RECORD","clinician_notes":"胸闷两天"}`,
	)
	if generation.Code != 200 || calls.generation == nil ||
		calls.generation.DoctorId != "DOC_1" ||
		calls.generation.RequestId != "req1" {
		t.Fatalf("generation response=%s request=%+v", generation.Body.String(), calls.generation)
	}
}
