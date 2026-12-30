package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"golang.org/x/crypto/bcrypt"
)

const (
	maxScheduleDoctors         = 40
	maxScheduleAssignments     = 14 * maxScheduleDoctors
	maxCombinedScheduleDoctors = 160
	maxCombinedScheduleBody    = 1 << 20
)

var scheduleAdminID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var scheduleDoctorID = regexp.MustCompile(`^DOC_[A-Za-z0-9_-]{1,60}$`)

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
	admin.GET("/schedules/analytics", g.triage.forward(5*time.Second))
	admin.GET("/schedules/resources", g.triage.forward(5*time.Second))
	admin.GET("/knowledge", g.triage.forward(2*time.Second))
	admin.GET("/knowledge/:id/feedback", g.triage.forward(2*time.Second))
	admin.POST("/knowledge", jsonLimit, g.triage.forward(5*time.Second))
	admin.PUT("/knowledge/:id/draft", jsonLimit, g.triage.forward(5*time.Second))
	admin.POST("/knowledge/:id/publish", jsonLimit, g.triage.forward(5*time.Second))
	admin.GET("/medicine-knowledge", g.triage.forward(2*time.Second))
	admin.GET("/exam-rooms", g.triage.forward(5*time.Second))
	admin.GET("/navigation-places", g.triage.forward(5*time.Second))
	admin.PUT("/navigation-places", jsonLimit, g.triage.forward(5*time.Second))
	admin.GET("/qa-quality/overview", g.triage.forward(5*time.Second))
	admin.POST("/medicine-knowledge", jsonLimit, g.triage.forward(5*time.Second))
	admin.PUT("/medicine-knowledge/:id/draft", jsonLimit, g.triage.forward(5*time.Second))
	admin.POST("/medicine-knowledge/:id/publish", jsonLimit, g.triage.forward(5*time.Second))
	admin.POST("/medicine-knowledge/import", maxBody(2*1024*1024+8192), g.triage.forward(20*time.Second))
	admin.GET("/schedules/combined", g.triage.forward(2*time.Second))
	admin.POST("/schedules/draft", jsonLimit, limitModelCalls(g.scheduleAdmin.modelCalls), g.prepareScheduleDraft, g.triage.forward(30*time.Second))
	admin.POST("/schedules/combined/draft", maxBody(maxCombinedScheduleBody), limitModelCalls(g.scheduleAdmin.modelCalls), g.prepareCombinedScheduleDraft, g.triage.forward(50*time.Second))
	admin.POST("/schedules/combined/split", jsonLimit, g.triage.forward(5*time.Second))
	admin.POST("/schedules/combined/publish", jsonLimit, g.validateCombinedSchedulePublish, g.triage.forward(5*time.Second))
	admin.PUT("/schedules/draft", jsonLimit, g.validateScheduleEdit, g.triage.forward(5*time.Second))
	admin.GET("/schedules/revisions", g.triage.forward(2*time.Second))
	admin.GET("/schedules/revisions/:revision", g.triage.forward(2*time.Second))
	admin.GET("/schedules/diff", g.triage.forward(2*time.Second))
	admin.POST("/schedules/restore", jsonLimit, g.validateScheduleRestore, g.triage.forward(5*time.Second))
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
	WeekStart          string               `json:"week_start"`
	Department         string               `json:"department"`
	CandidateDoctorIDs []string             `json:"candidate_doctor_ids"`
	RuleText           string               `json:"rule_text"`
	Revision           *int32               `json:"revision,omitempty"`
	LockedAssignments  []scheduleAssignment `json:"locked_assignments,omitempty"`
}

type scheduleAssignment struct {
	DoctorID string `json:"doctor_id"`
	Date     string `json:"date"`
	TimeSlot string `json:"time_slot"`
	Capacity int32  `json:"capacity"`
}

type combinedScheduleLock struct {
	Department string `json:"department"`
	scheduleAssignment
}

type combinedScheduleDepartment struct {
	Department         string   `json:"department"`
	CandidateDoctorIDs []string `json:"candidate_doctor_ids"`
}

type combinedScheduleDepartmentWithDoctors struct {
	combinedScheduleDepartment
	Doctors []scheduleDoctor `json:"doctors"`
}

type combinedScheduleRest struct {
	MaxConsecutiveWorkDays *int32 `json:"max_consecutive_work_days"`
	MinRestDaysPerWeek     *int32 `json:"min_rest_days_per_week"`
}

type combinedSchedulePreference struct {
	Type   string `json:"type"`
	Weight int32  `json:"weight"`
}

type combinedScheduleDraftInput struct {
	WeekStart         string                       `json:"week_start"`
	Departments       []combinedScheduleDepartment `json:"departments"`
	RuleText          string                       `json:"rule_text"`
	PlanRevision      *int32                       `json:"plan_revision,omitempty"`
	LockedAssignments []combinedScheduleLock       `json:"locked_assignments,omitempty"`
	RestConstraints   combinedScheduleRest         `json:"rest_constraints"`
	Preferences       []combinedSchedulePreference `json:"preferences"`
	HistoryAware      bool                         `json:"history_aware"`
	HistoryWeeks      *int32                       `json:"history_weeks,omitempty"`
}

type combinedSchedulePublishInput struct {
	WeekStart    string `json:"week_start"`
	PlanRevision int32  `json:"plan_revision"`
}

type scheduleRestoreInput struct {
	WeekStart      string `json:"week_start"`
	Department     string `json:"department"`
	SourceRevision int32  `json:"source_revision"`
	Revision       int32  `json:"revision"`
}

type scheduleDraftEditInput struct {
	WeekStart         string               `json:"week_start"`
	Department        string               `json:"department"`
	Revision          int32                `json:"revision"`
	Slots             []scheduleAssignment `json:"slots"`
	LockedAssignments []scheduleAssignment `json:"locked_assignments,omitempty"`
}

func (g *Gateway) prepareScheduleDraft(ctx context.Context, c *app.RequestContext) {
	var input scheduleDraftInput
	if status := bindScheduleJSON(c, &input, "week_start", "department", "candidate_doctor_ids", "rule_text"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if !validScheduleWeek(input.WeekStart) || strings.TrimSpace(input.Department) == "" || len(input.Department) > 100 ||
		len(input.CandidateDoctorIDs) == 0 || len(input.CandidateDoctorIDs) > maxScheduleDoctors ||
		strings.TrimSpace(input.RuleText) == "" || len(input.RuleText) > 2000 || (input.Revision != nil && *input.Revision < 1) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("provide a Monday week, department, valid rule, revision, and 1 to 40 candidate doctors"), nil)
		return
	}
	if status := validateLockedAssignments(input); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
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

func (g *Gateway) prepareCombinedScheduleDraft(ctx context.Context, c *app.RequestContext) {
	var input combinedScheduleDraftInput
	if status := bindScheduleJSON(c, &input, "week_start", "departments", "rule_text", "rest_constraints", "preferences"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if !validScheduleWeek(input.WeekStart) || len(input.Departments) < 2 || len(input.Departments) > 20 ||
		strings.TrimSpace(input.RuleText) == "" || utf8.RuneCountInString(input.RuleText) > 2000 || (input.PlanRevision != nil && *input.PlanRevision < 1) ||
		(input.RestConstraints.MaxConsecutiveWorkDays != nil && (*input.RestConstraints.MaxConsecutiveWorkDays < 1 || *input.RestConstraints.MaxConsecutiveWorkDays > 7)) ||
		(input.RestConstraints.MinRestDaysPerWeek != nil && (*input.RestConstraints.MinRestDaysPerWeek < 0 || *input.RestConstraints.MinRestDaysPerWeek > 7)) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("provide valid week, departments, rule, plan revision, and rest constraints"), nil)
		return
	}
	if input.HistoryWeeks != nil && (*input.HistoryWeeks < 1 || *input.HistoryWeeks > 12) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("history_weeks must be from 1 to 12"), nil)
		return
	}
	if len(input.LockedAssignments) > 14*maxCombinedScheduleDoctors || !validSchedulePreferences(input.Preferences) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("invalid combined schedule locks or preferences"), nil)
		return
	}
	departmentCandidates := make(map[string]map[string]struct{}, len(input.Departments))
	allCandidates := make(map[string]struct{})
	for _, department := range input.Departments {
		if strings.TrimSpace(department.Department) == "" || utf8.RuneCountInString(department.Department) > 100 ||
			len(department.CandidateDoctorIDs) == 0 || len(department.CandidateDoctorIDs) > maxScheduleDoctors {
			c.Abort()
			reply(c, errno.ErrInvalidParam.WithMsg("each selected department needs 1 to 40 candidate doctors"), nil)
			return
		}
		if _, exists := departmentCandidates[department.Department]; exists {
			c.Abort()
			reply(c, errno.ErrInvalidParam.WithMsg("department names must be unique"), nil)
			return
		}
		ids := make(map[string]struct{}, len(department.CandidateDoctorIDs))
		for _, id := range department.CandidateDoctorIDs {
			if !scheduleDoctorID.MatchString(id) {
				c.Abort()
				reply(c, errno.ErrInvalidParam.WithMsg("candidate doctor IDs are invalid"), nil)
				return
			}
			if _, exists := ids[id]; exists {
				c.Abort()
				reply(c, errno.ErrInvalidParam.WithMsg("candidate doctors must not be duplicated"), nil)
				return
			}
			ids[id] = struct{}{}
			allCandidates[id] = struct{}{}
		}
		departmentCandidates[department.Department] = ids
	}
	if len(allCandidates) > maxCombinedScheduleDoctors {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("select up to 160 distinct candidate doctors"), nil)
		return
	}
	lockedSlots := make([]scheduleAssignment, 0, len(input.LockedAssignments))
	for _, locked := range input.LockedAssignments {
		candidates, exists := departmentCandidates[locked.Department]
		if !exists {
			c.Abort()
			reply(c, errno.ErrInvalidParam.WithMsg("locked assignments must name a selected department"), nil)
			return
		}
		if _, exists := candidates[locked.DoctorID]; !exists {
			c.Abort()
			reply(c, errno.ErrInvalidParam.WithMsg("locked assignments must use a candidate doctor for that department"), nil)
			return
		}
		lockedSlots = append(lockedSlots, locked.scheduleAssignment)
	}
	if status := validateScheduleAssignments(input.WeekStart, lockedSlots); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	departments, status := g.resolveCombinedScheduleDoctors(ctx, input.Departments)
	if status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	body, err := json.Marshal(struct {
		combinedScheduleDraftInput
		Departments []combinedScheduleDepartmentWithDoctors `json:"departments"`
	}{input, departments})
	if err != nil {
		c.Abort()
		reply(c, errno.ErrInternal, nil)
		return
	}
	c.Request.SetBodyRaw(body)
	c.Next(ctx)
}

func (g *Gateway) resolveCombinedScheduleDoctors(ctx context.Context, departments []combinedScheduleDepartment) ([]combinedScheduleDepartmentWithDoctors, errno.Errno) {
	directory, status := g.scheduleDoctorDirectory(ctx)
	if status.Code != 0 {
		return nil, status
	}
	names := make(map[string]string, len(directory))
	departmentNames := make(map[string]struct{})
	for _, doctor := range directory {
		if doctor != nil && doctor.DoctorId != "" && doctor.Name != "" {
			names[doctor.DoctorId] = doctor.Name
			departmentNames[doctor.Department] = struct{}{}
		}
	}

	resolved := make([]combinedScheduleDepartmentWithDoctors, 0, len(departments))
	for _, department := range departments {
		if _, ok := departmentNames[department.Department]; !ok {
			return nil, errno.ErrInvalidParam.WithMsg("select departments from the doctor directory")
		}
		doctors := make([]scheduleDoctor, 0, len(department.CandidateDoctorIDs))
		for _, id := range department.CandidateDoctorIDs {
			name, ok := names[id]
			if !ok {
				return nil, errno.ErrInvalidParam.WithMsg("select candidate doctors from the full doctor directory")
			}
			doctors = append(doctors, scheduleDoctor{DoctorID: id, Name: name})
		}
		resolved = append(resolved, combinedScheduleDepartmentWithDoctors{department, doctors})
	}
	return resolved, errno.OK
}

func (g *Gateway) validateCombinedSchedulePublish(ctx context.Context, c *app.RequestContext) {
	var input combinedSchedulePublishInput
	if status := bindScheduleJSON(c, &input, "week_start", "plan_revision"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if !validScheduleWeek(input.WeekStart) || input.PlanRevision < 1 {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("provide a Monday week and a valid plan revision"), nil)
		return
	}
	c.Next(ctx)
}

func validSchedulePreferences(preferences []combinedSchedulePreference) bool {
	if len(preferences) > 2 {
		return false
	}
	seen := make(map[string]struct{}, len(preferences))
	for _, preference := range preferences {
		if (preference.Type != "BALANCE_WORKLOAD" && preference.Type != "AVOID_CONSECUTIVE_DAYS") ||
			preference.Weight < 1 || preference.Weight > 10 {
			return false
		}
		if _, exists := seen[preference.Type]; exists {
			return false
		}
		seen[preference.Type] = struct{}{}
	}
	return true
}

func (g *Gateway) validateScheduleRestore(ctx context.Context, c *app.RequestContext) {
	var input scheduleRestoreInput
	if status := bindScheduleJSON(c, &input, "week_start", "department", "source_revision", "revision"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if !validScheduleWeek(input.WeekStart) || strings.TrimSpace(input.Department) == "" || len(input.Department) > 100 ||
		input.SourceRevision < 1 || input.Revision < 1 {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("provide a valid week, department, source revision, and current revision"), nil)
		return
	}
	c.Next(ctx)
}

func (g *Gateway) validateScheduleEdit(ctx context.Context, c *app.RequestContext) {
	var input scheduleDraftEditInput
	if status := bindScheduleJSON(c, &input, "week_start", "department", "revision", "slots"); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if !validScheduleWeek(input.WeekStart) || strings.TrimSpace(input.Department) == "" || len(input.Department) > 100 ||
		input.Revision < 1 || len(input.Slots) == 0 || len(input.Slots) > maxScheduleAssignments ||
		len(input.LockedAssignments) > maxScheduleAssignments {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("provide a valid week, department, revision, and schedule slots"), nil)
		return
	}
	if status := validateScheduleAssignments(input.WeekStart, input.Slots); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	if status := validateScheduleAssignments(input.WeekStart, input.LockedAssignments); status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	slots := make(map[scheduleAssignment]struct{}, len(input.Slots))
	for _, slot := range input.Slots {
		slots[slot] = struct{}{}
	}
	for _, locked := range input.LockedAssignments {
		if _, ok := slots[locked]; !ok {
			c.Abort()
			reply(c, errno.ErrInvalidParam.WithMsg("locked assignments must be present unchanged in slots"), nil)
			return
		}
	}
	c.Next(ctx)
}

func bindScheduleJSON(c *app.RequestContext, req any, required ...string) errno.Errno {
	body := bytes.TrimSpace(c.Request.Body())
	if len(body) == 0 || body[0] != '{' || !requireJSONFields(body, required...) {
		return errno.ErrInvalidParam
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(req) != nil {
		return errno.ErrInvalidParam
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errno.ErrInvalidParam
	}
	return errno.OK
}

func validScheduleWeek(value string) bool {
	week, err := time.Parse("2006-01-02", value)
	return err == nil && week.Weekday() == time.Monday
}

func validateLockedAssignments(input scheduleDraftInput) errno.Errno {
	if len(input.LockedAssignments) > maxScheduleAssignments {
		return errno.ErrInvalidParam.WithMsg("locked assignments exceed the weekly limit")
	}
	candidates := make(map[string]struct{}, len(input.CandidateDoctorIDs))
	for _, id := range input.CandidateDoctorIDs {
		if id == "" {
			return errno.ErrInvalidParam.WithMsg("candidate doctor IDs must not be empty")
		}
		if _, exists := candidates[id]; exists {
			return errno.ErrInvalidParam.WithMsg("candidate doctor IDs must be unique")
		}
		candidates[id] = struct{}{}
	}
	if status := validateScheduleAssignments(input.WeekStart, input.LockedAssignments); status.Code != 0 {
		return status
	}
	for _, assignment := range input.LockedAssignments {
		if _, ok := candidates[assignment.DoctorID]; !ok {
			return errno.ErrInvalidParam.WithMsg("locked assignments must use candidate doctors")
		}
	}
	return errno.OK
}

func validateScheduleAssignments(weekStart string, assignments []scheduleAssignment) errno.Errno {
	week, err := time.Parse("2006-01-02", weekStart)
	if err != nil || week.Weekday() != time.Monday {
		return errno.ErrInvalidParam.WithMsg("schedule assignment week must start on Monday")
	}
	seen := make(map[string]struct{}, len(assignments))
	for _, assignment := range assignments {
		if !scheduleDoctorID.MatchString(assignment.DoctorID) || assignment.Capacity < 1 || assignment.Capacity > 10000 ||
			(assignment.TimeSlot != "AM" && assignment.TimeSlot != "PM") {
			return errno.ErrInvalidParam.WithMsg("schedule assignments need a doctor ID, AM or PM, and capacity from 1 to 10000")
		}
		date, parseErr := time.Parse("2006-01-02", assignment.Date)
		if parseErr != nil || date.Before(week) || !date.Before(week.AddDate(0, 0, 7)) {
			return errno.ErrInvalidParam.WithMsg("schedule assignment dates must fall within the selected week")
		}
		key := assignment.DoctorID + "\x00" + assignment.Date + "\x00" + assignment.TimeSlot
		if _, exists := seen[key]; exists {
			return errno.ErrInvalidParam.WithMsg("schedule assignments must not duplicate a doctor and time slot")
		}
		seen[key] = struct{}{}
	}
	return errno.OK
}

func (g *Gateway) scheduleDoctors(ctx context.Context, department string, candidateIDs []string) ([]scheduleDoctor, errno.Errno) {
	directory, status := g.scheduleDoctorDirectory(ctx)
	if status.Code != 0 {
		return nil, status
	}
	return scheduleDoctorsFromDirectory(directory, department, candidateIDs)
}

func (g *Gateway) scheduleDoctorDirectory(ctx context.Context) ([]*record.DoctorInfoDTO, errno.Errno) {
	list, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Record.ListDoctors, &record.ListDoctorsReq{})
	if status := rpcStatus(list, err); status.Code != 0 {
		return nil, status
	}
	return list.Doctors, errno.OK
}

func scheduleDoctorsFromDirectory(directory []*record.DoctorInfoDTO, department string, candidateIDs []string) ([]scheduleDoctor, errno.Errno) {
	names := make(map[string]string, len(directory))
	for _, doctor := range directory {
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
