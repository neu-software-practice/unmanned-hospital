package gateway

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"golang.org/x/crypto/bcrypt"
)

const maxScheduleDoctors = 40

var scheduleAdminID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

type scheduleAdminAuth struct {
	username     string
	passwordHash []byte
	modelCalls   chan struct{}
}

func newScheduleAdminAuth(cfg config.GatewayConfig, upstream *triageUpstream) *scheduleAdminAuth {
	if cfg.ScheduleAdminUsername == "" && cfg.ScheduleAdminPasswordHash == "" {
		return nil
	}
	hash := []byte(cfg.ScheduleAdminPasswordHash)
	if _, err := bcrypt.Cost(hash); err != nil || !scheduleAdminID.MatchString(cfg.ScheduleAdminUsername) {
		panic("configure SCHEDULE_ADMIN_USERNAME and SCHEDULE_ADMIN_PASSWORD_HASH together with a valid username and bcrypt hash")
	}
	if upstream == nil || cfg.JWTSecret == "" {
		panic("schedule administrator access requires the AI triage upstream and JWT_SECRET")
	}
	return &scheduleAdminAuth{username: cfg.ScheduleAdminUsername, passwordHash: hash, modelCalls: make(chan struct{}, 20)}
}

func (g *Gateway) registerScheduleAdmin(h *server.Hertz) {
	if g.scheduleAdmin == nil {
		return
	}
	jsonLimit := maxBody(jsonBodyLimit)
	h.POST("/v1/auth/schedule-admin/login", jsonLimit, g.requireLoginReady, g.authScheduleAdmin)
	admin := h.Group("/v1/admin", g.requireRoles(roleScheduleAdmin), g.requireScheduleAdminSubject)
	admin.GET("/doctors", route(g, 500*time.Millisecond, 1, nil, g.clients.Record.ListDoctors))
	admin.GET("/schedules", g.triage.forward(2*time.Second))
	admin.POST("/schedules/draft", jsonLimit, limitModelCalls(g.scheduleAdmin.modelCalls), g.prepareScheduleDraft, g.triage.forward(30*time.Second))
	admin.PUT("/schedules/draft", jsonLimit, g.triage.forward(5*time.Second))
	admin.POST("/schedules/publish", jsonLimit, g.triage.forward(5*time.Second))
}

func (g *Gateway) authScheduleAdmin(_ context.Context, c *app.RequestContext) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if status := bindJSON(c, &input, "username", "password"); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if !scheduleAdminID.MatchString(input.Username) || input.Password == "" || len(input.Password) > 72 {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	if bcrypt.CompareHashAndPassword(g.scheduleAdmin.passwordHash, []byte(input.Password)) != nil || input.Username != g.scheduleAdmin.username {
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	token, err := g.sign(roleScheduleAdmin, g.scheduleAdmin.username)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, map[string]string{"admin_id": g.scheduleAdmin.username, "admin_token": token})
}

func (g *Gateway) requireScheduleAdminSubject(ctx context.Context, c *app.RequestContext) {
	if c.GetString("sub") != g.scheduleAdmin.username {
		c.Abort()
		c.Header("WWW-Authenticate", "Bearer")
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	c.Next(ctx)
}

type scheduleDoctor struct {
	DoctorID string `json:"doctor_id"`
	Name     string `json:"name"`
}

type scheduleDraftInput struct {
	WeekStart          string   `json:"week_start"`
	Department         string   `json:"department"`
	CandidateDoctorIDs []string `json:"candidate_doctor_ids"`
	RuleText           string   `json:"rule_text"`
	Revision           *int32   `json:"revision,omitempty"`
}

func (g *Gateway) prepareScheduleDraft(ctx context.Context, c *app.RequestContext) {
	var input scheduleDraftInput
	if status := bindJSON(c, &input, "week_start", "department", "candidate_doctor_ids", "rule_text"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if strings.TrimSpace(input.Department) == "" || len(input.CandidateDoctorIDs) == 0 || len(input.CandidateDoctorIDs) > maxScheduleDoctors {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("select a department and 1 to 40 candidate doctors"), nil)
		return
	}
	doctors, status := g.scheduleDoctors(ctx, input.Department, input.CandidateDoctorIDs)
	if status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	canonical, err := json.Marshal(struct {
		scheduleDraftInput
		Doctors []scheduleDoctor `json:"doctors"`
	}{scheduleDraftInput: input, Doctors: doctors})
	if err != nil {
		c.Abort()
		reply(c, errno.ErrInternal, nil)
		return
	}
	c.Request.SetBodyRaw(canonical)
	c.Next(ctx)
}

func (g *Gateway) scheduleDoctors(ctx context.Context, department string, candidateIDs []string) ([]scheduleDoctor, errno.Errno) {
	list, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Record.ListDoctors, &record.ListDoctorsReq{})
	if status := rpcStatus(list, err); status.Code != 0 {
		return nil, status
	}
	names := make(map[string]string, len(list.Doctors))
	for _, doctor := range list.Doctors {
		if doctor != nil && doctor.Department == department && doctor.DoctorId != "" && doctor.Name != "" {
			names[doctor.DoctorId] = doctor.Name
		}
	}
	doctors := make([]scheduleDoctor, 0, len(candidateIDs))
	for _, id := range candidateIDs {
		name, ok := names[id]
		if !ok {
			return nil, errno.ErrInvalidParam.WithMsg("select distinct doctors from the chosen department")
		}
		doctors = append(doctors, scheduleDoctor{DoctorID: id, Name: name})
		delete(names, id)
	}
	return doctors, errno.OK
}
