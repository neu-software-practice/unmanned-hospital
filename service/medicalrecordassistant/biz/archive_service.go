package biz

import (
	"context"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) CreateArchive(
	ctx context.Context, req *mra.CreateArchiveReq,
) (*mra.CreateArchiveResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid archive request")
	}
	item, err := s.archives.CreateArchive(
		ctx, s.id("ARC_"), req.EncounterNo, strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateArchiveResp{Base: errno.OkBaseResp(), Archive: item}, nil
}

func (s *Service) GetArchive(
	ctx context.Context, req *mra.GetArchiveReq,
) (*mra.GetArchiveResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.archives.GetArchive(ctx, req.EncounterNo, req.DoctorId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "ARCHIVE_READ", "archive", item.ArchiveId); err != nil {
		return nil, err
	}
	return &mra.GetArchiveResp{Base: errno.OkBaseResp(), Archive: item}, nil
}

func (s *Service) CreateExportTask(
	ctx context.Context, req *mra.CreateExportTaskReq,
) (*mra.CreateExportTaskResp, error) {
	if req == nil ||
		!validText(req.ArchiveId, 64) ||
		!slices.Contains([]string{"PDF", "PRINT", "STANDARD_PACKAGE", "EXPORT_MANIFEST"}, req.ExportKind) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid export request")
	}
	task, err := s.archives.CreateExportTask(
		ctx, s.id("EXP_"), req.ArchiveId, req.ExportKind, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateExportTaskResp{Base: errno.OkBaseResp(), Task: task}, nil
}

func (s *Service) GetExportTask(
	ctx context.Context, req *mra.GetExportTaskReq,
) (*mra.GetExportTaskResp, error) {
	if req == nil || !validText(req.TaskId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.archives.GetExportTask(ctx, req.TaskId, req.DoctorId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "EXPORT_TASK_READ", "export_task", req.TaskId); err != nil {
		return nil, err
	}
	return &mra.GetExportTaskResp{Base: errno.OkBaseResp(), Task: task}, nil
}

func (s *Service) GetExportContent(
	ctx context.Context, req *mra.GetExportContentReq,
) (*mra.GetExportContentResp, error) {
	if req == nil || !validText(req.TaskId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	name, contentType, hash, content, err := s.archives.GetExportContent(
		ctx, req.TaskId, req.DoctorId,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "EXPORT_DOWNLOAD", "export_task", req.TaskId); err != nil {
		return nil, err
	}
	return &mra.GetExportContentResp{
		Base: errno.OkBaseResp(), FileName: name, ContentType: contentType,
		ContentHash: hash, Content: content,
	}, nil
}

func (s *Service) RunExportOnce(ctx context.Context) (bool, error) {
	if s.archives == nil {
		return false, nil
	}
	processed, err := s.archives.ProcessOneExport(ctx)
	if processed {
		if err != nil {
			obs.AddMedicalRecordAssistantJob("export", "error")
		} else {
			obs.AddMedicalRecordAssistantJob("export", "ready")
		}
	}
	return processed, err
}
