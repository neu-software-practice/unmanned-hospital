# 成员 A 检查调度 API 交付说明（草案 v0.1）

## 1. 服务职责与边界

成员 A 决定患者“先去哪一个检查室”，成员 B 决定“如何走到检查室”。成员 A 只返回有序的 `room_id` / `task_id` 和预计时间，不返回 3D 坐标或路径点。`room_id` 必须使用导航表的 `location_id`。

所有接口最终应由联合网关统一鉴权，并沿用现有 `{code,msg,request_id,data}` 响应格式。下文中 `X-Patient-Id` 表示网关完成患者 JWT 校验后注入的可信患者 ID；不得信任小程序自行提交的该 Header。`X-Internal-Token` 仅用于服务间同步，不能下发到客户端。

## 2. 患者业务接口

### 2.1 生成/重新生成检查顺序

`POST /v1/ai-triage/exam-scheduling/optimize`

Headers:

```http
Authorization: Bearer <patient_token>
X-Patient-Id: P10001
X-Request-ID: <每次新操作唯一；重试沿用原值>
Content-Type: application/json
```

Request:

```json
{
  "current_location": "demo-1-05",
  "weights": {"wait": 1.0, "walk": 1.0, "exam": 0.0},
  "hard_precedence": [
    {"before_task_id": "TASK_001", "after_task_id": "TASK_002"}
  ]
}
```

`weights` 和 `hard_precedence` 可省略。默认只优化排队等待与步行时间；`exam` 默认 0，因为检查总时长在固定房间映射下通常不影响顺序。硬约束表示 `before_task_id` 必须先于 `after_task_id`。

Response（示例字段，时间为模拟值）：

```json
{
  "code": 0,
  "msg": "ok",
  "request_id": "req-123",
  "data": {
    "plan_id": "PLAN_a1b2c3",
    "revision": 1,
    "patient_id": "P10001",
    "current_location": "demo-1-05",
    "navigation_cost_version": "nav-v1",
    "status": "ACTIVE",
    "generated_at_ms": 1790000000000,
    "total_wait_s": 900,
    "total_walk_s": 620,
    "total_exam_s": 1800,
    "objective_value": 1520,
    "exam_sequence": [
      {
        "order": 1,
        "task_id": "TASK_001",
        "exam_item_id": "ITEM_BLOOD",
        "room_id": "blood",
        "estimated_arrival_at_ms": 1790000200000,
        "estimated_wait_s": 300,
        "estimated_service_s": 180,
        "distance_from_previous_m": 28.5,
        "travel_time_from_previous_s": 35.0,
        "arrived_at_ms": null
      }
    ]
  }
}
```

优化时从数据库读取该患者全部 `PENDING` 任务。请求体不允许客户端任意传入他人的任务 ID 作为待检任务来源。

### 2.2 查询当前有效方案

`GET /v1/ai-triage/exam-scheduling/plans/active`

仅返回 Header 对应患者的 ACTIVE 方案。也可使用 `GET /v1/ai-triage/exam-scheduling/plans/{plan_id}` 查询指定方案，但仍需校验患者归属。

### 2.3 回传到达检查室

`POST /v1/ai-triage/exam-scheduling/plans/{plan_id}/revisions/{revision}/arrivals`

Request:

```json
{"task_id":"TASK_001"}
```

该接口只更新 `ai_triage_exam_plan_items.arrived_at_ms`。患者到达不代表检查完成；完成状态由检查业务系统确认，再通过内部任务同步接口回传。

## 3. 服务间内部接口

内部接口必须由可信服务调用，并校验 `X-Internal-Token`。生产环境建议由网关/服务网格限制网络来源。

### 3.1 同步检查任务

`POST /internal/v1/ai-triage/exam-tasks/sync`

```json
{
  "source_system":"legacy-pg",
  "tasks":[
    {
      "task_id":"TASK_001",
      "patient_id":"P10001",
      "source_patient_id":"10001",
      "source_order_id":"ORDER_01",
      "source_order_item_id":"ITEM_ROW_01",
      "source_registration_id":"REG_01",
      "exam_item_id":"ITEM_BLOOD",
      "status":"PENDING",
      "ordered_at_ms":1790000000000,
      "completed_at_ms":null
    }
  ]
}
```

`source_system + source_order_item_id` 唯一，用于幂等同步。`patient_id` 必须先完成身份映射，不能简单把外部患者数字 ID 转成字符串。旧的 PENDING 消息不能覆盖已经进入 COMPLETED / CANCELLED 的终态任务。

正式门诊检查接入固定使用 `source_system=outpatient`、`task_id=exam_id=EXAM_...`、`source_order_item_id=exam_id`、`source_order_id=encounter_id`、`source_registration_id=appointment_id`，患者使用原始 `patient_id`。`CBC`、`URINE`、`GLU`、`CRP`、`LIVER`、`RENAL` 保持项目代码，`CT` 映射为 `ct`、`US` 映射为 `ultrasound`；对应队列地点为 `ct`、`ultrasound`，其余检验任务进入 `blood`。

患者缴费事务只写本地 outbox，提交后由门诊服务后台投递 `PENDING` 任务；检验科采样完成再投递任务和队列 `COMPLETED`。该正式链路不依赖演示开关或演示种子，网络调用不得位于 SQL 事务中。

### 3.2 更新检查队列快照

`PUT /internal/v1/ai-triage/exam-queues/{task_id}`

```json
{
  "queue_entry_id":"QUEUE_001",
  "location_id":"blood",
  "status":"WAITING",
  "priority":0,
  "joined_at_ms":1790000000000,
  "service_started_at_ms":null,
  "service_ended_at_ms":null
}
```

`status` 支持 `WAITING`、`IN_SERVICE`、`COMPLETED`、`CANCELLED`。队列入口的业务所有方应提供稳定的 `queue_entry_id`，同一次重试沿用该 ID。

正式门诊检查的 `queue_entry_id` 固定为 `JQ_` 加 `UUID.nameUUIDFromBytes(taskId.getBytes(UTF_8)).toString().replace("-","")`，其中 `taskId` 为检查编号 `EXAM_...`。缴费后按 `WAITING` 同步，检验科受理时更新为 `IN_SERVICE`，采样完成时更新为 `COMPLETED`；重复投递必须保持同一编号和单调状态，不能用迟到事件覆盖终态。

### 3.3 更新检查室开放状态与并行服务台数

`PUT /internal/v1/ai-triage/exam-rooms/{location_id}`

```json
{"operating_status":"OPEN","active_service_count":2}
```

`operating_status` 支持 `OPEN`、`CLOSED`、`SUSPENDED`。OPEN 时 `active_service_count` 必须大于 0。`location_id` 必须先存在于导航场所表。

## 4. 调度算法约定

目标函数：

`J = alpha * T_wait + beta * T_walk + gamma * T_exam`

- `T_wait`：按预计到达时刻和房间队列快照预测的等待秒数总和。
- `T_walk`：从当前点到每个检查室的预计通行秒数之和，来自 `ai_triage_navigation_costs.estimated_time_s`。
- `T_exam`：检查服务秒数总和。
- `hard_precedence`：必须满足的先后约束，先过滤不可行顺序，不以惩罚权重代替。

检查任务数不超过 `SCHEDULING_EXACT_MAX_TASKS` 时尝试穷举搜索；搜索状态数超过 `SCHEDULING_MAX_STATES` 时退化为贪心；超过任务阈值时直接使用贪心。默认阈值分别为 8 和 250000。

等待预测将 IN_SERVICE 任务的预计剩余服务时间分配到服务台，再按 WAITING 队列的 priority 降序、joined_at_ms 升序分配服务台，计算患者预计到达时最早可用服务台的等待时间。这是可解释的基线估计，后续可替换成历史服务时长预测模型。

## 5. 数据库约定

本模块只使用统一 `hospital_triage` 数据库。新增表来自交接包 `schema/exam-scheduling-schema.sql`，不修改既有患者、预约、医生、导航表。

映射关系：

- `ai_triage_exam_tasks.exam_item_id` → `ai_triage_exam_item_locations.exam_item_id`
- `ai_triage_exam_item_locations.location_id` → `ai_triage_exam_room_configs.location_id`
- `ai_triage_exam_room_configs.location_id` → `ai_triage_navigation_locations.location_id`
- `ai_triage_navigation_costs` 提供 location 到 location 的距离、估时与成本版本
- `ai_triage_exam_plan_items.location_id` 为成员 B 的导航目标 `room_id`

## 6. 错误码

| HTTP | code | 含义 |
|---|---:|---|
| 400 | 40001 | 参数、任务状态、先后约束不合法 |
| 401 | 40101 | 患者鉴权或内部令牌无效 |
| 404 | 40401 | 患者没有有效方案，或方案/任务不存在 |
| 409 | 40901 | 无可行方案、导航成本版本不一致或业务状态冲突 |
| 500 | 50001 | 未处理的服务内部错误 |

## 7. 联调顺序

1. B 将 `locations.json` 和两张矩阵对应的导航成本导入同一个 `hospital_triage`。
2. A 执行 `V1__exam_scheduling.sql`，确认六张检查调度表存在。
3. A/B/C 确认 `exam_item_id` 字典、`location_id`、服务时长、房间开放状态及队列数据的责任方。
4. 上游检查业务调用内部任务同步接口，队列服务同步 WAITING / IN_SERVICE 状态。
5. 患者到达医院并签到后，网关注入 `X-Patient-Id`，客户端请求 optimize。
6. A 返回 `exam_sequence`；B 按顺序调用现有导航 `/navigation/path`，从当前 `location_id` 导航至每个 `room_id`。
7. B 在到达时回传 arrivals；检查业务完成后同步任务终态和队列变化，再由业务触发重新调度。

## 8. 尚需三组确认后才能进入正式 OpenAPI

- `/exam-scheduling/*` 路径是否由 ai-triage 服务直接提供，还是由统一网关转发。
- 患者 ID 如何从 JWT 注入服务（本开发模块暂用可信 `X-Patient-Id` Header）。
- 检查医嘱数据源、患者 ID 映射责任方、队列数据责任方及项目字典。
- 检查约束（空腹、先后依赖、特殊患者优先级）的来源与字段；当前 SQL 不包含这些临床约束字段。

### 2.4 查询方案的指标字段说明

`ai_triage_exam_plans` / `ai_triage_exam_plan_items` 当前交接表没有保存整条方案的步行时间、总目标值和每段成本快照。因此重新读取历史方案时，`total_walk_s`、`objective_value` 以及每个 item 的 `distance_from_previous_m`、`travel_time_from_previous_s` 返回 `null`；优化生成当次响应会返回实际计算值。若前端需要历史指标复现，需经三组确认后新增方案指标/成本快照字段或单独的方案指标表。

`X-Request-ID` 当前用于链路追踪；由于交接表尚无调度请求幂等记录，优化接口重复提交可能产生新 revision。正式上线前建议增加经三组确认的幂等键存储，不能仅凭请求 ID 假装已经实现幂等。
