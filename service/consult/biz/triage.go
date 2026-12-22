package biz

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
)

func (s *Service) online(ctx context.Context) ([]*record.DoctorInfoDTO, error) {
	r, err := read(ctx, func(ctx context.Context) (*record.ListDoctorsResp, error) {
		return s.Record.ListDoctors(ctx, &record.ListDoctorsReq{OnlineOnly: true})
	})
	if err != nil {
		return nil, err
	}
	var doctors []*record.DoctorInfoDTO
	for _, d := range r.Doctors {
		if d != nil && d.OnlineStatus == 1 && !blank(d.DoctorId) {
			doctors = append(doctors, d)
		}
	}
	return doctors, nil
}

func (s *Service) TriageRecommend(ctx context.Context, q *c.TriageRecommendReq) (*c.TriageRecommendResp, error) {
	if q == nil || !validComplaint(q.PatientId, q.ChiefComplaint, q.MediaIds) {
		return nil, errno.ErrInvalidParam
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	docs, err := s.online(ctx)
	if err != nil {
		return nil, err
	}
	out := &c.TriageRecommendResp{Base: errno.OkBaseResp(), Doctors: []*c.RecommendedDoctorDTO{}}
	if len(docs) == 0 {
		return out, nil
	}
	var ids []string
	var candidates []engine.Candidate
	for _, d := range docs {
		ids = append(ids, d.DoctorId)
		candidates = append(candidates, engine.Candidate{ID: d.DoctorId, Department: d.Department, Specialties: d.Specialties})
	}
	loads, err := s.Queue.CountActiveByDoctors(ctx, ids)
	if err != nil {
		return nil, err
	}
	ranks, err := s.Engine.Evaluate(ctx, q.ChiefComplaint, q.MediaIds, candidates)
	if err != nil {
		return nil, mapLLMError(err)
	}
	out.TriageDepartment = ranks.Department
	out.TriageSummary = ranks.Summary
	matches := map[string]engine.Match{}
	for _, m := range ranks.Matches {
		if _, ok := matches[m.ID]; ok || m.Score < 0 || m.Score > 100 || blank(m.Reason) {
			return nil, errors.New("invalid doctor match")
		}
		matches[m.ID] = m
	}
	if len(matches) != len(docs) {
		return nil, errors.New("incomplete doctor match")
	}
	for _, d := range docs {
		m, ok := matches[d.DoctorId]
		if !ok {
			return nil, errors.New("missing doctor match")
		}
		n, capacity := loads[d.DoctorId], d.MaxConcurrent
		if capacity <= 0 {
			capacity = 5
		}
		level := "IDLE"
		if n >= 4 {
			level = "BUSY"
		} else if n >= 2 {
			level = "NORMAL"
		}
		idle := max(0, 100-int(n)*100/int(capacity))
		score := m.Score * 7
		if m.Score >= 40 {
			score += idle * 3
		}
		out.Doctors = append(out.Doctors, &c.RecommendedDoctorDTO{
			DoctorId:      d.DoctorId,
			Name:          d.Name,
			Title:         d.Title,
			Department:    d.Department,
			Specialties:   d.Specialties,
			ActiveCount:   n,
			MaxConcurrent: capacity,
			LoadLevel:     level,
			MatchReason:   m.Reason,
			FinalScore:    int32(score / 10),
		})
	}
	sort.SliceStable(out.Doctors, func(i, j int) bool {
		a, b := out.Doctors[i], out.Doctors[j]
		if a.FinalScore == b.FinalScore {
			return a.ActiveCount < b.ActiveCount
		}
		return a.FinalScore > b.FinalScore
	})
	out.Doctors[0].Recommended = true
	return out, nil
}

func (s *Service) assign(ctx context.Context, q *c.StartSessionReq) (string, string, error) {
	if q.DoctorId == "" {
		r, err := s.TriageRecommend(ctx, &c.TriageRecommendReq{PatientId: q.PatientId, ChiefComplaint: q.ChiefComplaint, MediaIds: q.MediaIds})
		if err != nil {
			return "", "", err
		}
		if len(r.Doctors) > 0 {
			d := r.Doctors[0]
			return d.DoctorId, strings.TrimSpace(d.Name + " " + d.Title), nil
		}
	} else {
		docs, err := s.online(ctx)
		if err != nil {
			return "", "", err
		}
		for _, d := range docs {
			if d.DoctorId == q.DoctorId {
				return d.DoctorId, strings.TrimSpace(d.Name + " " + d.Title), nil
			}
		}
	}
	return "", "", errno.ErrNotFound.WithMsg("医生不在线")
}
