package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const inpatientWorkloadRuleVersion = "INPATIENT_WORKLOAD_V1"

func (s *Service) QueryInpatientWorkload(
	ctx context.Context, req *mra.QueryInpatientWorkloadReq,
) (*mra.QueryInpatientWorkloadResp, error) {
	if req == nil || !validWorkloadRange(req.FromMs, req.ToMs) ||
		!validWorkloadDataset(req.Dataset) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.StaffId != "" && !validText(req.StaffId, 64)) ||
		req.Offset < 0 || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid workload query")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WORKLOAD_VIEW"); err != nil {
		return nil, err
	}
	rows, _, err := s.workload.QueryInpatientWorkload(ctx, req.FromMs, req.ToMs,
		req.WardId, req.StaffId, req.Dataset, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.OperatorId, "INPATIENT_WORKLOAD_QUERY",
		"workload", req.WardId); err != nil {
		return nil, err
	}
	return &mra.QueryInpatientWorkloadResp{
		Base: errno.OkBaseResp(), Rows: rows, GeneratedAtMs: s.now().UnixMilli(),
	}, nil
}

func validWorkloadRange(fromMS, toMS int64) bool {
	const maxRange = int64(366 * 24 * time.Hour / time.Millisecond)
	return fromMS > 0 && toMS > fromMS && toMS-fromMS <= maxRange
}

func validWorkloadDataset(dataset string) bool {
	return slices.Contains([]string{"REAL", "DEMO", "ALL"}, dataset)
}

func (s *Service) CreateInpatientWorkloadSnapshot(
	ctx context.Context, req *mra.CreateInpatientWorkloadSnapshotReq,
) (*mra.CreateInpatientWorkloadSnapshotResp, error) {
	if req == nil || !validWorkloadRange(req.FromMs, req.ToMs) ||
		!slices.Contains([]string{"REAL", "DEMO"}, req.Dataset) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.StaffId != "" && !validText(req.StaffId, 64)) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid workload snapshot request")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WORKLOAD_SNAPSHOT"); err != nil {
		return nil, err
	}
	rows, sourceCount, err := s.workload.QueryInpatientWorkload(ctx, req.FromMs, req.ToMs,
		req.WardId, req.StaffId, req.Dataset, 0, 0)
	if err != nil {
		return nil, err
	}
	rowsJSON, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	hashInput := append([]byte(inpatientWorkloadRuleVersion+":"), rowsJSON...)
	sum := sha256.Sum256(hashInput)
	snapshot, err := s.workload.CreateInpatientWorkloadSnapshot(ctx,
		&mra.InpatientWorkloadSnapshotDTO{
			SnapshotId: s.id("WLS_"), FromMs: req.FromMs, ToMs: req.ToMs,
			Dataset: req.Dataset, WardId: req.WardId, StaffId: req.StaffId,
			RuleVersion: inpatientWorkloadRuleVersion,
			RowsJson:    string(rowsJSON), SourceEventCount: sourceCount,
			SnapshotHash: hex.EncodeToString(sum[:]), GeneratedAtMs: s.now().UnixMilli(),
		}, rowsJSON, sourceCount, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientWorkloadSnapshotResp{
		Base: errno.OkBaseResp(), Snapshot: snapshot,
	}, nil
}

func (s *Service) ListInpatientWorkloadSnapshots(
	ctx context.Context, req *mra.ListInpatientWorkloadSnapshotsReq,
) (*mra.ListInpatientWorkloadSnapshotsResp, error) {
	if req == nil || req.FromMs < 0 || req.ToMs < 0 ||
		(req.FromMs > 0 && req.ToMs > 0 && req.FromMs >= req.ToMs) ||
		(req.Dataset != "" && !slices.Contains([]string{"REAL", "DEMO"}, req.Dataset)) ||
		req.Offset < 0 || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WORKLOAD_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.workload.ListInpatientWorkloadSnapshots(ctx, req.FromMs, req.ToMs,
		req.WardId, req.Dataset, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientWorkloadSnapshotsResp{
		Base: errno.OkBaseResp(), Snapshots: items,
	}, nil
}

func (s *Service) ExportInpatientWorkloadCsv(
	ctx context.Context, req *mra.ExportInpatientWorkloadCsvReq,
) (*mra.ExportInpatientWorkloadCsvResp, error) {
	if req == nil || !validWorkloadRange(req.FromMs, req.ToMs) ||
		!validWorkloadDataset(req.Dataset) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.StaffId != "" && !validText(req.StaffId, 64)) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WORKLOAD_EXPORT"); err != nil {
		return nil, err
	}
	rows, _, err := s.workload.QueryInpatientWorkload(ctx, req.FromMs, req.ToMs,
		req.WardId, req.StaffId, req.Dataset, 0, 0)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	_ = writer.Write([]string{
		"from_ms", "to_ms", "dataset", "rule_version", "staff_id", "role",
		"ward_id", "nurse_station_id", "shift_type", "metric", "event_count",
		"total_minutes", "source_ids",
	})
	for _, row := range rows {
		ids, _ := json.Marshal(row.SourceIds)
		_ = writer.Write([]string{
			strconv.FormatInt(req.FromMs, 10), strconv.FormatInt(req.ToMs, 10),
			req.Dataset, inpatientWorkloadRuleVersion, row.StaffId, row.Role,
			row.WardId, row.NurseStationId, row.ShiftType, row.Metric,
			strconv.FormatInt(row.EventCount, 10), strconv.FormatInt(row.TotalMinutes, 10),
			string(ids),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &mra.ExportInpatientWorkloadCsvResp{
		Base: errno.OkBaseResp(),
		FileName: "inpatient-workload-" + strconv.FormatInt(req.FromMs, 10) + "-" +
			strconv.FormatInt(req.ToMs, 10) + ".csv",
		ContentType: "text/csv; charset=utf-8",
		Content:     buffer.String(),
	}, nil
}
