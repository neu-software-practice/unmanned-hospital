package gateway

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerCaseAssistant(h *server.Hertz, doctorRole app.HandlerFunc) {
	if g.clients.CaseAssistant == nil {
		return
	}
	jsonLimit := maxBody(jsonBodyLimit)
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond
	const write = 2 * time.Second
	clients := g.clients
	assistant := h.Group("/v1/case-assistant", doctorRole)

	assistant.POST("/cases", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCaseReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateCase))

	assistant.POST("/case-imports", jsonLimit, route(g, 3*time.Second, 0, func(c *app.RequestContext, q *ca.CreateImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "patient_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.AcceptImportCandidate))
	assistant.POST("/case-imports/:candidate_id/discard", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DiscardImportCandidateReq) errno.Errno {
		if err := bindJSON(c, q, "reason"); err.Code != 0 {
			return err
		}
		q.CandidateId, q.DoctorId = c.Param("candidate_id"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.DiscardImportCandidate))

	assistant.POST("/wards", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateWardReq) errno.Errno {
		if err := bindJSON(c, q, "name", "department"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateBedStatus))

	assistant.POST("/encounters", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.AdmitPatientReq) errno.Errno {
		if err := bindJSON(c, q, "case_no", "ward_id", "bed_id", "attending_doctor_id", "nursing_level", "condition_level", "chief_complaint", "admission_diagnosis", "reason"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateEncounter))
	assistant.POST("/encounters/:encounter_no/transfer-bed", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.TransferBedReq) errno.Errno {
		if err := bindJSON(c, q, "bed_id", "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.TransferBed))
	assistant.POST("/encounters/:encounter_no/discharge", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.DischargeEncounterReq) errno.Errno {
		if err := bindJSON(c, q, "reason", "expected_version"); err.Code != 0 {
			return err
		}
		q.EncounterNo, q.DoctorId = c.Param("encounter_no"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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

	assistant.POST("/care-sources", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCareSourceReq) errno.Errno {
		if err := bindJSON(c, q, "name", "source_type", "ward_id", "task_categories"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateCareSource))
	assistant.POST("/care-tasks", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateCareTaskReq) errno.Errno {
		if err := bindJSON(c, q, "encounter_no", "task_name", "task_kind", "priority", "due_at_ms", "source_id"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.CreateCareTask))
	assistant.POST("/care-tasks/:task_id/confirm", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ConfirmCareTaskReq) errno.Errno {
		if err := bindOptionalJSON(c, q); err.Code != 0 {
			return err
		}
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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

	assistant.POST("/document-templates", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.CreateDocumentTemplateReq) errno.Errno {
		if err := bindJSON(c, q, "doc_type", "name", "sections", "due_minutes"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.CreateDocumentTemplate))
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
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.UpdateDocumentVersion))
	assistant.POST("/documents/:document_id/submit", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SubmitDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.SubmitDocument))
	assistant.POST("/documents/:document_id/sign", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.SignDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "statement"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.SignDocument))
	assistant.POST("/documents/:document_id/revise", jsonLimit, route(g, write, 0, func(c *app.RequestContext, q *ca.ReviseDocumentReq) errno.Errno {
		if err := bindJSON(c, q, "expected_version", "reason"); err.Code != 0 {
			return err
		}
		q.DocumentId, q.DoctorId = c.Param("document_id"), c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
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
		return fillRequestID(c, &q.RequestId)
	}, clients.CaseAssistant.CreateDocumentGenerationTask))
	assistant.GET("/document-generation-tasks/:task_id", route(g, read, 1, func(c *app.RequestContext, q *ca.GetDocumentGenerationTaskReq) errno.Errno {
		q.TaskId, q.DoctorId = c.Param("task_id"), c.GetString("sub")
		return errno.OK
	}, clients.CaseAssistant.GetDocumentGenerationTask))
}
