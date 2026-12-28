package biz

import (
	"context"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/inpatientadapter"
)

type clinicalRequestSyncStub struct {
	record    *mra.InpatientRecordDTO
	encounter *mra.EncounterDTO
	calls     int
}

type transitionReplayClinicalStore struct {
	patientClinicalStore
}

func (s *transitionReplayClinicalStore) TransitionApplied(
	context.Context, string, string,
) (bool, error) {
	return true, nil
}

func (s *clinicalRequestSyncStub) SyncClinicalRequest(
	_ context.Context, record *mra.InpatientRecordDTO,
	encounter *mra.EncounterDTO, _ string,
) error {
	s.calls++
	s.record = record
	s.encounter = encounter
	return nil
}

func TestCreateClinicalRequestSynchronizesExistingExamScheduler(t *testing.T) {
	clinical := &medicationClinicalStore{}
	catalog := &fakeDrugCatalog{}
	syncer := &clinicalRequestSyncStub{}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Access: encounterAccessAllowed{}, DrugCatalog: catalog,
		RequestSync: syncer,
	})
	service.now = func() time.Time { return time.UnixMilli(1_800_000_000_000) }
	service.id = func(prefix string) string { return prefix + "SYNC" }

	response, err := service.CreateInpatientRecord(
		t.Context(), &mra.CreateInpatientRecordReq{
			ResourceType: "CLINICAL_REQUEST", BusinessNo: "LAB_1",
			EncounterNo: "ENC_1", Priority: "URGENT",
			DataJson:      `{"request_kind":"LAB","exam_item_id":"CBC"}`,
			EffectiveAtMs: 1_800_000_000_000,
			RequestId:     "REQ_CLINICAL_SYNC", DoctorId: "DOC_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if syncer.calls != 1 || syncer.record == nil ||
		syncer.record.RecordId != response.Record.RecordId ||
		syncer.encounter == nil || syncer.encounter.PatientId != "P1" {
		t.Fatalf("sync calls=%d record=%+v encounter=%+v response=%+v",
			syncer.calls, syncer.record, syncer.encounter, response)
	}
}

type clinicalAdapterStub struct {
	domain inpatientadapter.Domain
	submit *inpatientadapter.Command
}

func (s *clinicalAdapterStub) AdapterDomain() inpatientadapter.Domain {
	return s.domain
}

func (s *clinicalAdapterStub) Status(context.Context) inpatientadapter.AdapterStatus {
	return inpatientadapter.AdapterStatus{
		Domain: s.domain, State: inpatientadapter.AdapterConnected,
	}
}

func (s *clinicalAdapterStub) Submit(
	_ context.Context, command inpatientadapter.Command,
) (inpatientadapter.Receipt, error) {
	copyCommand := command
	s.submit = &copyCommand
	return inpatientadapter.Receipt{
		State:             inpatientadapter.ReceiptSucceeded,
		ProviderRequestID: command.RequestID,
		AuthorityQuery:    "/requests/" + command.RequestID,
		FinalFactID:       "FINAL_1", EvidenceBoundary: "REAL_PROVIDER",
	}, nil
}

func (s *clinicalAdapterStub) Query(
	context.Context, string,
) (inpatientadapter.Receipt, error) {
	return inpatientadapter.Receipt{}, nil
}

func TestCreateClinicalRequestSubmitsToConfiguredExternalAdapter(t *testing.T) {
	adapter := &clinicalAdapterStub{domain: inpatientadapter.DomainImaging}
	scheduler := &clinicalRequestSyncStub{}
	service := NewService(Dependencies{
		Clinical: &medicationClinicalStore{},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Access:           encounterAccessAllowed{},
		RequestSync:      scheduler,
		ExternalAdapters: []inpatientadapter.Adapter{adapter},
	})
	service.now = func() time.Time { return time.UnixMilli(1_800_000_000_000) }
	service.id = func(prefix string) string { return prefix + "ADAPTER" }

	_, err := service.CreateInpatientRecord(
		t.Context(), &mra.CreateInpatientRecordReq{
			ResourceType: "CLINICAL_REQUEST", BusinessNo: "IMG_1",
			EncounterNo: "ENC_1", Priority: "URGENT",
			DataJson:      `{"request_kind":"IMAGING","exam_item_id":"CT"}`,
			EffectiveAtMs: 1_800_000_000_000,
			RequestId:     "REQ_IMAGE_ADAPTER", DoctorId: "DOC_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.submit == nil ||
		adapter.submit.Domain != inpatientadapter.DomainImaging ||
		adapter.submit.EncounterNo != "ENC_1" ||
		adapter.submit.PatientID != "P1" ||
		adapter.submit.RequestID != "IREC_ADAPTER:1" ||
		adapter.submit.Operation != "SYNC_REQUESTED" {
		t.Fatalf("adapter command=%+v", adapter.submit)
	}
	if scheduler.calls != 0 {
		t.Fatalf("configured formal adapter also used scheduling bridge %d times",
			scheduler.calls)
	}
}

func TestClinicalRequestTransitionReplayRetriesExternalSynchronization(t *testing.T) {
	clinical := &transitionReplayClinicalStore{
		patientClinicalStore: patientClinicalStore{
			record: &mra.InpatientRecordDTO{
				RecordId: "IREC_REPLAY", ResourceType: "CLINICAL_REQUEST",
				EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
				Status: "ACCEPTED", Version: 2,
				DataJson: `{"request_kind":"LAB","exam_item_id":"CBC"}`,
			},
		},
	}
	scheduler := &clinicalRequestSyncStub{}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Access: encounterAccessAllowed{}, RequestSync: scheduler,
	})

	response, err := service.TransitionInpatientRecord(
		t.Context(), &mra.TransitionInpatientRecordReq{
			RecordId: "IREC_REPLAY", Action: "ACCEPT", ExpectedVersion: 1,
			Reason: "重试已提交的受理", RequestId: "REQ_REPLAY",
			DoctorId: "DOC_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if response.Record == nil || response.Record.Status != "ACCEPTED" ||
		scheduler.calls != 1 {
		t.Fatalf("response=%+v sync_calls=%d, want stored fact and retried sync",
			response, scheduler.calls)
	}
}
