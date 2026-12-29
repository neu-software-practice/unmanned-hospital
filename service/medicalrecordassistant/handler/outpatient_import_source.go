package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type outpatientImportClient struct {
	base  *url.URL
	token string
	http  *http.Client
	now   func() time.Time
}

type outpatientRecord struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	CreatedAtMs    int64  `json:"created_at_ms"`
	Demo           bool   `json:"demo"`
	DoctorName     string `json:"doctor_name"`
	ChiefComplaint string `json:"chief_complaint"`
	Diagnosis      string `json:"diagnosis"`
	Treatment      string `json:"treatment"`
}

func NewOutpatientImportClient(
	baseURL, token string,
) (*outpatientImportClient, error) {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || base.Scheme == "" || base.Host == "" ||
		(base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery ||
		base.Fragment != "" {
		return nil, errors.New("outpatient import base URL is invalid")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("outpatient import token is required")
	}
	return &outpatientImportClient{
		base: base, token: token,
		http: &http.Client{
			Timeout: 2 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}, nil
}

func (c *outpatientImportClient) GetOutpatientImportSource(
	ctx context.Context, patientID, requestID string,
) (*biz.OutpatientImportData, error) {
	if c == nil || c.base == nil || strings.TrimSpace(patientID) == "" ||
		strings.TrimSpace(requestID) == "" {
		return nil, errors.New("outpatient import request is invalid")
	}
	target := c.base.ResolveReference(&url.URL{
		Path: "/v1/ai-triage/outpatient-records",
		RawQuery: url.Values{
			"limit": {"100"}, "offset": {"0"},
		}.Encode(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Triage-Token", c.token)
	req.Header.Set("X-Patient-ID", strings.TrimSpace(patientID))
	req.Header.Set("X-Request-ID", strings.TrimSpace(requestID))
	response, err := c.http.Do(req) //nolint:gosec // URL is pinned to the validated configured origin.
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("outpatient records returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Code *int            `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&envelope); err != nil {
		return nil, err
	}
	if envelope.Code == nil || *envelope.Code != 0 {
		return nil, fmt.Errorf("outpatient records rejected: %s", envelope.Msg)
	}
	var page struct {
		Items []outpatientRecord `json:"items"`
	}
	if err := json.Unmarshal(envelope.Data, &page); err != nil {
		return nil, err
	}
	out := &biz.OutpatientImportData{
		FetchedAtMs: c.now().UnixMilli(),
		PastVisits:  []*mra.CasePastVisitDTO{},
	}
	for _, item := range page.Items {
		if item.Demo || item.Status != "COMPLETED" ||
			strings.TrimSpace(item.ID) == "" {
			continue
		}
		visitID := strings.TrimSpace(item.ID)
		sum := sha256.Sum256([]byte("ai-triage:" + patientID + ":" + visitID))
		out.PastVisits = append(out.PastVisits, &mra.CasePastVisitDTO{
			PastVisitId:      "PV_" + hex.EncodeToString(sum[:16]),
			SessionId:        visitID,
			ConsultMode:      "OUTPATIENT",
			DoctorName:       strings.TrimSpace(item.DoctorName),
			ChiefComplaint:   strings.TrimSpace(item.ChiefComplaint),
			Diagnosis:        strings.TrimSpace(item.Diagnosis),
			Advice:           strings.TrimSpace(item.Treatment),
			CreatedAtMs:      item.CreatedAtMs,
			SourceSnapshotId: "",
			SourceVersion:    fmt.Sprintf("%s:%d", visitID, item.CreatedAtMs),
		})
	}
	if len(out.PastVisits) == 0 {
		return out, nil
	}
	latest := outpatientRecord{CreatedAtMs: -1}
	for _, item := range page.Items {
		if !item.Demo && item.Status == "COMPLETED" &&
			item.CreatedAtMs >= latest.CreatedAtMs {
			latest = item
		}
	}
	out.SourceSnapshotID = fmt.Sprintf(
		"TRIAGE_RECORD_%s_%d", latest.ID, latest.CreatedAtMs,
	)
	out.SourceVersion = fmt.Sprintf("%s:%d", latest.ID, latest.CreatedAtMs)
	for _, visit := range out.PastVisits {
		visit.SourceSnapshotId = out.SourceSnapshotID
		visit.SourceVersion = out.SourceVersion
	}
	return out, nil
}
