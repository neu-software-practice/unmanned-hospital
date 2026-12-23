package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"golang.org/x/crypto/bcrypt"
)

const (
	defaultDoctorMaxConcurrent = int32(5)
	defaultDoctorOnlineStatus  = int32(1)
	maxDoctorSpecialties       = 20
)

func cleanSpecialties(tags []string) ([]string, bool) {
	if len(tags) > maxDoctorSpecialties {
		return nil, false
	}
	cleaned := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if !valid(tag, 64) {
			return nil, false
		}
		if !seen[tag] {
			seen[tag] = true
			cleaned = append(cleaned, tag)
		}
	}
	return cleaned, true
}

// CreateDoctor creates a login-capable doctor profile. The password is only
// retained as a bcrypt hash and is never included in any response DTO.
func (h *Handler) CreateDoctor(ctx context.Context, r *record.CreateDoctorReq) (*record.CreateDoctorResp, error) {
	invalid := &record.CreateDoctorResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}
	if r == nil {
		return invalid, nil
	}
	username, name := strings.TrimSpace(r.Username), strings.TrimSpace(r.Name)
	department, title, bio := strings.TrimSpace(r.Department), strings.TrimSpace(r.Title), strings.TrimSpace(r.Bio)
	if !validCredentials(username, r.Password) || !valid(name, 64) || !valid(department, 64) || !valid(title, 64) ||
		utf8.RuneCountInString(bio) > 255 {
		return invalid, nil
	}
	specialties, ok := cleanSpecialties(r.Specialties)
	if !ok {
		return invalid, nil
	}
	maxConcurrent, onlineStatus := defaultDoctorMaxConcurrent, defaultDoctorOnlineStatus
	if r.MaxConcurrent != nil {
		maxConcurrent = *r.MaxConcurrent
	}
	if r.OnlineStatus != nil {
		onlineStatus = *r.OnlineStatus
	}
	if maxConcurrent < 1 || (onlineStatus != 0 && onlineStatus != 1) {
		return invalid, nil
	}
	encoded, err := json.Marshal(specialties)
	if err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(r.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	doctor := &record.DoctorInfoDTO{
		DoctorId: idgen.NewDoctorID(), Name: name, Department: department, Title: title,
		Specialties: specialties, Bio: bio, MaxConcurrent: maxConcurrent, OnlineStatus: onlineStatus,
	}
	_, err = h.db.ExecContext(ctx, `INSERT INTO doctors
 (doctor_id,username,password_hash,name,department,title,specialties,bio,max_concurrent,online_status,updated_at_ms)
 VALUES (?,?,?,?,?,?,?,?,?,?,?)`, doctor.DoctorId, username, hash, name, department, title, string(encoded),
		bio, maxConcurrent, onlineStatus, time.Now().UnixMilli())
	if duplicate(err) {
		return &record.CreateDoctorResp{Base: errno.ToBaseResp(errno.ErrInvalidParam.WithMsg("username already exists"))}, nil
	}
	if err != nil {
		return nil, err
	}
	return &record.CreateDoctorResp{Base: errno.OkBaseResp(), Doctor: doctor}, nil
}

// UpdateDoctor applies only supplied optional fields so an admin can edit a
// profile or its specialty tags without resending password credentials.
func (h *Handler) UpdateDoctor(ctx context.Context, r *record.UpdateDoctorReq) (*record.UpdateDoctorResp, error) {
	invalid := &record.UpdateDoctorResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}
	if r == nil || !valid(r.DoctorId, 64) {
		return invalid, nil
	}
	sets := []string{"updated_at_ms=?"}
	args := []any{time.Now().UnixMilli()}
	if r.Name != nil {
		name := strings.TrimSpace(*r.Name)
		if !valid(name, 64) {
			return invalid, nil
		}
		sets, args = append(sets, "name=?"), append(args, name)
	}
	if r.Department != nil {
		department := strings.TrimSpace(*r.Department)
		if !valid(department, 64) {
			return invalid, nil
		}
		sets, args = append(sets, "department=?"), append(args, department)
	}
	if r.Title != nil {
		title := strings.TrimSpace(*r.Title)
		if !valid(title, 64) {
			return invalid, nil
		}
		sets, args = append(sets, "title=?"), append(args, title)
	}
	if r.Specialties != nil {
		specialties, ok := cleanSpecialties(r.Specialties)
		if !ok {
			return invalid, nil
		}
		encoded, err := json.Marshal(specialties)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "specialties=?"), append(args, string(encoded))
	}
	if r.Bio != nil {
		bio := strings.TrimSpace(*r.Bio)
		if utf8.RuneCountInString(bio) > 255 {
			return invalid, nil
		}
		sets, args = append(sets, "bio=?"), append(args, bio)
	}
	if r.MaxConcurrent != nil {
		if *r.MaxConcurrent < 1 {
			return invalid, nil
		}
		sets, args = append(sets, "max_concurrent=?"), append(args, *r.MaxConcurrent)
	}
	if r.OnlineStatus != nil {
		if *r.OnlineStatus != 0 && *r.OnlineStatus != 1 {
			return invalid, nil
		}
		sets, args = append(sets, "online_status=?"), append(args, *r.OnlineStatus)
	}
	if len(sets) == 1 {
		return invalid, nil
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	query := "UPDATE doctors SET " + strings.Join(sets, ",") + " WHERE doctor_id=?" //nolint:gosec // G202: fixed column fragments only.
	if _, err = tx.ExecContext(ctx, query, append(args, r.DoctorId)...); err != nil {
		return nil, err
	}
	doctor, err := scanDoctor(tx.QueryRowContext(ctx, "SELECT "+doctorColumns+" FROM doctors WHERE doctor_id=?", r.DoctorId))
	if errors.Is(err, sql.ErrNoRows) {
		return &record.UpdateDoctorResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
	}
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &record.UpdateDoctorResp{Base: errno.OkBaseResp(), Doctor: doctor}, nil
}
