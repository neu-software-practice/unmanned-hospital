package gateway

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent"
	mraassistant "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var agentAdminID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

func (g *Gateway) registerMedicalRecordAgentPublic(
	h *server.Hertz, doctorRole, patientRole app.HandlerFunc,
) {
	if g.clients.MedicalRecordAgent == nil {
		return
	}
	roles := g.requireRoles(rolePatient, roleDoctor)
	jsonLimit := maxBody(jsonBodyLimit)
	const read = 500 * time.Millisecond
	const write = 3 * time.Second
	client := g.clients.MedicalRecordAgent
	assistant := g.clients.MedicalRecordAssistant
	agentContext := func(ctx context.Context, c *app.RequestContext) {
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-actor-id", c.GetString("sub"),
		)
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-actor-role", c.GetString("role"),
		)
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-request-id", c.GetString("request_id"),
		)
		c.Next(ctx)
	}

	if assistant != nil {
		h.GET("/v1/medical-record-assistant/capabilities", roles,
			route(g, read, 1, func(c *app.RequestContext, q *mraassistant.ListAgentCapabilitiesReq) errno.Errno {
				q.ActorRole = c.GetString("role")
				return errno.OK
			}, assistant.ListAgentCapabilities),
		)
	}

	h.POST("/v1/medical-record-assistant/tasks", jsonLimit, roles, agentContext,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateTaskReq) errno.Errno {
			if err := bindJSON(c, q, "task_kind", "goal"); err.Code != 0 {
				return err
			}
			actor, requestErr := publicAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.IdempotencyKey = ""
			if err := requireRequestIDHeader(c, &q.IdempotencyKey); err.Code != 0 {
				return err
			}
			if actor.Role == rolePatient {
				q.PatientId = actor.ActorId
			}
			return errno.OK
		}, client.CreateTask),
	)
	h.GET("/v1/medical-record-assistant/tasks", roles, agentContext,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListTasksReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			actor, requestErr := publicAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.State, q.Limit, q.Offset = actor, c.Query("state"), limit, offset
			return errno.OK
		}, client.ListTasks),
	)
	h.GET("/v1/medical-record-assistant/tasks/:id", roles, agentContext,
		route(g, read, 1, func(c *app.RequestContext, q *mra.GetTaskReq) errno.Errno {
			actor, requestErr := publicAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			return errno.OK
		}, client.GetTask),
	)
	h.POST("/v1/medical-record-assistant/tasks/:id/control", jsonLimit, roles, agentContext,
		route(g, write, 0, func(c *app.RequestContext, q *mra.ControlTaskReq) errno.Errno {
			if err := bindJSON(c, q, "action", "reason"); err.Code != 0 {
				return err
			}
			actor, requestErr := publicAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.ControlTask),
	)
	h.POST("/v1/medical-record-assistant/tasks/:id/l3-confirmation",
		jsonLimit, doctorRole, agentContext,
		route(g, write, 0, func(c *app.RequestContext, q *mra.ConfirmL3ActionReq) errno.Errno {
			if err := bindJSON(
				c, q, "expected_version", "plan_hash", "decision",
				"reason", "evidence_hash",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := publicAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.ConfirmL3Action),
	)
}

func (g *Gateway) registerMedicalRecordAgentAdmin(h *server.Hertz) {
	if g.clients.MedicalRecordAgent == nil {
		return
	}
	jsonLimit := maxBody(jsonBodyLimit)
	const read = time.Second
	const write = 3 * time.Second
	client := g.clients.MedicalRecordAgent
	assistant := g.clients.MedicalRecordAssistant
	adminActor := func(ctx context.Context, c *app.RequestContext) {
		ctx = metainfo.WithPersistentValue(ctx, "x-admin-token", g.adminToken)
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-actor-id", string(c.GetHeader("X-Admin-ID")),
		)
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-actor-role", "ADMIN",
		)
		ctx = metainfo.WithPersistentValue(
			ctx, "x-medicalrecordagent-request-id", c.GetString("request_id"),
		)
		c.Next(ctx)
	}
	if assistant != nil {
		h.GET("/admin/medical-record-assistant/capabilities", g.requireAdmin, adminActor,
			route(g, read, 1, func(_ *app.RequestContext, q *mraassistant.ListAgentCapabilitiesReq) errno.Errno {
				q.ActorRole = "ADMIN"
				return errno.OK
			}, assistant.ListAgentCapabilities),
		)
	}
	h.POST("/admin/medical-record-assistant/continuous-authorizations", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateContinuousAuthorizationReq) errno.Errno {
			if err := bindJSON(c, q,
				"function_kind", "hospital_id", "department_id", "ward_id",
				"nurse_station_id", "assigned_staff_id", "responsible_department",
				"max_actions_per_batch", "request_id",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.CreateContinuousAuthorization),
	)
	h.GET("/admin/medical-record-assistant/continuous-authorizations",
		g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListContinuousAuthorizationsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.State = actor, c.Query("state")
			q.Limit, q.Offset = limit, offset
			q.WardId = c.Query("ward_id")
			q.ResponsibleActorId = c.Query("responsible_actor_id")
			return errno.OK
		}, client.ListContinuousAuthorizations),
	)
	h.GET("/admin/medical-record-assistant/continuous-authorizations/:id",
		g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.GetContinuousAuthorizationReq) errno.Errno {
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.AuthorizationId = actor, c.Param("id")
			return errno.OK
		}, client.GetContinuousAuthorization),
	)
	h.POST("/admin/medical-record-assistant/continuous-authorizations/:id/state",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.SetContinuousAuthorizationStateReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "action", "reason"); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.AuthorizationId = actor, c.Param("id")
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.SetContinuousAuthorizationState),
	)
	h.POST("/admin/medical-record-assistant/tasks", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateTaskReq) errno.Errno {
			if err := bindJSON(
				c, q, "task_kind", "goal", "ward_id",
				"nurse_station_id", "from_ms", "to_ms",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.IdempotencyKey = ""
			return requireRequestIDHeader(c, &q.IdempotencyKey)
		}, client.CreateTask),
	)
	h.POST("/admin/medical-record-assistant/authorized-actions", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateAuthorizedActionReq) errno.Errno {
			if err := bindJSON(
				c, q, "authorization_id", "expected_authorization_version",
				"capability_id", "target_type", "target_id",
				"expected_version", "input_json", "goal",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.IdempotencyKey, q.RequestId = "", ""
			if errnoCode := requireRequestIDHeader(c, &q.IdempotencyKey); errnoCode.Code != 0 {
				return errnoCode
			}
			q.RequestId = q.IdempotencyKey
			return errno.OK
		}, client.CreateAuthorizedAction),
	)
	h.POST("/admin/medical-record-assistant/tasks/:id/l3-confirmation", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.ConfirmL3ActionReq) errno.Errno {
			if err := bindJSON(
				c, q, "expected_version", "plan_hash", "decision",
				"reason", "evidence_hash",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.ConfirmL3Action),
	)
	h.POST("/admin/medical-record-assistant/emergency-stops", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.SetEmergencyStopReq) errno.Errno {
			if err := bindJSON(
				c, q, "scope_type", "scope_id", "hospital_id",
				"action", "reason",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.SetEmergencyStop),
	)
	h.POST("/admin/medical-record-assistant/pilot-audit-exports", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 1, func(c *app.RequestContext, q *mra.ExportPilotAuditReq) errno.Errno {
			if err := bindJSON(
				c, q, "governance_id", "hospital_id", "ward_id",
				"capability_id", "from_ms", "to_ms",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			return errno.OK
		}, client.ExportPilotAudit),
	)
	h.POST("/admin/medical-record-assistant/shadow-comparisons", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CompareAgentShadowReq) errno.Errno {
			if err := bindJSON(
				c, q, "task_id", "human_eligible",
				"human_fact_hash", "reason",
			); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor = actor
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.CompareAgentShadow),
	)
	h.GET("/admin/medical-record-assistant/tasks", g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListTasksReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.State = actor, c.Query("state")
			q.Limit, q.Offset = limit, offset
			q.AuthorizationId = c.Query("authorization_id")
			q.PatientId = c.Query("patient_id")
			q.WardId = c.Query("ward_id")
			q.ResponsibleActorId = c.Query("responsible_actor_id")
			return errno.OK
		}, client.ListTasks),
	)
	h.GET("/admin/medical-record-assistant/tasks/:id", g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.GetTaskReq) errno.Errno {
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			return errno.OK
		}, client.GetTask),
	)
	h.POST("/admin/medical-record-assistant/tasks/:id/control", jsonLimit,
		g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.ControlTaskReq) errno.Errno {
			if err := bindJSON(c, q, "action", "reason"); err.Code != 0 {
				return err
			}
			actor, requestErr := adminAgentActor(c)
			if requestErr.Code != 0 {
				return requestErr
			}
			q.Actor, q.TaskId = actor, c.Param("id")
			q.RequestId = ""
			return requireRequestIDHeader(c, &q.RequestId)
		}, client.ControlTask),
	)
}

func publicAgentActor(c *app.RequestContext) (*mra.ActorContext, errno.Errno) {
	id := strings.TrimSpace(c.GetString("sub"))
	role := strings.TrimSpace(c.GetString("role"))
	if id == "" || (role != rolePatient && role != roleDoctor) {
		return nil, errno.ErrUnauthorized
	}
	return &mra.ActorContext{
		ActorId: id, Role: role,
		RequestId: c.GetString("request_id"),
	}, errno.OK
}

func adminAgentActor(c *app.RequestContext) (*mra.ActorContext, errno.Errno) {
	id := strings.TrimSpace(string(c.GetHeader("X-Admin-ID")))
	if id == "" || !agentAdminID.MatchString(id) {
		return nil, errno.ErrUnauthorized
	}
	return &mra.ActorContext{
		ActorId: id, Role: "ADMIN", RequestId: c.GetString("request_id"),
	}, errno.OK
}
