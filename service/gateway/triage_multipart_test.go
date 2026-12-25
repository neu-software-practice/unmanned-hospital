package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func TestPatientTriageTranscriptionPreservesMultipartBoundary(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		mediaType, parameters, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" || parameters["boundary"] == "" ||
			request.Header.Get("X-Patient-ID") != "P10001" || request.Header.Get("X-Triage-Token") != "internal-test-only" {
			t.Error("multipart request or gateway identity was not preserved")
		}
		reader, err := request.MultipartReader()
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "file" {
			t.Error("uploaded recording field was not forwarded")
		}
		audio, err := io.ReadAll(part)
		if err != nil || string(audio) != "ID3-demo-audio" {
			t.Error("uploaded recording bytes were not forwarded")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"text":"识别文字"}}`)
	}))
	defer upstream.Close()

	gateway, hertz, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only",
	})
	patient, err := gateway.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "recording.mp3")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("ID3-demo-audio"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	response := ut.PerformRequest(hertz.Engine, http.MethodPost, "/v1/ai-triage/transcriptions",
		&ut.Body{Body: bytes.NewReader(body.Bytes()), Len: body.Len()},
		ut.Header{Key: "Authorization", Value: "Bearer " + patient},
		ut.Header{Key: "Content-Type", Value: writer.FormDataContentType()},
	)
	var result struct {
		Code int `json:"code"`
		Data struct {
			Text string `json:"text"`
		} `json:"data"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
		result.Code != 0 || result.Data.Text != "识别文字" || calls.Load() != 1 {
		t.Fatal(response.Code, strings.TrimSpace(response.Body.String()))
	}
}
