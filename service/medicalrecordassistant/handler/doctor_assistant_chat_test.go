package handler

import (
	"context"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type handlerChatAccess struct {
	biz.AccessStore
	doctorID string
}

func (s *handlerChatAccess) RequireEncounterAccess(
	_ context.Context, doctorID, _ string,
) error {
	s.doctorID = doctorID
	return nil
}

func (s *handlerChatAccess) AuditAccess(
	context.Context, string, string, string, string, string,
) error {
	return nil
}

type handlerChatEncounterStore struct {
	biz.EncounterStore
}

func (s *handlerChatEncounterStore) GetEncounter(
	context.Context, string,
) (*mra.EncounterDTO, error) {
	return nil, errno.ErrNotFound.WithMsg("encounter not found")
}

func TestDoctorAssistantChatOverridesDoctorIDFromMetainfo(t *testing.T) {
	access := &handlerChatAccess{}
	h := New(biz.NewService(biz.Dependencies{
		Access: access, Encounters: &handlerChatEncounterStore{},
	}))
	forged := "DOC_FORGED"
	req := &mra.DoctorAssistantChatReq{
		EncounterNo: "ENC_1", Message: "你好", RequestId: "REQ_1",
		DoctorId: &forged,
	}
	ctx := metainfo.WithPersistentValue(t.Context(), "x-doctor-id", "DOC_1")
	resp, err := h.DoctorAssistantChat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Base == nil || resp.Base.Code != errno.ErrNotFound.Code {
		t.Fatalf("base = %+v", resp.Base)
	}
	if access.doctorID != "DOC_1" {
		t.Fatalf("doctor id = %q, want metainfo DOC_1", access.doctorID)
	}
}

func TestDoctorAssistantChatRejectsMissingIdentityAndMapsErrors(t *testing.T) {
	access := &handlerChatAccess{}
	h := New(biz.NewService(biz.Dependencies{
		Access: access, Encounters: &handlerChatEncounterStore{},
	}))
	unauthorized, err := h.DoctorAssistantChat(
		t.Context(), &mra.DoctorAssistantChatReq{
			EncounterNo: "ENC_1", Message: "你好", RequestId: "REQ_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if unauthorized.Base == nil ||
		unauthorized.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("unauthorized base = %+v", unauthorized.Base)
	}
	if access.doctorID != "" {
		t.Fatalf("service accessed with doctor id %q without identity", access.doctorID)
	}

	ctx := metainfo.WithPersistentValue(t.Context(), "x-doctor-id", "DOC_1")
	invalid, err := h.DoctorAssistantChat(ctx, &mra.DoctorAssistantChatReq{
		EncounterNo: "ENC_1", Message: " ", RequestId: "REQ_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if invalid.Base == nil ||
		invalid.Base.Code != errno.ErrInvalidParam.Code ||
		invalid.Base.Msg == "" {
		t.Fatalf("invalid base = %+v", invalid.Base)
	}
}
