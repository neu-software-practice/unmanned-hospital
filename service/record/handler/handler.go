package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Handler implements the frozen RPC surface. Replace each stub as its business logic lands.
type Handler struct{}

func (*Handler) RegisterPatient(context.Context, *record.RegisterPatientReq) (*record.AuthPatientResp, error) {
	return &record.AuthPatientResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) AuthPatient(context.Context, *record.AuthPatientReq) (*record.AuthPatientResp, error) {
	return &record.AuthPatientResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) AuthDoctor(context.Context, *record.AuthDoctorReq) (*record.AuthDoctorResp, error) {
	return &record.AuthDoctorResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) ListDoctors(context.Context, *record.ListDoctorsReq) (*record.ListDoctorsResp, error) {
	return &record.ListDoctorsResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) UpdateDoctorStatus(context.Context, *record.UpdateDoctorStatusReq) (*record.UpdateDoctorStatusResp, error) {
	return &record.UpdateDoctorStatusResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetPatientMedicalRecord(context.Context, *record.GetPatientMedicalRecordReq) (*record.GetPatientMedicalRecordResp, error) {
	return &record.GetPatientMedicalRecordResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetPatientProfile(context.Context, *record.GetPatientProfileReq) (*record.GetPatientProfileResp, error) {
	return &record.GetPatientProfileResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) UpsertPatientProfile(context.Context, *record.UpsertPatientProfileReq) (*record.UpsertPatientProfileResp, error) {
	return &record.UpsertPatientProfileResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetSessionDetail(context.Context, *record.GetSessionDetailReq) (*record.GetSessionDetailResp, error) {
	return &record.GetSessionDetailResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) ListPatientRecords(context.Context, *record.ListPatientRecordsReq) (*record.ListPatientRecordsResp, error) {
	return &record.ListPatientRecordsResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetSessionSnapshot(context.Context, *record.GetSessionSnapshotReq) (*record.GetSessionSnapshotResp, error) {
	return &record.GetSessionSnapshotResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}
