package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type imageStore struct{}

func (imageStore) LoadImage(context.Context, string) (string, []byte, error) {
	return "image/png", []byte("mock"), nil
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestModelToolsAndImages(t *testing.T) {
	var requests []string
	calls := []openaicompat.Call{
		{Name: "evaluate_doctor_match", Arguments: `{"triage_department":"科室","triage_summary":"说明","matches":[{"doctor_id":"D","specialty_score":80,"match_reason":"匹配"}]}`},
		{Name: "ask_patient", Arguments: `{"question":"追问"}`},
		{Name: "ready_to_prescribe", Arguments: `{"drug_names":["氯雷他定片"]}`},
		{Name: "advise_exam", Arguments: `{"preliminary_judgment":"初步","suggested_exams":["检查"],"advice":"建议"}`},
		{Name: "unknown", Arguments: "{}"},
	}
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret" || r.Method != "POST" {
			t.Fatal("invalid HTTP request")
		}
		raw, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		requests = append(requests, string(raw))
		var toolCalls []schema
		if len(calls) > 0 {
			toolCalls = append(toolCalls, schema{"function": calls[0]})
			calls = calls[1:]
		}
		response, _ := json.Marshal(schema{"choices": []schema{{"message": schema{"tool_calls": toolCalls}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(response)))}, nil
	})}
	m := Model{Media: imageStore{}, Client: openaicompat.Client{HTTP: client, Key: "secret", Model: "mock", BaseURL: "https://offline.invalid/v1/"}}
	ctx := t.Context()
	ranks, e := m.Evaluate(ctx, "主诉", []string{"IMG_1"}, []Candidate{{ID: "D"}})
	if e != nil || ranks.Matches[0].Score != 80 || !strings.Contains(requests[0], "data:image/png;base64,bW9jaw==") || hasTool(t, requests[0], "ask_patient") {
		t.Fatal(ranks, e)
	}
	in := Input{
		Remaining: 1,
		Record:    json.RawMessage(`{"past_visits":[{"diagnosis":"过往诊断"}]}`),
		Messages:  []Message{{Role: "patient", MediaIDs: []string{"IMG_1"}}},
		MediaIDs:  []string{"IMG_1"},
	}
	d, e := m.Step(ctx, in)
	if e != nil || d.Kind != KindAsk || d.Question != "追问" || !strings.Contains(requests[1], "过往诊断") || !strings.Contains(requests[1], "data:image/png") || !strings.Contains(requests[1], "阿莫西林胶囊") {
		t.Fatal(d, e)
	}
	in.Remaining = 0
	d, e = m.Step(ctx, in)
	if e != nil || d.Kind != KindQuery || d.DrugNames[0] != "氯雷他定片" || hasTool(t, requests[2], "ask_patient") || !hasTool(t, requests[2], "ready_to_prescribe") {
		t.Fatal(d, e)
	}
	in.Feedback = "库存不足"
	in.Drugs = []DrugSpec{{DrugID: 2}}
	in.DrugsVerified = true
	in.DrugQueryUsed = true
	d, e = m.Step(ctx, in)
	if hasTool(t, requests[3], "ready_to_prescribe") || !hasTool(t, requests[3], "prescribe") || strings.Contains(requests[3], "DrugQueryUsed") || strings.Contains(requests[3], "DrugsVerified") {
		t.Fatal("stock feedback must not enable a second query or expose internal state")
	}
	if e != nil || d.Kind != KindAdviseExam || d.ExamAdvice.SuggestedExams[0] != "检查" {
		t.Fatal(d, e)
	}
	for range 2 {
		if _, e = m.Step(ctx, in); e == nil {
			t.Fatal("unexpected or absent tool accepted")
		}
	}
}

func hasTool(t *testing.T, request, name string) bool {
	t.Helper()
	var req struct {
		Tools []struct{ Function struct{ Name string } }
	}
	if err := json.Unmarshal([]byte(request), &req); err != nil {
		t.Fatal(err)
	}
	for _, tool := range req.Tools {
		if tool.Function.Name == name {
			return true
		}
	}
	return false
}

func mockModelWithCall(call openaicompat.Call) Model {
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		response, _ := json.Marshal(schema{
			"choices": []schema{{"message": schema{"tool_calls": []schema{{"function": call}}}}},
		})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(response)))}, nil
	})}
	return Model{
		Media:  imageStore{},
		Client: openaicompat.Client{HTTP: client, Key: "secret", Model: "mock", BaseURL: "https://offline.invalid/v1"},
	}
}

func TestModelInvalidToolOutputWrapping(t *testing.T) {
	ctx := t.Context()
	stepCases := []struct {
		name       string
		call       openaicompat.Call
		wantSubstr string
	}{
		{
			name:       "unexpected tool name",
			call:       openaicompat.Call{Name: "unknown_tool", Arguments: `{}`},
			wantSubstr: "unexpected consult tool",
		},
		{
			name:       "malformed json syntax",
			call:       openaicompat.Call{Name: "ask_patient", Arguments: `{"question":`},
			wantSubstr: "invalid tool arguments",
		},
		{
			name:       "json type mismatch on ask_patient",
			call:       openaicompat.Call{Name: "ask_patient", Arguments: `{"question":123}`},
			wantSubstr: "decode ask_patient arguments",
		},
		{
			name:       "json type mismatch on prescribe",
			call:       openaicompat.Call{Name: "prescribe", Arguments: `{"rx_items":"not-an-array"}`},
			wantSubstr: "decode prescribe arguments",
		},
	}
	for _, tc := range stepCases {
		t.Run("Step/"+tc.name, func(t *testing.T) {
			m := mockModelWithCall(tc.call)
			_, err := m.Step(ctx, Input{Remaining: 1})
			if !errors.Is(err, openaicompat.ErrInvalidToolOutput) {
				t.Fatalf("expected ErrInvalidToolOutput, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
			}
		})
	}

	evalCases := []struct {
		name       string
		call       openaicompat.Call
		wantSubstr string
	}{
		{
			name:       "unexpected tool name",
			call:       openaicompat.Call{Name: "ask_patient", Arguments: `{"question":"追问"}`},
			wantSubstr: "unexpected triage tool",
		},
		{
			name:       "malformed json syntax",
			call:       openaicompat.Call{Name: "evaluate_doctor_match", Arguments: `{"matches":[`},
			wantSubstr: "invalid tool arguments",
		},
		{
			name:       "json type mismatch on evaluate_doctor_match",
			call:       openaicompat.Call{Name: "evaluate_doctor_match", Arguments: `{"matches":"not-an-array"}`},
			wantSubstr: "decode triage arguments",
		},
	}
	for _, tc := range evalCases {
		t.Run("Evaluate/"+tc.name, func(t *testing.T) {
			m := mockModelWithCall(tc.call)
			_, err := m.Evaluate(ctx, "头痛", nil, []Candidate{{ID: "D1"}})
			if !errors.Is(err, openaicompat.ErrInvalidToolOutput) {
				t.Fatalf("expected ErrInvalidToolOutput, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
			}
		})
	}
}

func TestModelNilMediaReader(t *testing.T) {
	ctx := t.Context()
	httpCalled := false
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		httpCalled = true
		return nil, errors.New("unexpected http call")
	})}
	m := Model{
		Media:  nil,
		Client: openaicompat.Client{HTTP: client, Key: "secret", Model: "mock", BaseURL: "https://offline.invalid/v1"},
	}
	if _, err := m.Step(ctx, Input{Remaining: 1, MediaIDs: []string{"IMG_1"}}); err == nil || !strings.Contains(err.Error(), "media reader not configured") {
		t.Fatalf("Step with nil Media expected media reader error, got %v", err)
	}
	if _, err := m.Evaluate(ctx, "皮疹", []string{"IMG_1"}, []Candidate{{ID: "D1"}}); err == nil || !strings.Contains(err.Error(), "media reader not configured") {
		t.Fatalf("Evaluate with nil Media expected media reader error, got %v", err)
	}
	if httpCalled {
		t.Fatal("expected nil Media guard to fail before HTTP request")
	}
}

func TestEvaluateExpandsEquivalentDoctors(t *testing.T) {
	doctors := []Candidate{
		{ID: "A", Department: "内科", Specialties: []string{"呼吸"}},
		{ID: "B", Department: "内科", Specialties: []string{"消化"}},
		{ID: "C", Department: "内科", Specialties: []string{"呼吸"}},
		{ID: "D", Department: "儿科", Specialties: []string{"呼吸"}},
	}
	m := mockModelWithCall(openaicompat.Call{Name: "evaluate_doctor_match", Arguments: `{"matches":[
		{"doctor_id":"D","specialty_score":50,"match_reason":"儿科"},
		{"doctor_id":"A","specialty_score":90,"match_reason":"呼吸"},
		{"doctor_id":"B","specialty_score":10,"match_reason":"消化"}]}`})
	r, err := m.Evaluate(t.Context(), "咳嗽", nil, doctors)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"A": 90, "B": 10, "C": 90, "D": 50}
	for _, match := range r.Matches {
		if want[match.ID] != match.Score || match.Reason == "" {
			t.Fatalf("unexpected match: %+v", match)
		}
		delete(want, match.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing matches: %v", want)
	}
}
