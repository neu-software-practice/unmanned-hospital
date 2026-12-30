package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
)

// Keep the public snapshot schema stable. The transcript also carries replay
// data so patient polling never needs record, billing or a second model call.
type history struct {
	Messages   []*c.DoctorSessionMessage       `json:"messages"`
	Last       *c.ConsultStepResp              `json:"last,omitempty"`
	Questions  int                             `json:"questions"`
	Bonus      int                             `json:"bonus"`
	Requests   map[string]string               `json:"requests,omitempty"`
	Pending    []contract.ConsultEventEnvelope `json:"pending,omitempty"`
	Settlement *settlement                     `json:"settlement,omitempty"`
}

type settlement struct {
	Fingerprint string
	Rx          *c.PrescriptionDTO
	Audit       []contract.ToolCallAudit
}

type turn struct {
	contract.SessionSnapshot
	history
	original                                  contract.SessionSnapshot
	input                                     *c.DoctorSessionMessage
	upload                                    *contract.ExamUploadedPayload
	audit                                     []contract.ToolCallAudit
	diagnosis, advice, requestID, fingerprint string
}

func encode(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func decode(snap *contract.SessionSnapshot) (*turn, error) {
	if snap == nil {
		return nil, errno.ErrNotFound
	}
	t := &turn{SessionSnapshot: *snap, original: *snap}
	if err := json.Unmarshal(t.Transcript, &t.history); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *Service) load(ctx context.Context, id string) (*turn, error) {
	snap, err := s.Sessions.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	return decode(snap)
}

func (s *Service) restore(ctx context.Context, id, p string) (*turn, error) {
	r, err := read(ctx, func(ctx context.Context) (*record.GetSessionSnapshotResp, error) {
		return s.Record.GetSessionSnapshot(ctx, &record.GetSessionSnapshotReq{SessionId: id, PatientId: p})
	})
	if err != nil {
		return nil, err
	}
	var snap contract.SessionSnapshot
	if err = json.Unmarshal([]byte(r.SnapshotJson), &snap); err != nil {
		return nil, err
	}
	if snap.SessionID != id || snap.PatientID != p {
		return nil, errno.ErrUnauthorized
	}
	if snap.FSMState != fsm.StateWaitExam || r.FsmState != fsm.StateWaitExam {
		return nil, errno.ErrInvalidParam
	}
	return decode(&snap)
}

func (s *Service) StartSession(ctx context.Context, q *c.StartSessionReq) (*c.ConsultStepResp, error) {
	if q == nil || !validComplaint(q.PatientId, q.ChiefComplaint, q.MediaIds) || !validExams(q.InitialExams) {
		return nil, errno.ErrInvalidParam
	}
	if q.ConsultMode != "" && q.ConsultMode != fsm.ModeAI && q.ConsultMode != fsm.ModeHuman {
		return nil, errno.ErrInvalidParam
	}
	id := idgen.NewSessionID()
	// Start has no session_id in Thrift. A gateway retry with the same request ID
	// must find the same lock and snapshot on every process.
	if rid := requestMeta(ctx).RequestID; rid != "" {
		id = fmt.Sprintf("SES_%x", sha256.Sum256([]byte(q.PatientId+"\x00"+rid)))[:30]
	}
	return s.withSession(ctx, id, "start", q,
		func(ctx context.Context) (*turn, error) {
			t, err := s.load(ctx, id)
			if errors.Is(err, errno.ErrNotFound) {
				return s.start(ctx, id, q)
			}
			return t, err
		},
		func(ctx context.Context, t *turn) error {
			if q.PatientId != t.PatientID {
				return errno.ErrUnauthorized
			}
			if t.FSMState != fsm.StateLoad {
				return errno.ErrInvalidParam
			}
			if len(q.InitialExams) > 0 {
				t.upload = examUpload(q.InitialExams, q.MediaIds)
			}
			t.add("patient", q.ChiefComplaint, q.MediaIds, q.InitialExams)
			return s.advancePatientTurn(ctx, t)
		},
	)
}

func (s *Service) Chat(ctx context.Context, q *c.ChatReq) (*c.ConsultStepResp, error) {
	if q == nil || !validMedia(q.MediaIds) || (blank(q.Message) && len(q.MediaIds) == 0) || blank(q.PatientId) {
		return nil, errno.ErrInvalidParam
	}
	return s.withSession(ctx, q.SessionId, "chat", q,
		func(ctx context.Context) (*turn, error) { return s.load(ctx, q.SessionId) },
		func(ctx context.Context, t *turn) error {
			if q.PatientId != t.PatientID {
				return errno.ErrUnauthorized
			}
			if t.FSMState != fsm.StateConsulting {
				return errno.ErrInvalidParam
			}
			t.add("patient", q.Message, q.MediaIds, nil)
			return s.advancePatientTurn(ctx, t)
		},
	)
}

func (s *Service) SubmitExamResult(ctx context.Context, q *c.SubmitExamResultReq) (*c.ConsultStepResp, error) {
	if q == nil || !validMedia(q.MediaIds) || !validExams(q.ExamResults) || len(q.ExamResults)+len(q.MediaIds) == 0 || blank(q.PatientId) {
		return nil, errno.ErrInvalidParam
	}
	return s.withSession(ctx, q.SessionId, "exam", q,
		func(ctx context.Context) (*turn, error) {
			t, err := s.load(ctx, q.SessionId)
			if errors.Is(err, errno.ErrNotFound) {
				return s.restore(ctx, q.SessionId, q.PatientId)
			}
			return t, err
		},
		func(ctx context.Context, t *turn) error {
			if q.PatientId != t.PatientID {
				return errno.ErrUnauthorized
			}
			if t.FSMState != fsm.StateWaitExam {
				return errno.ErrInvalidParam
			}
			t.upload = examUpload(q.ExamResults, q.MediaIds)
			t.add("exam_upload", "", q.MediaIds, q.ExamResults)
			t.Bonus += 2
			return s.advancePatientTurn(ctx, t)
		},
	)
}

func (s *Service) DoctorDecide(ctx context.Context, q *c.DoctorDecideReq) (*c.ConsultStepResp, error) {
	if q == nil || blank(q.DoctorId) {
		return nil, errno.ErrInvalidParam
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.withSession(ctx, q.SessionId, "decide", q,
		func(ctx context.Context) (*turn, error) { return s.load(ctx, q.SessionId) },
		func(ctx context.Context, t *turn) error {
			if t.ConsultMode != fsm.ModeHuman || q.DoctorId != t.DoctorID {
				return errno.ErrUnauthorized
			}
			if t.FSMState != fsm.StateWaitDoctor {
				return errno.ErrInvalidParam
			}
			if t.Settlement != nil {
				t.audit = t.Settlement.Audit
				return s.settle(ctx, t, t.Settlement.Rx)
			}
			return s.applyDecision(ctx, t, decisionFromDoctor(q), nil)
		},
	)
}

func (s *Service) advancePatientTurn(ctx context.Context, t *turn) error {
	if t.Settlement != nil {
		t.audit = t.Settlement.Audit
		return s.settle(ctx, t, t.Settlement.Rx)
	}
	if t.ConsultMode == fsm.ModeHuman {
		t.respond(fsm.StateWaitDoctor, "WAIT_DOCTOR", "等待医生回复")
		return nil
	}
	t.FSMState = fsm.StateConsulting
	return s.infer(ctx, t)
}

func (s *Service) start(ctx context.Context, id string, q *c.StartSessionReq) (*turn, error) {
	r, err := read(ctx, func(ctx context.Context) (*record.GetPatientMedicalRecordResp, error) {
		return s.Record.GetPatientMedicalRecord(ctx, &record.GetPatientMedicalRecordReq{PatientId: q.PatientId})
	})
	if err != nil {
		return nil, err
	}
	if r.Record == nil || r.Record.PatientId != q.PatientId {
		return nil, errors.New("invalid patient record")
	}
	t := &turn{SessionSnapshot: contract.SessionSnapshot{
		SessionID:            id,
		PatientID:            q.PatientId,
		ChiefComplaint:       q.ChiefComplaint,
		FSMState:             fsm.StateLoad,
		ConsultMode:          fsm.ModeAI,
		PatientRecordSummary: encode(r.Record),
	}}
	if q.ConsultMode == fsm.ModeHuman {
		t.ConsultMode = fsm.ModeHuman
		t.DoctorID, t.DoctorName, err = s.assign(ctx, q)
		if err != nil {
			return nil, err
		}
	}
	t.Transcript = encode(t.history)
	t.original = t.SessionSnapshot
	return t, nil
}

func (s *Service) withSession(
	ctx context.Context,
	id, op string,
	req any,
	loadFn func(context.Context) (*turn, error),
	applyFn func(context.Context, *turn) error,
) (*c.ConsultStepResp, error) {
	if blank(id) {
		return nil, errno.ErrInvalidParam
	}
	ctx, cancel := context.WithTimeout(ctx, contract.ConsultTurnTimeout)
	defer cancel()
	unlock, err := s.Locks.TryLock(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	t, err := loadFn(ctx)
	if err != nil {
		return nil, err
	}
	t.requestID = requestMeta(ctx).RequestID
	t.fingerprint = fmt.Sprintf("%x", sha256.Sum256(append([]byte(op+":"), encode(req)...)))
	if len(t.Pending) > 0 {
		if err = s.flush(ctx, t); err != nil {
			return nil, err
		}
		t.original = t.SessionSnapshot
	}
	if old, ok := t.Requests[t.requestID]; ok {
		if old != t.fingerprint {
			return nil, errno.ErrInvalidParam
		}
		return t.Last, nil
	}
	if t.Settlement != nil && t.Settlement.Fingerprint != t.fingerprint {
		return nil, errno.ErrSessionBusy
	}
	now := time.Now().UnixMilli()
	t.UpdatedAtMs = max(now, t.UpdatedAtMs+1)
	t.TurnCount++

	err = applyFn(ctx, t)
	if errors.Is(err, errno.ErrCacheUnavailable) {
		t.respond(fsm.StateBusy, "BUSY", err.Error())
		t.Last.Base = errno.ToBaseResp(err)
		return t.Last, nil
	}
	if err != nil {
		return nil, err
	}
	if t.requestID != "" {
		if t.Requests == nil {
			t.Requests = map[string]string{}
		}
		t.Requests[t.requestID] = t.fingerprint
	}
	if err = s.commit(ctx, t); err != nil {
		return nil, err
	}
	return t.Last, nil
}

func (t *turn) add(role, text string, ids []string, exams []*c.ExamItemResult_) {
	if len(exams) > 0 {
		var all []*c.ExamItemResult_
		if len(t.ExamResults) > 0 {
			_ = json.Unmarshal(t.ExamResults, &all)
		}
		t.ExamResults = encode(append(all, exams...))
		text = strings.TrimSpace(text + "\n" + string(encode(exams)))
	}
	t.input = &c.DoctorSessionMessage{Role: role, Content: text, MediaIds: ids, CreatedAtMs: t.UpdatedAtMs}
	t.Messages = append(t.Messages, t.input)
}

func (t *turn) respond(state, kind, text string) {
	t.FSMState = state
	t.Last = &c.ConsultStepResp{
		Base:        errno.OkBaseResp(),
		SessionId:   t.SessionID,
		ConsultMode: t.ConsultMode,
		DoctorId:    t.DoctorID,
		DoctorName:  t.DoctorName,
		FsmState:    state,
		ActionKind:  kind,
		ReplyText:   text,
	}
}
