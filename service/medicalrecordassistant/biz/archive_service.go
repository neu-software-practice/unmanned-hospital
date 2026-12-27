package biz

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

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

func (s *Service) SearchArchives(
	ctx context.Context, req *mra.SearchArchivesReq,
) (*mra.SearchArchivesResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		utf8.RuneCountInString(req.Query) > 500 ||
		utf8.RuneCountInString(req.Department) > 128 ||
		(req.DocType != "" && !slices.Contains(supportedDocumentTypes, req.DocType)) ||
		req.FromMs < 0 ||
		req.ToMs < 0 ||
		(req.FromMs > 0 && req.ToMs > 0 && req.FromMs > req.ToMs) ||
		req.Offset < 0 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid archive search")
	}
	items, err := s.archives.SearchArchives(
		ctx, strings.TrimSpace(req.Query), strings.TrimSpace(req.Department),
		req.DocType, req.DoctorId, req.FromMs, req.ToMs,
		normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "ARCHIVE_SEARCH", "archive", "search"); err != nil {
		return nil, err
	}
	return &mra.SearchArchivesResp{Base: errno.OkBaseResp(), Results: items}, nil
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

func (s *Service) GetStatistics(
	ctx context.Context, req *mra.GetStatisticsReq,
) (*mra.GetStatisticsResp, error) {
	if req == nil ||
		req.FromMs < 0 ||
		req.ToMs < 0 ||
		(req.FromMs > 0 && req.ToMs > 0 && req.FromMs > req.ToMs) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	rows, err := s.archives.GetStatistics(ctx, req.FromMs, req.ToMs, req.DoctorId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "STATISTICS_READ", "statistics", "summary"); err != nil {
		return nil, err
	}
	return &mra.GetStatisticsResp{
		Base: errno.OkBaseResp(), Rows: rows, GeneratedAtMs: s.now().UnixMilli(),
	}, nil
}

func (s *Service) GetStatisticsCsv(
	ctx context.Context, req *mra.GetStatisticsReq,
) (*mra.GetStatisticsCsvResp, error) {
	rows, err := s.GetStatistics(ctx, req)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{"dataset", "grouping", "dimension", "metric", "value"}); err != nil {
		return nil, err
	}
	for _, row := range rows.Rows {
		if err := writer.Write([]string{
			row.Dataset, row.Grouping, row.Dimension, row.Metric,
			fmt.Sprintf("%d", row.Value),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &mra.GetStatisticsCsvResp{
		Base: errno.OkBaseResp(), FileName: "medicalrecordassistant-statistics.csv",
		ContentType: "text/csv; charset=utf-8", Content: buffer.Bytes(),
	}, nil
}
