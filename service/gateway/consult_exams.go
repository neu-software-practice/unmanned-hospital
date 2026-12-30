package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Catalog outages must not prevent consultation or emergency routing. Only
// server-sourced entries travel over TTHeader, never a client-supplied list.
func (g *Gateway) withExamCatalog(ctx context.Context, c *app.RequestContext) {
	if g.triage != nil {
		readCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
		req, err := g.triage.newUpstreamRequest(readCtx, http.MethodGet, "/v1/ai-triage/exam-catalog", "", nil)
		if err == nil {
			req.Header.Set("X-Patient-ID", c.GetString("sub"))
			raw, status := g.triage.call(req, c.GetString("request_id"))
			var catalog struct {
				Items []contract.ConsultExamItem `json:"items"`
			}
			if status.Code == 0 && len(raw) <= 8192 && json.Unmarshal(raw, &catalog) == nil && len(catalog.Items) > 0 {
				items, _ := json.Marshal(catalog.Items)
				ctx = metainfo.WithPersistentValue(ctx, contract.ExamCatalogHeader, string(items))
			}
		}
		cancel()
	}
	c.Next(ctx)
}

type examConfirmation struct {
	Code  string `json:"code"`
	Price int64  `json:"price_cents"`
	Turn  int32  `json:"turn_no"`
}

func (g *Gateway) consultExams(ctx context.Context, c *app.RequestContext) {
	id, patient := c.Param("id"), c.GetString("sub")
	var confirm examConfirmation
	if string(c.Method()) == http.MethodPost {
		if bindJSON(c, &confirm).Code != 0 || confirm.Code == "" || confirm.Price <= 0 || confirm.Turn < 1 {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
	}
	archive, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Record.GetSessionSnapshot, &record.GetSessionSnapshotReq{SessionId: id, PatientId: patient})
	if status := rpcStatus(archive, err); status.Code != 0 {
		if status.Code == 40401 {
			status = errno.ErrNotFound.WithMsg("未找到当前检查建议，请稍后刷新")
		}
		reply(c, status, nil)
		return
	}
	var snap contract.SessionSnapshot
	var transcript struct {
		Last *consult.ConsultStepResp `json:"last"`
	}
	if json.Unmarshal([]byte(archive.SnapshotJson), &snap) != nil || snap.SessionID != id || snap.PatientID != patient ||
		snap.FSMState != "S_WAIT_EXAM" || json.Unmarshal(snap.Transcript, &transcript) != nil || transcript.Last == nil ||
		transcript.Last.ExamAdvice == nil || transcript.Last.ActionKind != "ADVISE_EXAM" {
		reply(c, errno.ErrNotFound, nil)
		return
	}
	advice := transcript.Last.ExamAdvice
	if confirm.Code != "" {
		if snap.ConsultMode != "HUMAN" || snap.DoctorID == "" || transcript.Last.DoctorId != snap.DoctorID || snap.TurnCount != confirm.Turn {
			reply(c, errno.ErrSessionBusy.WithMsg("请先取得本轮接诊医生的检查建议"), nil)
			return
		}
		// A live session can be ahead of Kafka. Only use its archived recovery
		// snapshot on an actual cache miss, not on timeouts or permission errors.
		live, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Consult.GetLiveSession, &consult.GetLiveSessionReq{SessionId: id, PatientId: patient})
		status := rpcStatus(live, err)
		if status.Code != 0 && status.Code != errno.ErrNotFound.Code {
			reply(c, status, nil)
			return
		}
		if status.Code == 0 && (live.SessionId != id || live.FsmState != "S_WAIT_EXAM" || live.ConsultMode != "HUMAN" || live.DoctorId != snap.DoctorID ||
			live.ExamAdvice == nil || !slices.Equal(live.ExamAdvice.SuggestedExams, advice.SuggestedExams) || live.ReplyText != transcript.Last.ReplyText) {
			reply(c, errno.ErrSessionBusy.WithMsg("检查建议已变更，请刷新问诊"), nil)
			return
		}
	}
	names := make([]string, 0, len(advice.SuggestedExams))
	for _, name := range advice.SuggestedExams {
		names = append(names, strings.TrimSpace(name))
	}
	body, _ := json.Marshal(map[string]any{
		"session_id": id, "patient_id": patient, "turn_no": snap.TurnCount, "names": names,
		"doctor_id": snap.DoctorID, "doctor_name": snap.DoctorName, "code": confirm.Code, "price_cents": confirm.Price,
	})
	data, status := g.triage.settlementPost(ctx, "exams/online", body)
	reply(c, status, data)
}
