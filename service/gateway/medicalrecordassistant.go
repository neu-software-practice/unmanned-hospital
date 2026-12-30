package gateway

import (
	"context"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerMedicalRecordAssistant(
	h *server.Hertz, doctorRole, staffRole, patientRole app.HandlerFunc,
) {
	if g.clients.MedicalRecordAssistant == nil {
		return
	}
	g.registerMedicalRecordAssistantRoutes(
		h, doctorRole, staffRole, patientRole, "medical-record-assistant",
	)
}

func (g *Gateway) registerMedicalRecordAssistantRoutes(
	h *server.Hertz, doctorRole, staffRole, patientRole app.HandlerFunc,
	servicePath string,
) {
	jsonLimit := maxBody(jsonBodyLimit)
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond
	const write = 2 * time.Second
	clients := g.clients
	adminPrefix := "/admin/" + servicePath
	apiPrefix := "/v1/" + servicePath
	assistant := h.Group(apiPrefix, doctorRole)
	admission := h.Group(apiPrefix, staffRole)
	patientAssistant := h.Group("/v1/patient/"+servicePath, patientRole)
	patientAssistant.GET("/archives", route(g, read, 1, func(c *app.RequestContext, q *mra.ListPatientArchivesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.Limit, q.Offset = limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListPatientArchives))
	adminActor := func(ctx context.Context, c *app.RequestContext) {
		ctx = metainfo.WithPersistentValue(ctx, "x-doctor-id", "TECH_ADMIN")
		c.Next(ctx)
	}
	h.POST(
		adminPrefix+"/doctor-ward-assignments",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.UpsertDoctorWardAssignmentReq) errno.Errno {
			if err := bindJSON(c, q, "target_doctor_id", "ward_id", "assignment_role", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.UpsertDoctorWardAssignment),
	)
	h.POST(
		adminPrefix+"/doctor-patient-grants",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.UpsertDoctorPatientGrantReq) errno.Errno {
			if err := bindJSON(c, q, "target_doctor_id", "patient_id", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.UpsertDoctorPatientGrant),
	)
	h.GET(
		adminPrefix+"/doctor-ward-assignments",
		g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListDoctorWardAssignmentsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.StaffId, q.WardId = c.Query("staff_id"), c.Query("ward_id")
			q.IncludeDisabled = c.Query("include_disabled") == "true"
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.MedicalRecordAssistant.ListDoctorWardAssignments),
	)
	h.GET(
		adminPrefix+"/doctor-patient-grants",
		g.requireAdmin, adminActor,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListDoctorPatientGrantsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.StaffId, q.PatientId = c.Query("staff_id"), c.Query("patient_id")
			q.IncludeDisabled = c.Query("include_disabled") == "true"
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.MedicalRecordAssistant.ListDoctorPatientGrants),
	)
	governanceActor := func(c *app.RequestContext) (string, errno.Errno) {
		actorID := strings.TrimSpace(string(c.GetHeader("X-Admin-ID")))
		if actorID == "" || !agentAdminID.MatchString(actorID) {
			return "", errno.ErrUnauthorized
		}
		return actorID, errno.OK
	}
	h.POST(
		adminPrefix+"/agent-governance",
		jsonLimit, g.requireAdmin,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateAgentGovernanceReq) errno.Errno {
			if err := bindJSON(
				c, q, "governance_id", "capability_id", "capability_version",
				"hospital_id", "campus_id", "department_id", "ward_id",
				"nurse_station_id", "shift_scope",
				"data_fields", "model_name", "prompt_version", "catalog_version",
				"policy_version", "responsible_actor_id", "effective_from_ms",
				"expires_at_ms", "review_at_ms", "metrics_json",
				"stop_thresholds_json",
			); err.Code != 0 {
				return err
			}
			actorID, actorErr := governanceActor(c)
			if actorErr.Code != 0 {
				return actorErr
			}
			q.ActorId = actorID
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.CreateAgentGovernance),
	)
	h.POST(
		adminPrefix+"/agent-governance/:id/approval",
		jsonLimit, g.requireAdmin,
		route(g, write, 0, func(c *app.RequestContext, q *mra.DecideAgentGovernanceApprovalReq) errno.Errno {
			if err := bindJSON(
				c, q, "domain", "decision", "evidence_hash", "reason",
			); err.Code != 0 {
				return err
			}
			reviewerID, actorErr := governanceActor(c)
			if actorErr.Code != 0 {
				return actorErr
			}
			q.GovernanceId, q.ReviewerId = c.Param("id"), reviewerID
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.DecideAgentGovernanceApproval),
	)
	h.POST(
		adminPrefix+"/agent-governance/:id/state",
		jsonLimit, g.requireAdmin,
		route(g, write, 0, func(c *app.RequestContext, q *mra.SetAgentGovernanceStateReq) errno.Errno {
			if err := bindJSON(
				c, q, "expected_version", "action", "reason",
			); err.Code != 0 {
				return err
			}
			actorID, actorErr := governanceActor(c)
			if actorErr.Code != 0 {
				return actorErr
			}
			q.ActorId, q.GovernanceId = actorID, c.Param("id")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.SetAgentGovernanceState),
	)
	h.GET(
		adminPrefix+"/agent-governance/:id",
		g.requireAdmin,
		route(g, read, 1, func(c *app.RequestContext, q *mra.GetAgentGovernanceReq) errno.Errno {
			q.GovernanceId = c.Param("id")
			return errno.OK
		}, clients.MedicalRecordAssistant.GetAgentGovernance),
	)
	h.GET(
		adminPrefix+"/agent-governance",
		g.requireAdmin,
		route(g, read, 1, func(c *app.RequestContext, q *mra.ListAgentGovernanceReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.CapabilityId, q.HospitalId, q.State = c.Query("capability_id"), c.Query("hospital_id"), c.Query("state")
			q.Limit, q.Offset = limit, offset
			return errno.OK
		}, clients.MedicalRecordAssistant.ListAgentGovernance),
	)
	h.GET(
		adminPrefix+"/inpatient-adapters",
		g.requireAdmin,
		route(g, read, 1, func(_ *app.RequestContext, q *mra.ListInpatientAdapterStatusesReq) errno.Errno {
			return errno.OK
		}, clients.MedicalRecordAssistant.ListInpatientAdapterStatuses),
	)
	h.POST(
		apiPrefix+"/standard-packages",
		jsonLimit,
		g.requireAdmin,
		adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.ImportStandardPackageReq) errno.Errno {
			if err := bindJSON(c, q, "package_kind", "name", "version", "source", "content_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.ImportStandardPackage),
	)

	assistant.GET("/ai-status", route(g, read, 1, func(c *app.RequestContext, q *mra.GetAssistantAiStatusReq) errno.Errno {
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetAssistantAiStatus))
	assistant.POST("/assistant/chat", jsonLimit, limitModelCalls(g.slow), route(g, modelRequestTimeout, 0, func(c *app.RequestContext, q *mra.DoctorAssistantChatReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "message"); err.Code != 0 {
			return err
		}
		doctorID := c.GetString("sub")
		q.DoctorId = &doctorID
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.DoctorAssistantChat))
	assistant.POST("/cases", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateCaseReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateCase))
	assistant.GET("/cases/:case_no", route(g, read, 1, func(c *app.RequestContext, q *mra.GetCaseReq) errno.Errno {
		q.CaseNo, q.DoctorId = c.Param("case_no"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetCase))
	assistant.GET("/cases", route(g, read, 1, func(c *app.RequestContext, q *mra.ListCasesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.DoctorId, q.Limit, q.Offset = c.Query("patient_id"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListCases))
	assistant.PUT("/cases/:case_no", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.UpdateCaseReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "changed_fields", "reason"); err.Code != 0 {
			return err
		}
		q.CaseNo, q.DoctorId = c.Param("case_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.UpdateCase))

	assistant.POST("/case-imports", jsonLimit, route(g, 5*time.Second, 0, func(c *app.RequestContext, q *mra.CreateImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateImportCandidate))
	assistant.GET("/case-imports/:candidate_id", route(g, read, 1, func(c *app.RequestContext, q *mra.GetImportCandidateReq) errno.Errno {
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetImportCandidate))
	assistant.POST("/case-imports/:candidate_id/accept", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.AcceptImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "selected_fields", "reason"); err.Code != 0 {
			return err
		}
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.AcceptImportCandidate))
	assistant.POST("/case-imports/:candidate_id/discard", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.DiscardImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.DiscardImportCandidate))

	assistant.POST("/wards", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateWardReq) errno.Errno {
		if err := bindJSON(c, q, "name", "department"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateWard))
	assistant.GET("/wards", route(g, read, 1, func(c *app.RequestContext, q *mra.ListWardsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.IncludeDisabled = c.Query("include_disabled") == "true"
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListWards))
	assistant.POST("/beds", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateBedReq) errno.Errno {
		if err := bindJSON(c, q, "ward_id", "room_no", "bed_no", "allowed_gender"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateBed))
	assistant.GET("/beds", route(g, read, 1, func(c *app.RequestContext, q *mra.ListBedsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.WardId, q.Status, q.DoctorId, q.Limit, q.Offset = c.Query("ward_id"), c.Query("status"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListBeds))
	assistant.PATCH("/beds/:bed_id/status", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.UpdateBedStatusReq) errno.Errno {
		if err := bindJSON(c, q, "status", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.BedId, q.DoctorId = c.Param("bed_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.UpdateBedStatus))

	assistant.GET("/encounters/:encounter_no", route(g, read, 1, func(c *app.RequestContext, q *mra.GetEncounterReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetEncounter))
	assistant.GET("/encounters", route(g, read, 1, func(c *app.RequestContext, q *mra.ListEncountersReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.CaseNo, q.WardId, q.Status, q.DoctorId, q.Limit, q.Offset =
			c.Query("case_no"), c.Query("ward_id"), c.Query("status"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListEncounters))
	assistant.PATCH("/encounters/:encounter_no", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.UpdateEncounterReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.UpdateEncounter))
	assistant.POST("/encounters/:encounter_no/transfer-bed", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.TransferBedReq) errno.Errno {
		if err := bindJSON(c, q, "bed_id", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.TransferBed))
	assistant.GET("/encounters/:encounter_no/events", route(g, fast, 1, func(c *app.RequestContext, q *mra.ListEncounterEventsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.EventType, q.DoctorId, q.Limit, q.Offset =
			c.Param("encounter_no"), c.Query("event_type"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListEncounterEvents))

	admission.POST("/pre-admissions", jsonLimit, func(ctx context.Context, c *app.RequestContext) {
		req := new(mra.CreatePreAdmissionReq)
		if err := bindJSON(c, req, "source", "department", "ward_id", "admission_reason", "priority"); err.Code != 0 {
			reply(c, err, nil)
			return
		}
		req.DoctorId = c.GetString("sub")
		if err := requireRequestIDHeader(c, &req.RequestId); err.Code != 0 {
			reply(c, err, nil)
			return
		}
		if err := g.prepareOutpatientPreAdmission(ctx, c, req); err.Code != 0 {
			reply(c, err, nil)
			return
		}
		res, err := invoke(ctx, write, 0, clients.MedicalRecordAssistant.CreatePreAdmission, req)
		g.respond(c, res, err, false)
	})
	admission.GET("/pre-admissions/:pre_admission_no", route(g, read, 1, func(c *app.RequestContext, q *mra.GetPreAdmissionReq) errno.Errno {
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetPreAdmission))
	admission.GET("/pre-admissions", route(g, read, 1, func(c *app.RequestContext, q *mra.ListPreAdmissionsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.WardId, q.Status =
			c.Query("patient_id"), c.Query("ward_id"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListPreAdmissions))
	admission.POST("/pre-admissions/:pre_admission_no/reserve-bed", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.ReservePreAdmissionBedReq) errno.Errno {
		if err := bindJSON(c, q, "bed_id", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.ReservePreAdmissionBed))
	admission.POST("/pre-admissions/:pre_admission_no/cancel", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CancelPreAdmissionReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CancelPreAdmission))
	admission.POST("/pre-admissions/:pre_admission_no/admit", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.AdmitPreAdmissionReq) errno.Errno {
		if err := bindJSON(c, q, "attending_doctor_id", "nursing_level", "condition_level", "chief_complaint", "admission_diagnosis", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.AdmitPreAdmission))
	assistant.GET("/bed-waitlist", route(g, read, 1, func(c *app.RequestContext, q *mra.ListBedWaitlistReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.WardId, q.Status = c.Query("ward_id"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListBedWaitlist))
	assistant.GET("/bed-cleaning-tasks", route(g, read, 1, func(c *app.RequestContext, q *mra.ListBedCleaningTasksReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.WardId, q.Status = c.Query("ward_id"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListBedCleaningTasks))
	assistant.POST("/bed-cleaning-tasks/:task_id/complete", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CompleteBedCleaningReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CompleteBedCleaning))
	assistant.GET("/bed-occupancy-history", route(g, read, 1, func(c *app.RequestContext, q *mra.ListBedOccupancyHistoryReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.BedId, q.EncounterNo = c.Query("bed_id"), c.Query("encounter_no")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListBedOccupancyHistory))

	h.POST(
		apiPrefix+"/document-templates",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.CreateDocumentTemplateReq) errno.Errno {
			if err := bindJSON(c, q, "doc_type", "name", "sections", "due_minutes"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.CreateDocumentTemplate),
	)
	h.PATCH(
		adminPrefix+"/document-templates/:template_id/publish",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.SetDocumentTemplatePublishedReq) errno.Errno {
			if err := bindJSON(c, q, "published", "reason"); err.Code != 0 {
				return err
			}
			q.TemplateId, q.DoctorId = c.Param("template_id"), "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.SetDocumentTemplatePublished),
	)
	h.POST(
		adminPrefix+"/document-templates/rollback",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *mra.RollbackDocumentTemplateReq) errno.Errno {
			if err := bindJSON(c, q, "doc_type", "target_version", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.MedicalRecordAssistant.RollbackDocumentTemplate),
	)
	assistant.GET("/document-templates", route(g, read, 1, func(c *app.RequestContext, q *mra.ListDocumentTemplatesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.DocType, q.DoctorId, q.Limit, q.Offset = c.Query("doc_type"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListDocumentTemplates))
	assistant.POST("/documents", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateDocumentDraftReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "doc_type", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateDocumentDraft))
	assistant.GET("/documents", route(g, read, 1, func(c *app.RequestContext, q *mra.ListDocumentsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.DocType, q.Status = c.Query("encounter_no"), c.Query("doc_type"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListDocuments))
	assistant.GET("/documents/:document_id", route(g, read, 1, func(c *app.RequestContext, q *mra.GetDocumentReq) errno.Errno {
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetDocument))
	assistant.GET("/documents/:document_id/versions", route(g, read, 1, func(c *app.RequestContext, q *mra.ListDocumentVersionsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.DocumentId, q.DoctorId, q.Limit, q.Offset = c.Param("document_id"), c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListDocumentVersions))
	assistant.GET("/documents/:document_id/quality-runs", route(g, read, 1, func(c *app.RequestContext, q *mra.ListDocumentQualityRunsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		doctorID := c.GetString("sub")
		q.DocumentId = c.Param("document_id")
		q.DoctorId, q.Limit, q.Offset = &doctorID, &limit, &offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListDocumentQualityRuns))
	assistant.PUT("/documents/:document_id/versions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.UpdateDocumentVersionReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "sections", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.UpdateDocumentVersion))
	assistant.POST("/documents/:document_id/submit", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.SubmitDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.SubmitDocument))
	assistant.POST("/documents/:document_id/sign", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.SignDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "statement"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.SignDocument))
	assistant.POST("/documents/:document_id/revise", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.ReviseDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.ReviseDocument))
	assistant.POST("/documents/:document_id/delete-draft", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.DeleteDocumentDraftReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.DeleteDocumentDraft))
	assistant.GET("/document-deadlines", route(g, read, 1, func(c *app.RequestContext, q *mra.ListDocumentDeadlinesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.Status = c.Query("encounter_no"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListDocumentDeadlines))
	assistant.POST("/document-generation-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateDocumentGenerationTaskReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "doc_type"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateDocumentGenerationTask))
	assistant.GET("/document-generation-tasks/:task_id", route(g, read, 1, func(c *app.RequestContext, q *mra.GetDocumentGenerationTaskReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetDocumentGenerationTask))

	assistant.POST("/quality-runs", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateQualityRunReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateQualityRun))
	assistant.GET("/quality-runs/:run_id", route(g, read, 1, func(c *app.RequestContext, q *mra.GetQualityRunReq) errno.Errno {
		q.RunId, q.DoctorId = c.Param("run_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetQualityRun))
	assistant.GET("/quality-defects", route(g, read, 1, func(c *app.RequestContext, q *mra.ListQualityDefectsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.DocumentId, q.Status = c.Query("encounter_no"), c.Query("document_id"), c.Query("status")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListQualityDefects))
	assistant.POST("/quality-defects/:defect_id/remediation", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.SubmitDefectRemediationReq) errno.Errno {
		// evidence and reason are optional; the remediation step itself is recorded
		// even when the doctor leaves both blank.
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.DefectId, q.DoctorId = c.Param("defect_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.SubmitDefectRemediation))
	assistant.POST("/quality-defects/:defect_id/adjudicate", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.AdjudicateQualityDefectReq) errno.Errno {
		if err := bindJSON(c, q, "decision"); err.Code != 0 {
			return err
		}
		q.DefectId, q.DoctorId = c.Param("defect_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.AdjudicateQualityDefect))

	assistant.GET("/encounters/:encounter_no/homepage", route(g, read, 1, func(c *app.RequestContext, q *mra.GetHomepageReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetHomepage))
	assistant.POST("/encounters/:encounter_no/homepage/refresh", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.RefreshHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.RefreshHomepage))
	assistant.PUT("/encounters/:encounter_no/homepage", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.UpdateHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "fields", "changed_fields", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.UpdateHomepage))
	assistant.POST("/encounters/:encounter_no/homepage/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.ConfirmHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "primary_diagnosis", "diagnoses", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.ConfirmHomepage))

	assistant.GET("/standard-packages", route(g, read, 1, func(c *app.RequestContext, q *mra.ListStandardPackagesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PackageKind = c.Query("package_kind")
		q.IncludeDisabled = c.Query("include_disabled") == "true"
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.MedicalRecordAssistant.ListStandardPackages))
	assistant.POST("/terminology-suggestions", jsonLimit, route(g, read, 1, func(c *app.RequestContext, q *mra.SuggestTerminologyReq) errno.Errno {
		if err := bindJSON(c, q, "term"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.SuggestTerminology))
	assistant.POST("/encounters/:encounter_no/icd-suggestions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.SuggestIcdMappingsReq) errno.Errno {
		if err := bindJSON(c, q, "diagnosis", "diagnosis_role"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.SuggestIcdMappings))
	assistant.POST("/icd-mappings/:mapping_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.ConfirmIcdMappingReq) errno.Errno {
		if err := bindJSON(c, q, "code", "reason"); err.Code != 0 {
			return err
		}
		q.MappingId, q.DoctorId = c.Param("mapping_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.ConfirmIcdMapping))

	assistant.POST("/encounters/:encounter_no/archive", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateArchiveReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateArchive))
	assistant.GET("/encounters/:encounter_no/archive", route(g, read, 1, func(c *app.RequestContext, q *mra.GetArchiveReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetArchive))
	assistant.POST("/export-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *mra.CreateExportTaskReq) errno.Errno {
		if err := bindJSON(c, q, "archive_id", "export_kind"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.MedicalRecordAssistant.CreateExportTask))
	assistant.GET("/export-tasks/:task_id", route(g, read, 1, func(c *app.RequestContext, q *mra.GetExportTaskReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetExportTask))
	assistant.GET("/export-tasks/:task_id/content", route(g, read, 1, func(c *app.RequestContext, q *mra.GetExportContentReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.MedicalRecordAssistant.GetExportContent))
}

func (g *Gateway) prepareOutpatientPreAdmission(
	ctx context.Context, c *app.RequestContext, req *mra.CreatePreAdmissionReq,
) errno.Errno {
	if req == nil || req.Source != "OUTPATIENT" {
		return errno.OK
	}
	if c.GetString("role") != roleDoctor {
		return errno.ErrUnauthorized.WithMsg(
			"outpatient conversion requires the attending doctor identity",
		)
	}
	sourceEncounterID := strings.TrimSpace(req.SourceEncounterId)
	if !encounterID.MatchString(sourceEncounterID) {
		return errno.ErrInvalidParam.WithMsg(
			"source_encounter_id is required for an outpatient conversion",
		)
	}
	visit, status := g.doctorEncounterByID(
		ctx, req.DoctorId, sourceEncounterID, req.RequestId,
	)
	if status.Code != 0 {
		return status
	}
	if visit.Status != "COMPLETED" {
		return errno.ErrInvalidParam.WithMsg(
			"outpatient encounter must be signed before conversion",
		)
	}
	// MRA handlers derive the actor from metainfo. Keep the doctor identity for
	// ward/case access checks and use the admin identity only for the patient
	// grant that makes the automatic case creation possible.
	doctorCtx := metainfo.WithPersistentValue(ctx, "x-doctor-id", req.DoctorId)
	adminCtx := metainfo.WithPersistentValue(ctx, "x-doctor-id", "TECH_ADMIN")
	wards, err := invoke(
		doctorCtx, 500*time.Millisecond, 1,
		g.clients.MedicalRecordAssistant.ListWards,
		&mra.ListWardsReq{
			DoctorId: req.DoctorId, Limit: 100, Offset: 0,
		},
	)
	if err != nil || wards == nil || wards.Base == nil {
		return errno.ErrCacheUnavailable.WithMsg(
			"inpatient ward authorization is unavailable",
		)
	}
	if wards.Base.Code != 0 {
		return errno.Errno{Code: wards.Base.Code, Msg: wards.Base.Msg}
	}
	wardAllowed := false
	for _, ward := range wards.Wards {
		if ward != nil && ward.WardId == req.WardId && ward.Enabled {
			wardAllowed = true
			break
		}
	}
	if !wardAllowed {
		return errno.ErrNotFound
	}
	grant, err := invoke(
		adminCtx, 2*time.Second, 0,
		g.clients.MedicalRecordAssistant.UpsertDoctorPatientGrant,
		&mra.UpsertDoctorPatientGrantReq{
			TargetDoctorId: req.DoctorId, PatientId: visit.PatientID,
			Active: true, ValidUntilMs: 0,
			Reason:    "outpatient conversion " + sourceEncounterID,
			RequestId: req.RequestId, DoctorId: "TECH_ADMIN",
		},
	)
	if err != nil || grant == nil || grant.Base == nil {
		return errno.ErrCacheUnavailable.WithMsg(
			"inpatient authorization bridge is unavailable",
		)
	}
	if grant.Base.Code != 0 {
		return errno.Errno{Code: grant.Base.Code, Msg: grant.Base.Msg}
	}
	created, err := invoke(
		doctorCtx, 2*time.Second, 0,
		g.clients.MedicalRecordAssistant.CreateCase,
		&mra.CreateCaseReq{
			PatientId: visit.PatientID,
			Profile:   &mra.CaseProfile{PatientId: visit.PatientID},
			Reason:    "outpatient conversion " + sourceEncounterID,
			RequestId: req.RequestId, DoctorId: req.DoctorId,
		},
	)
	if err != nil || created == nil || created.Base == nil {
		return errno.ErrCacheUnavailable.WithMsg(
			"inpatient case bridge is unavailable",
		)
	}
	if created.Base.Code != 0 {
		return errno.Errno{Code: created.Base.Code, Msg: created.Base.Msg}
	}
	if created.InpatientCase == nil || !validOpaqueID(created.InpatientCase.CaseNo) {
		return errno.ErrInternal.WithMsg(
			"inpatient case bridge returned an invalid case",
		)
	}
	if req.CaseNo != "" && req.CaseNo != created.InpatientCase.CaseNo {
		return errno.ErrInvalidParam.WithMsg(
			"case_no does not match the patient's inpatient case",
		)
	}
	req.CaseNo = created.InpatientCase.CaseNo
	req.SourceEncounterId = sourceEncounterID
	return errno.OK
}

func validOpaqueID(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 64
}
