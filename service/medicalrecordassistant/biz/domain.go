package biz

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	stateAvailable   = "AVAILABLE"
	stateKnownNone   = "KNOWN_NONE"
	stateNotProvided = "NOT_PROVIDED"

	fieldDisplayName     = "display_name"
	fieldGender          = "gender"
	fieldAge             = "age"
	fieldIdentityNo      = "identity_no"
	fieldContact         = "contact"
	fieldAllergies       = "allergies"
	fieldChronicDiseases = "chronic_diseases"
	fieldPastHistory     = "past_history"
	fieldPersonalHistory = "personal_history"
	fieldFamilyHistory   = "family_history"
	fieldImmunizations   = "immunizations"
	fieldHistorySummary  = "history_summary"

	taskDispatched = "DISPATCHED"
	taskCompleted  = "COMPLETED"
)

var importableFields = []string{
	fieldDisplayName,
	fieldGender,
	fieldAge,
	fieldIdentityNo,
	fieldContact,
	fieldAllergies,
	fieldChronicDiseases,
	fieldPastHistory,
	fieldPersonalHistory,
	fieldFamilyHistory,
	fieldImmunizations,
	fieldHistorySummary,
}

func cloneProfile(in *mra.CaseProfile) *mra.CaseProfile {
	if in == nil {
		return &mra.CaseProfile{}
	}
	out := *in
	out.Allergies = slices.Clone(in.Allergies)
	out.ChronicDiseases = slices.Clone(in.ChronicDiseases)
	out.Immunizations = slices.Clone(in.Immunizations)
	return &out
}

func cloneStates(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func profileField(profile *mra.CaseProfile, field string) (any, bool) {
	if profile == nil {
		profile = &mra.CaseProfile{}
	}
	switch field {
	case fieldDisplayName:
		return profile.DisplayName, true
	case fieldGender:
		return profile.Gender, true
	case fieldAge:
		return profile.Age, true
	case fieldIdentityNo:
		return profile.IdentityNo, true
	case fieldContact:
		return profile.Contact, true
	case fieldAllergies:
		return slices.Clone(profile.Allergies), true
	case fieldChronicDiseases:
		return slices.Clone(profile.ChronicDiseases), true
	case fieldPastHistory:
		return profile.PastHistory, true
	case fieldPersonalHistory:
		return profile.PersonalHistory, true
	case fieldFamilyHistory:
		return profile.FamilyHistory, true
	case fieldImmunizations:
		return slices.Clone(profile.Immunizations), true
	case fieldHistorySummary:
		return profile.HistorySummary, true
	default:
		return nil, false
	}
}

func encodeProfileField(profile *mra.CaseProfile, field string) string {
	v, ok := profileField(profile, field)
	if !ok {
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func setProfileField(profile *mra.CaseProfile, field string, source *mra.CaseProfile, state string) bool {
	if state == stateKnownNone {
		switch field {
		case fieldAllergies:
			profile.Allergies = []string{}
		case fieldChronicDiseases:
			profile.ChronicDiseases = []string{}
		case fieldImmunizations:
			profile.Immunizations = []string{}
		default:
			setTextOrNumberField(profile, field, 0, "")
		}
		return true
	}
	if state != stateAvailable {
		return false
	}
	if profile == nil || source == nil {
		return false
	}
	switch field {
	case fieldDisplayName:
		profile.DisplayName = source.DisplayName
	case fieldGender:
		profile.Gender = source.Gender
	case fieldAge:
		profile.Age = source.Age
	case fieldIdentityNo:
		profile.IdentityNo = source.IdentityNo
	case fieldContact:
		profile.Contact = source.Contact
	case fieldAllergies:
		profile.Allergies = slices.Clone(source.Allergies)
	case fieldChronicDiseases:
		profile.ChronicDiseases = slices.Clone(source.ChronicDiseases)
	case fieldPastHistory:
		profile.PastHistory = source.PastHistory
	case fieldPersonalHistory:
		profile.PersonalHistory = source.PersonalHistory
	case fieldFamilyHistory:
		profile.FamilyHistory = source.FamilyHistory
	case fieldImmunizations:
		profile.Immunizations = slices.Clone(source.Immunizations)
	case fieldHistorySummary:
		profile.HistorySummary = source.HistorySummary
	default:
		return false
	}
	return true
}

func setTextOrNumberField(profile *mra.CaseProfile, field string, age int32, text string) {
	if profile == nil {
		return
	}
	switch field {
	case fieldDisplayName:
		profile.DisplayName = text
	case fieldGender:
		profile.Gender = text
	case fieldAge:
		profile.Age = age
	case fieldIdentityNo:
		profile.IdentityNo = text
	case fieldContact:
		profile.Contact = text
	case fieldPastHistory:
		profile.PastHistory = text
	case fieldPersonalHistory:
		profile.PersonalHistory = text
	case fieldFamilyHistory:
		profile.FamilyHistory = text
	case fieldHistorySummary:
		profile.HistorySummary = text
	}
}

func clearProfileField(profile *mra.CaseProfile, field string) {
	if profile == nil {
		return
	}
	switch field {
	case fieldAllergies:
		profile.Allergies = []string{}
	case fieldChronicDiseases:
		profile.ChronicDiseases = []string{}
	case fieldImmunizations:
		profile.Immunizations = []string{}
	default:
		setTextOrNumberField(profile, field, 0, "")
	}
}

func diffProfileFields(
	current, source *mra.CaseProfile, states map[string]string,
) ([]string, map[string]string) {
	diff := make([]string, 0, len(importableFields))
	values := make(map[string]string, len(importableFields))
	current = cloneProfile(current)
	source = cloneProfile(source)
	for _, field := range importableFields {
		state := states[field]
		if state != stateAvailable && state != stateKnownNone {
			continue
		}
		probe := cloneProfile(current)
		setProfileField(probe, field, source, state)
		if reflect.DeepEqual(profileFieldValue(current, field), profileFieldValue(probe, field)) {
			continue
		}
		diff = append(diff, field)
		values[field] = encodeProfileField(probe, field)
	}
	return diff, values
}

func profileFieldValue(profile *mra.CaseProfile, field string) any {
	v, _ := profileField(profile, field)
	return v
}

func applySelectedImportFields(
	current, source *mra.CaseProfile, states map[string]string, selected []string,
) (*mra.CaseProfile, map[string]string, []string, error) {
	if len(selected) == 0 {
		return nil, nil, nil, errno.ErrInvalidParam.WithMsg("selected_fields is required")
	}
	selected = slices.Clone(selected)
	slices.Sort(selected)
	for i, field := range selected {
		if i > 0 && selected[i-1] == field {
			return nil, nil, nil, errno.ErrInvalidParam.WithMsg("duplicate selected field")
		}
		if !slices.Contains(importableFields, field) {
			return nil, nil, nil, errno.ErrInvalidParam.WithMsg("unsupported case field")
		}
		state := states[field]
		if state != stateAvailable && state != stateKnownNone {
			return nil, nil, nil, errno.ErrInvalidParam.WithMsg("selected field is unavailable")
		}
	}

	next := cloneProfile(current)
	nextStates := cloneStates(states)
	changed := make([]string, 0, len(selected))
	for _, field := range selected {
		state := states[field]
		before := encodeProfileField(next, field)
		if !setProfileField(next, field, source, state) {
			return nil, nil, nil, fmt.Errorf("case field %q cannot be set", field)
		}
		after := encodeProfileField(next, field)
		nextStates[field] = state
		if before != after {
			changed = append(changed, field)
		}
	}
	return next, nextStates, changed, nil
}

func normalizeProfile(profile *mra.CaseProfile, patientID string) *mra.CaseProfile {
	out := cloneProfile(profile)
	out.PatientId = strings.TrimSpace(patientID)
	out.DisplayName = strings.TrimSpace(out.DisplayName)
	out.Gender = strings.ToUpper(strings.TrimSpace(out.Gender))
	if out.Gender == "" {
		out.Gender = "UNKNOWN"
	}
	out.IdentityNo = strings.TrimSpace(out.IdentityNo)
	out.Contact = strings.TrimSpace(out.Contact)
	out.Allergies = cleanList(out.Allergies)
	out.ChronicDiseases = cleanList(out.ChronicDiseases)
	out.Immunizations = cleanList(out.Immunizations)
	return out
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func validateCaseProfile(profile *mra.CaseProfile) error {
	if profile == nil {
		return errno.ErrInvalidParam.WithMsg("profile is required")
	}
	if profile.Age < 0 || profile.Age > 150 {
		return errno.ErrInvalidParam.WithMsg("invalid age")
	}
	for name, value := range map[string]string{
		"display_name": profile.DisplayName,
		"gender":       profile.Gender,
		"identity_no":  profile.IdentityNo,
		"contact":      profile.Contact,
	} {
		if utf8.RuneCountInString(value) > 128 {
			return errno.ErrInvalidParam.WithMsg(name + " too long")
		}
	}
	for _, value := range []string{profile.PastHistory, profile.PersonalHistory, profile.FamilyHistory, profile.HistorySummary} {
		if utf8.RuneCountInString(value) > 4000 {
			return errno.ErrInvalidParam.WithMsg("history field too long")
		}
	}
	return nil
}

func confirmCareTaskStatus(current string) (string, error) {
	switch current {
	case taskDispatched:
		return taskCompleted, nil
	case taskCompleted:
		return taskCompleted, nil
	default:
		return "", errno.ErrInvalidParam.WithMsg("care task is not dispatched")
	}
}

func validateCareTask(req *mra.CreateCareTaskReq) error {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.TaskName, 128) ||
		!validText(req.TaskKind, 64) ||
		!validText(req.SourceId, 64) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		req.DueAtMs <= 0 ||
		!slices.Contains([]string{"LOW", "NORMAL", "HIGH"}, req.Priority) ||
		utf8.RuneCountInString(req.Requirements) > 2000 {
		return errno.ErrInvalidParam.WithMsg("invalid care task")
	}
	return nil
}

func validText(value string, max int) bool {
	value = strings.TrimSpace(value)
	return value != "" && utf8.RuneCountInString(value) <= max
}

func validateBedStatusChange(current, next string) error {
	if !slices.Contains([]string{"AVAILABLE", "DISABLED", "MAINTENANCE"}, next) {
		return errno.ErrInvalidParam.WithMsg("bed status cannot be set manually")
	}
	if !slices.Contains([]string{"AVAILABLE", "DISABLED", "MAINTENANCE"}, current) {
		return errno.ErrInvalidParam.WithMsg("bed must be released by its workflow before manual maintenance")
	}
	return nil
}
