package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var homepageEditableFields = []string{
	"display_name", "gender", "admission_diagnosis", "department", "ward_id",
	"attending_doctor_id", "admitted_at_ms", "discharged_at_ms", "outcome",
	"surgery", "procedures", "prescriptions", "expenses",
}

func (s *Service) GetHomepage(
	ctx context.Context, req *mra.GetHomepageReq,
) (*mra.GetHomepageResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	homepage, err := s.standards.GetHomepage(ctx, req.EncounterNo, req.DoctorId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "HOMEPAGE_READ", "homepage", req.EncounterNo); err != nil {
		return nil, err
	}
	return &mra.GetHomepageResp{Base: errno.OkBaseResp(), Homepage: homepage}, nil
}

func (s *Service) RefreshHomepage(
	ctx context.Context, req *mra.RefreshHomepageReq,
) (*mra.RefreshHomepageResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid homepage refresh")
	}
	homepage, err := s.standards.RefreshHomepage(
		ctx, req.EncounterNo, strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId, "HOMEPAGE_REFRESH",
	)
	if err != nil {
		return nil, err
	}
	return &mra.RefreshHomepageResp{Base: errno.OkBaseResp(), Homepage: homepage}, nil
}

func (s *Service) UpdateHomepage(
	ctx context.Context, req *mra.UpdateHomepageReq,
) (*mra.UpdateHomepageResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		req.ExpectedVersion <= 0 ||
		len(req.ChangedFields) == 0 ||
		len(req.ChangedFields) > len(homepageEditableFields) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid homepage update")
	}
	seen := map[string]struct{}{}
	for _, field := range req.ChangedFields {
		if !slices.Contains(homepageEditableFields, field) {
			return nil, errno.ErrInvalidParam.WithMsg("field is not editable")
		}
		if _, duplicate := seen[field]; duplicate {
			return nil, errno.ErrInvalidParam.WithMsg("duplicate homepage field")
		}
		seen[field] = struct{}{}
		if _, exists := req.Fields[field]; !exists {
			return nil, errno.ErrInvalidParam.WithMsg("changed field value is required")
		}
		if value := req.Fields[field]; utf8.RuneCountInString(value) > 2000 {
			return nil, errno.ErrInvalidParam.WithMsg("homepage field too long")
		}
		state, stateProvided := req.FieldStates[field]
		if !stateProvided || state == "" || !slices.Contains(
			[]string{"AVAILABLE", "AUTO_FILLED", "MANUAL", "MANUAL_IMPORT", "MISSING", "CONFLICT"},
			state,
		) {
			return nil, errno.ErrInvalidParam.WithMsg("invalid homepage field state")
		}
		if slices.Contains([]string{"surgery", "procedures", "prescriptions", "expenses"}, field) &&
			state != "MANUAL_IMPORT" && state != "MISSING" && state != "" {
			return nil, errno.ErrInvalidParam.WithMsg("unconnected external data requires manual import or missing state")
		}
	}
	homepage, err := s.standards.UpdateHomepage(
		ctx,
		&mra.HomepageDTO{
			EncounterNo: req.EncounterNo, Fields: req.Fields, FieldStates: req.FieldStates,
		},
		req.ExpectedVersion, slices.Clone(req.ChangedFields),
		strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.UpdateHomepageResp{Base: errno.OkBaseResp(), Homepage: homepage}, nil
}

func (s *Service) ConfirmHomepage(
	ctx context.Context, req *mra.ConfirmHomepageReq,
) (*mra.ConfirmHomepageResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.PrimaryDiagnosis, 1000) ||
		len(req.Diagnoses) == 0 ||
		len(req.Diagnoses) > 100 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid homepage confirmation")
	}
	diagnoses := cleanList(req.Diagnoses)
	if len(diagnoses) != len(req.Diagnoses) {
		return nil, errno.ErrInvalidParam.WithMsg("diagnoses must be unique and non-empty")
	}
	homepage, err := s.standards.ConfirmHomepage(
		ctx, req.EncounterNo, req.ExpectedVersion, strings.TrimSpace(req.PrimaryDiagnosis),
		diagnoses, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	if err := s.startAutomaticQualityRun(
		ctx, req.EncounterNo, "", req.DoctorId, "homepage-confirm:"+req.RequestId,
	); err != nil {
		return nil, err
	}
	return &mra.ConfirmHomepageResp{Base: errno.OkBaseResp(), Homepage: homepage}, nil
}

func (s *Service) ImportStandardPackage(
	ctx context.Context, req *mra.ImportStandardPackageReq,
) (*mra.ImportStandardPackageResp, error) {
	if req == nil ||
		req.DoctorId != "TECH_ADMIN" ||
		!slices.Contains(
			[]string{"ICD10", "TERMINOLOGY", "TEMPLATE", "QC_RULE", "CLINICAL_RULE"},
			req.PackageKind,
		) ||
		!validText(req.Name, 128) ||
		!validText(req.Version, 64) ||
		!validText(req.Source, 256) ||
		utf8.RuneCountInString(req.ContentJson) == 0 ||
		utf8.RuneCountInString(req.ContentJson) > 1_000_000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		!json.Valid([]byte(req.ContentJson)) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid standard package")
	}
	item := &mra.StandardPackageDTO{
		PackageId: s.id("PKG_"), PackageKind: req.PackageKind,
		Name: strings.TrimSpace(req.Name), Version: strings.TrimSpace(req.Version),
		Source: strings.TrimSpace(req.Source), Demo: req.Demo,
	}
	result, err := s.standards.ImportStandardPackage(
		ctx, item, strings.TrimSpace(req.ContentJson), req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ImportStandardPackageResp{Base: errno.OkBaseResp(), Package: result}, nil
}

func (s *Service) ListStandardPackages(
	ctx context.Context, req *mra.ListStandardPackagesReq,
) (*mra.ListStandardPackagesResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.PackageKind != "" && !slices.Contains(
			[]string{"ICD10", "TERMINOLOGY", "TEMPLATE", "QC_RULE", "CLINICAL_RULE"},
			req.PackageKind,
		)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.standards.ListStandardPackages(
		ctx, req.PackageKind, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "STANDARD_PACKAGE_LIST", "standard_package", "list"); err != nil {
		return nil, err
	}
	return &mra.ListStandardPackagesResp{Base: errno.OkBaseResp(), Packages: items}, nil
}

func (s *Service) SuggestTerminology(
	ctx context.Context, req *mra.SuggestTerminologyReq,
) (*mra.SuggestTerminologyResp, error) {
	if req == nil ||
		!validText(req.Term, 256) ||
		utf8.RuneCountInString(req.CatalogVersion) > 64 ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	matches, err := s.standards.SuggestTerminology(
		ctx, strings.TrimSpace(req.Term), strings.TrimSpace(req.CatalogVersion),
		normalizedLimit(req.Limit),
	)
	if err != nil {
		return nil, err
	}
	return &mra.SuggestTerminologyResp{
		Base: errno.OkBaseResp(), Matches: matches,
	}, nil
}

func (s *Service) SuggestIcdMappings(
	ctx context.Context, req *mra.SuggestIcdMappingsReq,
) (*mra.SuggestIcdMappingsResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.Diagnosis, 1000) ||
		!slices.Contains([]string{"PRIMARY", "OTHER"}, req.DiagnosisRole) ||
		utf8.RuneCountInString(req.CatalogVersion) > 64 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid ICD suggestion request")
	}
	items, err := s.standards.SuggestIcdMappings(
		ctx, req.EncounterNo, strings.TrimSpace(req.Diagnosis),
		req.DiagnosisRole, strings.TrimSpace(req.CatalogVersion),
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.SuggestIcdMappingsResp{Base: errno.OkBaseResp(), Suggestions: items}, nil
}

func (s *Service) ConfirmIcdMapping(
	ctx context.Context, req *mra.ConfirmIcdMappingReq,
) (*mra.ConfirmIcdMappingResp, error) {
	if req == nil ||
		!validText(req.MappingId, 64) ||
		!validText(req.Code, 64) ||
		utf8.RuneCountInString(req.CatalogVersion) > 64 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid ICD confirmation")
	}
	item, err := s.standards.ConfirmIcdMapping(
		ctx, req.MappingId, strings.TrimSpace(req.Code),
		strings.TrimSpace(req.CatalogVersion), strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ConfirmIcdMappingResp{Base: errno.OkBaseResp(), Mapping: item}, nil
}
