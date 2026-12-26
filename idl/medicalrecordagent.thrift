include "base.thrift"

namespace go medicalrecordagent

struct ActorContext {
    1: string actor_id
    2: string role
    3: string hospital_id
    4: string department_id
    5: string ward_id
    6: string shift_id
    7: string request_id
}

struct CreateTaskReq {
    1: ActorContext actor
    2: string task_kind
    3: string patient_id
    4: string encounter_no
    5: string goal
    6: string idempotency_key
    7: i64 expires_at_ms
    8: string ward_id
    9: string nurse_station_id
    10: i64 from_ms
    11: i64 to_ms
    12: string input_json
}

struct TaskDTO {
    1: string task_id
    2: string task_kind
    3: string state
    4: string goal
    5: string actor_id
    6: string actor_role
    7: string patient_id
    8: string encounter_no
    9: string authorization_id
    10: i64 authorization_version
    11: string plan_hash
    12: string result_json
    13: string result_status
    14: string error_code
    15: bool stop_requested
    16: i64 created_at_ms
    17: i64 updated_at_ms
    18: i64 version
    19: string steps_json
}

struct CreateTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct GetTaskReq {
    1: ActorContext actor
    2: string task_id
}

struct GetTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct ListTasksReq {
    1: ActorContext actor
    2: string state
    3: i32 limit
    4: i32 offset
    5: string authorization_id
    6: string patient_id
    7: string ward_id
    8: string responsible_actor_id
}

struct ListTasksResp {
    1: base.BaseResp base
    2: list<TaskDTO> tasks
}

struct ControlTaskReq {
    1: ActorContext actor
    2: string task_id
    3: string action
    4: string reason
    5: string request_id
}

struct ControlTaskResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct ConfirmL3ActionReq {
    1: ActorContext actor
    2: string task_id
    3: i64 expected_version
    4: string plan_hash
    5: string decision
    6: string reason
    7: string evidence_hash
    8: string request_id
}

struct ConfirmL3ActionResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct EmergencyStopDTO {
    1: string stop_id
    2: string scope_type
    3: string scope_id
    4: string hospital_id
    5: string capability_id
    6: string authorization_id
    7: string task_id
    8: string state
    9: string reason
    10: string set_by
    11: i64 set_at_ms
    12: string cleared_by
    13: i64 cleared_at_ms
    14: string request_id
    15: i64 version
}

struct SetEmergencyStopReq {
    1: ActorContext actor
    2: string scope_type
    3: string scope_id
    4: string hospital_id
    5: string capability_id
    6: string authorization_id
    7: string task_id
    8: string action
    9: string reason
    10: string request_id
}

struct SetEmergencyStopResp {
    1: base.BaseResp base
    2: list<EmergencyStopDTO> stops
    3: list<TaskDTO> affected_tasks
}

struct ExportPilotAuditReq {
    1: ActorContext actor
    2: string governance_id
    3: string hospital_id
    4: string ward_id
    5: string capability_id
    6: i64 from_ms
    7: i64 to_ms
    8: i32 sample_size
}

struct ExportPilotAuditResp {
    1: base.BaseResp base
    2: string export_json
}

struct CompareAgentShadowReq {
    1: ActorContext actor
    2: string task_id
    3: bool human_eligible
    4: string human_fact_hash
    5: string reason
    6: string request_id
}

struct CompareAgentShadowResp {
    1: base.BaseResp base
    2: string task_id
    3: string governance_id
    4: bool shadow_eligible
    5: bool human_eligible
    6: bool matched
    7: string human_fact_hash
    8: i64 compared_at_ms
}

struct CreateAuthorizedActionReq {
    1: ActorContext actor
    2: string authorization_id
    3: i64 expected_authorization_version
    4: string capability_id
    5: string target_type
    6: string target_id
    7: i64 expected_version
    8: string input_json
    9: string goal
    10: string idempotency_key
    11: string request_id
    12: string model_name
    13: string prompt_version
    14: string policy_version
}

struct CreateAuthorizedActionResp {
    1: base.BaseResp base
    2: TaskDTO task
}

struct CreateContinuousAuthorizationReq {
    1: ActorContext actor
    2: string function_kind
    3: string hospital_id
    4: string department_id
    5: string ward_id
    6: string nurse_station_id
    7: string assigned_staff_id
    8: string responsible_department
    9: i32 max_actions_per_batch
    10: i64 valid_from_ms
    11: i64 valid_until_ms
    12: string request_id
    13: list<string> allowed_nurse_station_ids
}

struct ContinuousAuthorizationDTO {
    1: string authorization_id
    2: string function_kind
    3: string state
    4: string hospital_id
    5: string department_id
    6: string ward_id
    7: string nurse_station_id
    8: string assigned_staff_id
    9: string responsible_department
    10: string responsible_actor_id
    11: string created_by
    12: i32 max_actions_per_batch
    13: i64 valid_from_ms
    14: i64 valid_until_ms
    15: i64 last_run_at_ms
    16: i64 created_at_ms
    17: i64 updated_at_ms
    18: i64 version
    19: list<string> allowed_nurse_station_ids
}

struct CreateContinuousAuthorizationResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

struct GetContinuousAuthorizationReq {
    1: ActorContext actor
    2: string authorization_id
}

struct GetContinuousAuthorizationResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

struct ListContinuousAuthorizationsReq {
    1: ActorContext actor
    2: string state
    3: i32 limit
    4: i32 offset
    5: string ward_id
    6: string responsible_actor_id
}

struct ListContinuousAuthorizationsResp {
    1: base.BaseResp base
    2: list<ContinuousAuthorizationDTO> authorizations
}

struct SetContinuousAuthorizationStateReq {
    1: ActorContext actor
    2: string authorization_id
    3: i64 expected_version
    4: string action
    5: string reason
    6: string request_id
}

struct SetContinuousAuthorizationStateResp {
    1: base.BaseResp base
    2: ContinuousAuthorizationDTO authorization
}

service MedicalRecordAgentService {
    CreateTaskResp CreateTask(1: CreateTaskReq req)
    CreateAuthorizedActionResp CreateAuthorizedAction(1: CreateAuthorizedActionReq req)
    GetTaskResp GetTask(1: GetTaskReq req)
    ListTasksResp ListTasks(1: ListTasksReq req)
    ControlTaskResp ControlTask(1: ControlTaskReq req)
    ConfirmL3ActionResp ConfirmL3Action(1: ConfirmL3ActionReq req)
    SetEmergencyStopResp SetEmergencyStop(1: SetEmergencyStopReq req)
    ExportPilotAuditResp ExportPilotAudit(1: ExportPilotAuditReq req)
    CompareAgentShadowResp CompareAgentShadow(1: CompareAgentShadowReq req)
    CreateContinuousAuthorizationResp CreateContinuousAuthorization(
        1: CreateContinuousAuthorizationReq req
    )
    GetContinuousAuthorizationResp GetContinuousAuthorization(
        1: GetContinuousAuthorizationReq req
    )
    ListContinuousAuthorizationsResp ListContinuousAuthorizations(
        1: ListContinuousAuthorizationsReq req
    )
    SetContinuousAuthorizationStateResp SetContinuousAuthorizationState(
        1: SetContinuousAuthorizationStateReq req
    )
}
