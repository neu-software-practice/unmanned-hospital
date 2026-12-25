package gateway

import (
	"context"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerCaseAssistant(
	h *server.Hertz, doctorRole, patientRole app.HandlerFunc,
) {
	if g.clients.CaseAssistant == nil {
		return
	}
	jsonLimit := maxBody(jsonBodyLimit)
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond
	const write = 2 * time.Second
	clients := g.clients
	assistant := h.Group("/v1/case-assistant", doctorRole)
	patientAssistant := h.Group("/v1/patient/case-assistant", patientRole)
	patientAssistant.GET("/archives", route(g, read, 1, func(c *app.RequestContext, q *ca.ListPatientArchivesReq) errno.Errno {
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
	}, clients.CaseAssistant.ListPatientArchives))
	adminActor := func(ctx context.Context, c *app.RequestContext) {
		ctx = metainfo.WithPersistentValue(ctx, "x-doctor-id", "TECH_ADMIN")
		c.Next(ctx)
	}
	h.POST(
		"/admin/case-assistant/doctor-ward-assignments",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.UpsertDoctorWardAssignmentReq) errno.Errno {
			if err := bindJSON(c, q, "target_doctor_id", "ward_id", "assignment_role", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.UpsertDoctorWardAssignment),
	)
	h.POST(
		"/admin/case-assistant/doctor-patient-grants",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.UpsertDoctorPatientGrantReq) errno.Errno {
			if err := bindJSON(c, q, "target_doctor_id", "patient_id", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.UpsertDoctorPatientGrant),
	)
	h.POST(
		"/admin/case-assistant/archive-search-index/rebuild",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.RebuildArchiveSearchIndexReq) errno.Errno {
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RebuildArchiveSearchIndex),
	)
	h.POST(
		"/v1/case-assistant/standard-packages",
		jsonLimit,
		g.requireAdmin,
		adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.ImportStandardPackageReq) errno.Errno {
			if err := bindJSON(c, q, "package_kind", "name", "version", "source", "content_json"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.ImportStandardPackage),
	)

	assistant.POST("/cases", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCaseReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateCase))
	assistant.GET("/cases/:case_no", route(g, read, 1, func(c *app.RequestContext, q *ca.GetCaseReq) errno.Errno {
		q.CaseNo, q.DoctorId = c.Param("case_no"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetCase))
	assistant.GET("/cases", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCasesReq) errno.Errno {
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
	}, clients.CaseAssistant.ListCases))
	assistant.PUT("/cases/:case_no", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateCaseReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "changed_fields", "reason"); err.Code != 0 {
			return err
		}
		q.CaseNo, q.DoctorId = c.Param("case_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateCase))

	assistant.POST("/case-imports", jsonLimit, route(g, 3*time.Second, 0, func(c *app.RequestContext, q *ca.CreateImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateImportCandidate))
	assistant.GET("/case-imports/:candidate_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetImportCandidateReq) errno.Errno {
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetImportCandidate))
	assistant.POST("/case-imports/:candidate_id/accept", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AcceptImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "selected_fields", "reason"); err.Code != 0 {
			return err
		}
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AcceptImportCandidate))
	assistant.POST("/case-imports/:candidate_id/discard", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DiscardImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.DiscardImportCandidate))

	assistant.POST("/wards", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateWardReq) errno.Errno {
		if err := bindJSON(c, q, "name", "department"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateWard))
	assistant.GET("/wards", route(g, read, 1, func(c *app.RequestContext, q *ca.ListWardsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListWards))
	assistant.POST("/beds", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateBedReq) errno.Errno {
		if err := bindJSON(c, q, "ward_id", "room_no", "bed_no", "allowed_gender"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateBed))
	assistant.GET("/beds", route(g, read, 1, func(c *app.RequestContext, q *ca.ListBedsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListBeds))
	assistant.PATCH("/beds/:bed_id/status", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateBedStatusReq) errno.Errno {
		if err := bindJSON(c, q, "status", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.BedId, q.DoctorId = c.Param("bed_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateBedStatus))

	assistant.POST("/encounters", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AdmitPatientReq) errno.Errno {
		if err := bindJSON(c, q, "case_no", "ward_id", "bed_id", "attending_doctor_id", "nursing_level", "condition_level", "chief_complaint", "admission_diagnosis", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AdmitPatient))
	assistant.GET("/encounters/:encounter_no", route(g, read, 1, func(c *app.RequestContext, q *ca.GetEncounterReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetEncounter))
	assistant.GET("/encounters", route(g, read, 1, func(c *app.RequestContext, q *ca.ListEncountersReq) errno.Errno {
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
	}, clients.CaseAssistant.ListEncounters))
	assistant.PATCH("/encounters/:encounter_no", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateEncounterReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateEncounter))
	assistant.POST("/encounters/:encounter_no/transfer-bed", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransferBedReq) errno.Errno {
		if err := bindJSON(c, q, "bed_id", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.TransferBed))
	assistant.POST("/encounters/:encounter_no/discharge", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DischargeEncounterReq) errno.Errno {
		if err := bindJSON(c, q, "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.DischargeEncounter))
	assistant.GET("/encounters/:encounter_no/events", route(g, fast, 1, func(c *app.RequestContext, q *ca.ListEncounterEventsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListEncounterEvents))

	assistant.POST("/pre-admissions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreatePreAdmissionReq) errno.Errno {
		if err := bindJSON(c, q, "case_no", "source", "department", "ward_id", "admission_reason", "priority"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreatePreAdmission))
	assistant.GET("/pre-admissions/:pre_admission_no", route(g, read, 1, func(c *app.RequestContext, q *ca.GetPreAdmissionReq) errno.Errno {
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetPreAdmission))
	assistant.GET("/pre-admissions", route(g, read, 1, func(c *app.RequestContext, q *ca.ListPreAdmissionsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListPreAdmissions))
	assistant.POST("/pre-admissions/:pre_admission_no/reserve-bed", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReservePreAdmissionBedReq) errno.Errno {
		if err := bindJSON(c, q, "bed_id", "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ReservePreAdmissionBed))
	assistant.POST("/pre-admissions/:pre_admission_no/cancel", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CancelPreAdmissionReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CancelPreAdmission))
	assistant.POST("/pre-admissions/:pre_admission_no/admit", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AdmitPreAdmissionReq) errno.Errno {
		if err := bindJSON(c, q, "attending_doctor_id", "nursing_level", "condition_level", "chief_complaint", "admission_diagnosis", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.PreAdmissionNo, q.DoctorId = c.Param("pre_admission_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AdmitPreAdmission))
	assistant.GET("/bed-waitlist", route(g, read, 1, func(c *app.RequestContext, q *ca.ListBedWaitlistReq) errno.Errno {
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
	}, clients.CaseAssistant.ListBedWaitlist))
	assistant.GET("/bed-cleaning-tasks", route(g, read, 1, func(c *app.RequestContext, q *ca.ListBedCleaningTasksReq) errno.Errno {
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
	}, clients.CaseAssistant.ListBedCleaningTasks))
	assistant.POST("/bed-cleaning-tasks/:task_id/complete", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CompleteBedCleaningReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CompleteBedCleaning))
	assistant.GET("/bed-occupancy-history", route(g, read, 1, func(c *app.RequestContext, q *ca.ListBedOccupancyHistoryReq) errno.Errno {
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
	}, clients.CaseAssistant.ListBedOccupancyHistory))

	assistant.POST("/care-sources", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCareSourceReq) errno.Errno {
		if err := bindJSON(c, q, "name", "source_type", "ward_id", "task_categories"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateCareSource))
	assistant.GET("/care-sources", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCareSourcesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.WardId, q.IncludeDisabled = c.Query("ward_id"), c.Query("include_disabled") == "true"
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListCareSources))
	assistant.PATCH("/care-sources/:source_id", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateCareSourceReq) errno.Errno {
		if err := bindJSON(c, q, "name", "task_categories", "enabled", "reason"); err.Code != 0 {
			return err
		}
		q.SourceId, q.DoctorId = c.Param("source_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateCareSource))
	assistant.POST("/care-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCareTaskReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "task_name", "task_kind", "priority", "due_at_ms", "source_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateCareTask))
	assistant.POST("/care-tasks/:task_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmCareTaskReq) errno.Errno {
		if err := bindOptionalJSON(c, q); err.Code != 0 {
			return err
		}
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ConfirmCareTask))
	assistant.GET("/care-tasks", route(g, read, 1, func(c *app.RequestContext, q *ca.ListCareTasksReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.EncounterNo, q.Status, q.SourceId = c.Query("encounter_no"), c.Query("status"), c.Query("source_id")
		q.DoctorId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.ListCareTasks))

	h.POST(
		"/v1/case-assistant/document-templates",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDocumentTemplateReq) errno.Errno {
			if err := bindJSON(c, q, "doc_type", "name", "sections", "due_minutes"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.CreateDocumentTemplate),
	)
	h.PATCH(
		"/admin/case-assistant/document-templates/:template_id/publish",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.SetDocumentTemplatePublishedReq) errno.Errno {
			if err := bindJSON(c, q, "published", "reason"); err.Code != 0 {
				return err
			}
			q.TemplateId, q.DoctorId = c.Param("template_id"), "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.SetDocumentTemplatePublished),
	)
	h.POST(
		"/admin/case-assistant/document-templates/rollback",
		jsonLimit, g.requireAdmin, adminActor,
		route(g, write, 0, func(c *app.RequestContext, q *ca.RollbackDocumentTemplateReq) errno.Errno {
			if err := bindJSON(c, q, "doc_type", "target_version", "reason"); err.Code != 0 {
				return err
			}
			q.DoctorId = "TECH_ADMIN"
			return requireRequestIDHeader(c, &q.RequestId)
		}, clients.CaseAssistant.RollbackDocumentTemplate),
	)
	assistant.GET("/document-templates", route(g, read, 1, func(c *app.RequestContext, q *ca.ListDocumentTemplatesReq) errno.Errno {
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
	}, clients.CaseAssistant.ListDocumentTemplates))
	assistant.POST("/documents", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDocumentDraftReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "doc_type", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateDocumentDraft))
	assistant.GET("/documents", route(g, read, 1, func(c *app.RequestContext, q *ca.ListDocumentsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListDocuments))
	assistant.GET("/documents/:document_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetDocumentReq) errno.Errno {
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetDocument))
	assistant.GET("/documents/:document_id/versions", route(g, read, 1, func(c *app.RequestContext, q *ca.ListDocumentVersionsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListDocumentVersions))
	assistant.PUT("/documents/:document_id/versions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateDocumentVersionReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "sections", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateDocumentVersion))
	assistant.POST("/documents/:document_id/submit", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SubmitDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.SubmitDocument))
	assistant.POST("/documents/:document_id/sign", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SignDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "statement"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.SignDocument))
	assistant.POST("/documents/:document_id/revise", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReviseDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ReviseDocument))
	assistant.GET("/document-deadlines", route(g, read, 1, func(c *app.RequestContext, q *ca.ListDocumentDeadlinesReq) errno.Errno {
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
	}, clients.CaseAssistant.ListDocumentDeadlines))
	assistant.POST("/document-generation-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDocumentGenerationTaskReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "doc_type"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateDocumentGenerationTask))
	assistant.GET("/document-generation-tasks/:task_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetDocumentGenerationTaskReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetDocumentGenerationTask))

	assistant.POST("/quality-runs", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateQualityRunReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateQualityRun))
	assistant.GET("/quality-runs/:run_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetQualityRunReq) errno.Errno {
		q.RunId, q.DoctorId = c.Param("run_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetQualityRun))
	assistant.GET("/quality-defects", route(g, read, 1, func(c *app.RequestContext, q *ca.ListQualityDefectsReq) errno.Errno {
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
	}, clients.CaseAssistant.ListQualityDefects))
	assistant.POST("/quality-defects/:defect_id/remediation", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SubmitDefectRemediationReq) errno.Errno {
		if err := bindJSON(c, q, "evidence", "reason"); err.Code != 0 {
			return err
		}
		q.DefectId, q.DoctorId = c.Param("defect_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.SubmitDefectRemediation))
	assistant.POST("/quality-defects/:defect_id/adjudicate", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AdjudicateQualityDefectReq) errno.Errno {
		if err := bindJSON(c, q, "decision", "reason"); err.Code != 0 {
			return err
		}
		q.DefectId, q.DoctorId = c.Param("defect_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.AdjudicateQualityDefect))

	assistant.GET("/encounters/:encounter_no/homepage", route(g, read, 1, func(c *app.RequestContext, q *ca.GetHomepageReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetHomepage))
	assistant.POST("/encounters/:encounter_no/homepage/refresh", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.RefreshHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.RefreshHomepage))
	assistant.PUT("/encounters/:encounter_no/homepage", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.UpdateHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "fields", "changed_fields", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateHomepage))
	assistant.POST("/encounters/:encounter_no/homepage/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmHomepageReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "primary_diagnosis", "diagnoses", "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ConfirmHomepage))

	assistant.GET("/standard-packages", route(g, read, 1, func(c *app.RequestContext, q *ca.ListStandardPackagesReq) errno.Errno {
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
	}, clients.CaseAssistant.ListStandardPackages))
	assistant.POST("/terminology-suggestions", jsonLimit, route(g, read, 1, func(c *app.RequestContext, q *ca.SuggestTerminologyReq) errno.Errno {
		if err := bindJSON(c, q, "term"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.SuggestTerminology))
	assistant.POST("/encounters/:encounter_no/icd-suggestions", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SuggestIcdMappingsReq) errno.Errno {
		if err := bindJSON(c, q, "diagnosis", "diagnosis_role"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.SuggestIcdMappings))
	assistant.POST("/icd-mappings/:mapping_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmIcdMappingReq) errno.Errno {
		if err := bindJSON(c, q, "code", "reason"); err.Code != 0 {
			return err
		}
		q.MappingId, q.DoctorId = c.Param("mapping_id"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.ConfirmIcdMapping))

	assistant.POST("/encounters/:encounter_no/archive", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateArchiveReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateArchive))
	assistant.GET("/encounters/:encounter_no/archive", route(g, read, 1, func(c *app.RequestContext, q *ca.GetArchiveReq) errno.Errno {
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetArchive))
	assistant.GET("/archives/search", route(g, read, 1, func(c *app.RequestContext, q *ca.SearchArchivesReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		fromMS, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		toMS, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.Query, q.Department, q.DocType = c.Query("q"), c.Query("department"), c.Query("doc_type")
		q.FromMs, q.ToMs, q.DoctorId, q.Limit, q.Offset = fromMS, toMS, c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.CaseAssistant.SearchArchives))
	assistant.POST("/export-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateExportTaskReq) errno.Errno {
		if err := bindJSON(c, q, "archive_id", "export_kind"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return requireRequestIDHeader(c, &q.RequestId)
	}, clients.CaseAssistant.CreateExportTask))
	assistant.GET("/export-tasks/:task_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetExportTaskReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetExportTask))
	assistant.GET("/export-tasks/:task_id/content", route(g, read, 1, func(c *app.RequestContext, q *ca.GetExportContentReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetExportContent))
	assistant.GET("/statistics", route(g, read, 1, func(c *app.RequestContext, q *ca.GetStatisticsReq) errno.Errno {
		fromMS, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		toMS, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.FromMs, q.ToMs, q.DoctorId = fromMS, toMS, c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetStatistics))
	assistant.GET("/statistics.csv", route(g, read, 1, func(c *app.RequestContext, q *ca.GetStatisticsReq) errno.Errno {
		fromMS, err := parseQueryInt64(c.Query("from_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		toMS, err := parseQueryInt64(c.Query("to_ms"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.FromMs, q.ToMs, q.DoctorId = fromMS, toMS, c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetStatisticsCsv))
}
