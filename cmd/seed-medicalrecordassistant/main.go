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
	must(seedDemoTerminology(ctx, store))
	caseNo, encounterNo := seedDemoAdmission(ctx, store, ward, bed, now)
	log.Printf("medicalrecordassistant demo seed ready: case=%s encounter=%s",
		caseNo, encounterNo)
}

// seedDemoAdmission is idempotent: repeated make up runs reuse the demo
// encounter instead of tripping the active-admission guard.
func seedDemoAdmission(
	ctx context.Context, store *dal.Store, ward *mra.WardDTO, bed *mra.BedDTO, now int64,
) (string, string) {
	if existing, err := store.GetEncounter(ctx, "ENC_DEMO_01"); err == nil && existing != nil {
		return existing.CaseNo, existing.EncounterNo
	}
	inpatientCase, err := store.GetCaseByPatient(ctx, "P_DEMO_CASE_01")
	if err != nil {
		inpatientCase, err = store.CreateCase(ctx, &mra.InpatientCaseDTO{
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
	}
	if active, err := store.ListPreAdmissions(ctx, "P_DEMO_CASE_01", "", "RESERVED", 10, 0); err == nil && len(active) > 0 {
		preAdmission := active[0]
		encounter, admitted, admitErr := store.AdmitPreAdmission(ctx, &mra.EncounterDTO{
			EncounterNo:                "ENC_DEMO_01",
			CaseNo:                     preAdmission.CaseNo,
			WardId:                     preAdmission.PreferredWardId,
			BedId:                      preAdmission.PreferredBedId,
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
		must(admitErr)
		if admitted == nil || encounter == nil {
			log.Fatal("medicalrecordassistant demo seed admission returned no encounter")
		}
		return inpatientCase.CaseNo, encounter.EncounterNo
	}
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
	if preAdmission.Status == "ADMITTED" && preAdmission.EncounterNo != "" {
		return inpatientCase.CaseNo, preAdmission.EncounterNo
	}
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
	return inpatientCase.CaseNo, encounter.EncounterNo
}

func seedDemoTerminology(ctx context.Context, store *dal.Store) error {
	const content = `{"items":[
{"code":"T_PNEUMONIA","term":"社区获得性肺炎","synonyms":["肺炎","肺部感染","CAP"]},
{"code":"T_HYPERTENSION","term":"原发性高血压","synonyms":["高血压"]},
{"code":"T_DIABETES","term":"2型糖尿病","synonyms":["糖尿病"]},
{"code":"T_CHEST_PAIN","term":"胸痛","synonyms":["胸闷","胸部疼痛"]},
{"code":"T_FEVER","term":"发热","synonyms":["发烧","高热"]},
{"code":"T_COUGH","term":"咳嗽","synonyms":["干咳","咳痰"]},
{"code":"T_ABDOMINAL_PAIN","term":"腹痛","synonyms":["腹部疼痛","肚子痛"]},
{"code":"T_ANEMIA","term":"贫血","synonyms":["血红蛋白偏低"]},
{"code":"T_CORONARY","term":"冠心病","synonyms":["冠状动脉粥样硬化性心脏病"]},
{"code":"T_GASTRITIS","term":"慢性胃炎","synonyms":["胃炎"]}
]}`
	_, err := store.ImportStandardPackage(ctx, &mra.StandardPackageDTO{
		PackageId: "STD_TERMINOLOGY_DEMO_V1", PackageKind: "TERMINOLOGY",
		Name: "演示标准术语", Version: "DEMO_CASE_V1", Source: "DEMO", Demo: true,
	}, content, "DEMO_SYSTEM", "SEED_TERMINOLOGY_DEMO_V1")
	return err
}

func seedIntegrationActors(
	ctx context.Context, store *dal.Store, wardID string, now int64,
) error {
	until := now + (10 * 365 * 24 * time.Hour).Milliseconds()
	for _, actor := range []struct {
		seedID, staffID, kind, role, coverageSuffix string
		permissions                                 []string
	}{
		{
			seedID: "CRED_DEMO_LAB_001", staffID: "LAB_001",
			kind: "OTHER", role: "LAB", coverageSuffix: "LAB",
			permissions: []string{
				"CLINICAL_REQUEST_EXECUTE", "CLINICAL_RESULT_PUBLISH",
				"INPATIENT_RECORD_VIEW",
			},
		},
		{
			seedID: "CRED_DEMO_REGISTRAR_001", staffID: "REGISTRAR_DEMO_01",
			kind: "REGISTRAR", role: "REGISTRAR", coverageSuffix: "REGISTRAR",
			permissions: []string{"ADMISSION_MANAGE"},
		},
		{
			seedID: "CRED_DEMO_NURSE_001", staffID: "NURSE_DEMO_01",
			kind: "NURSE", role: "RESPONSIBLE_NURSE", coverageSuffix: "NURSE_001",
			permissions: []string{
				"NURSING_TASK_EXECUTE", "OBSERVATION_RECORD",
				"MEDICATION_ADMINISTER", "SAFETY_EVENT_REPORT",
			},
		},
		{
			seedID: "CRED_DEMO_CASHIER_001", staffID: "CASHIER_DEMO_01",
			kind: "CASHIER", role: "CASHIER", coverageSuffix: "CASHIER_001",
			permissions: []string{"BILLING_MANAGE", "PRICE_MANAGE"},
		},
		{
			seedID: "CRED_DEMO_CASHIER_002", staffID: "CASHIER_DEMO_02",
			kind: "CASHIER", role: "CASHIER", coverageSuffix: "CASHIER_002",
			permissions: []string{"BILLING_MANAGE", "PRICE_MANAGE"},
		},
		{
			seedID: "CRED_DEMO_PHARMACIST_001", staffID: "PHARMACIST_DEMO_01",
			kind: "PHARMACIST", role: "PHARMACIST", coverageSuffix: "PHARMACIST_001",
			permissions: []string{
				"PHARMACY_REVIEW", "MEDICATION_DISPENSE",
				"MEDICATION_RETURN_MANAGE",
			},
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
			CoverageId: "COVER_DEMO_" + actor.coverageSuffix, StaffId: actor.staffID,
			StaffKind: "OTHER", WardId: wardID, CoverageRole: actor.role,
			Scopes: actor.permissions, ValidFromMs: now - 1_000,
			ValidUntilMs: until, Reason: "演示联调病区覆盖",
		}, "DEMO_SYSTEM", "SEED_COVER_"+actor.coverageSuffix); err != nil {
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
