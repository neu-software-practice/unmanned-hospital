package gateway

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func TestNavigationTranscriptionKeepsItsOwnUpstreamAndMultipart(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/ai-triage/navigation/transcriptions" || r.URL.RawQuery != "" || r.Header.Get("X-Patient-Id") != "P10001" ||
			r.Header.Get("X-Internal-Token") != "navigation-only" || r.Header.Get("Authorization") != "" {
			t.Error("navigation speech used an incorrect route or identity")
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		part, err := reader.NextPart()
		if err != nil {
			t.Error(err)
			return
		}
		audio, err := io.ReadAll(part)
		if err != nil || part.FormName() != "file" || string(audio) != "ID3-navigation" {
			t.Error("recording changed while forwarding")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"text":"采血处"}}`)
	}))
	defer upstream.Close()
	t.Setenv("EXAM_SCHEDULING_HTTP_URL", upstream.URL)
	t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", "navigation-only")
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "voice.mp3")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("ID3-navigation"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	response := ut.PerformRequest(h.Engine, http.MethodPost, "/v1/ai-triage/navigation/transcriptions?url=http%3A%2F%2Funtrusted.invalid",
		&ut.Body{Body: bytes.NewReader(body.Bytes()), Len: body.Len()},
		ut.Header{Key: "Authorization", Value: "Bearer " + patient},
		ut.Header{Key: "Content-Type", Value: writer.FormDataContentType()},
		ut.Header{Key: "X-Patient-Id", Value: "forged-patient"},
		ut.Header{Key: "X-Internal-Token", Value: "forged-token"})
	if response.Code != 200 || !strings.Contains(response.Body.String(), "采血处") || calls.Load() != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(h, "POST", "/v1/ai-triage/navigation/transcriptions", patient, `{}`); response.Code != 400 || calls.Load() != 1 {
		t.Fatal("invalid multipart reached navigation upstream")
	}
}
