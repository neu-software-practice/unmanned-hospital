package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent/medicalrecordagentservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type agentRPCStub struct {
	medicalrecordagentservice.Client
	createTask *mra.CreateTaskReq
	actorID    string
	actorRole  string
}

func (s *agentRPCStub) CreateTask(
	ctx context.Context, req *mra.CreateTaskReq, _ ...callopt.Option,
) (*mra.CreateTaskResp, error) {
	copy := *req
	s.createTask = &copy
	s.actorID, _ = metainfo.GetPersistentValue(ctx, "x-medicalrecordagent-actor-id")
	s.actorRole, _ = metainfo.GetPersistentValue(ctx, "x-medicalrecordagent-actor-role")
	return &mra.CreateTaskResp{
		Base: errno.OkBaseResp(), Task: &mra.TaskDTO{TaskId: "TASK-1"},
	}, nil
}

func TestPublicAgentTaskRouteReplacesClientActorWithVerifiedJWTIdentity(t *testing.T) {
	stub := &agentRPCStub{}
	g, _, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "agent-gateway-test", AdminToken: "admin-test",
		MediaDir: t.TempDir(), RateLimitBurst: 100,
	})
	g.clients.MedicalRecordAgent = stub
	h := g.Public(":8080")
	token, err := g.sign(rolePatient, "P1")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"actor":{"actor_id":"P2","role":"ADMIN"},` +
		`"task_kind":"PATIENT_INPATIENT_SUMMARY","patient_id":"P2",` +
		`"goal":"总结我的住院资料"}`
	resp := send(h, "POST", "/v1/medical-record-assistant/tasks", token, body)
	if resp.Code != 200 {
		t.Fatalf("HTTP %d body=%s", resp.Code, resp.Body.String())
	}
	if stub.createTask == nil ||
		stub.createTask.Actor == nil ||
		stub.createTask.Actor.ActorId != "P1" ||
		stub.createTask.Actor.Role != rolePatient ||
		stub.createTask.PatientId != "P1" {
		t.Fatalf("mapped task request=%+v", stub.createTask)
	}
	if stub.actorID != "P1" || stub.actorRole != rolePatient {
		t.Fatalf("metadata actor id=%q role=%q", stub.actorID, stub.actorRole)
	}
	if stub.createTask == nil {
		var decoded struct {
			Data struct {
				Task struct {
					TaskID string `json:"task_id"`
				} `json:"task"`
			} `json:"data"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &decoded); err != nil ||
			decoded.Data.Task.TaskID != "TASK-1" {
			t.Fatalf("response body=%s err=%v", resp.Body.String(), err)
		}
	}
	if !strings.Contains(resp.Body.String(), `"task_id":"TASK-1"`) {
		t.Fatalf("response body=%s", resp.Body.String())
	}
}

func TestAdminAgentAuthorizationRequiresExplicitAdminActorID(t *testing.T) {
	stub := &agentRPCStub{}
	g, _, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "agent-gateway-test", AdminToken: "admin-test",
		MediaDir: t.TempDir(), RateLimitBurst: 100,
	})
	g.clients.MedicalRecordAgent = stub
	h := g.Admin(":8090")
	body := `{"function_kind":"NURSING_TASK_DISPATCH","hospital_id":"H1",` +
		`"department_id":"D1","ward_id":"WARD-1","nurse_station_id":"NS-1",` +
		`"assigned_staff_id":"NURSE-1","responsible_department":"D1",` +
		`"max_actions_per_batch":2,"request_id":"request-1"}`
	missing := ut.PerformRequest(h.Engine, "POST",
		"/admin/medical-record-assistant/continuous-authorizations",
		&ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Authorization", Value: "Bearer admin-test"},
		ut.Header{Key: "X-Request-ID", Value: "request-1"})
	if missing.Code != 401 {
		t.Fatalf("missing admin actor HTTP %d body=%s", missing.Code, missing.Body.String())
	}
}
