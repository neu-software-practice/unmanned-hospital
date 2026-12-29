package main

import (
	"context"
	"log"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/dal"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	store := dal.New(db)
	now := time.Now().UnixMilli()

	ward, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId:      "WARD_DEMO_01",
		Name:        "演示病区",
		Department:  "综合内科",
		Enabled:     true,
		Demo:        true,
		CreatedAtMs: now,
	}, "DEMO_SYSTEM", "SEED_WARD_DEMO_01")
	must(err)
	_, err = store.UpsertDoctorWardAssignment(
		ctx, "DOC_DEMO_01", ward.WardId, "ATTENDING", true, 0, 0,
		"演示医生病区访问", "DEMO_SYSTEM", "SEED_DOCTOR_WARD_DEMO_01",
	)
	must(err)
	must(seedDemoWardStandard(ctx, store, ward.WardId, now))
	bed, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId:         "BED_DEMO_01",
		WardId:        ward.WardId,
		RoomNo:        "A-01",
		BedNo:         "01",
		Status:        "AVAILABLE",
		AllowedGender: "ANY",
		Version:       1,
		Demo:          true,
		UpdatedAtMs:   now,
	}, "DEMO_SYSTEM", "SEED_BED_DEMO_01")
	must(err)
	must(seedDemoNurseStation(ctx, store, ward.WardId, bed.BedId, bed.Version, now))
	must(seedIntegrationActors(ctx, store, ward.WardId, now))
	inpatientCase, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo:    "CASE_DEMO_01",
		PatientId: "P_DEMO_CASE_01",
		Profile: &mra.CaseProfile{
			PatientId:       "P_DEMO_CASE_01",
			DisplayName:     "演示患者",
			Gender:          "FEMALE",
			Age:             46,
			Allergies:       []string{},
			ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"display_name":     "AVAILABLE",
			"gender":           "AVAILABLE",
			"age":              "AVAILABLE",
			"identity_no":      "NOT_PROVIDED",
			"contact":          "NOT_PROVIDED",
			"allergies":        "KNOWN_NONE",
			"chronic_diseases": "AVAILABLE",
			"past_history":     "NOT_PROVIDED",
			"personal_history": "NOT_PROVIDED",
			"family_history":   "NOT_PROVIDED",
			"immunizations":    "NOT_PROVIDED",
			"history_summary":  "NOT_PROVIDED",
		},
		Version:     1,
		Demo:        true,
		CreatedAtMs: now,
		UpdatedAtMs: now,
	}, "DEMO_SYSTEM", "初始化演示住院病案", "SEED_CASE_DEMO_01")
	must(err)
	preAdmission, err := store.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
		PreAdmissionNo:       "PRE_DEMO_01",
		CaseNo:               inpatientCase.CaseNo,
		Source:               "DIRECT",
		Department:           ward.Department,
		PreferredWardId:      ward.WardId,
		PreferredBedId:       bed.BedId,
		AdmissionReason:      "胸闷伴乏力",
		PreliminaryDiagnosis: "胸闷待查",
		ExpectedAdmittedAtMs: now,
		Priority:             "NORMAL",
		Attention:            "演示留观",
		Version:              1,
		Demo:                 true,
		CreatedAtMs:          now,
		UpdatedAtMs:          now,
	}, bed.BedId, now+24*60*60*1000, "DEMO_SYSTEM", "初始化演示预入院", "SEED_PRE_DEMO_01")
	must(err)
	encounter, admitted, err := store.AdmitPreAdmission(ctx, &mra.EncounterDTO{
		EncounterNo:                "ENC_DEMO_01",
		CaseNo:                     inpatientCase.CaseNo,
		WardId:                     ward.WardId,
		BedId:                      bed.BedId,
		AttendingDoctorId:          "DOC_DEMO_01",
		ResponsibleNursingResource: "模拟护理员 A",
		NursingLevel:               "LEVEL_2",
		ConditionLevel:             "STABLE",
		ChiefComplaint:             "胸闷伴乏力",
		AdmissionDiagnosis:         "胸闷待查",
		Status:                     "IN_HOSPITAL",
		AdmittedAtMs:               now,
		RecordedAtMs:               now,
		Version:                    1,
		Demo:                       true,
		UpdatedAtMs:                now,
	}, preAdmission.PreAdmissionNo, preAdmission.Version,
		"初始化演示住院", "DEMO_SYSTEM", "SEED_ADMIT_DEMO_01")
	must(err)
	if admitted == nil || encounter == nil {
		log.Fatal("medicalrecordassistant demo seed admission returned no encounter")
	}

	log.Printf("medicalrecordassistant demo seed ready: case=%s encounter=%s",
		inpatientCase.CaseNo, encounter.EncounterNo)
}

func seedIntegrationActors(
	ctx context.Context, store *dal.Store, wardID string, now int64,
) error {
	until := now + (10 * 365 * 24 * time.Hour).Milliseconds()
	for _, actor := range []struct {
		seedID, staffID, kind, role string
		permissions                 []string
	}{
		{
			seedID: "CRED_DEMO_LAB_001", staffID: "LAB_001",
			kind: "OTHER", role: "LAB",
			permissions: []string{
				"CLINICAL_REQUEST_EXECUTE", "CLINICAL_RESULT_PUBLISH",
				"INPATIENT_RECORD_VIEW",
			},
		},
		{
			seedID: "CRED_DEMO_REGISTRAR_001", staffID: "REGISTRAR_DEMO_01",
			kind: "REGISTRAR", role: "REGISTRAR",
			permissions: []string{"ADMISSION_MANAGE"},
		},
	} {
		if _, err := store.UpsertStaffCredential(ctx, &mra.StaffCredentialDTO{
			CredentialId: actor.seedID, StaffId: actor.staffID,
			StaffKind: actor.kind, JobRole: actor.role, Status: "ACTIVE",
			Permissions: actor.permissions, ValidFromMs: now - 1_000,
			ValidUntilMs: until, Reason: "演示联调身份",
		}, "DEMO_SYSTEM", "SEED_"+actor.seedID); err != nil {
			return err
		}
		if _, err := store.CreateCoverageAssignment(ctx, &mra.CoverageAssignmentDTO{
			CoverageId: "COVER_DEMO_" + actor.role, StaffId: actor.staffID,
			StaffKind: "OTHER", WardId: wardID, CoverageRole: actor.role,
			Scopes: actor.permissions, ValidFromMs: now - 1_000,
			ValidUntilMs: until, Reason: "演示联调病区覆盖",
		}, "DEMO_SYSTEM", "SEED_COVER_"+actor.role); err != nil {
			return err
		}
	}
	return nil
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

type demoReadinessWriter interface {
	CreateWardStandard(
		context.Context, *mra.WardStandardDTO, string, string,
	) (*mra.WardStandardDTO, error)
	PublishWardStandard(
		context.Context, string, int64, string, string, string,
	) (*mra.WardStandardDTO, error)
	CreateNurseStation(
		context.Context, *mra.NurseStationDTO, string, string,
	) (*mra.NurseStationDTO, error)
	AssignBedNurseStation(
		context.Context, string, string, int64, string, string, string,
	) (*mra.BedDTO, error)
}

func seedDemoWardStandard(
	ctx context.Context, store demoReadinessWriter, wardID string, now int64,
) error {
	standard, err := store.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId:          "STD_DEMO_01",
		WardId:              wardID,
		WardType:            "GENERAL",
		SupportedCareLevels: []string{"LEVEL_2"},
		ConfigJson:          "{}",
		EffectiveFromMs:     now,
		Reason:              "演示病区服务标准",
	}, "DEMO_SYSTEM", "SEED_WARD_STANDARD_DEMO_01")
	if err != nil || standard.Status == "PUBLISHED" {
		return err
	}
	_, err = store.PublishWardStandard(
		ctx, standard.StandardId, standard.Version,
		"启用演示病区服务标准", "DEMO_SYSTEM", "SEED_WARD_STANDARD_PUBLISH_DEMO_01",
	)
	return err
}

func seedDemoNurseStation(
	ctx context.Context, store demoReadinessWriter, wardID, bedID string,
	bedVersion, now int64,
) error {
	station, err := store.CreateNurseStation(ctx, &mra.NurseStationDTO{
		NurseStationId: "NURSE_STATION_DEMO_01",
		WardId:         wardID,
		Name:           "演示病区护士站",
		Enabled:        true,
		Demo:           true,
		CreatedAtMs:    now,
	}, "DEMO_SYSTEM", "SEED_NURSE_STATION_DEMO_01")
	if err != nil {
		return err
	}
	_, err = store.AssignBedNurseStation(
		ctx, bedID, station.NurseStationId, bedVersion,
		"演示床位归属护士站", "DEMO_SYSTEM", "SEED_BED_NURSE_STATION_DEMO_01",
	)
	return err
}
