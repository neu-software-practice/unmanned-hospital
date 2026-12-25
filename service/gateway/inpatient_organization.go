package gateway

import (
	"context"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	hertzroute "github.com/cloudwego/hertz/pkg/route"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerInpatientOrganization(
	h *server.Hertz, registerAdmin, registerClinical bool,
	doctorRole, staffRole app.HandlerFunc,
) {
	if g.clients.CaseAssistant == nil {
		return
	}
	const read = 500 * time.Millisecond
	const write = 2 * time.Second
	jsonLimit := maxBody(jsonBodyLimit)
	clients := g.clients
	adminActor := func(ctx context.Context, c *app.RequestContext) {
		ctx = metainfo.WithPersistentValue(ctx, "x-staff-id", "TECH_ADMIN")
		c.Next(ctx)
	}
	var admin, doctor, staff *hertzroute.RouterGroup
	if registerAdmin {
		admin = h.Group("/v1/inpatient/admin", jsonLimit, g.requireAdmin, adminActor)
	}
	if registerClinical {
		doctor = h.Group("/v1/inpatient/doctor", doctorRole)
		staff = h.Group("/v1/inpatient/staff", staffRole)
	}

	if registerAdmin {
		admin.POST("/campuses", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCampusReq) errno.Errno {
			if err := bindJSON(c, q, "name"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateCampus))
		admin.GET("/campuses", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCampusesReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.IncludeDisabled = c.Query("include_disabled") == "true"
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListCampuses))
		admin.POST("/prices", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateInpatientPriceRuleReq) errno.Errno {
			if err := bindJSON(c, q, "item_code", "category", "billing_mode",
				"unit_price_cents", "charge_trigger", "effective_from_ms",
				"approved_by", "approval_id", "admission_day_charge",
				"discharge_day_charge", "transfer_day_charge",
				"partial_day_mode", "auto_bill"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateInpatientPriceRule))
		admin.POST("/departments", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDepartmentReq) errno.Errno {
			if err := bindJSON(c, q, "campus_id", "name"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateDepartment))
		admin.GET("/departments", route(g, read, 1, func(c *app.RequestContext, q *ca.ListDepartmentsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.CampusId = c.Query("campus_id")
			q.IncludeDisabled = c.Query("include_disabled") == "true"
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListDepartments))
		admin.PATCH("/departments/:department_id/status", route(g, write, 0, func(c *app.RequestContext, q *ca.SetDepartmentDisabledReq) errno.Errno {
			if err := bindJSON(c, q, "disabled", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.DepartmentId, q.OperatorId = c.Param("department_id"), "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.SetDepartmentDisabled))
		admin.POST("/patient-merge-candidates", route(g, write, 0, func(c *app.RequestContext, q *ca.CreatePatientMergeCandidateReq) errno.Errno {
			if err := bindJSON(c, q, "source_patient_id", "target_patient_id", "reason", "evidence_json"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreatePatientMergeCandidate))
		admin.GET("/patient-merge-candidates", route(g, read, 1, func(c *app.RequestContext, q *ca.ListPatientMergeCandidatesReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.Status, q.OperatorId = c.Query("status"), "TECH_ADMIN"
			q.Limit, q.Offset = limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListPatientMergeCandidates))
		admin.POST("/patient-merge-candidates/:candidate_id/decision", route(g, write, 0, func(c *app.RequestContext, q *ca.DecidePatientMergeCandidateReq) errno.Errno {
			if err := bindJSON(c, q, "action", "expected_version", "reason", "secondary_actor_id"); err.Code != 0 {
				return err
			}
			q.CandidateId, q.OperatorId = c.Param("candidate_id"), "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.DecidePatientMergeCandidate))
		admin.GET("/audit", route(g, read, 1, func(c *app.RequestContext, q *ca.ListInpatientAuditReq) errno.Errno {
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
			q.FromMs, q.ToMs = from, to
			q.Action, q.ResourceType, q.ResourceId =
				c.Query("action"), c.Query("resource_type"), c.Query("resource_id")
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListInpatientAudit))
		admin.GET("/cases/:case_no/revisions", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCaseRevisionsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.CaseNo, q.OperatorId = c.Param("case_no"), "TECH_ADMIN"
			q.Limit, q.Offset = limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListCaseRevisions))

		admin.POST("/nurse-stations", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateNurseStationReq) errno.Errno {
			if err := bindJSON(c, q, "ward_id", "name"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateNurseStation))
		admin.GET("/nurse-stations", route(g, read, 1, func(c *app.RequestContext, q *ca.ListNurseStationsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.WardId, q.IncludeDisabled = c.Query("ward_id"), c.Query("include_disabled") == "true"
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListNurseStations))
		admin.PATCH("/beds/:bed_id/nurse-station", route(g, write, 0, func(c *app.RequestContext, q *ca.AssignBedNurseStationReq) errno.Errno {
			if err := bindJSON(c, q, "nurse_station_id", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.BedId = c.Param("bed_id")
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.AssignBedNurseStation))

		admin.PUT("/staff-credentials/:staff_id", route(g, write, 0, func(c *app.RequestContext, q *ca.UpsertStaffCredentialReq) errno.Errno {
			if err := bindJSON(c, q, "staff_kind", "job_role", "status", "permissions", "reason"); err.Code != 0 {
				return err
			}
			q.TargetStaffId = c.Param("staff_id")
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.UpsertStaffCredential))
		admin.GET("/staff-credentials/:staff_id/authorization", route(g, read, 1, func(c *app.RequestContext, q *ca.GetStaffAuthorizationReq) errno.Errno {
			at, err := parseQueryInt64(c.Query("at_ms"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.TargetStaffId, q.StaffKind, q.WardId, q.Action, q.AtMs =
				c.Param("staff_id"), c.Query("staff_kind"), c.Query("ward_id"), c.Query("action"), at
			q.OperatorId = "TECH_ADMIN"
			return errno.OK
		}, clients.CaseAssistant.GetStaffAuthorization))
		admin.POST("/coverage-assignments", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCoverageAssignmentReq) errno.Errno {
			if err := bindJSON(c, q, "staff_id", "staff_kind", "ward_id", "coverage_role", "scopes", "valid_from_ms", "valid_until_ms", "reason"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateCoverageAssignment))
		admin.POST("/coverage-assignments/:coverage_id/cancel", route(g, write, 0, func(c *app.RequestContext, q *ca.CancelCoverageAssignmentReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.CoverageId = c.Param("coverage_id")
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CancelCoverageAssignment))
		admin.GET("/coverage-assignments", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCoverageAssignmentsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.StaffId, q.WardId, q.Status = c.Query("staff_id"), c.Query("ward_id"), c.Query("status")
			q.OperatorId, q.Limit, q.Offset = "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListCoverageAssignments))

		admin.POST("/ward-standards", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateWardStandardReq) errno.Errno {
			if err := bindJSON(c, q, "ward_id", "ward_type", "supported_care_levels", "config_json", "effective_from_ms", "reason"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateWardStandard))
		admin.POST("/ward-standards/:standard_id/publish", route(g, write, 0, func(c *app.RequestContext, q *ca.PublishWardStandardReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.StandardId = c.Param("standard_id")
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.PublishWardStandard))
		admin.GET("/ward-standards", route(g, read, 1, func(c *app.RequestContext, q *ca.ListWardStandardsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.WardId, q.Status, q.OperatorId, q.Limit, q.Offset =
				c.Query("ward_id"), c.Query("status"), "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListWardStandards))
		admin.GET("/ward-standards/:standard_id/impact", route(g, read, 1, func(c *app.RequestContext, q *ca.PreviewWardStandardImpactReq) errno.Errno {
			q.StandardId, q.OperatorId = c.Param("standard_id"), "TECH_ADMIN"
			return errno.OK
		}, clients.CaseAssistant.PreviewWardStandardImpact))
		admin.POST("/encounters/:encounter_no/ward-standard-migration", route(g, write, 0, func(c *app.RequestContext, q *ca.MigrateInpatientWardStandardReq) errno.Errno {
			if err := bindJSON(c, q, "standard_id", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.EncounterNo, q.OperatorId = c.Param("encounter_no"), "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.MigrateInpatientWardStandard))

		admin.POST("/ward-shifts", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateWardShiftReq) errno.Errno {
			if err := bindJSON(c, q, "ward_id", "shift_type", "coverage_scope", "primary_staff_id", "starts_at_ms", "ends_at_ms", "reason"); err.Code != 0 {
				return err
			}
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateWardShift))
		admin.POST("/ward-shifts/:shift_id/publish", route(g, write, 0, func(c *app.RequestContext, q *ca.SetWardShiftPublishedReq) errno.Errno {
			if err := bindJSON(c, q, "published", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.ShiftId = c.Param("shift_id")
			q.OperatorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.SetWardShiftPublished))
		admin.GET("/ward-shifts", route(g, read, 1, func(c *app.RequestContext, q *ca.ListWardShiftsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			from, err := parseQueryInt64(c.Query("from_ms"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			to, err := parseQueryInt64(c.Query("to_ms"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.WardId, q.Status, q.FromMs, q.ToMs, q.OperatorId, q.Limit, q.Offset =
				c.Query("ward_id"), c.Query("status"), from, to, "TECH_ADMIN", limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListWardShifts))
	}

	if registerClinical {
		doctor.POST("/encounters/:encounter_no/nursing-level", route(g, write, 0, func(c *app.RequestContext, q *ca.SetPatientNursingLevelReq) errno.Errno {
			if err := bindJSON(c, q, "nursing_level", "basis", "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.EncounterNo = c.Param("encounter_no")
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.SetPatientNursingLevel))
		doctor.GET("/encounters/:encounter_no/nursing-levels", route(g, read, 1, func(c *app.RequestContext, q *ca.ListPatientNursingLevelsReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.IncludeHistory = c.Param("encounter_no"), c.Query("include_history") == "true"
			q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
			return errno.OK
		}, clients.CaseAssistant.ListPatientNursingLevels))
		doctor.POST("/encounters/:encounter_no/attending-doctor-change", route(g, write, 0, func(c *app.RequestContext, q *ca.ChangeAttendingDoctorReq) errno.Errno {
			if err := bindJSON(c, q, "to_doctor_id", "pending_items_json", "reason", "expected_version"); err.Code != 0 {
				return err
			}
			q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.ChangeAttendingDoctor))
		doctor.POST("/attending-doctor-changes/:change_id/accept", route(g, write, 0, func(c *app.RequestContext, q *ca.AcceptAttendingDoctorChangeReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version"); err.Code != 0 {
				return err
			}
			q.ChangeId, q.DoctorId = c.Param("change_id"), c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.AcceptAttendingDoctorChange))

		registerNursingTaskRoutes(doctor, staff, clients, g, write, read, jsonLimit)
		staff.GET("/nurse-stations/:nurse_station_id/board", route(g, read, 1, func(c *app.RequestContext, q *ca.GetNurseStationBoardReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("task_limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.NurseStationId, q.TaskLimit = c.Param("nurse_station_id"), limit
			q.OperatorId = c.GetString("sub")
			return errno.OK
		}, clients.CaseAssistant.GetNurseStationBoard))
		staff.POST("/handovers", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateClinicalHandoverReq) errno.Errno {
			if err := bindJSON(c, q, "encounter_no", "nurse_station_id", "shift_code", "to_staff_id"); err.Code != 0 {
				return err
			}
			q.DoctorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateClinicalHandover))
		staff.GET("/handovers", route(g, read, 1, func(c *app.RequestContext, q *ca.ListClinicalHandoversReq) errno.Errno {
			limit, err := parseQueryInt(c.Query("limit"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			offset, err := parseQueryInt(c.Query("offset"))
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.EncounterNo, q.WardId, q.NurseStationId, q.ToStaffId, q.Status =
				c.Query("encounter_no"), c.Query("ward_id"), c.Query("nurse_station_id"),
				c.Query("to_staff_id"), c.Query("status")
			q.Limit, q.Offset = limit, offset
			q.OperatorId = c.GetString("sub")
			return errno.OK
		}, clients.CaseAssistant.ListClinicalHandovers))
		staff.POST("/handovers/:handover_id/acknowledge", route(g, write, 0, func(c *app.RequestContext, q *ca.AcknowledgeClinicalHandoverReq) errno.Errno {
			if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
				return err
			}
			q.HandoverId = c.Param("handover_id")
			q.OperatorId = c.GetString("sub")
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.AcknowledgeClinicalHandover))
	}
}

func registerNursingTaskRoutes(
	doctor, staff *hertzroute.RouterGroup,
	clients Clients, g *Gateway, write, read time.Duration, jsonLimit app.HandlerFunc,
) {
	doctor.POST("/nursing-tasks", route(g, write, 0, func(c *app.RequestContext, q *ca.CreateNursingTaskReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "nurse_station_id", "task_type", "title", "priority", "planned_at_ms", "due_at_ms"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateNursingTask))
	doctor.GET("/nursing-tasks", route(g, read, 1, func(c *app.RequestContext, q *ca.ListNursingTasksReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.WardId, q.NurseStationId, q.AssignedStaffId, q.Status, q.TaskType =
			c.Query("encounter_no"), c.Query("ward_id"), c.Query("nurse_station_id"),
			c.Query("assigned_staff_id"), c.Query("status"), c.Query("task_type")
		q.Limit, q.Offset = limit, offset
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.ListNursingTasks))
	doctor.POST("/nursing-tasks/:task_id/assign", route(g, write, 0, func(c *app.RequestContext, q *ca.AssignNursingTaskReq) errno.Errno {
		if err := bindJSON(c, q, "assigned_staff_id", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.TaskId = c.Param("task_id")
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AssignNursingTask))
	staff.POST("/nursing-tasks/:task_id/assign", route(g, write, 0, func(c *app.RequestContext, q *ca.AssignNursingTaskReq) errno.Errno {
		if err := bindJSON(c, q, "assigned_staff_id", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.TaskId = c.Param("task_id")
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AssignNursingTask))
	staff.POST("/nursing-tasks/:task_id/complete", route(g, write, 0, func(c *app.RequestContext, q *ca.CompleteNursingTaskReq) errno.Errno {
		if err := bindJSON(c, q, "outcome", "result_json", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.TaskId = c.Param("task_id")
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CompleteNursingTask))
	staff.GET("/nursing-tasks", route(g, read, 1, func(c *app.RequestContext, q *ca.ListNursingTasksReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.WardId, q.NurseStationId, q.AssignedStaffId, q.Status, q.TaskType =
			c.Query("encounter_no"), c.Query("ward_id"), c.Query("nurse_station_id"),
			c.Query("assigned_staff_id"), c.Query("status"), c.Query("task_type")
		q.Limit, q.Offset = limit, offset
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.ListNursingTasks))
}
