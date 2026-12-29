package gateway

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

const roleLab = "LAB"

func (g *Gateway) requireStation(role, token string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Cache-Control", "no-store")
		if ok, after := g.allow(role + ":" + clientIPKey(c)); !ok {
			obs.AddRateLimitRejected("rate")
			c.Header("Retry-After", after)
			c.Abort()
			reply(c, errno.ErrRateLimited, nil)
			return
		}
		value, bearer := strings.CutPrefix(string(c.GetHeader("Authorization")), "Bearer ")
		if !bearer || !hmac.Equal([]byte(value), []byte(token)) {
			c.Header("WWW-Authenticate", "Bearer")
			c.Abort()
			reply(c, errno.ErrUnauthorized, nil)
			return
		}
		c.Set("role", role)
		if role == roleLab {
			c.Set("sub", "LAB_001")
			// MRA handlers derive actors from Kitex metainfo; keep the fixed
			// lab station identity on the request context for the inpatient bridge.
			ctx = metainfo.WithPersistentValue(ctx, "x-staff-id", "LAB_001")
		}
		c.Next(ctx)
	}
}

// This demo deployment has a single lab station. Do not trust identities supplied by the browser.
func (g *Gateway) registerLab(h *server.Hertz, read, write app.HandlerFunc) {
	if g.labToken == "" {
		return
	}
	lab := h.Group("/v1/ai-triage/lab", g.requireStation(roleLab, g.labToken), maxBody(jsonBodyLimit))
	lab.GET("/exam-orders", g.labOrders)
	lab.POST("/exam-orders/:id/accept", g.labTransition("ACCEPT", write))
	lab.POST("/exam-orders/:id/publish", g.labPublish)
	lab.POST("/exam-orders/:id/call", g.labTransition("CALL", write))
	lab.POST("/exam-orders/:id/perform", g.labTransition("START", write))
}

func (g *Gateway) labTransition(action string, outpatient app.HandlerFunc) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := c.Param("id")
		if !strings.HasPrefix(id, "IREC_") {
			outpatient(ctx, c)
			return
		}
		record, status := g.findInpatientLabRecord(ctx, id)
		if status.Code != 0 {
			reply(c, status, nil)
			return
		}
		if !isLabWorkbenchRequest(record) {
			reply(c, errno.ErrNotFound, nil)
			return
		}
		if action == "CALL" {
			reply(c, errno.OK, inpatientLabView(record, ""))
			return
		}
		transition, err := invoke(
			ctx, 2*time.Second, 0,
			g.clients.MedicalRecordAssistant.TransitionInpatientRecord,
			&mra.TransitionInpatientRecordReq{
				RecordId: id, Action: action, ExpectedVersion: record.Version,
				Reason: "检验工作台处理", RequestId: c.GetString("request_id"),
				DoctorId: "LAB_001",
			},
		)
		if err != nil || transition == nil || transition.Base == nil {
			reply(c, errno.ErrCacheUnavailable.WithMsg("住院检验状态更新不可用"), nil)
			return
		}
		if transition.Base.Code != 0 {
			reply(c, errno.Errno{Code: transition.Base.Code, Msg: transition.Base.Msg}, nil)
			return
		}
		reply(c, errno.OK, inpatientLabView(transition.Record, ""))
	}
}

func (g *Gateway) labPublish(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if !strings.HasPrefix(id, "IREC_") {
		// The outpatient path is registered in front of this bridge only through
		// the triage upstream; preserve its existing payload and behavior.
		g.forwardOutpatientLabPublish(ctx, c)
		return
	}
	var input struct {
		Summary    string `json:"summary"`
		ReportText string `json:"report_text"`
	}
	if json.Unmarshal(c.Request.Body(), &input) != nil ||
		strings.TrimSpace(input.Summary) == "" {
		reply(c, errno.ErrInvalidParam.WithMsg("summary is required"), nil)
		return
	}
	record, status := g.findInpatientLabRecord(ctx, id)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if !isLabWorkbenchRequest(record) {
		reply(c, errno.ErrNotFound, nil)
		return
	}
	requestData := map[string]any{}
	_ = json.Unmarshal([]byte(record.DataJson), &requestData)
	resultKind := "OTHER"
	if strings.EqualFold(stringValue(requestData["request_kind"]), "LAB") {
		resultKind = "LAB"
	}
	content, _ := json.Marshal(map[string]any{
		"report_text": strings.TrimSpace(input.ReportText),
	})
	result, err := invoke(
		ctx, 2*time.Second, 0,
		g.clients.MedicalRecordAssistant.PublishClinicalResultVersion,
		&mra.PublishClinicalResultReq{
			RequestRecordId: id, ResultKind: resultKind,
			SourceSystem: "INPATIENT_LAB", SourceResultId: id,
			SourceVersion: strconv.FormatInt(time.Now().UnixMilli(), 10),
			Summary:       strings.TrimSpace(input.Summary), ContentJson: string(content),
			PublishedAtMs: time.Now().UnixMilli(),
			RequestId:     c.GetString("request_id"), OperatorId: "LAB_001",
		},
	)
	if err != nil || result == nil || result.Base == nil {
		reply(c, errno.ErrCacheUnavailable.WithMsg("住院检验结果发布不可用"), nil)
		return
	}
	if result.Base.Code != 0 {
		reply(c, errno.Errno{Code: result.Base.Code, Msg: result.Base.Msg}, nil)
		return
	}
	reply(c, errno.OK, map[string]any{
		"exam_id": id, "status": "PUBLISHED", "summary": input.Summary,
		"report_text": input.ReportText,
	})
}

func (g *Gateway) labOrders(ctx context.Context, c *app.RequestContext) {
	limit, parseErr := parseQueryInt(c.Query("limit"))
	if parseErr != nil || limit < 0 || limit > 100 {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	if limit == 0 {
		limit = 50
	}
	offset, parseErr := parseQueryInt(c.Query("offset"))
	if parseErr != nil || offset < 0 {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	data, status := g.outpatientLabOrders(ctx, c)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	var page struct {
		Items []json.RawMessage `json:"items"`
		Total int64             `json:"total"`
	}
	if json.Unmarshal(data, &page) != nil {
		reply(c, errno.ErrCacheUnavailable.WithMsg("门诊检验队列响应无效"), nil)
		return
	}
	if g.clients.MedicalRecordAssistant != nil {
		list, err := invoke(
			ctx, 500*time.Millisecond, 1,
			g.clients.MedicalRecordAssistant.ListInpatientRecords,
			&mra.ListInpatientRecordsReq{
				ResourceType: "CLINICAL_REQUEST", DoctorId: "LAB_001",
				Limit: 100, Offset: offset,
			},
		)
		if err != nil || list == nil || list.Base == nil {
			reply(c, errno.ErrCacheUnavailable.WithMsg("住院检验队列不可用"), nil)
			return
		}
		if list.Base.Code != 0 {
			reply(c, errno.Errno{Code: list.Base.Code, Msg: list.Base.Msg}, nil)
			return
		}
		wanted := strings.ToUpper(strings.TrimSpace(c.Query("status")))
		for _, record := range list.Records {
			if !isLabWorkbenchRequest(record) {
				continue
			}
			view := inpatientLabView(record, "")
			if wanted != "" && wanted != "ALL" &&
				strings.ToUpper(stringValue(view["status"])) != wanted {
				continue
			}
			encoded, _ := json.Marshal(view)
			page.Items = append(page.Items, encoded)
			page.Total++
		}
	}
	if len(page.Items) > int(limit) {
		page.Items = page.Items[:int(limit)]
	}
	reply(c, errno.OK, page)
}

func (g *Gateway) findInpatientLabRecord(
	ctx context.Context, id string,
) (*mra.InpatientRecordDTO, errno.Errno) {
	for offset := int32(0); ; offset += 100 {
		list, err := invoke(
			ctx, 500*time.Millisecond, 1,
			g.clients.MedicalRecordAssistant.ListInpatientRecords,
			&mra.ListInpatientRecordsReq{
				ResourceType: "CLINICAL_REQUEST", DoctorId: "LAB_001",
				Limit: 100, Offset: offset,
			},
		)
		if err != nil || list == nil || list.Base == nil {
			return nil, errno.ErrCacheUnavailable.WithMsg("住院检验队列不可用")
		}
		if list.Base.Code != 0 {
			return nil, errno.Errno{Code: list.Base.Code, Msg: list.Base.Msg}
		}
		for _, record := range list.Records {
			if record != nil && record.RecordId == id {
				return record, errno.OK
			}
		}
		if len(list.Records) < 100 {
			return nil, errno.ErrNotFound
		}
	}
}

func (g *Gateway) outpatientLabOrders(
	ctx context.Context, c *app.RequestContext,
) (json.RawMessage, errno.Errno) {
	if g.triage == nil {
		return nil, errno.ErrCacheUnavailable.WithMsg("门诊检验队列不可用")
	}
	path := "/v1/ai-triage/lab/exam-orders"
	req, err := g.triage.newUpstreamRequest(
		ctx, http.MethodGet, path, string(c.Request.URI().QueryString()), nil,
	)
	if err != nil {
		return nil, errno.ErrInternal
	}
	req.Header.Set("X-Lab-ID", c.GetString("sub"))
	return g.triage.call(req, c.GetString("request_id"))
}

func (g *Gateway) forwardOutpatientLabPublish(
	ctx context.Context, c *app.RequestContext,
) {
	if g.triage == nil {
		reply(c, errno.ErrCacheUnavailable, nil)
		return
	}
	target := "/v1/ai-triage/lab/exam-orders/" + url.PathEscape(c.Param("id")) + "/publish"
	req, err := g.triage.newUpstreamRequest(
		ctx, http.MethodPost, target, "", strings.NewReader(string(c.Request.Body())),
	)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lab-ID", c.GetString("sub"))
	data, status := g.triage.call(req, c.GetString("request_id"))
	reply(c, status, data)
}

func inpatientLabView(record *mra.InpatientRecordDTO, _ string) map[string]any {
	if record == nil {
		return map[string]any{}
	}
	data := map[string]any{}
	_ = json.Unmarshal([]byte(record.DataJson), &data)
	status := strings.ToUpper(strings.TrimSpace(record.Status))
	switch status {
	case "REQUESTED", "SCHEDULED":
		status = "PAID"
	case "IN_PROGRESS":
		status = "PERFORMED"
	case "REPORTED", "REVIEWED", "CLOSED":
		status = "PUBLISHED"
	}
	code := stringValue(data["exam_item_id"])
	name := stringValue(data["exam_name"])
	if name == "" {
		name = code
	}
	return map[string]any{
		"exam_id": record.RecordId, "encounter_id": record.EncounterNo,
		"patient_id": record.PatientId, "code": code,
		"name": name, "status": status,
		"created_at_ms": record.CreatedAtMs, "source": "INPATIENT",
	}
}

func isLabWorkbenchRequest(record *mra.InpatientRecordDTO) bool {
	if record == nil || record.ResourceType != "CLINICAL_REQUEST" {
		return false
	}
	data := map[string]any{}
	if json.Unmarshal([]byte(record.DataJson), &data) != nil {
		return false
	}
	switch strings.ToUpper(stringValue(data["request_kind"])) {
	case "LAB", "LABORATORY", "IMAGING", "EXAM", "FUNCTION":
		return true
	default:
		return false
	}
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
