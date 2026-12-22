package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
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

func metadata(ctx context.Context, key string) string {
	v, _ := metainfo.GetPersistentValue(ctx, key)
	if v == "" {
		v, _ = metainfo.GetValue(ctx, key)
	}
	return v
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
	t, err := decode(snap)
	if err == nil && t.SessionID != id {
		return nil, errors.New("inconsistent session")
	}
	return t, err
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
	if snap.FSMState != fsm.Exam || r.FsmState != fsm.Exam {
		return nil, errno.ErrInvalidParam
	}
	return decode(&snap)
}

func (s *Service) StartSession(ctx context.Context, q *c.StartSessionReq) (*c.ConsultStepResp, error) {
	if q == nil || !validComplaint(q.PatientId, q.ChiefComplaint, q.MediaIds) || !validExams(q.InitialExams) {
		return nil, errno.ErrInvalidParam
	}
	if q.ConsultMode != "" && q.ConsultMode != fsm.AI && q.ConsultMode != fsm.Human {
		return nil, errno.ErrInvalidParam
	}
	id := idgen.NewSessionID()
	// Start has no session_id in Thrift. A gateway retry with the same request ID
	// must find the same lock and snapshot on every process.
	if rid := metadata(ctx, "x-request-id"); rid != "" {
		id = fmt.Sprintf("SES_%x", sha256.Sum256([]byte(q.PatientId+"\x00"+rid)))[:30]
	}
	return s.write(ctx, id, q)
}

func (s *Service) Chat(ctx context.Context, q *c.ChatReq) (*c.ConsultStepResp, error) {
	if q == nil || !validMedia(q.MediaIds) || (blank(q.Message) && len(q.MediaIds) == 0) || blank(q.PatientId) {
		return nil, errno.ErrInvalidParam
	}
	return s.write(ctx, q.SessionId, q)
}

func (s *Service) SubmitExamResult_(ctx context.Context, q *c.SubmitExamResultReq) (*c.ConsultStepResp, error) {
	if q == nil || !validMedia(q.MediaIds) || !validExams(q.ExamResults) || len(q.ExamResults)+len(q.MediaIds) == 0 || blank(q.PatientId) {
		return nil, errno.ErrInvalidParam
	}
	return s.write(ctx, q.SessionId, q)
}

func (s *Service) DoctorDecide(ctx context.Context, q *c.DoctorDecideReq) (*c.ConsultStepResp, error) {
	if q == nil || blank(q.DoctorId) {
		return nil, errno.ErrInvalidParam
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.write(ctx, q.SessionId, q)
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
		FSMState:             fsm.Load,
		ConsultMode:          fsm.AI,
		PatientRecordSummary: encode(r.Record),
	}}
	if q.ConsultMode == fsm.Human {
		t.ConsultMode = fsm.Human
		t.DoctorID, t.DoctorName, err = s.assign(ctx, q)
		if err != nil {
			return nil, err
		}
	}
	t.Transcript = encode(t.history)
	t.original = t.SessionSnapshot
	return t, nil
}

func (s *Service) write(ctx context.Context, id string, req any) (*c.ConsultStepResp, error) {
	if blank(id) {
		return nil, errno.ErrInvalidParam
	}
	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	unlock, err := s.Locks.TryLock(ctx, id)
	if err != nil {
		return nil, err
	}
	if unlock == nil {
		return nil, errno.ErrSessionBusy
	}
	defer unlock()
	t, err := s.load(ctx, id)
	if errors.Is(err, errno.ErrNotFound) {
		switch q := req.(type) {
		case *c.StartSessionReq:
			t, err = s.start(ctx, id, q)
		case *c.SubmitExamResultReq:
			t, err = s.restore(ctx, id, q.PatientId)
		}
	}
	if err != nil {
		return nil, err
	}
	var decision *c.DoctorDecideReq
	switch q := req.(type) {
	case *c.DoctorDecideReq:
		if t.ConsultMode != fsm.Human || q.DoctorId != t.DoctorID {
			return nil, errno.ErrUnauthorized
		}
		decision = q
	case interface{ GetPatientId() string }:
		if q.GetPatientId() != t.PatientID {
			return nil, errno.ErrUnauthorized
		}
	default:
		return nil, errno.ErrInvalidParam
	}
	if t.ConsultMode != fsm.Human && t.ConsultMode != fsm.AI {
		return nil, errno.ErrInvalidParam
	}
	t.requestID = metadata(ctx, "x-request-id")
	t.fingerprint = fmt.Sprintf("%x", sha256.Sum256(append([]byte(fmt.Sprintf("%T", req)), encode(req)...)))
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
	switch q := req.(type) {
	case *c.StartSessionReq:
		if t.FSMState != fsm.Load {
			return nil, errno.ErrInvalidParam
		}
		if len(q.InitialExams) > 0 {
			t.upload = examUpload(q.InitialExams, q.MediaIds)
		}
		t.add("patient", q.ChiefComplaint, q.MediaIds, q.InitialExams)
	case *c.ChatReq:
		if t.FSMState != fsm.Consulting {
			return nil, errno.ErrInvalidParam
		}
		t.add("patient", q.Message, q.MediaIds, nil)
	case *c.SubmitExamResultReq:
		if t.FSMState != fsm.Exam {
			return nil, errno.ErrInvalidParam
		}
		t.upload = examUpload(q.ExamResults, q.MediaIds)
		t.add("exam_upload", "", q.MediaIds, q.ExamResults)
		t.Bonus += 2
	case *c.DoctorDecideReq:
		if t.FSMState != fsm.Doctor {
			return nil, errno.ErrInvalidParam
		}
	}
	t.TurnCount++
	switch {
	case t.Settlement != nil:
		t.audit = t.Settlement.Audit
		err = s.settle(ctx, t, t.Settlement.Rx)
	case decision != nil:
		err = s.ApplyDecision(ctx, t, decision, nil)
	case t.ConsultMode == fsm.Human:
		t.respond(fsm.Doctor, "WAIT_DOCTOR", "等待医生回复")
	default:
		t.FSMState = fsm.Consulting
		err = s.infer(ctx, t)
	}
	if errors.Is(err, errno.ErrCacheUnavailable) {
		t.respond(fsm.Busy, "BUSY", err.Error())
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
