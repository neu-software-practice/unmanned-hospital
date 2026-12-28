package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type examRequestSync struct {
	target *url.URL
	token  string
	http   *http.Client
}

func NewExamRequestSync(baseURL, token string) (*examRequestSync, error) {
	target, err := url.Parse(
		strings.TrimRight(strings.TrimSpace(baseURL), "/") +
			"/internal/v1/ai-triage/exam-tasks/sync",
	)
	if err != nil || target.Scheme == "" || target.Host == "" ||
		(target.Scheme != "http" && target.Scheme != "https") ||
		target.User != nil || target.RawQuery != "" || target.ForceQuery ||
		target.Fragment != "" {
		return nil, errors.New("exam scheduling URL is invalid")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("exam scheduling token is required")
	}
	return &examRequestSync{
		target: target, token: token,
		http: &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (s *examRequestSync) SyncClinicalRequest(
	ctx context.Context, record *mra.InpatientRecordDTO,
	encounter *mra.EncounterDTO, requestID string,
) error {
	if s == nil || record == nil || encounter == nil ||
		record.ResourceType != "CLINICAL_REQUEST" {
		return nil
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
		return nil
	}
	examItemID := strings.TrimSpace(fmt.Sprint(data["exam_item_id"]))
	if examItemID == "" || examItemID == "<nil>" {
		return nil
	}
	orderedAt := record.EffectiveAtMs
	if orderedAt <= 0 {
		orderedAt = record.CreatedAtMs
	}
	if orderedAt <= 0 {
		orderedAt = time.Now().UnixMilli()
	}
	status := "PENDING"
	var completedAt *int64
	switch strings.ToUpper(strings.TrimSpace(record.Status)) {
	case "CANCELLED", "REJECTED":
		status = "CANCELLED"
	case "COMPLETED", "CLOSED", "REPORTED", "REVIEWED":
		status = "COMPLETED"
		at := time.Now().UnixMilli()
		completedAt = &at
	}
	body, err := json.Marshal(map[string]any{
		// Reuse the existing "outpatient" scheduling catalog and location
		// mappings. The inpatient record and encounter identifiers preserve
		// the authoritative source without introducing a second mapper.
		"source_system": "outpatient",
		"tasks": []map[string]any{{
			"task_id":                record.RecordId,
			"patient_id":             encounter.PatientId,
			"source_patient_id":      encounter.PatientId,
			"source_order_id":        record.RecordId,
			"source_order_item_id":   record.RecordId,
			"source_registration_id": encounter.EncounterNo,
			"exam_item_id":           examItemID,
			"status":                 status,
			"ordered_at_ms":          orderedAt,
			"completed_at_ms":        completedAt,
		}},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, s.target.String(), bytes.NewReader(body),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Token", s.token)
	req.Header.Set("X-Request-ID", strings.TrimSpace(requestID))
	response, err := s.http.Do(req) //nolint:gosec // URL is pinned to the validated configured origin.
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	var result struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 ||
		json.Unmarshal(payload, &result) != nil ||
		result.Code == nil || *result.Code != 0 {
		return fmt.Errorf(
			"exam scheduling sync failed: HTTP %d %s",
			response.StatusCode, strings.TrimSpace(result.Msg),
		)
	}
	return nil
}
