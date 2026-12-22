package fsm

// Consult modes (immutable after session creation).
const (
	ModeAI    = "AI"
	ModeHuman = "HUMAN"
)

// Consultation FSM states.
const (
	StateLoad        = "S0_LOAD_RECORD"
	StateConsulting  = "S1_CONSULTING"
	StateWaitDoctor  = "S_WAIT_DOCTOR"
	StateWaitExam    = "S_WAIT_EXAM"
	StatePrescribing = "S3_PRESCRIBE"
	StateWaitPay     = "S4_WAIT_PAY"
	StatePaid        = "S5_PAID_DISPENSED"
	StateCompleted   = "S4_COMPLETED"
	StateEmergency   = "S_EMERGENCY"
	StateBusy        = "S_BUSY"
)

func Active(state string) bool { return state == StateWaitDoctor || state == StateConsulting }

func Closed(state string) bool {
	return state == StateCompleted || state == StateEmergency || state == StatePaid || state == StateWaitPay
}
