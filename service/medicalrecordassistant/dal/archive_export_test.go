package dal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestHomepageProjectsIntoConfirmedDocument(t *testing.T) {
	document, err := homepageDocumentDTO(homepageRow{
		EncounterNo:      "ENC_HOME",
		Version:          3,
		Status:           "CONFIRMED",
		FieldsJSON:       []byte(`{"department":"内科"}`),
		FieldStatesJSON:  []byte(`{"department":"AVAILABLE"}`),
		FieldUpdatedJSON: []byte(`{"department":100}`),
		DiagnosesJSON:    []byte(`["肺炎"]`),
		PrimaryDiagnosis: "肺炎",
		ConfirmedBy:      "DOC_1",
		ConfirmedAtMs:    200,
		GeneratedAtMs:    100,
		UpdatedAtMs:      200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.DocumentId != "HOME_ENC_HOME" || document.DocType != "HOMEPAGE" ||
		document.Status != "CONFIRMED" || document.Current == nil ||
		!document.Current.Signed || document.Current.Sections["department"] != "内科" {
		t.Fatalf("homepage document projection=%+v", document)
	}
}

func TestHomepageVersionProjectsFieldsAndSignature(t *testing.T) {
	item := &mra.DocumentVersionDTO{
		VersionId: "HOME_ENC_HOME_V3", DocumentId: "HOME_ENC_HOME",
		VersionNo: 3, Sections: map[string]string{},
	}
	projectHomepageVersion(item, `{"encounter_no":"ENC_HOME","version":3,"status":"CONFIRMED",
 "fields":{"outcome":"好转"},"diagnoses":["肺炎","高血压"],"primary_diagnosis":"肺炎",
 "confirmed_by":"DOC_1","confirmed_at_ms":200}`)
	if !item.Signed || item.Signature == nil || item.Signature.SignerId != "DOC_1" ||
		item.Sections["outcome"] != "好转" ||
		item.Sections["primary_diagnosis"] != "肺炎" ||
		item.Sections["diagnoses"] != "肺炎；高血压" {
		t.Fatalf("projected homepage version=%+v", item)
	}
}

func TestExportArtifactProducesHashedPdfAndExplicitDemoNotice(t *testing.T) {
	manifest := map[string]any{
		"encounter_no": "ENC_001", "snapshot_hash": strings.Repeat("a", 64),
	}
	raw, _ := json.Marshal(manifest)
	snapshot := `{
		"encounter":{"patient_id":"P_001"},
		"documents":[{"doc_type":"DISCHARGE_SUMMARY","title":"出院小结","status":"SIGNED","current":{
			"version_no":2,"sections":{"diagnosis":"高血压"},"narrative":"",
			"signature":{"signer_id":"DOC_1","signed_at_ms":1700000000000}
		}}],
		"homepage":{"version":1,"status":"CONFIRMED","fields":{"outcome":"好转"},"diagnoses":["高血压"]}
	}`
	content, name, contentType, err := buildExportArtifact("PDF", raw, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if name != "ENC_001.pdf" || contentType != "application/pdf" ||
		!bytes.HasPrefix(content, []byte("%PDF-1.4")) ||
		!containsPDFText(content, "has not been certified") ||
		!containsPDFText(content, "高血压") ||
		!containsPDFText(content, "出院小结") ||
		!containsPDFText(content, "HOMEPAGE v1 CONFIRMED") ||
		!containsPDFText(content, "好转") {
		t.Fatalf("pdf export name=%q type=%q content=%q", name, contentType, content)
	}
	if !bytes.HasSuffix(content, []byte("%%EOF\n")) {
		t.Fatalf("PDF is not complete")
	}
	again, _, _, err := buildExportArtifact("PDF", raw, snapshot)
	if err != nil || !bytes.Equal(content, again) {
		t.Fatalf("archive export is not deterministic: err=%v", err)
	}
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); len(got) != 64 {
		t.Fatalf("hash length = %d", len(got))
	}
}

func containsPDFText(content []byte, text string) bool {
	encoded := pdfUnicodeText(text)
	encoded = strings.TrimPrefix(encoded, "<FEFF")
	encoded = strings.TrimSuffix(encoded, ">")
	return bytes.Contains(content, []byte(encoded))
}

func TestExportArtifactKeepsMissingPackageDataInsteadOfInventingFields(t *testing.T) {
	snapshot := `{"homepage":{"fields":{"surgery":"","field_states":{"surgery":"NOT_CONNECTED"}}}}`
	content, name, contentType, err := buildExportArtifact(
		"STANDARD_PACKAGE",
		[]byte(`{"encounter_no":"ENC_002"}`),
		snapshot,
	)
	if err != nil {
		t.Fatal(err)
	}
	if name != "ENC_002.standard-package.json" || contentType != "application/json" ||
		string(content) != snapshot ||
		!strings.Contains(string(content), "NOT_CONNECTED") {
		t.Fatalf("package export name=%q type=%q content=%s", name, contentType, content)
	}
}
