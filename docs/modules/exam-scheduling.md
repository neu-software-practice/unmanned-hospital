# 检查调度增量交付

目标为原 ai-triage-navigation-handoff 中的 MySQL hospital_triage。原包文件逐字节保留，原有表未加字段。已安装导航基础表时只执行 schema/exam-scheduling-schema.sql。新库先按原 README 初始化，在 schema/navigation-schema.sql 后执行该脚本。脚本仅建表，演示导航种子仍按原说明单独导入。本增量不写入患者、医嘱或未确认的项目映射。

| 新表 | 用途 |
| --- | --- |
| ai_triage_exam_tasks | 幂等同步上游已开具的检查任务，来源系统和明细 ID 唯一。 |
| ai_triage_exam_room_configs | 复用导航 location_id，保存开放状态和可同时服务的台数。 |
| ai_triage_exam_item_locations | 项目到可去房间的多对多映射，包含预计服务秒数与启用状态。 |
| ai_triage_exam_queue_entries | 保存队列状态和服务时刻。每项任务最多一条有效队列记录。优先级高的靠前，同级按入队时间及 ID 排序。 |
| ai_triage_exam_plans | 保存患者、起点、生成时间和导航成本版本。每位患者最多一份 ACTIVE 方案。 |
| ai_triage_exam_plan_items | 保存每版方案的任务顺序、房间、预计到达、预计等待及实际到达时间。 |

## 检查任务来源映射

旧项目 PostgreSQL 表只作为来源字段参考。当前服务不直接连接 PostgreSQL，而由上游检查业务通过约定接口同步检查任务。演示数据使用 triage-demo 来源。同步任务前必须按身份对照取得 `hospital_triage` 的 `patient_id`。

| 新列 | 来源 |
| --- | --- |
| source_system | 约定的来源名称，例如 legacy-pg。 |
| source_order_item_id | examination.id 的十进制字符串。 |
| exam_item_id | examination.item_id 的十进制字符串，对应 examination_item.id。 |
| source_patient_id | examination.patient_id 的十进制字符串。 |
| patient_id | 经身份对照后取得的 hospital_triage 患者 ID。数字转字符串不能替代身份对照。 |
| source_registration_id | examination.registration_id，可空。 |
| source_order_id | 独立医嘱单号。当前上游没有对应字段时留空。 |
| status | 待检查、已完成、已撤销分别映射 PENDING、COMPLETED、CANCELLED。 |
| ordered_at_ms / completed_at_ms | create_time / complete_time 用双方约定的业务时区解释，再转 Unix 毫秒。缺少完成时间时留空。 |
| synced_at_ms | 成功同步时刻的 Unix 毫秒。 |

来源 ID、项目、患者和创建时间齐全时才建立任务。同一来源明细幂等写入，旧的待检消息不能覆盖终态。入队及编排时，服务要校验任务归属、项目和房间映射、房间开放状态，并避免超过服务容量。重排时在同一个事务内停用旧版并激活新版，同时核对同一方案 ID 的患者一致。

`GET /v1/ai-triage/exam-queue` 查询当前患者的检查任务和队列地点。`POST /v1/ai-triage/exam-queue/{task_id}/join` 可为待检查任务加入开放且映射到该项目的检查室队列，重复请求复用现有有效项。患者由可信网关令牌确定，不接受请求体中的患者编号。响应提供 `queue.location_id`，可传给导航 API。检查完成状态仍由上游检查业务确认。

导航 API 提供场所、成本矩阵、场所对成本及按目标计算路线。检查调度表中的 `navigation_cost_version` 在持久化路线方案时用于记录所使用的成本快照。当前演示可用 `lobby` 和 `ct` 验证患者从门诊大厅到 CT 室的路径。

## 现有医生和患者资料

ai_triage_slots 已有 doctor_id、doctor_name、department、日期、时段、容量及发布标志，排班表也包含科室及版本。完整医生档案（职称、专长等）由医生资料服务提供。ai_triage_patient_contact_profiles 有 patient_id、display_name、phone、avatar_media_id，ai_triage_patient_wechat 有微信绑定。完整患者临床资料仍向档案服务获取。本次不重复建医生和患者主表。
