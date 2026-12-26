package biz

import (
	"context"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type clinicalResultStoreStub struct {
	ClinicalResultStore
	published []*mra.ClinicalResultDTO
}

func (s *clinicalResultStoreStub) PublishClinicalResult(
	_ context.Context, item *mra.ClinicalResultDTO, _, _ string,
) (*mra.ClinicalResultDTO, error) {
	copyItem := *item
	s.published = append(s.published, &copyItem)
	return &copyItem, nil
}

func imagingResultService(results *clinicalResultStoreStub) *Service {
	return NewService(Dependencies{
		Clinical: &cpoeClinicalStore{
			record: &mra.InpatientRecordDTO{
				RecordId: "REQUEST_1", ResourceType: "CLINICAL_REQUEST",
				EncounterNo: "ENC_1", WardId: "WARD_1",
				DataJson: `{"request_kind":"IMAGING"}`,
			},
		},
		Results: results,
		Organization: cpoeAuthorizationStore{
			kind: "RADIOLOGY",
			allowedAction: map[string]bool{
				"CLINICAL_RESULT_PUBLISH": true,
			},
		},
	})
}

func TestImagingResultRequiresImageReference(t *testing.T) {
	results := &clinicalResultStoreStub{}
	service := imagingResultService(results)

	_, err := service.PublishClinicalResult(
		t.Context(), &mra.PublishClinicalResultReq{
			RequestRecordId: "REQUEST_1", ResultKind: "IMAGING",
			SourceSystem: "PACS", SourceResultId: "PACS_1",
			SourceVersion: "1", Summary: "右肺结节", ContentJson: `{"conclusion":"结节"}`,
			PublishedAtMs: 1, RequestId: "REQ_IMAGING_1", OperatorId: "RAD_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want missing image reference rejection", err)
	}
	if len(results.published) != 0 {
		t.Fatalf("imaging result without attachment was persisted: %+v", results.published)
	}
}

func TestImagingResultPersistsValidatedImageReferences(t *testing.T) {
	results := &clinicalResultStoreStub{}
	service := imagingResultService(results)

	response, err := service.PublishClinicalResult(
		t.Context(), &mra.PublishClinicalResultReq{
			RequestRecordId: "REQUEST_1", ResultKind: "IMAGING",
			SourceSystem: "PACS", SourceResultId: "PACS_1",
			SourceVersion: "1", Summary: "右肺结节",
			ContentJson:   `{"conclusion":"结节","image_ids":["IMG_1","IMG_2"]}`,
			PublishedAtMs: 1, RequestId: "REQ_IMAGING_2", OperatorId: "RAD_1",
		},
	)
	if err != nil {
		t.Fatalf("publish imaging result: %v", err)
	}
	if response.ClinicalResult_ == nil || len(results.published) != 1 ||
		results.published[0].ContentJson != `{"conclusion":"结节","image_ids":["IMG_1","IMG_2"]}` {
		t.Fatalf("imaging result response=%+v published=%+v", response, results.published)
	}
}
