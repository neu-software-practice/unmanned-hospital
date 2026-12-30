package handler

import (
	"context"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type handlerQualityListStore struct {
	biz.QualityStore
	documentID string
	limit      int32
	offset     int32
	doctorID   string
	calls      int
}

func (s *handlerQualityListStore) ListQualityRunsByDocument(
	_ context.Context, documentID string, limit, offset int32,
) ([]*mra.QualityRunDTO, error) {
	s.calls++
	s.documentID, s.limit, s.offset = documentID, limit, offset
	return []*mra.QualityRunDTO{{
		RunId: "QRUN_1", DocumentId: documentID, DocumentVersionId: "VER_1",
		DocumentVersion: 1, DeterministicStatus: "PASS", AiStatus: "FAILED",
		BlockerCount: 1, DefectCount: 2, AiErrorCode: "MODEL_DISABLED",
		AiErrorMessage: "quality model is disabled", CreatedAtMs: 1000,
	}}, nil
}

type handlerQualityAccessStore struct {
	biz.AccessStore
	doctorID   string
	documentID string
	calls      int
}

func (s *handlerQualityAccessStore) RequireDocumentAccess(
	_ context.Context, doctorID, documentID string,
) error {
	s.calls++
	s.doctorID, s.documentID = doctorID, documentID
	return nil
}

func (s *handlerQualityAccessStore) AuditAccess(
	context.Context, string, string, string, string, string,
) error {
	return nil
}

func TestListDocumentQualityRunsOverridesForgedDoctorID(t *testing.T) {
	store := &handlerQualityListStore{}
	access := &handlerQualityAccessStore{}
	h := New(biz.NewService(biz.Dependencies{Quality: store, Access: access}))
	ctx := metainfo.WithPersistentValue(t.Context(), "x-doctor-id", "DOC_TRUSTED")
	limit, offset := int32(10), int32(1)
	forged := "DOC_FORGED"
	resp, err := h.ListDocumentQualityRuns(ctx, &mra.ListDocumentQualityRunsReq{
		DocumentId: "DOC_1", Limit: &limit, Offset: &offset, DoctorId: &forged,
	})
	if err != nil || resp == nil || resp.Base == nil || resp.Base.Code != 0 {
		t.Fatalf("response=%+v err=%v", resp, err)
	}
	if store.calls != 1 || store.documentID != "DOC_1" ||
		store.limit != 10 || store.offset != 1 ||
		access.calls != 1 || access.doctorID != "DOC_TRUSTED" ||
		access.documentID != "DOC_1" {
		t.Fatalf("store=%+v access=%+v", store, access)
	}
	if len(resp.Runs) != 1 || resp.Runs[0].RunId != "QRUN_1" ||
		resp.Runs[0].AiErrorCode != "MODEL_DISABLED" ||
		resp.Runs[0].AiErrorMessage != "quality model is disabled" ||
		resp.Runs[0].BlockerCount != 1 || resp.Runs[0].DefectCount != 2 {
		t.Fatalf("runs=%+v", resp.Runs)
	}
}

func TestListDocumentQualityRunsRequiresDoctorIdentity(t *testing.T) {
	store := &handlerQualityListStore{}
	h := New(biz.NewService(biz.Dependencies{Quality: store}))
	resp, err := h.ListDocumentQualityRuns(t.Context(), &mra.ListDocumentQualityRunsReq{
		DocumentId: "DOC_1",
		DoctorId:   stringPtr("DOC_FORGED"),
	})
	if err != nil || resp == nil || resp.Base == nil ||
		resp.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("response=%+v err=%v", resp, err)
	}
	if store.calls != 0 {
		t.Fatalf("store called %d times without doctor identity", store.calls)
	}
}

func stringPtr(value string) *string {
	return &value
}
