package biz

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type fakeCaseStore struct {
	caseByNo      map[string]*mra.InpatientCaseDTO
	candidateByID map[string]*mra.ImportCandidateDTO
	acceptCalls   int
	updated       *mra.InpatientCaseDTO
}

func newFakeCaseStore() *fakeCaseStore {
	return &fakeCaseStore{
		caseByNo:      map[string]*mra.InpatientCaseDTO{},
		candidateByID: map[string]*mra.ImportCandidateDTO{},
	}
}

func (s *fakeCaseStore) CreateCase(
	_ context.Context, item *mra.InpatientCaseDTO, _, _, _ string,
) (*mra.InpatientCaseDTO, error) {
	if existing := s.caseByPatient(item.PatientId); existing != nil {
		return existing, nil
	}
	out := cloneCase(item)
	s.caseByNo[out.CaseNo] = out
	return out, nil
}

func (s *fakeCaseStore) GetCase(_ context.Context, caseNo string) (*mra.InpatientCaseDTO, error) {
	if item := s.caseByNo[caseNo]; item != nil {
		return cloneCase(item), nil
	}
	return nil, errno.ErrNotFound
}

func (s *fakeCaseStore) GetCaseByPatient(_ context.Context, patientID string) (*mra.InpatientCaseDTO, error) {
	if item := s.caseByPatient(patientID); item != nil {
		return cloneCase(item), nil
	}
	return nil, errno.ErrNotFound
}

func (s *fakeCaseStore) caseByPatient(patientID string) *mra.InpatientCaseDTO {
	for _, item := range s.caseByNo {
		if item.PatientId == patientID {
			return item
		}
	}
	return nil
}

func (s *fakeCaseStore) ListCases(
	_ context.Context, patientID string, _, _ int32,
) ([]*mra.InpatientCaseDTO, error) {
	out := []*mra.InpatientCaseDTO{}
	for _, item := range s.caseByNo {
		if patientID == "" || item.PatientId == patientID {
			out = append(out, cloneCase(item))
		}
	}
	return out, nil
}

func (s *fakeCaseStore) UpdateCase(
	_ context.Context,
	caseNo string,
	expectedVersion int64,
	profile *mra.CaseProfile,
	states map[string]string,
	_ []string,
	_, _, _ string,
) (*mra.InpatientCaseDTO, error) {
	item := s.caseByNo[caseNo]
	if item == nil {
		return nil, errno.ErrNotFound
	}
	if item.Version != expectedVersion {
		return nil, errno.ErrInvalidParam.WithMsg("version conflict")
	}
	item.Profile = cloneProfile(profile)
	item.FieldStates = cloneStates(states)
	item.Version++
	s.updated = cloneCase(item)
	return cloneCase(item), nil
}

func TestUpdateCaseAppliesOnlyChangedFields(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo:    "CASE_1",
		PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId:       "P1",
			DisplayName:     "旧姓名",
			Allergies:       []string{"青霉素"},
			ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			fieldDisplayName:     stateAvailable,
			fieldAllergies:       stateAvailable,
			fieldChronicDiseases: stateAvailable,
		},
		Version: 1,
	}
	s := newCaseService(store, nil)
	_, err := s.UpdateCase(t.Context(), &mra.UpdateCaseReq{
		CaseNo:          "CASE_1",
		ExpectedVersion: 1,
		Profile: &mra.CaseProfile{
			PatientId:       "P1",
			DisplayName:     "新姓名",
			Allergies:       []string{},
			ChronicDiseases: []string{},
		},
		FieldStates:   map[string]string{fieldDisplayName: stateAvailable},
		ChangedFields: []string{fieldDisplayName},
		Reason:        "更正姓名",
		DoctorId:      "DOC_1",
		RequestId:     "REQ_UPDATE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.updated.Profile.DisplayName != "新姓名" ||
		!slices.Equal(store.updated.Profile.Allergies, []string{"青霉素"}) ||
		!slices.Equal(store.updated.Profile.ChronicDiseases, []string{"高血压"}) {
		t.Fatalf("unselected fields were cleared: %+v", store.updated.Profile)
	}
}

func (s *fakeCaseStore) SaveImportCandidate(
	_ context.Context, item *mra.ImportCandidateDTO, _, _ string,
) (*mra.ImportCandidateDTO, error) {
	s.candidateByID[item.CandidateId] = cloneCandidate(item)
	return cloneCandidate(item), nil
}

func (s *fakeCaseStore) GetImportCandidate(
	_ context.Context, candidateID string,
) (*mra.ImportCandidateDTO, error) {
	if item := s.candidateByID[candidateID]; item != nil {
		return cloneCandidate(item), nil
	}
	return nil, errno.ErrNotFound
}

func (s *fakeCaseStore) DiscardImportCandidate(
	_ context.Context, candidateID, _, _, _ string,
) error {
	item := s.candidateByID[candidateID]
	if item == nil {
		return errno.ErrNotFound
	}
	if item.Status == "ACCEPTED" {
		return errno.ErrInvalidParam.WithMsg("candidate already accepted")
	}
	item.Status = "DISCARDED"
	return nil
}

func (s *fakeCaseStore) AcceptImportCandidate(
	_ context.Context,
	candidateID, caseNo string,
	expectedVersion int64,
	profile *mra.CaseProfile,
	states map[string]string,
	_ []string,
	_, _, _ string,
) (*mra.InpatientCaseDTO, error) {
	s.acceptCalls++
	candidate := s.candidateByID[candidateID]
	if candidate == nil {
		return nil, errno.ErrNotFound
	}
	if candidate.Status != "PENDING" {
		return nil, errno.ErrInvalidParam.WithMsg("candidate is not pending")
	}
	item := s.caseByNo[caseNo]
	if item == nil {
		if expectedVersion != 0 {
			return nil, errno.ErrSessionBusy.WithMsg("case version conflict")
		}
		item = &mra.InpatientCaseDTO{
			CaseNo:      caseNo,
			PatientId:   candidate.PatientId,
			Version:     1,
			CreatedAtMs: candidate.FetchedAtMs,
			UpdatedAtMs: candidate.FetchedAtMs,
		}
		s.caseByNo[caseNo] = item
	} else {
		if item.Version != expectedVersion {
			return nil, errno.ErrSessionBusy.WithMsg("case version conflict")
		}
		item.Version++
		item.UpdatedAtMs = candidate.FetchedAtMs
	}
	item.Profile = cloneProfile(profile)
	item.FieldStates = cloneStates(states)
	candidate.CaseNo = caseNo
	candidate.Status = "ACCEPTED"
	candidate.AcceptedAtMs = candidate.FetchedAtMs
	return cloneCase(item), nil
}

func cloneCase(in *mra.InpatientCaseDTO) *mra.InpatientCaseDTO {
	if in == nil {
		return nil
	}
	out := *in
	out.Profile = cloneProfile(in.Profile)
	out.FieldStates = cloneStates(in.FieldStates)
	return &out
}

func cloneCandidate(in *mra.ImportCandidateDTO) *mra.ImportCandidateDTO {
	if in == nil {
		return nil
	}
	out := *in
	out.Profile = cloneProfile(in.Profile)
	out.FieldStates = cloneStates(in.FieldStates)
	out.CurrentValues = cloneStates(in.CurrentValues)
	out.DiffFields = cloneStates(in.DiffFields)
	return &out
}

type fakeImportSource struct {
	resp *record.GetInpatientCaseImportSourceResp
	err  error
}

type fakeOutpatientImportSource struct {
	data *OutpatientImportData
}

func (s fakeOutpatientImportSource) GetOutpatientImportSource(
	context.Context, string, string,
) (*OutpatientImportData, error) {
	return s.data, nil
}

func (s fakeImportSource) GetInpatientCaseImportSource(
	context.Context, *record.GetInpatientCaseImportSourceReq,
) (*record.GetInpatientCaseImportSourceResp, error) {
	return s.resp, s.err
}

func newCaseService(store CaseStore, source ImportSource) *Service {
	s := NewService(Dependencies{Cases: store, ImportSource: source})
	s.now = func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	s.id = func(prefix string) string { return prefix + "TEST" }
	return s
}

func TestCreateImportCandidateStoresOnlySelectableDiffs(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo:    "CASE_1",
		PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId: "P1",
			Allergies: []string{"青霉素"},
		},
		FieldStates: map[string]string{fieldAllergies: stateAvailable},
		Version:     1,
	}
	source := fakeImportSource{resp: &record.GetInpatientCaseImportSourceResp{
		Base:             &base.BaseResp{},
		SourceSnapshotId: "SRC_1",
		SourceVersion:    "V1",
		FetchedAtMs:      123,
		Allergies: &record.ImportStringListField{
			Values: []string{"青霉素", "头孢"},
			State:  stateAvailable,
		},
		Gender: &record.ImportTextField{State: stateNotProvided},
		PastVisits: []*record.ImportPastVisit{{
			SessionId: "S1", ConsultMode: "HUMAN", DoctorName: "医生甲",
			ChiefComplaint: "咳嗽", Diagnosis: "上呼吸道感染", Advice: "观察",
			CreatedAtMs: 1_600_000_000_000,
		}},
	}}
	s := newCaseService(store, source)

	resp, err := s.CreateImportCandidate(t.Context(), &mra.CreateImportCandidateReq{
		PatientId: "P1",
		DoctorId:  "DOC_1",
		RequestId: "REQ_IMPORT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Candidate.CandidateId != "IMP_TEST" ||
		resp.Candidate.CaseNo != "CASE_1" ||
		len(resp.Candidate.DiffFields) != 1 ||
		resp.Candidate.DiffFields[fieldAllergies] == "" ||
		resp.Candidate.FieldStates[fieldGender] != stateNotProvided ||
		len(resp.Candidate.PastVisits) != 1 ||
		resp.Candidate.PastVisits[0].SessionId != "S1" ||
		resp.Candidate.PastVisits[0].SourceSnapshotId != "SRC_1" {
		t.Fatalf("unexpected candidate: %+v", resp.Candidate)
	}
}

func TestCreateImportCandidateIncludesSignedOutpatientVisits(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId: "P1", Allergies: []string{"青霉素"},
		},
		FieldStates: map[string]string{fieldAllergies: stateAvailable},
		Version:     1,
	}
	service := NewService(Dependencies{
		Cases: store,
		ImportSource: fakeImportSource{resp: &record.GetInpatientCaseImportSourceResp{
			Base: &base.BaseResp{}, SourceSnapshotId: "RECORD_1",
			SourceVersion: "1", Allergies: &record.ImportStringListField{
				Values: []string{"青霉素"}, State: stateAvailable,
			},
		}},
		OutpatientImport: fakeOutpatientImportSource{data: &OutpatientImportData{
			SourceSnapshotID: "TRIAGE_1", SourceVersion: "V2", FetchedAtMs: 200,
			PastVisits: []*mra.CasePastVisitDTO{{
				PastVisitId: "PV_OUTPATIENT_1", SessionId: "ENC_VISIT_1",
				ConsultMode: "OUTPATIENT", DoctorName: "医生甲",
				ChiefComplaint: "胸闷", Diagnosis: "冠心病", Advice: "收住院",
				CreatedAtMs: 190,
			}},
		}},
	})
	service.now = func() time.Time { return time.UnixMilli(250) }
	service.id = func(prefix string) string { return prefix + "IMPORTED" }

	resp, err := service.CreateImportCandidate(t.Context(), &mra.CreateImportCandidateReq{
		PatientId: "P1", DoctorId: "DOC_1", RequestId: "REQ_OUTPATIENT_IMPORT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Candidate.Status != "PENDING" || len(resp.Candidate.PastVisits) != 1 ||
		resp.Candidate.PastVisits[0].SessionId != "ENC_VISIT_1" ||
		resp.Candidate.PastVisits[0].SourceSnapshotId != "TRIAGE_1" {
		t.Fatalf("candidate=%+v, want signed outpatient visit in pending import",
			resp.Candidate)
	}
}

func TestRecordImportFailureIsRecordedWithoutTouchingCase(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo:      "CASE_1",
		PatientId:   "P1",
		Profile:     &mra.CaseProfile{PatientId: "P1", Allergies: []string{"青霉素"}},
		FieldStates: map[string]string{fieldAllergies: stateAvailable},
		Version:     1,
	}
	s := newCaseService(store, fakeImportSource{err: errors.New("record unavailable")})

	resp, err := s.CreateImportCandidate(t.Context(), &mra.CreateImportCandidateReq{
		PatientId: "P1",
		DoctorId:  "DOC_1",
		RequestId: "REQ_FAIL",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Candidate.Status != "IMPORT_FAILED" {
		t.Fatalf("candidate status = %q, want IMPORT_FAILED", resp.Candidate.Status)
	}
	if got := store.caseByNo["CASE_1"].Profile.Allergies; !slices.Equal(got, []string{"青霉素"}) {
		t.Fatalf("case changed after failed import: %v", got)
	}
}

func TestAcceptImportCandidateAppliesSelectionAndRejectsUnavailableField(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo:    "CASE_1",
		PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId:       "P1",
			DisplayName:     "住院姓名",
			Allergies:       []string{"青霉素"},
			ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			fieldDisplayName:     stateAvailable,
			fieldAllergies:       stateAvailable,
			fieldChronicDiseases: stateAvailable,
		},
		Version: 3,
	}
	store.candidateByID["IMP_1"] = &mra.ImportCandidateDTO{
		CandidateId: "IMP_1",
		PatientId:   "P1",
		CaseNo:      "CASE_1",
		Status:      "PENDING",
		Profile: &mra.CaseProfile{
			PatientId:       "P1",
			DisplayName:     "来源姓名",
			Allergies:       []string{"头孢"},
			ChronicDiseases: []string{"糖尿病"},
		},
		FieldStates: map[string]string{
			fieldDisplayName:     stateAvailable,
			fieldAllergies:       stateAvailable,
			fieldChronicDiseases: stateNotProvided,
		},
	}
	s := newCaseService(store, nil)

	if _, err := s.AcceptImportCandidate(t.Context(), &mra.AcceptImportCandidateReq{
		CandidateId:    "IMP_1",
		SelectedFields: []string{fieldChronicDiseases},
		Reason:         "确认",
		DoctorId:       "DOC_1",
		RequestId:      "REQ_BAD",
	}); errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("unavailable field error = %v", err)
	}
	if store.acceptCalls != 0 {
		t.Fatal("unavailable selection reached the store")
	}

	resp, err := s.AcceptImportCandidate(t.Context(), &mra.AcceptImportCandidateReq{
		CandidateId:    "IMP_1",
		SelectedFields: []string{fieldAllergies},
		Reason:         "确认来源更新",
		DoctorId:       "DOC_1",
		RequestId:      "REQ_OK",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.InpatientCase.Version != 4 ||
		!slices.Equal(resp.InpatientCase.Profile.Allergies, []string{"头孢"}) ||
		resp.InpatientCase.Profile.DisplayName != "住院姓名" ||
		!slices.Equal(resp.InpatientCase.Profile.ChronicDiseases, []string{"高血压"}) {
		t.Fatalf("unexpected accepted case: %+v", resp.InpatientCase)
	}
}

func TestAcceptImportCandidateAllowsSignedVisitWithoutProfileChange(t *testing.T) {
	store := newFakeCaseStore()
	store.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId: "P1", DisplayName: "患者甲", Allergies: []string{},
		},
		FieldStates: map[string]string{
			fieldDisplayName: stateAvailable,
			fieldAllergies:   stateKnownNone,
		},
		Version: 2,
	}
	store.candidateByID["IMP_VISIT"] = &mra.ImportCandidateDTO{
		CandidateId: "IMP_VISIT", PatientId: "P1", CaseNo: "CASE_1",
		Status: "PENDING",
		Profile: &mra.CaseProfile{
			PatientId: "P1", DisplayName: "患者甲", Allergies: []string{},
		},
		FieldStates: map[string]string{
			fieldDisplayName: stateAvailable,
			fieldAllergies:   stateKnownNone,
		},
		PastVisits: []*mra.CasePastVisitDTO{{
			PastVisitId: "PV_1", SessionId: "ENC_1",
			ConsultMode: "OUTPATIENT", Diagnosis: "胸痛",
		}},
	}
	service := newCaseService(store, nil)

	if _, err := service.AcceptImportCandidate(
		t.Context(), &mra.AcceptImportCandidateReq{
			CandidateId: "IMP_VISIT", SelectedFields: []string{fieldDisplayName},
			Reason: "导入已签门诊就诊", RequestId: "REQ_ACCEPT_VISIT",
			DoctorId: "DOC_1",
		},
	); err != nil {
		t.Fatalf("accept visit-only import: %v", err)
	}
	if store.acceptCalls != 1 {
		t.Fatalf("accept calls=%d, want 1", store.acceptCalls)
	}
}
