package fsm

import (
	"strings"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	AI          = "AI"
	Human       = "HUMAN"
	Load        = "S0_LOAD_RECORD"
	Consulting  = "S1_CONSULTING"
	Doctor      = "S_WAIT_DOCTOR"
	Exam        = "S_WAIT_EXAM"
	Query       = "S2_QUERY_DRUG"
	Prescribing = "S3_PRESCRIBE"
	WaitPay     = "S4_WAIT_PAY"
	Paid        = "S5_PAID_DISPENSED"
	Completed   = "S4_COMPLETED"
	Emergency   = "S_EMERGENCY"
	Busy        = "S_BUSY"
)

func Active(state string) bool { return state == Doctor || state == Consulting }
func Closed(state string) bool {
	return state == Completed || state == Emergency || state == Paid || state == WaitPay
}

func Validate(d *c.DoctorDecideReq) error {
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	switch d.ActionKind {
	case "ASK":
		if !blank(d.Question) {
			return nil
		}
	case "ADVISE_EXAM":
		a := d.ExamAdvice
		if a != nil && len(a.SuggestedExams) > 0 && !blank(a.PreliminaryJudgment) && !blank(a.Advice) {
			for _, e := range a.SuggestedExams {
				if blank(e) {
					return errno.ErrInvalidParam
				}
			}
			return nil
		}
	case "ADVICE_ONLY":
		if !blank(d.Diagnosis) && !blank(d.Advice) {
			return nil
		}
	case "PRESCRIBE":
		if blank(d.Diagnosis) || blank(d.Advice) || len(d.RxItems) == 0 || len(d.RxItems) > 20 {
			return errno.ErrInvalidParam
		}
		seen := map[int64]bool{}
		for _, x := range d.RxItems {
			if x == nil || x.DrugId <= 0 || seen[x.DrugId] || x.Boxes <= 0 || blank(x.Dosage) || blank(x.Duration) || blank(x.Frequency) {
				return errno.ErrInvalidParam
			}
			seen[x.DrugId] = true
		}
		return nil
	}
	return errno.ErrInvalidParam
}
