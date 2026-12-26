package handler

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (h *Handler) GetInpatientCaseImportSource(
	ctx context.Context,
	req *record.GetInpatientCaseImportSourceReq,
) (*record.GetInpatientCaseImportSourceResp, error) {
	out := &record.GetInpatientCaseImportSourceResp{
		Base: errno.ToBaseResp(errno.ErrUnauthorized),
	}
	token, _ := metainfo.GetPersistentValue(ctx, "x-medicalrecordassistant-token")
	if token == "" {
		token, _ = metainfo.GetValue(ctx, "x-medicalrecordassistant-token")
	}
	if req == nil || !valid(req.PatientId, 64) || h.importToken == "" ||
		subtle.ConstantTimeCompare([]byte(token), []byte(h.importToken)) != 1 {
		return out, nil
	}

	out.Base = errno.ToBaseResp(errno.ErrNotFound)
	var initialized bool
	var age int
	var gender string
	var allergiesRaw, chronicRaw []byte
	var updatedAtMs int64
	err := h.db.QueryRowContext(ctx, `SELECT is_profile_initialized=1,age,gender,allergies,chronic_diseases,updated_at_ms
 FROM patient_profiles WHERE patient_id=?`, req.PatientId).Scan(
		&initialized, &age, &gender, &allergiesRaw, &chronicRaw, &updatedAtMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var allergies, chronic []string
	if err := json.Unmarshal(allergiesRaw, &allergies); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(chronicRaw, &chronic); err != nil {
		return nil, err
	}

	now := time.Now().UnixMilli()
	out.Base = errno.OkBaseResp()
	out.FetchedAtMs = now
	out.SourceVersion = fmt.Sprintf("%d", updatedAtMs)
	out.SourceSnapshotId = fmt.Sprintf("SRC_%s_%d", req.PatientId, updatedAtMs)
	out.DisplayName = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.Gender = &record.ImportTextField{State: "NOT_PROVIDED"}
	if initialized && valid(gender, 16) && gender != "UNKNOWN" {
		out.Gender = &record.ImportTextField{Value: gender, State: "AVAILABLE"}
	}
	out.Age = &record.ImportNumberField{State: "NOT_PROVIDED"}
	if initialized && age > 0 {
		out.Age = &record.ImportNumberField{Value: int32(age), State: "AVAILABLE"}
	}
	out.IdentityNo = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.Contact = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.Allergies = importList(allergies, initialized)
	out.ChronicDiseases = importList(chronic, initialized)
	out.PastHistory = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.PersonalHistory = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.FamilyHistory = &record.ImportTextField{State: "NOT_PROVIDED"}
	out.Immunizations = &record.ImportStringListField{Values: []string{}, State: "NOT_PROVIDED"}
	out.HistorySummary = &record.ImportTextField{State: "NOT_PROVIDED"}

	out.PastVisits = []*record.ImportPastVisit{}
	query := `SELECT session_id,consult_mode,doctor_name,chief_complaint,
 diagnosis,COALESCE(advice,''),` + timeMS + ` FROM consult_sessions WHERE patient_id=?` +
		historyOrder + "10"
	rows, err := h.db.QueryContext(ctx, query, req.PatientId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		visit := &record.ImportPastVisit{}
		if err := rows.Scan(
			&visit.SessionId, &visit.ConsultMode, &visit.DoctorName, &visit.ChiefComplaint,
			&visit.Diagnosis, &visit.Advice, &visit.CreatedAtMs,
		); err != nil {
			return nil, err
		}
		out.PastVisits = append(out.PastVisits, visit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func importList(values []string, initialized bool) *record.ImportStringListField {
	if !initialized {
		return &record.ImportStringListField{Values: []string{}, State: "NOT_PROVIDED"}
	}
	if len(values) == 0 {
		return &record.ImportStringListField{Values: []string{}, State: "KNOWN_NONE"}
	}
	return &record.ImportStringListField{Values: values, State: "AVAILABLE"}
}
