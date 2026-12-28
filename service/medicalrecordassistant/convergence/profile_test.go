package convergence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestParseProfile(t *testing.T) {
	tests := []struct {
		raw  string
		want Profile
		ok   bool
	}{
		{raw: "", want: ProfileDemo, ok: true},
		{raw: "demo", want: ProfileDemo, ok: true},
		{raw: " FULL ", want: ProfileFull, ok: true},
		{raw: "unknown", ok: false},
	}
	for _, test := range tests {
		got, ok := ParseProfile(test.raw)
		if got != test.want || ok != test.ok {
			t.Fatalf("ParseProfile(%q) = %q, %v; want %q, %v", test.raw, got, ok, test.want, test.ok)
		}
	}
}

func TestDemoHidesOptionalInpatientGroups(t *testing.T) {
	policy := New(ProfileDemo)
	tests := []struct {
		request any
		group   Group
	}{
		{request: &mra.ReservePreAdmissionBedReq{}, group: GroupPreAdmissionBedFlow},
		{request: &mra.CreateNurseStationReq{}, group: GroupOrganizationStaffing},
		{request: &mra.CreateQualityRunReq{}, group: GroupDocumentGovernance},
		{request: &mra.CreateAutomaticInpatientChargeReq{}, group: GroupAdvancedBilling},
		{request: &mra.SearchArchivesReq{}, group: GroupArchiveAnalytics},
		{request: &mra.CreateInpatientMDTReq{}, group: GroupSpecialtyAuxiliary},
	}
	for _, test := range tests {
		group, hidden := policy.DisabledRequest(test.request)
		if !hidden || group != test.group {
			t.Fatalf("DisabledRequest(%T) = %q, %v; want %q, true", test.request, group, hidden, test.group)
		}
		if _, hidden := New(ProfileFull).DisabledRequest(test.request); hidden {
			t.Fatalf("Full profile hides %T", test.request)
		}
	}
}

func TestDemoKeepsCoreAndCrossServiceRequests(t *testing.T) {
	policy := New(ProfileDemo)
	requests := []any{
		&mra.CreateImportCandidateReq{},
		&mra.AcceptImportCandidateReq{},
		&mra.CreatePreAdmissionReq{},
		&mra.AdmitPreAdmissionReq{},
		&mra.CreateInpatientRecordReq{},
		&mra.TransitionInpatientRecordReq{},
		&mra.DispenseInpatientMedicationReq{},
		&mra.ReturnInpatientMedicationReq{},
		&mra.CreateInpatientSettlementReq{},
		&mra.RefundInpatientBillingOrderReq{},
		&mra.CreateDocumentDraftReq{},
		&mra.CreateDocumentGenerationTaskReq{},
		&mra.CreateArchiveReq{},
		&mra.CreateExportTaskReq{},
		&mra.GetPatientInpatientPortalReq{},
	}
	for _, request := range requests {
		if group, hidden := policy.DisabledRequest(request); hidden {
			t.Fatalf("demo hides protected boundary request %T in %q", request, group)
		}
	}
}

func TestDemoDoesNotGovernIndependentAgent(t *testing.T) {
	requests := []any{
		&mra.AgentCapabilityReq{},
		&mra.ListAgentCapabilitiesReq{},
		&mra.CreateAgentGovernanceReq{},
		&mra.DecideAgentGovernanceApprovalReq{},
	}
	policy := New(ProfileDemo)
	for _, request := range requests {
		if group, hidden := policy.DisabledRequest(request); hidden {
			t.Fatalf("demo unexpectedly hides independent agent request %T in %q", request, group)
		}
	}
}

func TestDemoBackgroundWorkers(t *testing.T) {
	policy := New(ProfileDemo)
	for _, worker := range []string{"quality-ai", "automatic-billing", "consultation-escalation"} {
		if policy.AllowsBackground(worker) {
			t.Fatalf("demo enables hidden worker %q", worker)
		}
	}
	for _, worker := range []string{"document-generation", "export", "lifecycle", "outbox"} {
		if !policy.AllowsBackground(worker) {
			t.Fatalf("demo disables core worker %q", worker)
		}
	}
}

func TestHiddenGroupsAreStable(t *testing.T) {
	groups := make([]Group, 0, len(hiddenByGroup))
	for group := range hiddenByGroup {
		groups = append(groups, group)
	}
	slices.Sort(groups)
	want := []Group{
		GroupAdvancedBilling,
		GroupArchiveAnalytics,
		GroupDocumentGovernance,
		GroupOrganizationStaffing,
		GroupPreAdmissionBedFlow,
		GroupSpecialtyAuxiliary,
	}
	if !slices.Equal(groups, want) {
		t.Fatalf("hidden groups = %v; want %v", groups, want)
	}
}

func TestPolicyRequestNamesMatchGeneratedContract(t *testing.T) {
	path := filepath.Join(
		"..", "..", "..", "kitex_gen", "medicalrecordassistant",
		"medicalrecordassistant.go",
	)
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read generated contract: %v", err)
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
	if err != nil {
		t.Fatalf("parse generated contract: %v", err)
	}
	known := make(map[string]struct{})
	for _, declaration := range parsed.Decls {
		generic, ok := declaration.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range generic.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if ok && typeSpec.Name.Name != "" {
				known[typeSpec.Name.Name] = struct{}{}
			}
		}
	}
	for name := range hiddenRequests {
		if _, ok := known[name+"Req"]; !ok {
			t.Errorf("hidden request %q has no generated %sReq type", name, name)
		}
	}
	for name := range protectedBridgeRequests {
		if _, ok := known[name+"Req"]; !ok {
			t.Errorf("protected request %q has no generated %sReq type", name, name)
		}
	}
}

func TestEveryHiddenRequestPassesThroughConvergenceAwareHandlerDispatch(t *testing.T) {
	path := filepath.Join("..", "handler", "handler.go")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read inpatient handler: %v", err)
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
	if err != nil {
		t.Fatalf("parse inpatient handler: %v", err)
	}
	handlers := make(map[string]*ast.BlockStmt)
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Recv == nil || function.Body == nil || len(function.Recv.List) == 0 {
			continue
		}
		pointer, ok := function.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		receiver, ok := pointer.X.(*ast.Ident)
		if !ok || receiver.Name != "Handler" {
			continue
		}
		handlers[function.Name.Name] = function.Body
	}
	for request := range hiddenRequests {
		body, ok := handlers[request]
		if !ok {
			t.Errorf("hidden request %q has no inpatient handler method", request)
			continue
		}
		usesDispatch := false
		ast.Inspect(body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			identifier, ok := call.Fun.(*ast.Ident)
			if ok && strings.HasPrefix(identifier.Name, "dispatch") {
				usesDispatch = true
				return false
			}
			return true
		})
		if !usesDispatch {
			t.Errorf("hidden request %q bypasses convergence-aware dispatch", request)
		}
	}
}
