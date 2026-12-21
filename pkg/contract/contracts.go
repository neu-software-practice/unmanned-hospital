package contract

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
)

var ErrSessionNotFound = errors.New("session not found in cache")

type SessionSnapshot struct {
	SessionID            string          `json:"session_id"`
	PatientID            string          `json:"patient_id"`
	ConsultMode          string          `json:"consult_mode"` // "AI" / "HUMAN"（创建后不可变）
	DoctorID             string          `json:"doctor_id,omitempty"`
	DoctorName           string          `json:"doctor_name,omitempty"`
	ChiefComplaint       string          `json:"chief_complaint"`
	FSMState             string          `json:"fsm_state"`
	TurnCount            int32           `json:"turn_count"`
	PatientRecordSummary json.RawMessage `json:"patient_record_summary"`
	ExamResults          json.RawMessage `json:"exam_results,omitempty"`
	VerifiedDrugs        json.RawMessage `json:"verified_drugs,omitempty"`
	Transcript           json.RawMessage `json:"transcript"`
	UpdatedAtMs          int64           `json:"updated_at_ms"`
}

// 1. 注入给业务模块 1 (service/consult) —— 彻底屏蔽 Redis 会话、锁、媒体卷与医生活跃队列
type SessionStore interface {
	Load(ctx context.Context, sessionID string) (*SessionSnapshot, error)
	Save(ctx context.Context, snap *SessionSnapshot) error // AI模式TTL=30m，HUMAN模式TTL=2h
}

type SessionLocker interface {
	TryLock(ctx context.Context, sessionID string) (unlock func(), err error)
}

type DoctorQueueStore interface {
	// 维护 Redis ZSet hospital:doctor:active:{doctor_id}（S_WAIT_EXAM 挂起或终态完结时 Remove 释放空闲名额）
	AddActiveSession(ctx context.Context, doctorID, sessionID string, updatedAtMs int64) error
	RemoveActiveSession(ctx context.Context, doctorID, sessionID string) error
	ListActiveSessionIDs(ctx context.Context, doctorID string) ([]string, error)
	CountActiveByDoctors(ctx context.Context, doctorIDs []string) (map[string]int32, error) // Pipeline O(1) 统计实时并发在诊数
}

type MediaReader interface {
	LoadImage(ctx context.Context, mediaID string) (mimeType string, data []byte, err error)
}

// 2. 注入给业务模块 1 (consult) 与业务模块 3 (billing)
type EventPublisher interface {
	PublishConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}

type DrugSnapshot struct {
	DrugID         int64  `json:"drug_id"`
	Name           string `json:"name"`
	Spec           string `json:"spec"`
	UnitPriceCents int64  `json:"unit_price_cents"`
	Stock          int32  `json:"stock"`
	Status         int32  `json:"status"`
	DataVersion    int64  `json:"data_version"`
}

type DrugCacheSyncer interface {
	RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d DrugSnapshot) error
	SyncAfterCommit(ctx context.Context, d DrugSnapshot)
}

type ConsultEventHandler interface {
	HandleConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}
