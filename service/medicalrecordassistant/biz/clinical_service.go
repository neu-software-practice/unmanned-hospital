package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/inpatientadapter"
)

var inpatientRecordTypes = []string{
	"ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER", "MEDICATION_ADMINISTRATION",
	"MEDICATION_DISPENSE", "BLOOD_PRODUCT_CHECK", "SURGERY_SAFETY_CHECK",
	"CLINICAL_REQUEST", "SPECIMEN", "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION",
	"OCCUPATIONAL_EXPOSURE", "ADVERSE_EVENT", "CONSUMABLE_USAGE", "IMPLANT_USAGE",
	"PRICE_ITEM", "CHARGE", "SETTLEMENT", "PAYMENT", "REFUND", "DISCHARGE_APPLICATION",
	"PATIENT_SERVICE", "PATIENT_CONFIRMATION", "FOLLOW_UP", "COMPLAINT", "RESCUE", "TRANSFER",
	"MDT", "MEDICATION_RECONCILIATION", "PHARMACIST_REVIEW", "MEDICATION_RETURN",
	"INFORMED_CONSENT",
}

var informedConsentTypes = []string{
	"EXAM", "SURGERY", "ANESTHESIA", "TRANSFUSION", "SPECIAL_MEDICATION",
	"HIGH_RISK_PROCEDURE", "TREATMENT_REFUSAL",
}

func initialRecordStatus(resourceType string) (string, error) {
	switch resourceType {
	case "ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER":
		return "SUBMITTED", nil
	case "MEDICATION_ADMINISTRATION":
		return "PENDING", nil
	case "MEDICATION_DISPENSE", "BLOOD_PRODUCT_CHECK", "SURGERY_SAFETY_CHECK":
		return "PENDING", nil
	case "CLINICAL_REQUEST", "SPECIMEN", "DISCHARGE_APPLICATION", "RESCUE", "TRANSFER":
		return "REQUESTED", nil
	case "MDT":
		return "IN_PROGRESS", nil
	case "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE",
		"ADVERSE_EVENT", "COMPLAINT":
		return "OPEN", nil
	case "CONSUMABLE_USAGE", "IMPLANT_USAGE":
		return "RECORDED", nil
	case "PRICE_ITEM":
		return "DRAFT", nil
	case "CHARGE":
		return "ACTIVE", nil
	case "SETTLEMENT":
		return "OPEN", nil
	case "PAYMENT", "REFUND":
		return "PENDING", nil
	case "PATIENT_SERVICE", "PATIENT_CONFIRMATION":
		return "DRAFT", nil
	case "INFORMED_CONSENT":
		return "DRAFT", nil
	case "MEDICATION_RECONCILIATION":
		return "DRAFT", nil
	case "PHARMACIST_REVIEW":
		return "PENDING", nil
	case "MEDICATION_RETURN":
		return "RECORDED", nil
	case "FOLLOW_UP":
		return "PLANNED", nil
	default:
		return "", errno.ErrInvalidParam.WithMsg("unsupported inpatient record type")
	}
}

func (s *Service) authorizeClinicalActor(
	ctx context.Context, actorID, resourceType, encounterNo, wardID, action string,
) error {
	doctorAction := resourceType == "" || doctorMayPerformClinicalAction(resourceType)
	if encounterNo != "" && doctorAction {
		if err := s.requireEncounterAccess(ctx, actorID, encounterNo); err == nil {
			return nil
		}
	}
	if isAdminActor(actorID) {
		if resourceType == "PRICE_ITEM" {
			return nil
		}
		return errno.ErrForbidden
	}
	if !doctorAction && doctorOnlyClinicalAction(resourceType) {
		return errno.ErrForbidden
	}
	staffAction := action
	requiredKind := ""
	switch resourceType {
	case "PRICE_ITEM":
		staffAction = "PRICE_MANAGE"
	case "CHARGE", "SETTLEMENT", "PAYMENT", "REFUND":
		staffAction = "BILLING_MANAGE"
	case "ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER",
		"MEDICATION_ADMINISTRATION":
		if resourceType == "MEDICATION_ADMINISTRATION" {
			staffAction, requiredKind = "ORDER_EXECUTE", "NURSE"
		} else {
			return errno.ErrForbidden
		}
	case "MEDICATION_DISPENSE":
		staffAction, requiredKind = "ORDER_EXECUTE", "PHARMACIST"
	case "CLINICAL_REQUEST", "SPECIMEN":
		staffAction = "CLINICAL_REQUEST_EXECUTE"
	case "MDT":
		return errno.ErrForbidden
	case "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE",
		"ADVERSE_EVENT", "COMPLAINT":
		staffAction = "SAFETY_EVENT_MANAGE"
	case "CONSUMABLE_USAGE", "IMPLANT_USAGE":
		staffAction = "CONSUMABLE_MANAGE"
	}
	return s.authorize(ctx, authorizationRequest{
		ActorID: actorID, RequiredKind: requiredKind, WardID: wardID,
		Action: staffAction, DenyAdmin: true,
	})
}

func doctorMayPerformClinicalAction(resourceType string) bool {
	return slices.Contains([]string{
		"ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER",
		"SURGERY_SAFETY_CHECK", "BLOOD_PRODUCT_CHECK",
		"CLINICAL_REQUEST", "SPECIMEN", "CRITICAL_VALUE",
		"SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE", "ADVERSE_EVENT",
		"CONSUMABLE_USAGE", "IMPLANT_USAGE", "DISCHARGE_APPLICATION",
		"COMPLAINT", "RESCUE", "TRANSFER", "MDT",
		"MEDICATION_RECONCILIATION", "INFORMED_CONSENT",
		"OBSERVATION",
	}, resourceType)
}

func doctorOnlyClinicalAction(resourceType string) bool {
	return slices.Contains([]string{
		"ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER",
		"MDT", "RESCUE",
	}, resourceType)
}

func (s *Service) CreateInpatientRecord(
	ctx context.Context, req *mra.CreateInpatientRecordReq,
) (*mra.CreateInpatientRecordResp, error) {
	if req == nil ||
		!slices.Contains(inpatientRecordTypes, req.ResourceType) ||
		!validText(req.BusinessNo, 64) ||
		len(req.Priority) > 16 ||
		!slices.Contains(admissionPriorities, req.Priority) ||
		!json.Valid([]byte(req.DataJson)) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		req.AmountCents < 0 || req.EffectiveAtMs < 0 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient record")
	}
	if existing, lookupErr := s.clinical.FindInpatientRecordByRequest(ctx, req.RequestId); lookupErr == nil {
		encounterNo, wardID := existing.EncounterNo, existing.WardId
		var existingEncounter *mra.EncounterDTO
		if encounterNo != "" {
			if encounter, err := s.encounters.GetEncounter(ctx, encounterNo); err == nil {
				wardID = encounter.WardId
				existingEncounter = encounter
			}
		}
		if err := s.authorizeClinicalActor(ctx, req.DoctorId, existing.ResourceType,
			encounterNo, wardID, "INPATIENT_RECORD_CREATE"); err != nil {
			return nil, err
		}
		if err := s.syncClinicalRequest(
			ctx, existing, existingEncounter, req.RequestId,
		); err != nil {
			return nil, err
		}
		return &mra.CreateInpatientRecordResp{Base: errno.OkBaseResp(), Record: existing}, nil
	} else if errno.CodeOf(lookupErr) != errno.ErrNotFound.Code {
		return nil, lookupErr
	}
	status, err := initialRecordStatus(req.ResourceType)
	if err != nil {
		return nil, err
	}
	if slices.Contains([]string{"PRICE_ITEM", "CHARGE", "SETTLEMENT", "PAYMENT", "REFUND"},
		req.ResourceType) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"inpatient price and financial records are owned by billing; use the inpatient billing commands",
		)
	}
	if req.ResourceType == "RESCUE" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"rescue must use the dedicated start, append and completion commands",
		)
	}
	if req.ResourceType == "MDT" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"MDT must use the dedicated team, opinion and close commands",
		)
	}
	if req.ResourceType == "INFORMED_CONSENT" {
		if err := validateInformedConsentData(req.DataJson); err != nil {
			return nil, err
		}
	}
	wardID := ""
	var encounter *mra.EncounterDTO
	if req.EncounterNo != "" {
		encounter, err = s.encounters.GetEncounter(ctx, req.EncounterNo)
		if err != nil {
			return nil, err
		}
		wardID = encounter.WardId
	} else if req.ResourceType != "PRICE_ITEM" && req.ResourceType != "OCCUPATIONAL_EXPOSURE" {
		return nil, errno.ErrInvalidParam.WithMsg("encounter_no is required for this record type")
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, req.ResourceType,
		req.EncounterNo, wardID, "INPATIENT_RECORD_CREATE"); err != nil {
		return nil, err
	}
	if req.ResourceType == "CHARGE" &&
		(!validText(req.SourceType, 40) || !validText(req.SourceId, 64) ||
			req.AmountCents <= 0) {
		return nil, errno.ErrInvalidParam.WithMsg("charge requires a positive amount and traceable source")
	}
	if req.ResourceType == "PRICE_ITEM" &&
		(req.SourceType != "VERSION" || req.SourceId == "" || !validText(req.DataJson, 8192)) {
		return nil, errno.ErrInvalidParam.WithMsg("price item requires a versioned source")
	}
	if req.ResourceType == "PRICE_ITEM" {
		priceData := map[string]any{}
		if err := json.Unmarshal([]byte(req.DataJson), &priceData); err != nil {
			return nil, errno.ErrInvalidParam.WithMsg("price item data must be a JSON object")
		}
		if !validText(stringValue(priceData["item_code"]), 64) ||
			!validText(stringValue(priceData["category"]), 64) ||
			!validText(stringValue(priceData["billing_mode"]), 64) ||
			int64Value(priceData["price_cents"]) <= 0 {
			return nil, errno.ErrInvalidParam.WithMsg(
				"price item requires item_code, category, billing_mode and positive price_cents",
			)
		}
	}
	if req.ResourceType == "PAYMENT" || req.ResourceType == "REFUND" {
		if req.AmountCents <= 0 || req.SourceType != "SETTLEMENT" || req.SourceId == "" {
			return nil, errno.ErrInvalidParam.WithMsg("financial transaction requires amount and settlement")
		}
	}
	if slices.Contains([]string{"SURGERY_SAFETY_CHECK", "BLOOD_PRODUCT_CHECK"},
		req.ResourceType) {
		if req.SourceType != "CLINICAL_REQUEST" || req.SourceId == "" {
			return nil, errno.ErrInvalidParam.WithMsg(
				"safety check must bind to a clinical request",
			)
		}
		sourceRequest, sourceErr := s.clinical.GetInpatientRecord(ctx, req.SourceId)
		if sourceErr != nil || sourceRequest.EncounterNo != req.EncounterNo ||
			sourceRequest.ResourceType != "CLINICAL_REQUEST" {
			return nil, errno.ErrInvalidParam.WithMsg("safety check request binding is invalid")
		}
		sourceData := map[string]any{}
		_ = json.Unmarshal([]byte(sourceRequest.DataJson), &sourceData)
		kind := strings.ToUpper(stringValue(sourceData["request_kind"]))
		if req.ResourceType == "SURGERY_SAFETY_CHECK" && kind != "SURGERY" ||
			req.ResourceType == "BLOOD_PRODUCT_CHECK" && kind != "TRANSFUSION" {
			return nil, errno.ErrInvalidParam.WithMsg(
				"safety check type does not match clinical request",
			)
		}
	}
	if req.ResourceType == "MEDICATION_ADMINISTRATION" {
		if req.SourceType != "MEDICATION_ORDER" || req.SourceId == "" {
			return nil, errno.ErrInvalidParam.WithMsg(
				"medication administration must bind to a medication order",
			)
		}
		order, orderErr := s.clinical.GetInpatientRecord(ctx, req.SourceId)
		if orderErr != nil || order.EncounterNo != req.EncounterNo ||
			order.ResourceType != "MEDICATION_ORDER" ||
			slices.Contains([]string{"STOPPED", "CANCELLED"}, order.Status) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"medication administration order binding is invalid",
			)
		}
	}
	if slices.Contains([]string{"CONSUMABLE_USAGE", "IMPLANT_USAGE"}, req.ResourceType) {
		if err := validateConsumableData(req.ResourceType, req.DataJson); err != nil {
			return nil, err
		}
	}
	if slices.Contains([]string{"ADVERSE_EVENT", "OCCUPATIONAL_EXPOSURE"}, req.ResourceType) {
		incident := map[string]any{}
		if err := json.Unmarshal([]byte(req.DataJson), &incident); err != nil {
			return nil, errno.ErrInvalidParam.WithMsg("incident data must be a JSON object")
		}
		for _, field := range []string{"category", "severity", "description", "immediate_action"} {
			if !validText(stringValue(incident[field]), 2000) {
				return nil, errno.ErrInvalidParam.WithMsg("safety incident missing " + field)
			}
		}
		occurred, discovered := int64Value(incident["occurred_at_ms"]),
			int64Value(incident["discovered_at_ms"])
		if occurred <= 0 || discovered < occurred || discovered > s.now().UnixMilli()+300_000 {
			return nil, errno.ErrInvalidParam.WithMsg("invalid incident occurrence/discovery time")
		}
	}
	dataJSON := req.DataJson
	if req.ResourceType == "MEDICATION_ORDER" {
		dataJSON, err = s.validateMedicationOrder(ctx, req, encounter)
		if err != nil {
			return nil, err
		}
	}
	dedupeKey := ""
	if req.ResourceType == "CHARGE" {
		dedupeKey = recordDedupeKey(req.SourceType, req.SourceId, req.BusinessNo)
	}
	if req.EffectiveAtMs == 0 {
		req.EffectiveAtMs = s.now().UnixMilli()
	}
	item, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: req.ResourceType, BusinessNo: req.BusinessNo,
		EncounterNo: req.EncounterNo, WardId: wardID, Status: status,
		Priority: req.Priority, SourceType: req.SourceType, SourceId: req.SourceId,
		EffectiveAtMs: req.EffectiveAtMs, AmountCents: req.AmountCents,
		DataJson: dataJSON,
	}, status, dedupeKey, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	if err := s.syncClinicalRequest(ctx, item, encounter, req.RequestId); err != nil {
		return nil, err
	}
	return &mra.CreateInpatientRecordResp{Base: errno.OkBaseResp(), Record: item}, nil
}

func (s *Service) syncClinicalRequest(
	ctx context.Context, record *mra.InpatientRecordDTO,
	encounter *mra.EncounterDTO, requestID string,
) error {
	if record == nil || record.ResourceType != "CLINICAL_REQUEST" {
		return nil
	}
	if encounter == nil && record.EncounterNo != "" {
		current, err := s.encounters.GetEncounter(ctx, record.EncounterNo)
		if err != nil {
			return err
		}
		encounter = current
	}
	if encounter == nil {
		return errno.ErrInvalidParam.WithMsg(
			"clinical request has no encounter for external synchronization",
		)
	}
	handled, err := s.syncClinicalRequestAdapter(ctx, record, encounter)
	if err != nil || handled {
		return err
	}
	if s.requestSync != nil {
		return s.requestSync.SyncClinicalRequest(
			ctx, record, encounter, requestID,
		)
	}
	return nil
}

func (s *Service) syncClinicalRequestAdapter(
	ctx context.Context, record *mra.InpatientRecordDTO,
	encounter *mra.EncounterDTO,
) (bool, error) {
	data := map[string]any{}
	if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
		return false, errno.ErrInvalidParam.WithMsg(
			"clinical request data must be a JSON object",
		)
	}
	domain := inpatientadapter.Domain("")
	switch strings.ToUpper(stringValue(data["request_kind"])) {
	case "LAB", "LABORATORY":
		domain = inpatientadapter.DomainLaboratory
	case "IMAGING", "EXAM", "FUNCTION":
		domain = inpatientadapter.DomainImaging
	case "SURGERY":
		domain = inpatientadapter.DomainSurgery
	case "TRANSFUSION":
		domain = inpatientadapter.DomainBloodProduct
	case "NUTRITION":
		domain = inpatientadapter.DomainNutrition
	default:
		return false, nil
	}
	adapter := s.externalAdapters[domain]
	if adapter == nil {
		return false, nil
	}
	receipt, err := adapter.Submit(ctx, inpatientadapter.Command{
		Domain:      domain,
		Operation:   "SYNC_" + strings.ToUpper(strings.TrimSpace(record.Status)),
		RequestID:   record.RecordId + ":" + formatInt64(record.Version),
		EncounterNo: record.EncounterNo,
		PatientID:   encounter.PatientId,
		Payload:     json.RawMessage(record.DataJson),
	})
	if err != nil {
		return true, errno.ErrCacheUnavailable.WithMsg(
			"inpatient external adapter is unavailable: " + err.Error(),
		)
	}
	if receipt.State == inpatientadapter.ReceiptFailed {
		return true, errno.ErrInternal.WithMsg(
			"inpatient external adapter rejected the request: " + receipt.Reason,
		)
	}
	return true, nil
}

func recordDedupeKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:])
}

var doseNumberPattern = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)

func (s *Service) validateMedicationOrder(
	ctx context.Context, req *mra.CreateInpatientRecordReq, encounter *mra.EncounterDTO,
) (string, error) {
	if encounter == nil {
		return "", errno.ErrInvalidParam.WithMsg("medication order requires an active encounter")
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(req.DataJson), &data); err != nil {
		return "", errno.ErrInvalidParam.WithMsg("medication order data must be a JSON object")
	}
	drugName := strings.TrimSpace(stringValue(data["drug_name"]))
	dose := strings.TrimSpace(stringValue(data["dose"]))
	route := strings.ToUpper(strings.TrimSpace(stringValue(data["route"])))
	frequency := strings.TrimSpace(stringValue(data["frequency"]))
	if drugName == "" || dose == "" || route == "" || frequency == "" {
		return "", errno.ErrInvalidParam.WithMsg(
			"medication order requires drug_name, dose, route and frequency",
		)
	}
	doseMatch := doseNumberPattern.FindString(dose)
	doseValue, err := strconv.ParseFloat(doseMatch, 64)
	if doseMatch == "" || err != nil || doseValue <= 0 {
		return "", errno.ErrInvalidParam.WithMsg("medication dose must contain a positive amount")
	}
	allowedRoutes := []string{
		"PO", "IV", "IM", "SC", "IH", "INHALED", "TOPICAL", "RECTAL", "SL", "OTHER",
		"口服", "静脉", "肌内", "皮下", "雾化", "外用",
	}
	if !slices.Contains(allowedRoutes, route) {
		return "", errno.ErrInvalidParam.WithMsg("unsupported medication route")
	}
	boxes := 1
	if rawBoxes, exists := data["boxes"]; exists {
		boxes, err = positiveJSONInteger(rawBoxes)
		if err != nil {
			return "", errno.ErrInvalidParam.WithMsg("medication boxes must be a positive integer")
		}
	}
	if boxes < 1 || boxes > 1000 {
		return "", errno.ErrInvalidParam.WithMsg("medication boxes must be between 1 and 1000")
	}

	patientCase, err := s.cases.GetCase(ctx, encounter.CaseNo)
	if err != nil {
		return "", err
	}
	normalizedDrug := normalizeDrugName(drugName)
	var warnings []string
	for _, allergy := range patientCase.Profile.Allergies {
		if allergyConflicts(allergy, drugName) {
			warnings = append(warnings, "allergy:"+allergy)
		}
	}
	activeOrders, err := s.clinical.ListInpatientRecords(ctx, encounter.EncounterNo,
		"", "", "MEDICATION_ORDER", "", 100, 0)
	if err != nil {
		return "", err
	}
	activeNames := make([]string, 0, len(activeOrders))
	for _, order := range activeOrders {
		if slices.Contains([]string{"STOPPED", "CANCELLED", "COMPLETED"}, order.Status) {
			continue
		}
		existingData := map[string]any{}
		_ = json.Unmarshal([]byte(order.DataJson), &existingData)
		existingName := stringValue(existingData["drug_name"])
		activeNames = append(activeNames, existingName)
		if normalizeDrugName(existingName) == normalizedDrug {
			warnings = append(warnings, "duplicate:"+existingName)
		}
		if interaction := medicationInteraction(existingName, drugName); interaction != "" {
			warnings = append(warnings, "interaction:"+interaction)
		}
	}

	if s.drugCatalog == nil {
		return "", errno.ErrCacheUnavailable.WithMsg("pharmacy drug catalog is unavailable")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	response, err := s.drugCatalog.QueryDrugSpecs(queryCtx,
		&pharmacy.QueryDrugSpecsReq{DrugNames: []string{drugName}})
	if err != nil || response == nil || response.Base == nil || response.Base.Code != 0 {
		return "", errno.ErrCacheUnavailable.WithMsg("pharmacy drug catalog is unavailable")
	}
	var selected *pharmacy.DrugSpecInfo
	for _, drug := range response.Drugs {
		if strings.EqualFold(strings.TrimSpace(drug.Name), drugName) {
			selected = drug
			break
		}
	}
	if selected == nil {
		return "", errno.ErrInvalidParam.WithMsg("drug is not configured in pharmacy catalog")
	}
	if selected.Status != 1 {
		return "", errno.ErrInvalidParam.WithMsg("drug is disabled for prescribing")
	}
	if selected.Stock < int32(boxes) {
		return "", errno.ErrInsufficientStock.WithMsg("pharmacy stock is insufficient")
	}
	overrideReason := strings.TrimSpace(stringValue(data["override_reason"]))
	if len(warnings) > 0 {
		if overrideReason == "" {
			return "", errno.ErrInvalidParam.WithMsg(
				"medication safety block: " + strings.Join(warnings, ","),
			)
		}
		if err := s.authorizeStaff(ctx, req.DoctorId, "DOCTOR", encounter.WardId,
			"MEDICATION_SAFETY_OVERRIDE"); err != nil {
			return "", err
		}
	}
	data["medication_safety"] = map[string]any{
		"checked_at_ms":       s.now().UnixMilli(),
		"catalog_status":      selected.Status,
		"catalog_drug_id":     selected.DrugId,
		"catalog_stock":       selected.Stock,
		"boxes":               boxes,
		"allergy_checked":     true,
		"duplicate_checked":   true,
		"interaction_checked": true,
		"warnings":            warnings,
		"override_reason":     overrideReason,
		"checks":              activeNames,
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func positiveJSONInteger(value any) (int, error) {
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(int(number)) {
		return 0, errno.ErrInvalidParam
	}
	return int(number), nil
}

func normalizeDrugName(value string) string {
	replacer := strings.NewReplacer(" ", "", "\t", "", "　", "", "片", "", "粒", "", "胶囊", "")
	return strings.ToLower(replacer.Replace(strings.TrimSpace(value)))
}

func allergyConflicts(allergy, drugName string) bool {
	allergy = strings.ToLower(strings.TrimSpace(allergy))
	drug := strings.ToLower(strings.TrimSpace(drugName))
	if allergy == "" || drug == "" {
		return false
	}
	if strings.Contains(drug, allergy) || strings.Contains(allergy, drug) {
		return true
	}
	classes := map[string][]string{
		"青霉素":  {"阿莫西林", "氨苄西林", "哌拉西林", "青霉素"},
		"头孢":   {"头孢", "cef"},
		"磺胺":   {"磺胺", "sulfa"},
		"阿司匹林": {"阿司匹林", "aspirin"},
	}
	for allergyClass, drugs := range classes {
		if strings.Contains(allergy, allergyClass) {
			for _, candidate := range drugs {
				if strings.Contains(drug, candidate) {
					return true
				}
			}
		}
	}
	return false
}

func medicationInteraction(left, right string) string {
	pairs := [][3]string{
		{"华法林", "阿司匹林", "warfarin-aspirin-bleeding"},
		{"warfarin", "aspirin", "warfarin-aspirin-bleeding"},
		{"华法林", "布洛芬", "warfarin-nsaid-bleeding"},
		{"氯吡格雷", "奥美拉唑", "clopidogrel-omeprazole"},
		{"辛伐他汀", "克拉霉素", "simvastatin-clarithromycin"},
		{"阿米替林", "吗氯贝胺", "maoi-serotonin"},
	}
	for _, pair := range pairs {
		if strings.Contains(left, pair[0]) && strings.Contains(right, pair[1]) ||
			strings.Contains(left, pair[1]) && strings.Contains(right, pair[0]) {
			return pair[2]
		}
	}
	return ""
}

func (s *Service) TransitionInpatientRecord(
	ctx context.Context, req *mra.TransitionInpatientRecordReq,
) (*mra.TransitionInpatientRecordResp, error) {
	if req == nil ||
		!validText(req.RecordId, 64) ||
		!validText(req.Action, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		(req.DataJson != "" && !json.Valid([]byte(req.DataJson))) ||
		req.EffectiveAtMs < 0 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient record transition")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, current.ResourceType,
		current.EncounterNo, current.WardId, "INPATIENT_RECORD_TRANSITION"); err != nil {
		return nil, err
	}
	if replayStore, ok := s.clinical.(interface {
		TransitionApplied(context.Context, string, string) (bool, error)
	}); ok {
		applied, replayErr := replayStore.TransitionApplied(
			ctx, req.RequestId, req.RecordId,
		)
		if replayErr != nil {
			return nil, replayErr
		}
		if applied {
			if err := s.syncClinicalRequest(ctx, current, nil, req.RequestId); err != nil {
				return nil, err
			}
			return &mra.TransitionInpatientRecordResp{
				Base: errno.OkBaseResp(), Record: current,
			}, nil
		}
	}
	if slices.Contains([]string{
		"PRICE_ITEM", "CHARGE", "SETTLEMENT", "PAYMENT", "REFUND",
	}, current.ResourceType) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"inpatient price and financial records are owned by billing",
		)
	}
	next, err := nextRecordStatus(current.ResourceType, current.Status, req.Action)
	if err != nil {
		return nil, err
	}
	if current.ResourceType == "DISCHARGE_APPLICATION" && next == "CONFIRMED" {
		encounter, err := s.encounters.GetEncounter(ctx, current.EncounterNo)
		if err != nil {
			return nil, err
		}
		if err := s.ensureBillingSettledForDischarge(ctx, encounter); err != nil {
			return nil, err
		}
	}
	transitionData := req.DataJson
	if current.ResourceType == "MEDICATION_ORDER" &&
		current.Status == "RETURNED" && req.Action == "RESUBMIT" {
		merged, mergeErr := mergeTransitionRecordData(current.DataJson, req.DataJson)
		if mergeErr != nil {
			return nil, mergeErr
		}
		encounter, getErr := s.encounters.GetEncounter(ctx, current.EncounterNo)
		if getErr != nil {
			return nil, getErr
		}
		validated, validateErr := s.validateMedicationOrder(
			ctx, &mra.CreateInpatientRecordReq{
				DataJson: merged, DoctorId: req.DoctorId,
			}, encounter,
		)
		if validateErr != nil {
			return nil, validateErr
		}
		transitionData = validated
	}
	if err := validateRecordTransitionSafety(
		s, ctx, current, req.Action, transitionData, req.DoctorId, req.SecondaryActorId,
	); err != nil {
		return nil, err
	}
	if req.Action == "COMPLETE" && slices.Contains([]string{
		"SURGERY_SAFETY_CHECK", "BLOOD_PRODUCT_CHECK",
	}, current.ResourceType) {
		transitionData, err = withTransitionVerification(transitionData, req.DoctorId,
			req.SecondaryActorId, s.now().UnixMilli())
		if err != nil {
			return nil, err
		}
	}
	item, err := s.clinical.TransitionInpatientRecord(ctx, req.RecordId, req.Action,
		next, strings.TrimSpace(req.Reason), transitionData, req.SecondaryActorId,
		req.EffectiveAtMs, req.ExpectedVersion, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	if item != nil && item.ResourceType == "CLINICAL_REQUEST" {
		encounter, getErr := s.encounters.GetEncounter(ctx, item.EncounterNo)
		if getErr != nil {
			return nil, getErr
		}
		if err := s.syncClinicalRequest(ctx, item, encounter, req.RequestId); err != nil {
			return nil, err
		}
	}
	return &mra.TransitionInpatientRecordResp{Base: errno.OkBaseResp(), Record: item}, nil
}

func mergeTransitionRecordData(currentRaw, patchJSON string) (string, error) {
	current := map[string]any{}
	if currentRaw != "" {
		if err := json.Unmarshal([]byte(currentRaw), &current); err != nil {
			return "", errno.ErrInvalidParam.WithMsg(
				"current record data must be a JSON object",
			)
		}
	}
	if patchJSON != "" {
		patch := map[string]any{}
		if err := json.Unmarshal([]byte(patchJSON), &patch); err != nil {
			return "", errno.ErrInvalidParam.WithMsg(
				"transition data must be a JSON object",
			)
		}
		for key, value := range patch {
			current[key] = value
		}
	}
	raw, err := json.Marshal(current)
	if err != nil {
		return "", errno.ErrInternal
	}
	return string(raw), nil
}

func withTransitionVerification(
	raw, primaryActorID, secondaryActorID string, atMS int64,
) (string, error) {
	data := map[string]any{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			return "", errno.ErrInvalidParam.WithMsg("transition data must be a JSON object")
		}
	}
	data["primary_actor_id"] = primaryActorID
	data["secondary_actor_id"] = secondaryActorID
	data["verified_at_ms"] = atMS
	merged, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return string(merged), nil
}

func nextRecordStatus(resourceType, current, action string) (string, error) {
	switch resourceType {
	case "ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER":
		switch current {
		case "PENDING_CONFIRMATION":
			if action == "CONFIRM" {
				return "SUBMITTED", nil
			}
			if action == "RETURN" {
				return "RETURNED", nil
			}
		case "DRAFT":
			if action == "SUBMIT" {
				return "SUBMITTED", nil
			}
		case "RETURNED":
			if action == "RESUBMIT" {
				return "SUBMITTED", nil
			}
		case "SUBMITTED":
			if action == "START" {
				return "EXECUTING", nil
			}
			if action == "STOP" {
				return "STOPPED", nil
			}
			if action == "CANCEL" {
				return "CANCELLED", nil
			}
		case "EXECUTING":
			if action == "COMPLETE" {
				return "COMPLETED", nil
			}
			if action == "STOP" {
				return "STOPPED", nil
			}
		}
	case "MEDICATION_ADMINISTRATION":
		if current == "PENDING" {
			if slices.Contains([]string{"COMPLETE", "SKIP", "REFUSE", "CANCEL"}, action) {
				switch action {
				case "COMPLETE":
					return "COMPLETED", nil
				case "SKIP":
					return "SKIPPED", nil
				case "REFUSE":
					return "REFUSED", nil
				default:
					return "CANCELLED", nil
				}
			}
		}
	case "MEDICATION_RECONCILIATION":
		if current == "DRAFT" && action == "CONFIRM" {
			return "CONFIRMED", nil
		}
	case "PHARMACIST_REVIEW":
		if current == "PENDING" {
			if action == "APPROVE" {
				return "APPROVED", nil
			}
			if action == "RETURN" {
				return "RETURNED", nil
			}
		}
	case "MEDICATION_DISPENSE", "SURGERY_SAFETY_CHECK", "BLOOD_PRODUCT_CHECK":
		if current == "PENDING" && action == "COMPLETE" {
			return "COMPLETED", nil
		}
		if current == "PENDING" && action == "CANCEL" {
			return "CANCELLED", nil
		}
	case "CLINICAL_REQUEST":
		transitions := map[string]map[string]string{
			"REQUESTED": {
				"ASSIGN": "REQUESTED", "ACCEPT": "ACCEPTED", "REJECT": "REJECTED",
				"CANCEL": "CANCELLED", "SCHEDULE": "SCHEDULED",
				"ADD_ON": "SCHEDULED", "EMERGENCY_INSERT": "SCHEDULED",
				"CROSSMATCH": "CROSSMATCHED",
			},
			"REJECTED":          {"RETURN": "REQUESTED"},
			"ACCEPTED":          {"START": "IN_PROGRESS", "RETURN": "RETURNED", "CANCEL": "CANCELLED"},
			"IN_PROGRESS":       {"REPORT": "REPORTED", "RETURN": "RETURNED", "CANCEL": "CANCELLED"},
			"REPORTED":          {"RETURN": "RETURNED", "SECOND_REVIEW": "REVIEWED", "CLOSE": "CLOSED"},
			"REVIEWED":          {"CLOSE": "CLOSED"},
			"RETURNED":          {"RETURN": "REQUESTED", "ASSIGN": "RETURNED"},
			"SCHEDULED":         {"PREPARE": "PREPARED", "POSTPONE": "POSTPONED", "CANCEL": "CANCELLED"},
			"PREPARED":          {"START": "IN_PROGRESS", "POSTPONE": "POSTPONED", "CANCEL": "CANCELLED"},
			"POSTPONED":         {"SCHEDULE": "SCHEDULED", "CANCEL": "CANCELLED"},
			"COMPLETED":         {"CLOSE": "CLOSED", "TO_RECOVERY": "IN_RECOVERY"},
			"IN_RECOVERY":       {"RETURN_WARD": "POSTOP_WARD"},
			"POSTOP_WARD":       {"CLOSE": "CLOSED"},
			"CROSSMATCHED":      {"ISSUE": "ISSUED", "RETURN": "RETURNED", "CANCEL": "CANCELLED"},
			"ISSUED":            {"START": "TRANSFUSING", "RETURN": "RETURNED", "CANCEL": "CANCELLED"},
			"TRANSFUSING":       {"COMPLETE": "COMPLETED", "DISCARD": "RETURNED", "REACTION": "REACTION_REPORTED"},
			"REACTION_REPORTED": {"COMPLETE": "COMPLETED"},
		}
		if next := transitions[current][action]; next != "" {
			return next, nil
		}
	case "SPECIMEN":
		transitions := map[string]map[string]string{
			"REQUESTED":  {"COLLECT": "COLLECTED", "CANCEL": "CANCELLED"},
			"COLLECTED":  {"TRANSPORT": "IN_TRANSIT", "CANCEL": "CANCELLED"},
			"IN_TRANSIT": {"RECEIVE": "RECEIVED", "REJECT": "REJECTED"},
			"RECEIVED": {
				"START": "IN_PROGRESS", "REPORT": "REPORTED",
				"RETURN": "RETURNED", "REJECT": "REJECTED",
			},
			"IN_PROGRESS": {"REPORT": "REPORTED", "RETURN": "RETURNED"},
			"REPORTED":    {"CLOSE": "CLOSED"},
			"RETURNED":    {"RECOLLECT": "REQUESTED"},
			"REJECTED":    {"RECOLLECT": "REQUESTED"},
		}
		if next := transitions[current][action]; next != "" {
			return next, nil
		}
	case "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE",
		"ADVERSE_EVENT", "COMPLAINT":
		transitions := map[string]map[string]string{
			"OPEN": {
				"ACKNOWLEDGE": "ACKNOWLEDGED", "NOTIFY": "ACKNOWLEDGED",
				"RESOLVE": "RESOLVED", "CLOSE": "CLOSED", "CANCEL": "CANCELLED",
			},
			"ACKNOWLEDGED": {"RESOLVE": "RESOLVED", "CLOSE": "CLOSED", "ESCALATE": "ESCALATED"},
			"ESCALATED":    {"RESOLVE": "RESOLVED", "CLOSE": "CLOSED"},
			"RESOLVED":     {"CLOSE": "CLOSED"},
		}
		if next := transitions[current][action]; next != "" {
			return next, nil
		}
	case "CONSUMABLE_USAGE", "IMPLANT_USAGE":
		if current == "RECORDED" {
			if action == "RECALL" {
				return "RECALLED", nil
			}
			if action == "RETIRE" {
				return "RETIRED", nil
			}
		}
	case "PRICE_ITEM":
		if current == "DRAFT" && action == "PUBLISH" {
			return "PUBLISHED", nil
		}
	case "CHARGE":
		if current == "ACTIVE" {
			if action == "VOID" {
				return "VOIDED", nil
			}
			if action == "REVERSE" {
				return "REVERSED", nil
			}
		}
	case "SETTLEMENT":
		transitions := map[string]map[string]string{
			"OPEN":               {"PRE_SETTLE": "PRE_SETTLED", "CANCEL": "OPEN"},
			"PRE_SETTLED":        {"SETTLE": "SETTLED", "REOPEN": "OPEN", "ADJUST": "ADJUSTMENT_PENDING"},
			"SETTLED":            {"ADJUST": "ADJUSTMENT_PENDING"},
			"ADJUSTMENT_PENDING": {"CONFIRM_ADJUSTMENT": "SETTLED"},
		}
		if next := transitions[current][action]; next != "" {
			return next, nil
		}
	case "PAYMENT", "REFUND":
		if current == "PENDING" && slices.Contains([]string{"SUCCEED", "FAIL", "MARK_UNKNOWN"}, action) {
			switch action {
			case "SUCCEED":
				return "SUCCEEDED", nil
			case "FAIL":
				return "FAILED", nil
			default:
				return "UNKNOWN", nil
			}
		}
		if current == "UNKNOWN" {
			if action == "SUCCEED" {
				return "SUCCEEDED", nil
			}
			if action == "FAIL" {
				return "FAILED", nil
			}
		}
	case "DISCHARGE_APPLICATION":
		if current == "REQUESTED" {
			if action == "CONFIRM" {
				return "CONFIRMED", nil
			}
			if action == "CANCEL" {
				return "CANCELLED", nil
			}
		}
	case "PATIENT_SERVICE", "PATIENT_CONFIRMATION":
		if current == "DRAFT" && action == "PUBLISH" {
			return "PUBLISHED", nil
		}
		if current == "SUBMITTED" && action == "ACCEPT" {
			return "PUBLISHED", nil
		}
		if current == "PUBLISHED" {
			if action == "CONFIRM" {
				return "CONFIRMED", nil
			}
			if action == "REFUSE" {
				return "REFUSED", nil
			}
			if action == "CLOSE" {
				return "CLOSED", nil
			}
		}
	case "FOLLOW_UP":
		if current == "PLANNED" && action == "COMPLETE" {
			return "COMPLETED", nil
		}
		if current == "PLANNED" && action == "CANCEL" {
			return "CANCELLED", nil
		}
	case "RESCUE":
		if current == "REQUESTED" && action == "START" {
			return "IN_PROGRESS", nil
		}
		if current == "IN_PROGRESS" && action == "COMPLETE" {
			return "COMPLETED", nil
		}
	case "MDT":
		if current == "IN_PROGRESS" && action == "CLOSE" {
			return "CLOSED", nil
		}
	case "TRANSFER":
		if current == "REQUESTED" {
			if action == "ACCEPT" {
				return "ACCEPTED", nil
			}
			if action == "CANCEL" {
				return "CANCELLED", nil
			}
		}
		if current == "ACCEPTED" && action == "COMPLETE" {
			return "COMPLETED", nil
		}
	case "INFORMED_CONSENT":
		if current == "DRAFT" && action == "PRESENT" {
			return "PRESENTED", nil
		}
	}
	return "", errno.ErrInvalidParam.WithMsg("invalid workflow transition")
}

func validateInformedConsentData(raw string) error {
	data := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return errno.ErrInvalidParam.WithMsg("consent data must be a JSON object")
	}
	consentType := strings.ToUpper(stringValue(data["consent_type"]))
	if !slices.Contains(informedConsentTypes, consentType) ||
		!validText(stringValue(data["title"]), 128) ||
		!validText(stringValue(data["statement"]), 20000) ||
		!validText(stringValue(data["risks"]), 10000) ||
		!validText(stringValue(data["alternatives"]), 10000) ||
		(consentType != "TREATMENT_REFUSAL" &&
			!validText(stringValue(data["procedure_code"]), 64)) {
		return errno.ErrInvalidParam.WithMsg(
			"informed consent requires type, title, statement, risks, alternatives and procedure",
		)
	}
	data["consent_type"] = consentType
	return nil
}

func informedConsentConfirmed(
	s *Service, ctx context.Context, encounterNo, procedureCode, consentRecordID string,
) bool {
	if s == nil || s.clinical == nil || consentRecordID == "" || encounterNo == "" {
		return false
	}
	records, err := s.clinical.ListInpatientRecords(ctx, encounterNo, "", "",
		"INFORMED_CONSENT", "CONFIRMED", 100, 0)
	if err != nil {
		return false
	}
	for _, record := range records {
		if record == nil || record.RecordId != consentRecordID ||
			record.ResourceType != "INFORMED_CONSENT" ||
			record.EncounterNo != encounterNo || record.Status != "CONFIRMED" {
			continue
		}
		data := map[string]any{}
		if json.Unmarshal([]byte(record.DataJson), &data) != nil ||
			!strings.EqualFold(stringValue(data["consent_type"]), "SURGERY") {
			continue
		}
		if procedureCode == "" ||
			strings.EqualFold(stringValue(data["procedure_code"]), procedureCode) {
			return true
		}
	}
	return false
}

func validateRecordTransitionSafety(
	s *Service, ctx context.Context, record *mra.InpatientRecordDTO, action, dataJSON,
	actorID, secondaryActorID string,
) error {
	if secondaryActorID != "" && secondaryActorID == actorID {
		return errno.ErrInvalidParam.WithMsg("independent secondary actor is required")
	}
	data := map[string]any{}
	if record.DataJson != "" {
		_ = json.Unmarshal([]byte(record.DataJson), &data)
	}
	if dataJSON != "" {
		patch := map[string]any{}
		_ = json.Unmarshal([]byte(dataJSON), &patch)
		for key, value := range patch {
			data[key] = value
		}
	}
	requireDouble := false
	switch record.ResourceType {
	case "SPECIMEN":
		switch action {
		case "COLLECT":
			if !validText(stringValue(data["collector_id"]), 64) ||
				int64Value(data["collected_at_ms"]) <= 0 ||
				!validText(stringValue(data["specimen_type"]), 64) {
				return errno.ErrInvalidParam.WithMsg(
					"specimen collection requires collector, collection time and specimen type",
				)
			}
		case "TRANSPORT":
			if !validText(stringValue(data["transported_by"]), 64) ||
				int64Value(data["transported_at_ms"]) <= 0 {
				return errno.ErrInvalidParam.WithMsg(
					"specimen transport requires transporter and actual transport time",
				)
			}
		case "RECEIVE":
			if !validText(stringValue(data["received_by"]), 64) ||
				int64Value(data["received_at_ms"]) <= 0 {
				return errno.ErrInvalidParam.WithMsg(
					"specimen receipt requires receiver and actual receipt time",
				)
			}
		}
	case "MEDICATION_ADMINISTRATION":
		if action == "COMPLETE" && (record.Priority == "EMERGENT" || record.Priority == "RESCUE") {
			requireDouble = true
		}
		if action == "COMPLETE" {
			dispenses, listErr := s.clinical.ListInpatientRecords(ctx,
				record.EncounterNo, "", "", "MEDICATION_DISPENSE", "COMPLETED", 100, 0)
			dispensed := false
			if listErr == nil {
				for _, dispense := range dispenses {
					if dispense.SourceType == "MEDICATION_ORDER" &&
						dispense.SourceId == record.SourceId {
						dispensed = true
						break
					}
				}
			}
			if !dispensed {
				return errno.ErrInvalidParam.WithMsg(
					"medication administration requires completed pharmacy dispense",
				)
			}
			verified, _ := data["patient_verified"].(bool)
			if !verified {
				return errno.ErrInvalidParam.WithMsg("patient identity verification is required")
			}
		}
	case "CLINICAL_REQUEST":
		kind := strings.ToUpper(stringValue(data["request_kind"]))
		if slices.Contains([]string{
			"ADD_ON", "EMERGENCY_INSERT", "TO_RECOVERY", "RETURN_WARD",
		}, action) && kind != "SURGERY" {
			return errno.ErrInvalidParam.WithMsg(
				"surgery stage action does not match the clinical request",
			)
		}
		if slices.Contains([]string{
			"CROSSMATCH", "ISSUE", "REACTION", "DISCARD",
		}, action) && kind != "TRANSFUSION" {
			return errno.ErrInvalidParam.WithMsg(
				"transfusion action does not match the clinical request",
			)
		}
		if kind == "TRANSFUSION" && action == "START" {
			if !completedSafetyCheck(s, ctx, record, "BLOOD_PRODUCT_CHECK", data) {
				return errno.ErrInvalidParam.WithMsg(
					"transfusion requires a completed independent blood product check",
				)
			}
			requireDouble = true
		}
		if kind == "TRANSFUSION" && action == "DISCARD" {
			if !validText(stringValue(data["disposition"]), 500) ||
				float64Value(data["returned_or_wasted_volume_ml"]) <= 0 {
				return errno.ErrInvalidParam.WithMsg(
					"transfusion discard requires disposition and volume",
				)
			}
			requireDouble = true
		}
		if kind == "SURGERY" && action == "START" {
			if !completedSafetyCheck(s, ctx, record, "SURGERY_SAFETY_CHECK", data) {
				return errno.ErrInvalidParam.WithMsg(
					"surgery requires a completed independent safety checklist",
				)
			}
			requireDouble = true
		}
		if kind == "SURGERY" && action == "CLOSE" &&
			stringValue(data["ward_handoff_json"]) == "" {
			return errno.ErrInvalidParam.WithMsg(
				"surgery can close only after post-op ward handoff",
			)
		}
		if kind == "IMAGING" && action == "SECOND_REVIEW" {
			if !validText(stringValue(data["reviewer_id"]), 64) ||
				int64Value(data["reviewed_at_ms"]) <= 0 ||
				!validText(stringValue(data["review_result"]), 2000) {
				return errno.ErrInvalidParam.WithMsg(
					"imaging second review requires reviewer, actual review time and result",
				)
			}
		}
	case "SURGERY_SAFETY_CHECK":
		if action == "COMPLETE" {
			requireDouble = true
			for _, key := range []string{
				"identity_confirmed", "site_confirmed", "procedure_confirmed",
				"anesthesia_confirmed",
			} {
				verified, _ := data[key].(bool)
				if !verified {
					return errno.ErrInvalidParam.WithMsg("incomplete surgery safety checklist: " + key)
				}
			}
			procedureCode := stringValue(data["procedure_code"])
			if procedureCode == "" && s.clinical != nil && record.SourceId != "" {
				if source, err := s.clinical.GetInpatientRecord(ctx, record.SourceId); err == nil {
					procedureCode = recordProcedureCode(source.DataJson)
				}
			}
			if !informedConsentConfirmed(
				s, ctx, record.EncounterNo, procedureCode,
				stringValue(data["consent_record_id"]),
			) {
				return errno.ErrInvalidParam.WithMsg(
					"surgery safety checklist requires a confirmed informed consent record",
				)
			}
		}
	case "BLOOD_PRODUCT_CHECK":
		if action == "COMPLETE" {
			requireDouble = true
			for _, key := range []string{
				"patient_confirmed", "crossmatch_confirmed", "blood_bag_confirmed",
				"expiry_confirmed",
			} {
				verified, _ := data[key].(bool)
				if !verified {
					return errno.ErrInvalidParam.WithMsg("incomplete blood product check: " + key)
				}
			}
			if stringValue(data["blood_bag_no"]) == "" {
				return errno.ErrInvalidParam.WithMsg("blood bag number is required")
			}
		}
	case "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION", "ADVERSE_EVENT",
		"OCCUPATIONAL_EXPOSURE":
		if action == "CLOSE" {
			if stringValue(data["disposition"]) == "" {
				return errno.ErrInvalidParam.WithMsg("close disposition is required")
			}
			if record.ResourceType == "CRITICAL_VALUE" ||
				record.ResourceType == "ISOLATION" ||
				record.ResourceType == "ADVERSE_EVENT" ||
				record.ResourceType == "OCCUPATIONAL_EXPOSURE" {
				requireDouble = true
			}
		}
	case "CHARGE":
		if action == "VOID" || action == "REVERSE" {
			requireDouble = true
		}
	case "DISCHARGE_APPLICATION":
		if action == "CONFIRM" {
			requireDouble = true
		}
	case "MDT":
		if action == "CLOSE" {
			opinions, _ := data["opinions"].([]any)
			if len(opinions) < 2 || stringValue(data["common_opinion"]) == "" {
				return errno.ErrInvalidParam.WithMsg(
					"MDT close requires at least two member opinions and a common opinion",
				)
			}
		}
	}
	if requireDouble && secondaryActorID == "" {
		return errno.ErrInvalidParam.WithMsg("independent secondary actor is required")
	}
	if requireDouble && secondaryActorID != "" {
		if err := s.authorizeClinicalActor(ctx, secondaryActorID, record.ResourceType,
			record.EncounterNo, record.WardId, "INPATIENT_RECORD_DOUBLE_CHECK"); err != nil {
			return err
		}
	}
	return nil
}

func recordProcedureCode(raw string) string {
	data := map[string]any{}
	if json.Unmarshal([]byte(raw), &data) != nil {
		return ""
	}
	return stringValue(data["procedure_code"])
}

func completedSafetyCheck(
	s *Service, ctx context.Context, request *mra.InpatientRecordDTO,
	resourceType string, transitionData map[string]any,
) bool {
	checks, err := s.clinical.ListInpatientRecords(ctx, request.EncounterNo, "", "",
		resourceType, "COMPLETED", 100, 0)
	if err != nil {
		return false
	}
	for _, check := range checks {
		if check.SourceType != "CLINICAL_REQUEST" || check.SourceId != request.RecordId {
			continue
		}
		checkData := map[string]any{}
		if err := json.Unmarshal([]byte(check.DataJson), &checkData); err != nil {
			continue
		}
		primary := stringValue(checkData["primary_actor_id"])
		secondary := stringValue(checkData["secondary_actor_id"])
		if primary == "" || secondary == "" || primary == secondary {
			continue
		}
		if resourceType == "BLOOD_PRODUCT_CHECK" &&
			stringValue(checkData["blood_bag_no"]) != stringValue(transitionData["blood_bag_no"]) {
			continue
		}
		return true
	}
	return false
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func (s *Service) ListInpatientRecords(
	ctx context.Context, req *mra.ListInpatientRecordsReq,
) (*mra.ListInpatientRecordsResp, error) {
	if req == nil || !validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.ResourceType != "" && !slices.Contains(inpatientRecordTypes, req.ResourceType)) ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		(req.WardId != "" && !validText(req.WardId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	if req.EncounterNo != "" {
		if err := s.authorizeClinicalActor(
			ctx, req.DoctorId, "", req.EncounterNo, req.WardId,
			"INPATIENT_RECORD_VIEW",
		); err != nil {
			return nil, err
		}
	}
	items, err := s.clinical.ListInpatientRecords(ctx,
		req.EncounterNo, req.PatientId, req.WardId, req.ResourceType, req.Status,
		normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.InpatientRecordDTO, 0, len(items))
	for _, item := range items {
		if err := s.authorizeClinicalActor(ctx, req.DoctorId, item.ResourceType,
			item.EncounterNo, item.WardId, "INPATIENT_RECORD_VIEW"); err == nil {
			visible = append(visible, item)
		}
	}
	return &mra.ListInpatientRecordsResp{Base: errno.OkBaseResp(), Records: visible}, nil
}

func (s *Service) RecordInpatientObservation(
	ctx context.Context, req *mra.RecordInpatientObservationReq,
) (*mra.RecordInpatientObservationResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains([]string{"ASSESSMENT", "VITAL_SIGNS", "INTAKE", "OUTPUT", "SCREEN", "OBSERVATION"}, req.Category) ||
		!validText(req.Code, 64) ||
		!slices.Contains([]string{"NONE", "LOW", "MODERATE", "HIGH", "CRITICAL"}, req.RiskLevel) ||
		!json.Valid([]byte(req.DataJson)) ||
		req.MeasuredAtMs <= 0 || req.MeasuredAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient observation")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "OBSERVATION_RECORD"); err != nil {
		return nil, err
	}
	abnormal, risk := observationRisk(req.Code, req.NumericValue, req.HasNumericValue, req.Abnormal, req.RiskLevel)
	item, err := s.clinical.RecordInpatientObservation(ctx, &mra.InpatientObservationDTO{
		ObservationId: s.id("OBS_"), EncounterNo: req.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		NurseStationId: req.NurseStationId, Category: req.Category, Code: req.Code,
		NumericValue: req.NumericValue, HasNumericValue: req.HasNumericValue,
		Unit: strings.TrimSpace(req.Unit), MeasuredAtMs: req.MeasuredAtMs,
		RecordedAtMs: s.now().UnixMilli(), Abnormal: abnormal, RiskLevel: risk,
		DataJson: req.DataJson, RecordedBy: req.DoctorId,
	}, req.RequestId, req.DoctorId)
	if err != nil {
		return nil, err
	}
	return &mra.RecordInpatientObservationResp{Base: errno.OkBaseResp(), Observation: item}, nil
}

func (s *Service) RecordInpatientObservationBatch(
	ctx context.Context, req *mra.RecordInpatientObservationBatchReq,
) (*mra.RecordInpatientObservationBatchResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		len(req.Observations) == 0 || len(req.Observations) > 100 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid observation batch")
	}
	now := s.now().UnixMilli()
	items := make([]*mra.InpatientObservationDTO, 0, len(req.Observations))
	for _, input := range req.Observations {
		if input == nil ||
			!slices.Contains([]string{
				"ASSESSMENT", "VITAL_SIGNS", "INTAKE", "OUTPUT", "SCREEN", "OBSERVATION",
			}, input.Category) ||
			!validText(input.Code, 64) ||
			!slices.Contains([]string{
				"NONE", "LOW", "MODERATE", "HIGH", "CRITICAL",
			}, input.RiskLevel) ||
			!json.Valid([]byte(input.DataJson)) ||
			input.MeasuredAtMs <= 0 || input.MeasuredAtMs > now+300_000 {
			return nil, errno.ErrInvalidParam.WithMsg(
				"every observation in the batch must be valid",
			)
		}
		abnormal, risk := observationRisk(
			input.Code, input.NumericValue, input.HasNumericValue,
			input.Abnormal, input.RiskLevel,
		)
		items = append(items, &mra.InpatientObservationDTO{
			ObservationId: s.id("OBS_"), EncounterNo: req.EncounterNo,
			NurseStationId: strings.TrimSpace(req.NurseStationId),
			Category:       input.Category, Code: strings.TrimSpace(input.Code),
			NumericValue: input.NumericValue, HasNumericValue: input.HasNumericValue,
			Unit: strings.TrimSpace(input.Unit), MeasuredAtMs: input.MeasuredAtMs,
			RecordedAtMs: now, Abnormal: abnormal, RiskLevel: risk,
			DataJson: input.DataJson, RecordedBy: req.DoctorId,
		})
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "OBSERVATION_RECORD"); err != nil {
		return nil, err
	}
	for _, item := range items {
		item.PatientId = encounter.PatientId
		item.WardId = encounter.WardId
	}
	if s.observationBatches == nil {
		return nil, errno.ErrNotFound.WithMsg("observation batch storage is not configured")
	}
	recorded, err := s.observationBatches.RecordInpatientObservationBatch(
		ctx, items, req.RequestId, req.DoctorId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.RecordInpatientObservationBatchResp{
		Base: errno.OkBaseResp(), Observations: recorded,
	}, nil
}

func observationRisk(
	code string, value float64, hasValue, abnormal bool, risk string,
) (bool, string) {
	if !hasValue {
		return abnormal, risk
	}
	var low, high float64
	switch strings.ToUpper(code) {
	case "TEMPERATURE_C":
		low, high = 36.0, 37.3
	case "HEART_RATE":
		low, high = 60, 100
	case "RESPIRATORY_RATE":
		low, high = 12, 20
	case "SBP":
		low, high = 90, 140
	case "DBP":
		low, high = 60, 90
	case "SPO2":
		low, high = 95, 100
	case "PAIN_SCORE":
		low, high = 0, 3
	case "GLUCOSE_MMOL_L":
		low, high = 3.9, 7.8
	default:
		return abnormal, risk
	}
	if value < low || value > high {
		abnormal = true
		if risk == "NONE" || risk == "LOW" {
			risk = "MODERATE"
		}
		if value < low*0.6 || value > high*1.5 {
			risk = "CRITICAL"
		}
	}
	return abnormal, risk
}

func (s *Service) ListInpatientObservations(
	ctx context.Context, req *mra.ListInpatientObservationsReq,
) (*mra.ListInpatientObservationsResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.Category != "" &&
			!slices.Contains([]string{"ASSESSMENT", "VITAL_SIGNS", "INTAKE", "OUTPUT", "SCREEN", "OBSERVATION"}, req.Category)) {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "OBSERVATION_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.clinical.ListInpatientObservations(ctx, req.EncounterNo,
		req.Category, req.Code, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientObservationsResp{Base: errno.OkBaseResp(), Observations: items}, nil
}

func (s *Service) GetInpatientFluidBalance(
	ctx context.Context, req *mra.GetInpatientFluidBalanceReq,
) (*mra.GetInpatientFluidBalanceResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		req.FromMs <= 0 || req.ToMs < req.FromMs ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid fluid balance request")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "OBSERVATION_VIEW"); err != nil {
		return nil, err
	}
	zone := time.FixedZone("Asia/Shanghai", int(8*60*60))
	daily := map[string]map[string]int64{}
	var intake, output int64
	entries := 0
	const pageSize int32 = 100
	for offset := int32(0); ; offset += pageSize {
		items, listErr := s.clinical.ListInpatientObservations(
			ctx, req.EncounterNo, "", "", pageSize, offset,
		)
		if listErr != nil {
			return nil, listErr
		}
		for _, item := range items {
			if item == nil || !item.HasNumericValue ||
				item.MeasuredAtMs < req.FromMs || item.MeasuredAtMs > req.ToMs ||
				(item.Category != "INTAKE" && item.Category != "OUTPUT") {
				continue
			}
			value := int64(math.Round(item.NumericValue))
			if value < 0 {
				continue
			}
			if value > math.MaxInt64-intake ||
				value > math.MaxInt64-output {
				return nil, errno.ErrInternal.WithMsg("fluid balance total overflow")
			}
			day := time.UnixMilli(item.MeasuredAtMs).In(zone).Format("2006-01-02")
			bucket := daily[day]
			if bucket == nil {
				bucket = map[string]int64{
					"intake_ml": 0, "output_ml": 0, "balance_ml": 0,
				}
				daily[day] = bucket
			}
			if item.Category == "INTAKE" {
				intake += value
				bucket["intake_ml"] += value
				bucket["balance_ml"] += value
			} else {
				output += value
				bucket["output_ml"] += value
				bucket["balance_ml"] -= value
			}
			entries++
		}
		if len(items) < int(pageSize) {
			break
		}
	}
	raw, _ := json.Marshal(daily)
	return &mra.GetInpatientFluidBalanceResp{
		Base: errno.OkBaseResp(), IntakeMl: intake, OutputMl: output,
		BalanceMl: intake - output, EntryCount: int32(entries),
		Truncated: false, DailyJson: string(raw),
	}, nil
}

func (s *Service) CalculateInpatientEarlyWarningScore(
	ctx context.Context, req *mra.CalculateInpatientEarlyWarningScoreReq,
) (*mra.CalculateInpatientEarlyWarningScoreResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) ||
		req.AtMs < 0 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid early warning score request")
	}
	at := req.AtMs
	if at <= 0 {
		at = s.now().UnixMilli()
	}
	if at > s.now().UnixMilli()+300_000 {
		return nil, errno.ErrInvalidParam.WithMsg("early warning score time is in the future")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "OBSERVATION_VIEW"); err != nil {
		return nil, err
	}
	latest := map[string]*mra.InpatientObservationDTO{}
	const window = int64(24 * 60 * 60 * 1000)
	const pageSize int32 = 100
scan:
	for offset := int32(0); ; offset += pageSize {
		items, listErr := s.clinical.ListInpatientObservations(
			ctx, req.EncounterNo, "VITAL_SIGNS", "", pageSize, offset,
		)
		if listErr != nil {
			return nil, listErr
		}
		for _, item := range items {
			if item == nil || !item.HasNumericValue ||
				item.MeasuredAtMs > at || item.MeasuredAtMs < at-window {
				continue
			}
			code := strings.ToUpper(item.Code)
			if existing := latest[code]; existing == nil ||
				item.MeasuredAtMs > existing.MeasuredAtMs {
				latest[code] = item
			}
		}
		if hasEarlyWarningInputs(latest) || len(items) < int(pageSize) {
			break scan
		}
	}
	total, components := earlyWarningScore(latest)
	risk := "LOW"
	switch {
	case total >= 7:
		risk = "CRITICAL"
	case total >= 5:
		risk = "HIGH"
	case total >= 3:
		risk = "MODERATE"
	}
	raw, _ := json.Marshal(components)
	taskID := ""
	if risk == "HIGH" || risk == "CRITICAL" {
		data, _ := json.Marshal(map[string]any{
			"early_warning_score": total, "risk_level": risk,
			"components": components, "evaluated_at_ms": at,
		})
		_, recordErr := s.RecordInpatientObservation(
			ctx, &mra.RecordInpatientObservationReq{
				EncounterNo: req.EncounterNo, Category: "SCREEN",
				Code: "EARLY_WARNING_SCORE", NumericValue: float64(total),
				HasNumericValue: true, Unit: "score", MeasuredAtMs: at,
				Abnormal: true, RiskLevel: risk, DataJson: string(data),
				RequestId: req.RequestId + ":ews", DoctorId: req.DoctorId,
			})
		if recordErr != nil {
			return nil, recordErr
		}
		if finder, ok := s.organization.(interface {
			FindNursingTaskByRequest(
				context.Context, string,
			) (*mra.NursingTaskDTO, error)
		}); ok {
			task, findErr := finder.FindNursingTaskByRequest(
				ctx, req.RequestId+":ews:observation",
			)
			if findErr != nil {
				return nil, findErr
			}
			taskID = task.TaskId
		}
	}
	return &mra.CalculateInpatientEarlyWarningScoreResp{
		Base: errno.OkBaseResp(), TotalScore: int32(total),
		RiskLevel: risk, ComponentsJson: string(raw), TaskId: taskID,
	}, nil
}

func hasEarlyWarningInputs(latest map[string]*mra.InpatientObservationDTO) bool {
	for _, code := range []string{
		"TEMPERATURE_C", "HEART_RATE", "RESPIRATORY_RATE", "SPO2", "SBP",
	} {
		if latest[code] == nil {
			return false
		}
	}
	return true
}

func earlyWarningScore(
	latest map[string]*mra.InpatientObservationDTO,
) (int, map[string]any) {
	components := map[string]any{}
	total := 0
	for _, spec := range []struct {
		code  string
		score func(float64) int
	}{
		{"TEMPERATURE_C", func(v float64) int {
			switch {
			case v < 35 || v >= 39:
				return 3
			case v < 36 || v >= 38:
				return 1
			default:
				return 0
			}
		}},
		{"HEART_RATE", func(v float64) int {
			switch {
			case v < 40 || v > 130:
				return 3
			case v < 50 || v > 110:
				return 2
			case v > 90:
				return 1
			default:
				return 0
			}
		}},
		{"RESPIRATORY_RATE", func(v float64) int {
			switch {
			case v <= 8 || v >= 25:
				return 3
			case v >= 21:
				return 2
			case v <= 11:
				return 1
			default:
				return 0
			}
		}},
		{"SPO2", func(v float64) int {
			switch {
			case v <= 91:
				return 3
			case v <= 93:
				return 2
			case v <= 95:
				return 1
			default:
				return 0
			}
		}},
		{"SBP", func(v float64) int {
			switch {
			case v <= 90 || v >= 220:
				return 3
			case v <= 100:
				return 2
			case v <= 110:
				return 1
			default:
				return 0
			}
		}},
	} {
		item := latest[spec.code]
		if item == nil {
			continue
		}
		score := spec.score(item.NumericValue)
		total += score
		components[spec.code] = map[string]any{
			"value": item.NumericValue, "score": score,
			"measured_at_ms": item.MeasuredAtMs,
		}
	}
	return total, components
}
