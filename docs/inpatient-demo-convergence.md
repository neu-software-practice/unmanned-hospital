# 住院后端结构收敛记录

适用范围：`medicalrecordassistant` 的住院域。本轮不再通过运行时 profile 隐藏入口，而是按《后端精简分析报告（2026-12-28）》对确认重复的结构做实际合并，并在独立分支保留完整调用链接和可逆 migration。

## 授权收敛

住院动作统一经过 MRA 内的 `authorize(actor, action, target)`：

- 身份只以网关注入的 `doctor_id`、`staff_id`、`patient_id` 或管理员哨兵为准；
- 身份有效但动作或数据范围不允许时返回 `40301`，对象不存在返回 `40401`；
- 医生本人、病案负责人、病区和患者例外仍作为数据范围条件；
- 角色动作权限及临床资源类型映射统一由 `service/medicalrecordassistant/authz` 的代码矩阵决定，业务服务不再实现第二套授权回退；
- 数据库不再读取 `permissions_json` 来决定动作权限；迁移时将旧权限 JSON 保存为审计快照，降级时可以恢复原值；
- 医生有住院范围即可读写观察类数据，即使没有员工资质记录；护士和其他岗位仍必须同时满足有效角色与病区范围；
- 管理员只允许住院管理动作，不能代替医生记录观察、创建临床记录或签署文书；
- 独立 `medicalrecordagent` 服务、其能力目录和治理路由不在该入口内，保持原样。

迁移 `000038` 建立统一兼容读模型，迁移 `000041` 将数据写入真实的 `inpatient_staff`、`inpatient_staff_ward_assignments` 和 `inpatient_staff_patient_grants` 三张表并删除旧权限表。管理端保留员工、医生病区授权、患者例外列表，以及管理员病区/床位创建入口。

病案负责人直接通过 `owner_doctor_id` 获得范围权限，不再在建案或接受导入候选时自动写入一条重复的患者例外；患者例外表只保存显式授权。

## 聚合与留痕收敛

- 预入院登记迁入 `inpatient_encounters`，`pre_admissions` 已删除；`PRE_ADMISSION` 周期保留登记、床位预约、等待、取消、过期和确认入院语义。旧预入院 API 继续作为兼容入口，正式入院后仍生成新的对外住院号。
- 已入院的历史预入院记录会回填到其正式 Encounter 的 `pre_admission_no` 和预入院字段，未关联正式 Encounter 的记录也会保留，不会在删表时跳过。
- 首页迁入 `inpatient_documents` 与 `document_versions`，`case_homepages/homepage_revisions` 已删除。旧首页修订会转换为历史文书版本，同时在审计中保留完整前后快照；`HOMEPAGE` 文书保存当前 JSON、版本、确认状态和签署哈希，旧 homepage API 继续可用。
- 文书签署并入 `document_versions`，`document_signatures` 已删除；归档、工作量、版本查询和文书列表统一读取版本内签署字段。
- 文书时限保存在所属 `inpatient_encounters.document_deadlines_json`，`document_deadlines` 已删除；尚无文书的模板期限、提交完成状态和归档逾期门禁均保留。
- 病案修改历史保存在 `inpatient_cases.revisions_json`，ICD 映射修改历史保存在 `icd_mappings.revisions_json`；`case_revisions`、`icd_mapping_revisions` 已删除，查询和降级迁移仍能还原原版本、前后快照与操作原因。
- 生命周期事件写入统一 `audit_events`，`inpatient_lifecycle_events` 已删除；必要的 `encounter_events`、`inpatient_outbox_events` 与 `work_dead_letters` 继续保留。
- 通用 `inpatient_records` 中的旧 `PRICE_ITEM/CHARGE/SETTLEMENT/PAYMENT/REFUND` 数据迁入审计留痕后删除，数据库 CHECK 约束不再允许写入这些旧财务变体。价格、收费项、调账、结算和退款统一由专用住院计费模型及 billing 总订单处理。
- 结算响应只保留专用 `InpatientSettlementDTO detail`，不再同时包装一份重复的 `InpatientRecordDTO settlement`。
- 归档只保留 `case_archives` 中的一份不可变快照和 manifest；导出任务不复制全文，也不使用 `export_blobs`，下载内容按任务类型从归档确定性生成并校验 SHA-256。
- 删除不可达的 `DISCHARGE_PENDING` 状态及所有死分支，在院周期只能从 `ADMITTED/IN_HOSPITAL` 进入真实终态。

## 已删除的确认无依赖能力

以下能力已在前一阶段经调用链核对后删除；需要恢复时从分支历史回溯，不通过隐藏入口伪装删除：

- `/case-assistant` 旧前缀别名和恒报错 stub；
- 旧 `care_sources/care_tasks` 模型及其 RPC、DAL、seed 和归档统计；
- 自动住院计费任务与 worker、本地财务占位入口；
- 全文归档检索、统计和 CSV 导出；
- 标准包导入等不属于病历助手核心演示的入口。

其余未列入本节、且在本分支仍存在的住院能力均保持可达；没有 `INPATIENT_CONVERGENCE_PROFILE` 运行时开关。

## 不可破坏的联通边界

以下链路继续使用原 RPC、原数据模型和原适配器：

- 病案建档和 `record` 病案只读导入；
- 预入院登记、床位预留、取消、过期和确认入院；
- 住院记录创建、流转和观察记录；
- 药房药品查询、发药和退药；
- 检查申请向检查调度同步；
- 收费项、结算单、billing 统一订单和退款；
- 文书生成、保存、签署和归档导出；
- 患者住院门户只读访问。

结构收敛不修改 `record`、`billing`、`pharmacy`、`consult`、检查调度、共享 JWT/AdminToken 语义或智能体独立服务，也不破坏事务内零网络 I/O、outbox/DLQ、幂等、tombstone 与文书签署哈希门禁。
