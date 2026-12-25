# 基础住院 P0 验收矩阵

> 基线：`docs/inpatient-system-requirements.md` v1.2 第 14 节。
>
> 本矩阵只登记自动化证据入口；测试失败时不得以本表替代修复。

## 1. 自动化入口

- 单元与服务契约：`go test -count=1 ./...`
- 并发检测：`go test -race -count=1 ./...`
- 静态门禁：`make lint`
- 真实 MySQL 集成：临时库执行全部 `caseassistant`、`billing`、`record`、`pharmacy` 迁移，并执行各服务 integration race；
- 跨服务住院端到端：`TestInpatientGatewayBillingMySQL` 经真实 Gateway、CaseAssistant RPC、Billing RPC 和两套 MySQL 完成价格发布、解析、自动计费、结算、患者支付与费用查询；
- CI 实际启动一次性 MySQL 执行 integration suite，不再只编译 integration 测试文件；
- 迁移生命周期：临时库执行全部 `up.sql` 两遍、全部 `down.sql` 逆序执行、再执行全部
  `up.sql`
- 部署与告警：`docker compose config`、Prometheus 配置/规则检查和健康检查

## 2. 14.1–14.12 对应关系

| 验收编号 | 实现入口 | 自动化证据 | 故障/边界覆盖 |
| --- | --- | --- | --- |
| 14.1 普通自费全流程 | 预入院、生命周期、知情同意、用药安全、临床结果、billing 定价结算、文书/质控/归档 | `TestInpatientGatewayBillingMySQL`、`TestPatientCanConfirmOrRefusePresentedInformedConsent`、`TestMySQLInformedConsentRecordViolatesNoLegacyTypeConstraint`、`TestMySQLLifecycleReservationExpiryAdmissionAndCleaning`、`TestMySQLClinicalWorkflowObservationBillingAndDischargeGate` | 患者本人确认/拒绝、手术同意记录绑定、跨服务真实数据库链路、过敏/缺货、未结算出院门禁、归档不可变 |
| 14.2 预入院取消与释放 | 预留、取消、过期回收、清洁 | `TestMySQLLifecycleReservationExpiryAdmissionAndCleaning` | 并发抢床、预留过期、取消释放、已入院不能撤销 |
| 14.3 转科/转床/交接 | 原子转床、占用历史、护理交接、主管医生交接 | `TestMySQLLifecycleReservationExpiryAdmissionAndCleaning`、`TestMySQLOrganizationStandardsNursingAndDoctorCoverage` | 目标床冲突、原床回滚、接班本人确认、跨病区权限 |
| 14.4 出院门禁与取消 | 出院申请、门禁重查、取消恢复、正式出院 | `TestMySQLClinicalWorkflowObservationBillingAndDischargeGate`、`TestDischargeConfirmationRejectsUnsettledBillingCharges` | 未完成流程、安全事件、质控缺陷、未签文书、billing 未结算和未确认首页 |
| 14.5 费用、补缴、退款 | billing 自动计费、结算、统一支付订单、不可覆盖调整和双人退款 | `TestInpatientPriceChargeSettlementUsesBillingAuthority`、`TestInpatientAdjustmentsPreserveChargeHistoryAndAffectSettlement`、`TestInpatientRefundRequiresTwoAuthorizedStaffAndDelegatesToBilling`、`TestInpatientGatewayBillingMySQL`、`TestMySQLInpatientBilling` | 价格维度、来源去重、结算版本、支付幂等、双人审批载荷、退款、跨服务真实数据库链路 |
| 14.6 护士站与病房医生 | 护士站看板、护理任务、排班、交接、医生覆盖 | `TestMySQLOrganizationStandardsNursingAndDoctorCoverage` | 跨护士站不可见、双人账号不同、接班确认、临时覆盖到期 |
| 14.7 医护等级与病区标准 | 不可变标准版本、人员资质、护理等级时间线 | `TestMySQLOrganizationStandardsNursingAndDoctorCoverage` | 有效期、并发版本、跨病区/能级拒绝、历史标准不回溯 |
| 14.8 分病区定价与自动计费 | billing 维度评分、套餐包含关系、上海自然日任务、价格解释和来源去重 | `TestInpatientPackagePreventsDuplicateIncludedItemCharges`、`TestInpatientAutomaticChargesApplyCalendarDayPolicyIdempotently`、`TestRunInpatientAutomaticBillingUsesShanghaiCalendarDays`、`TestInpatientPriceResolutionUsesHistoricalBillingDimensions`、`TestInpatientGatewayBillingMySQL` | 调价双主体、套餐防重、入院/转床/出院日策略、自然日幂等任务、历史维度、同特异性取新版本、新费用使旧结算失效 |
| 14.9 医嘱、给药和护理安全 | 药房目录校验、配发、给药核对、风险量表、批量观察、版本化执行来源 | `TestMedicationDispenseRequiresCurrentVersionPharmacistApproval`、`TestReturnedMedicationOrderResubmitRevalidatesPatientSafety`、`TestOrderTaskWorkerSchedulesStandardMedicationFrequency`、`TestMySQLExtendedObservationScaleMDTTransfusionAndDemoAdapter` | 药师当前版本通过前置、退回重开重校验、任务结构化绑定来源/版本、库存不足、未配发/未核身份、批次回滚与版本冲突 |
| 14.10 会诊/手术/输血/院感/事件 | 专用临床流转、MDT、危急值、隔离转床、耗材召回、安全事件、终末流程 | `TestConsultationSurgeryAndTransfusionTransitions`、`TestMDTClosesOnlyAfterIndependentOpinions`、`TestSurgeryAndTransfusionRequireBoundIndependentSafetyChecks`、`TestMySQLClinicalWorkflowObservationBillingAndDischargeGate`、`TestMySQLExtendedObservationScaleMDTTransfusionAndDemoAdapter` | 超时升级、独立安全核查、加台/急诊插台、麻醉/恢复室/病房交接、输血过程单调校验、隔离床位能力、输血反应与独立关闭 |
| 14.11 医护工作量 | 真实来源聚合、规则版本快照、CSV、权限钻取 | `TestMySQLClinicalWorkflowObservationBillingAndDischargeGate`、`TestMySQLOutboxLeaseRetryAndDeadLetter` | 重复请求不重复计数、取消/未执行不计、REAL/DEMO 分离、历史快照不覆盖 |
| 14.12 权限与异常 | JWT 主体、对象授权、二次审批、幂等、Outbox 租约/死信、短事务 AST 门禁 | `TestMySQLDualControlApprovalLifecycle`、`TestInpatientRefundRejectsApprovalForDifferentPayload`、`TestMySQLOrganizationStandardsNursingAndDoctorCoverage`、`TestNoNetworkCallsInsideDBTransactions` | 审批人独立 JWT、载荷绑定与防复用、重复请求、租约回收、死信告警、事务内网络调用静态拒绝 |

## 3. 演示适配边界

- `POST /v1/inpatient/staff/demo-adapter/events` 的结果、手术、输血、院感、营养和 SPD
  模拟事件都带 `demo=true`、`adapter=DEMO_ADAPTER` 与
  `evidence_boundary=SIMULATION_ONLY`；
- 非 DEMO 来源不得写入 `demo=true` 结果，DEMO 来源不得省略边界标记；
- 该适配器只用于 P0 契约和故障演练，不代表已连接真实检验、麻醉、血库、院感、
  营养或供应链系统。
