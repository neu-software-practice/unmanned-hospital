package biz

import (
	"context"
	"errors"
	"strings"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type deleteDocumentStore struct {
	DocumentStore
	called          bool
	documentID      string
	expectedVersion int64
	reason          string
	actorID         string
	requestID       string
	deletedVersion  int32
	deletedAtMS     int64
	err             error
}

func (s *deleteDocumentStore) DeleteDocumentDraft(
	_ context.Context,
	documentID string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (int32, int64, error) {
	s.called = true
	s.documentID = documentID
	s.expectedVersion = expectedVersion
	s.reason = reason
	s.actorID = actorID
	s.requestID = requestID
	return s.deletedVersion, s.deletedAtMS, s.err
}

type deleteDocumentAccessStore struct {
	AccessStore
	called bool
	err    error
}

func (s *deleteDocumentAccessStore) RequireDocumentAccess(
	_ context.Context, _, _ string,
) error {
	s.called = true
	return s.err
}

func TestDeleteDocumentDraftValidatesRequest(t *testing.T) {
	valid := func() *mra.DeleteDocumentDraftReq {
		return &mra.DeleteDocumentDraftReq{
			DocumentId: "DOC_1", ExpectedVersion: 2,
			Reason: "删除误建草稿", RequestId: "REQ_DEL_1", DoctorId: "DOC_1",
		}
	}
	tests := []struct {
		name   string
		mutate func(*mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq
	}{
		{name: "nil request", mutate: func(*mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq { return nil }},
		{name: "empty document", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.DocumentId = ""
			return r
		}},
		{name: "zero version", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.ExpectedVersion = 0
			return r
		}},
		{name: "negative version", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.ExpectedVersion = -1
			return r
		}},
		{name: "empty reason", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.Reason = " "
			return r
		}},
		{name: "reason too long", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.Reason = strings.Repeat("删", 501)
			return r
		}},
		{name: "empty request id", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.RequestId = ""
			return r
		}},
		{name: "empty doctor id", mutate: func(r *mra.DeleteDocumentDraftReq) *mra.DeleteDocumentDraftReq {
			r.DoctorId = ""
			return r
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			documents := &deleteDocumentStore{}
			access := &deleteDocumentAccessStore{}
			service := NewService(Dependencies{Documents: documents, Access: access})
			_, err := service.DeleteDocumentDraft(t.Context(), test.mutate(valid()))
			if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code {
				t.Fatalf("error = %v, want invalid param", err)
			}
			if documents.called || access.called {
				t.Fatalf("invalid request reached access=%v store=%v", access.called, documents.called)
			}
		})
	}
}

func TestDeleteDocumentDraftRejectsHomepageAndForbiddenAccess(t *testing.T) {
	documents := &deleteDocumentStore{}
	access := &deleteDocumentAccessStore{}
	service := NewService(Dependencies{Documents: documents, Access: access})
	_, err := service.DeleteDocumentDraft(t.Context(), &mra.DeleteDocumentDraftReq{
		DocumentId: "HOME_ENC_1", ExpectedVersion: 1,
		Reason: "删除首页", RequestId: "REQ_HOME", DoctorId: "DOC_1",
	})
	if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		!strings.Contains(err.Error(), "homepage") {
		t.Fatalf("homepage error = %v", err)
	}
	if documents.called || access.called {
		t.Fatalf("homepage reached access=%v store=%v", access.called, documents.called)
	}

	forbiddenAccess := &deleteDocumentAccessStore{err: errno.ErrForbidden}
	service = NewService(Dependencies{Documents: documents, Access: forbiddenAccess})
	_, err = service.DeleteDocumentDraft(t.Context(), &mra.DeleteDocumentDraftReq{
		DocumentId: "DOC_1", ExpectedVersion: 1,
		Reason: "删除草稿", RequestId: "REQ_FORBIDDEN", DoctorId: "DOC_1",
	})
	if !errors.Is(err, errno.ErrForbidden) || documents.called {
		t.Fatalf("forbidden error=%v store called=%v", err, documents.called)
	}
}

func TestDeleteDocumentDraftContinuesToStoreOnMissingAccessForIdempotentReplay(t *testing.T) {
	documents := &deleteDocumentStore{deletedVersion: 4, deletedAtMS: 5000}
	access := &deleteDocumentAccessStore{err: errno.ErrNotFound}
	service := NewService(Dependencies{Documents: documents, Access: access})
	resp, err := service.DeleteDocumentDraft(t.Context(), &mra.DeleteDocumentDraftReq{
		DocumentId: "DOC_GONE", ExpectedVersion: 4,
		Reason: "  重放删除草稿  ", RequestId: "  REQ_REPLAY  ", DoctorId: "DOC_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !access.called || !documents.called ||
		documents.documentID != "DOC_GONE" || documents.expectedVersion != 4 ||
		documents.reason != "重放删除草稿" || documents.actorID != "DOC_1" ||
		documents.requestID != "REQ_REPLAY" {
		t.Fatalf("access=%v documents=%+v", access.called, documents)
	}
	if resp.Base == nil || resp.Base.Code != 0 ||
		resp.DocumentId != "DOC_GONE" || resp.DeletedVersion != 4 {
		t.Fatalf("response = %+v", resp)
	}
}

func TestDeleteDocumentDraftReturnsStoreResultAndError(t *testing.T) {
	documents := &deleteDocumentStore{deletedVersion: 3, deletedAtMS: 7000}
	access := &deleteDocumentAccessStore{}
	service := NewService(Dependencies{Documents: documents, Access: access})
	resp, err := service.DeleteDocumentDraft(t.Context(), &mra.DeleteDocumentDraftReq{
		DocumentId: "DOC_OK", ExpectedVersion: 3,
		Reason: "删除草稿", RequestId: "REQ_OK", DoctorId: "DOC_1",
	})
	if err != nil || resp.DocumentId != "DOC_OK" || resp.DeletedVersion != 3 ||
		resp.Base == nil || resp.Base.Code != 0 {
		t.Fatalf("response=%+v err=%v", resp, err)
	}

	conflict := errno.ErrSessionBusy.WithMsg("document has an in-flight AI task")
	documents = &deleteDocumentStore{err: conflict}
	service = NewService(Dependencies{Documents: documents, Access: access})
	_, err = service.DeleteDocumentDraft(t.Context(), &mra.DeleteDocumentDraftReq{
		DocumentId: "DOC_BUSY", ExpectedVersion: 3,
		Reason: "删除草稿", RequestId: "REQ_BUSY", DoctorId: "DOC_1",
	})
	if !errors.Is(err, errno.ErrSessionBusy) {
		t.Fatalf("error = %v, want session busy", err)
	}
}
