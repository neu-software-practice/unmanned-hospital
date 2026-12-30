package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerOnlineAssist(h *server.Hertz, doctorRole app.HandlerFunc) {
	if g.triage == nil {
		return
	}
	h.POST("/v1/doctor/sessions/:id/assist", doctorRole, maxBody(jsonBodyLimit), limitModelCalls(g.triage.slow), g.onlineAssist)
}

type assistDrug struct {
	Name      string `json:"drug_name"`
	Spec      string `json:"spec"`
	Dosage    string `json:"dosage"`
	Frequency string `json:"frequency"`
	Duration  string `json:"duration"`
}

type onlineContext struct {
	Chief     string       `json:"chief_complaint"`
	Recent    string       `json:"present_illness"`
	Allergies []string     `json:"allergies,omitempty"`
	Chronic   []string     `json:"chronic_diseases,omitempty"`
	Medicines []assistDrug `json:"medicines,omitempty"`
}

// GetDoctorSessionView only permits the assigned human doctor. Re-read it after
// inference so another workstation's decision cannot leave stale advice.
func (g *Gateway) assignedSession(ctx context.Context, q *consult.GetDoctorSessionViewReq) (*consult.GetDoctorSessionViewResp, errno.Errno) {
	v, err := invoke(ctx, time.Second, 0, g.clients.Consult.GetDoctorSessionView, q)
	if status := rpcStatus(v, err); status.Code != 0 {
		return nil, status
	}
	if v.SessionId != q.SessionId || !patientRecordID.MatchString(v.PatientId) {
		return nil, errno.ErrUnauthorized
	}
	if v.FsmState != "S_WAIT_DOCTOR" {
		return nil, errno.ErrSessionBusy.WithMsg("仅在待医生回复时可生成建议")
	}
	return v, errno.OK
}

func (g *Gateway) onlineAssist(ctx context.Context, c *app.RequestContext) {
	var input struct {
		Medicines []assistDrug `json:"medicines"`
	}
	if raw := bytes.TrimSpace(c.Request.Body()); len(raw) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if raw[0] != '{' || !json.Valid(raw) || decoder.Decode(&input) != nil || len(input.Medicines) > 20 {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
	}
	q := &consult.GetDoctorSessionViewReq{DoctorId: c.GetString("sub"), SessionId: c.Param("id")}
	view, status := g.assignedSession(ctx, q)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	var profile record.MedicalRecordSummary
	if json.Unmarshal([]byte(view.PatientRecordJson), &profile) != nil || profile.PatientId != view.PatientId {
		reply(c, errno.ErrInternal.WithMsg("未能核对患者健康档案"), nil)
		return
	}
	payload := onlineContext{Chief: view.ChiefComplaint, Recent: recentText(view), Allergies: profile.Allergies, Chronic: profile.ChronicDiseases, Medicines: input.Medicines}
	if strings.TrimSpace(payload.Chief+payload.Recent) == "" {
		reply(c, errno.ErrInvalidParam.WithMsg("请先向患者询问症状，助手仅分析文字"), nil)
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, modelRequestTimeout)
	defer cancel()
	target := g.triage.base.ResolveReference(&url.URL{Path: "/internal/online/assist"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(data))
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("X-Patient-ID", view.PatientId)
	req.Header.Set("Content-Type", "application/json")
	result, status := g.triage.call(req, c.GetString("request_id"))
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	current, status := g.assignedSession(ctx, q)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if current.PatientId != view.PatientId || !reflect.DeepEqual(current.Messages, view.Messages) {
		reply(c, errno.ErrSessionBusy.WithMsg("会话已更新，请重新生成建议"), nil)
		return
	}
	reply(c, errno.OK, result)
}

// Limit disclosure to recent text. Leave out media IDs, prior visits and exam
// attachments, and skip the first message when it just repeats the complaint.
func recentText(view *consult.GetDoctorSessionViewResp) string {
	var parts []string
	left := 2000
	for i := len(view.Messages) - 1; i >= 0 && left > 0 && len(parts) < 6; i-- {
		m := view.Messages[i]
		if m == nil || (m.Role != "patient" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" || (i == 0 && m.Content == view.ChiefComplaint) {
			continue
		}
		prefix := "患者："
		if m.Role == "assistant" {
			prefix = "医生："
		}
		line := []rune(prefix + m.Content + "\n")
		if len(line) > left && len(parts) > 0 {
			break
		}
		line = line[:min(len(line), left)]
		parts = append(parts, string(line))
		left -= len(line)
	}
	var result strings.Builder
	for i := len(parts) - 1; i >= 0; i-- {
		result.WriteString(parts[i])
	}
	return strings.TrimSpace(result.String())
}
