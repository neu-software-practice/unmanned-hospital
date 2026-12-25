package gateway

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	hertzroute "github.com/cloudwego/hertz/pkg/route"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerInpatientClinical(
	h *server.Hertz, doctorRole, staffRole, patientRole app.HandlerFunc,
) {
	if g.clients.CaseAssistant == nil {
		return
	}
	const read = 500 * time.Millisecond
	const write = 2 * time.Second
	jsonLimit := maxBody(jsonBodyLimit)
	clients := g.clients
	doctor := h.Group("/v1/inpatient/doctor", doctorRole)
	staff := h.Group("/v1/inpatient/staff", staffRole)

	staff.POST("/approval-requests", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDualControlApprovalReq) errno.Errno {
		if err := bindJSON(c, q, "action", "resource_type", "resource_id",
			"payload_json", "reason", "ward_id"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateDualControlApproval))
	staff.POST("/approval-requests/:approval_id/decide", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DecideDualControlApprovalReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "decision", "reason"); err.Code != 0 {
			return err
		}
		q.ApprovalId, q.OperatorId = c.Param("approval_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.DecideDualControlApproval))

	registerClinicalRoutes := func(group *hertzroute.RouterGroup) {
		group.POST("/records", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientRecordReq) errno.Errno {
			if err := bindJSON(c, q, "resource_type", "business_no", "priority", "data_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateInpatientRecord))
		group.GET("/records", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientRecordsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.PatientId, q.WardId = c.Query("encounter_no"), c.Query("patient_id"), c.Query("ward_id")
			q.ResourceType, q.Status = c.Query("resource_type"), c.Query("status")
			q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientRecords))
		group.POST("/records/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientRecordReq) errno.Errno {
			if err := bindJSON(c, q, "action", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.TransitionInpatientRecord))
		group.POST("/observations", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RecordInpatientObservationReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "category", "code", "measured_at_ms", "risk_level", "data_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RecordInpatientObservation))
		group.POST("/observations/batch", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RecordInpatientObservationBatchReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "observations"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RecordInpatientObservationBatch))
		group.GET("/observations", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientObservationsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.Category, q.Code = c.Query("encounter_no"), c.Query("category"), c.Query("code")
			q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientObservations))
		group.GET("/observations/fluid-balance", route(g, read, 1, func(c *app.RequestContext, q *ca.GetInpatientFluidBalanceReq) errno.Errno {
			from, err := parseQueryInt64(c.Query("from_ms"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			to, err := parseQueryInt64(c.Query("to_ms"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.FromMs, q.ToMs =
				c.Query("encounter_no"), from, to
			q.DoctorId = c.GetString("sub")
			return errno.OK
		}, clients.CaseAssistant.GetInpatientFluidBalance))
		group.POST("/observations/early-warning-score", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CalculateInpatientEarlyWarningScoreReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CalculateInpatientEarlyWarningScore))
	}
	registerClinicalRoutes(doctor)
	registerClinicalRoutes(staff)
	doctor.POST("/consultations", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientConsultationReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "target_department", "purpose", "urgency", "patient_summary", "expected_due_at_ms"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientConsultation))
	doctor.POST("/consultations/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientConsultationReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransitionInpatientConsultation))
	doctor.POST("/mdts", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientMDTReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "team_name", "member_ids", "purpose", "patient_summary", "planned_at_ms"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientMDT))
	doctor.POST("/mdts/:record_id/opinions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AppendInpatientMDTOpinionReq) errno.Errno {
		if err := bindJSON(c, q, "opinion", "recommendation", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AppendInpatientMDTOpinion))
	doctor.POST("/mdts/:record_id/close", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CloseInpatientMDTReq) errno.Errno {
		if err := bindJSON(c, q, "common_opinion", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CloseInpatientMDT))
	doctor.POST("/surgeries", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientSurgeryReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "procedure_name", "site", "side", "lead_surgeon_id", "anesthesia_method", "urgency", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientSurgery))
	doctor.POST("/surgeries/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientSurgeryReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransitionInpatientSurgery))
	staff.POST("/surgeries/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientSurgeryReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransitionInpatientSurgery))
	doctor.POST("/transfusions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientTransfusionReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "blood_type", "product_type", "quantity", "urgency", "indication", "expected_due_at_ms"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientTransfusion))
	doctor.POST("/transfusions/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientTransfusionReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransitionInpatientTransfusion))
	doctor.POST("/transfusions/:record_id/process", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AppendInpatientTransfusionProcessReq) errno.Errno {
		if err := bindJSON(c, q, "observed_at_ms", "infusion_rate_ml_min", "vital_signs_json", "remaining_volume_ml", "content", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AppendInpatientTransfusionProcess))
	doctor.POST("/encounters/:encounter_no/terminate", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TerminateInpatientStayReq) errno.Errno {
		if err := bindJSON(c, q, "termination_type", "occurred_at_ms", "reason", "summary_json", "notification_evidence_json"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TerminateInpatientStay))
	doctor.POST("/rescues", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientRescueReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "reason", "team_ids", "started_at_ms", "initial_json"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientRescue))
	doctor.POST("/rescues/:record_id/entries", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AppendInpatientRescueReq) errno.Errno {
		if err := bindJSON(c, q, "occurred_at_ms", "participant_ids", "content_json", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AppendInpatientRescue))
	doctor.POST("/rescues/:record_id/complete", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CompleteInpatientRescueReq) errno.Errno {
		if err := bindJSON(c, q, "ended_at_ms", "outcome", "summary", "reviewer_ids", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CompleteInpatientRescue))
	registerRiskAndDeviceRoutes := func(group *hertzroute.RouterGroup) {
		group.POST("/risk-scales", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CalculateInpatientRiskScaleReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "scale_type", "scale_version", "answers_json", "measured_at_ms"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CalculateInpatientRiskScale))
		group.POST("/care-devices", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.PlaceInpatientCareDeviceReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "device_type", "device_identifier", "placed_at_ms", "data_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.PlaceInpatientCareDevice))
		group.POST("/care-devices/:device_id/review", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReviewInpatientCareDeviceReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "next_review_due_at_ms", "data_json", "reason"); err.Code != 0 {
				return err
			}
			q.DeviceId, q.DoctorId = c.Param("device_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.ReviewInpatientCareDevice))
		group.POST("/care-devices/:device_id/remove", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RemoveInpatientCareDeviceReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "reason", "data_json"); err.Code != 0 {
				return err
			}
			q.DeviceId, q.DoctorId = c.Param("device_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RemoveInpatientCareDevice))
		group.GET("/care-devices", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientCareDevicesReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.Status, q.DeviceType =
				c.Query("encounter_no"), c.Query("status"), c.Query("device_type")
			q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientCareDevices))
	}
	registerRiskAndDeviceRoutes(doctor)
	registerRiskAndDeviceRoutes(staff)
	staff.POST("/scale-rules", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientScaleRuleReq) errno.Errno {
		if err := bindJSON(c, q, "scale_type", "version", "config_json"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientScaleRule))
	staff.POST("/scale-rules/:rule_id/retire", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RetireInpatientScaleRuleReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.RuleId, q.OperatorId = c.Param("rule_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.RetireInpatientScaleRule))
	staff.GET("/scale-rules", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientScaleRulesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.ScaleType = c.Query("scale_type")
		q.IncludeRetired = c.Query("include_retired") == "true"
		q.OperatorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListInpatientScaleRules))
	registerCarePlanRoutes := func(group *hertzroute.RouterGroup) {
		group.POST("/care-plans", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientCarePlanReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "nursing_diagnosis", "goals_json", "interventions_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateInpatientCarePlan))
		group.GET("/care-plans", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientCarePlansReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.IncludeEnded = c.Query("encounter_no"), c.Query("include_ended") == "true"
			q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientCarePlans))
		group.POST("/care-plans/:care_plan_id/complete", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CompleteInpatientCarePlanReq) errno.Errno {
			if err := bindJSON(c, q, "status", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.CarePlanId, q.DoctorId = c.Param("care_plan_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CompleteInpatientCarePlan))
		group.POST("/education", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RecordInpatientEducationReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "topic", "content_json", "delivered_at_ms", "understanding_level", "patient_response_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RecordInpatientEducation))
		group.GET("/education", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientEducationReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.DoctorId, q.Limit, q.Offset =
				c.Query("encounter_no"), c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientEducation))
	}
	registerCarePlanRoutes(doctor)
	registerCarePlanRoutes(staff)
	staff.POST("/transfusions/:record_id/transitions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransitionInpatientTransfusionReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransitionInpatientTransfusion))
	staff.POST("/transfusions/:record_id/process", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AppendInpatientTransfusionProcessReq) errno.Errno {
		if err := bindJSON(c, q, "observed_at_ms", "infusion_rate_ml_min", "vital_signs_json", "remaining_volume_ml", "content", "expected_version"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AppendInpatientTransfusionProcess))
	staff.POST("/demo-adapter/events", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.EmitInpatientDemoAdapterEventReq) errno.Errno {
		if err := bindJSON(c, q, "event_kind", "record_id", "source_delivery_id", "occurred_at_ms", "expected_version", "payload_json"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.EmitInpatientDemoAdapterEvent))
	registerNotificationRoutes := func(group *hertzroute.RouterGroup) {
		group.GET("/notifications", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientNotificationsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.WardId, q.Status = c.Query("ward_id"), c.Query("status")
			q.ActorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientNotifications))
		group.POST("/notifications/:notification_id/acknowledge", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AcknowledgeInpatientNotificationReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.NotificationId, q.ActorId = c.Param("notification_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.AcknowledgeInpatientNotification))
	}
	registerNotificationRoutes(doctor)
	registerNotificationRoutes(staff)
	staff.POST("/clinical-results", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.PublishClinicalResultReq) errno.Errno {
		if err := bindJSON(c, q, "request_record_id", "result_kind", "source_system", "source_result_id", "source_version", "summary", "content_json"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.PublishClinicalResultVersion))
	doctor.GET("/clinical-results", route(g, read, 1, func(c *app.RequestContext, q *ca.ListClinicalResultsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.RequestRecordId = c.Query("encounter_no"), c.Query("request_record_id")
		q.IncludeSuperseded = c.Query("include_superseded") == "true"
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListClinicalResults))
	staff.POST("/medication-orders/:record_id/dispense", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DispenseInpatientMedicationReq) errno.Errno {
		q.OrderRecordId, q.OperatorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.DispenseInpatientMedication))
	doctor.POST("/verbal-orders", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientVerbalOrderReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "ordered_doctor_id", "urgency", "reason",
			"confirmation_due_at_ms", "data_json"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientVerbalOrder))
	doctor.POST("/verbal-orders/:record_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmInpatientVerbalOrderReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ConfirmInpatientVerbalOrder))
	doctor.POST("/medication-reconciliations", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientMedicationReconciliationReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "items_json", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientMedicationReconciliation))
	doctor.POST("/medication-reconciliations/:record_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmInpatientMedicationReconciliationReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.RecordId, q.DoctorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ConfirmInpatientMedicationReconciliation))
	doctor.POST("/order-set-templates", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientOrderSetTemplateReq) errno.Errno {
		if err := bindJSON(c, q, "name", "items_json"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientOrderSetTemplate))
	doctor.POST("/order-sets/apply", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ApplyInpatientOrderSetReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "template_record_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ApplyInpatientOrderSet))
	staff.POST("/medication-reviews", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReviewInpatientMedicationOrderReq) errno.Errno {
		if err := bindJSON(c, q, "order_record_id", "decision", "opinion", "reason"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ReviewInpatientMedicationOrder))
	staff.POST("/medication-returns", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReturnInpatientMedicationReq) errno.Errno {
		if err := bindJSON(c, q, "dispense_record_id", "quantity", "reason", "data_json"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ReturnInpatientMedication))
	staff.POST("/prices/resolve", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ResolveInpatientPriceReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "item_code", "charge_trigger", "quantity"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.ResolveInpatientPrice))
	staff.POST("/charges/automatic", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateAutomaticInpatientChargeReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "source_type", "source_id", "item_code", "charge_trigger", "quantity"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateAutomaticInpatientCharge))
	staff.POST("/charges/:charge_id/adjustments", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientChargeAdjustmentReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "adjustment_type",
			"adjustment_value", "reason", "evidence_json", "approval_id"); err.Code != 0 {
			return err
		}
		q.ChargeId, q.OperatorId = c.Param("charge_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientChargeAdjustment))
	staff.POST("/encounters/:encounter_no/settlements", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientSettlementReq) errno.Errno {
		q.EncounterNo, q.OperatorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientSettlement))
	staff.POST("/financial-transactions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientFinancialTransactionReq) errno.Errno {
		if err := bindJSON(c, q, "source_record_id", "transaction_type", "amount_cents", "channel", "reason"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientFinancialTransaction))
	staff.POST("/financial-transactions/:record_id/complete", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CompleteInpatientFinancialTransactionReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason"); err.Code != 0 {
			return err
		}
		q.TransactionRecordId, q.OperatorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CompleteInpatientFinancialTransaction))
	staff.POST("/billing/orders/:order_no/refund", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RefundInpatientBillingOrderReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id", "encounter_no", "reason", "approval_id"); err.Code != 0 {
			return err
		}
		q.BillingOrderNo, q.OperatorId = c.Param("order_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.RefundInpatientBillingOrder))
	staff.GET("/consumable-usages", route(g, read, 1, func(c *app.RequestContext, q *ca.ListConsumableUsageReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.BatchNo, q.SerialNo = c.Query("patient_id"), c.Query("batch_no"), c.Query("serial_no")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListConsumableUsage))
	staff.POST("/consumable-batches/:batch_no/recall", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RecallConsumableBatchReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.BatchNo, q.OperatorId = c.Param("batch_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.RecallConsumableBatch))
	staff.GET("/workload", route(g, read, 1, func(c *app.RequestContext, q *ca.QueryInpatientWorkloadReq) errno.Errno {
		from, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		to, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.FromMs, q.ToMs, q.WardId, q.StaffId =
			from, to, c.Query("ward_id"), c.Query("staff_id")
		q.Dataset = c.Query("dataset")
		if q.Dataset == "" {
			q.Dataset = "ALL"
		}
		q.OperatorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.QueryInpatientWorkload))
	staff.POST("/workload/snapshots", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientWorkloadSnapshotReq) errno.Errno {
		if err := bindJSON(c, q, "from_ms", "to_ms", "dataset"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientWorkloadSnapshot))
	staff.GET("/workload/snapshots", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientWorkloadSnapshotsReq) errno.Errno {
		from, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		to, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.FromMs, q.ToMs, q.WardId, q.Dataset = from, to, c.Query("ward_id"), c.Query("dataset")
		q.OperatorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListInpatientWorkloadSnapshots))
	staff.GET("/workload.csv", route(g, read, 1, func(c *app.RequestContext, q *ca.ExportInpatientWorkloadCsvReq) errno.Errno {
		from, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		to, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.FromMs, q.ToMs, q.WardId, q.StaffId =
			from, to, c.Query("ward_id"), c.Query("staff_id")
		q.Dataset = c.Query("dataset")
		if q.Dataset == "" {
			q.Dataset = "ALL"
		}
		q.OperatorId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.ExportInpatientWorkloadCsv))
	staff.POST("/safety-incidents", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReportInpatientSafetyIncidentReq) errno.Errno {
		if err := bindJSON(c, q, "incident_type", "category", "severity", "occurred_at_ms", "discovered_at_ms", "reporter_id", "description", "immediate_action"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ReportInpatientSafetyIncident))
	staff.POST("/safety-incidents/:record_id/investigation", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.InvestigateInpatientSafetyIncidentReq) errno.Errno {
		if err := bindJSON(c, q, "investigation", "root_cause", "corrective_actions", "due_at_ms"); err.Code != 0 {
			return err
		}
		q.RecordId, q.OperatorId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.InvestigateInpatientSafetyIncident))
	staff.POST("/corrections", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientCorrectionReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "correction_type", "reason", "before_json", "after_json", "evidence_json", "secondary_actor_id"); err.Code != 0 {
			return err
		}
		q.OperatorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateInpatientCorrection))
	patient := h.Group("/v1/patient/inpatient", patientRole)
	patient.GET("/portal", route(g, read, 1, func(c *app.RequestContext, q *ca.GetPatientInpatientPortalReq) errno.Errno {
		q.PatientId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetPatientInpatientPortal))
	patient.GET("/records", route(g, read, 1, func(c *app.RequestContext, q *ca.ListPatientInpatientRecordsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.EncounterNo, q.ResourceType = c.GetString("sub"), c.Query("encounter_no"), c.Query("resource_type")
		q.Limit, q.Offset = limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListPatientInpatientRecords))
	patient.POST("/records/:record_id/respond", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RespondPatientRecordReq) errno.Errno {
		if err := bindJSON(c, q, "action", "reason"); err.Code != 0 {
			return err
		}
		q.RecordId, q.PatientId = c.Param("record_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.RespondPatientRecord))
	patient.POST("/requests", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SubmitPatientRequestReq) errno.Errno {
		if err := bindJSON(c, q, "request_type", "title", "data_json"); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.SubmitPatientRequest))
	patient.GET("/billing", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientBillingReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.EncounterNo = c.GetString("sub"), c.Query("encounter_no")
		q.Limit, q.Offset = limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListInpatientBilling))
}
