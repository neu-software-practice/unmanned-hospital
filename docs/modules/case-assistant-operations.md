# 病例助手运维、备份与数据保护

> 状态：M8 已实现。适用于 `hospital_caseassistant` 数据库、归档文件和导出任务。

## 1. 数据保护边界

- `hospital_caseassistant`、MySQL 数据卷和备份文件必须位于加密存储；生产连接必须使用 TLS，禁止把数据库口令写入仓库、命令历史或日志。
- AI 文书与 AI 质控使用两套独立配置。`CASEASSISTANT_LLM_*` 只允许文书生成，`CASEASSISTANT_QC_LLM_*` 只允许独立 `AI_QC` 任务；两套配置均默认关闭，不得互相回退。
- 审计只保存标识、原因、版本和摘要，不保存完整文书、完整模型输入输出、Token 或图片 Base64。结构化日志统一经过 `pkg/logx` 的敏感字段与值脱敏。
- 全文索引和导出文件与病案同等级保护。检索、PDF、数据包、清单和统计按病例助手内部的医生-病区/患者授权与主治关系过滤，未授权对象返回 `404`，不泄露其存在性。

## 2. 备份

备份必须对 `hospital_caseassistant` 做一致性快照，并在离开数据库前加密。仓库脚本要求调用者提供密钥环境变量和数据库凭据：

```bash
export CASEASSISTANT_BACKUP_KEY='使用密钥管理服务注入，不写入脚本'
export CASEASSISTANT_DB_USER='backup'
export CASEASSISTANT_DB_PASSWORD='由密钥管理服务注入'
bash deploy/backup-caseassistant.sh backups/hospital_caseassistant-20261223.enc
```

脚本使用 `mysqldump --single-transaction`，通过病例助手二进制以分块 AES-256-GCM 认证加密，同时写入 SHA-256 校验文件。生产部署应把 32 字节密钥（Base64）和备份文件放在不同权限域，并由 KMS 注入和轮换。

## 3. 恢复验证

恢复脚本只接受显式目标数据库名，并要求目标名以 `hospital_caseassistant_restore_` 开头，避免误覆盖在线库：

```bash
export CASEASSISTANT_BACKUP_KEY='与备份时相同的密钥'
export CASEASSISTANT_RESTORE_DB='hospital_caseassistant_restore_20261223'
export CASEASSISTANT_RESTORE_USER='仅拥有恢复演练库权限的账号'
export CASEASSISTANT_RESTORE_PASSWORD='由密钥管理服务注入'
bash deploy/restore-caseassistant.sh backups/hospital_caseassistant-20261223.enc
```

恢复脚本先校验密文 SHA-256，再解密导入临时库，并执行最小完整性检查：

1. `case_archives` 中不一致的归档数必须为 0；
2. 必需表均存在；
3. 恢复完成后应用只对临时库执行只读验证，确认归档哈希、文档版本和质控缺陷可读取。

验收或季度演练时必须实际运行上述恢复并在结束后销毁临时库与临时解密数据；不得把恢复出的明文导入日志。

## 4. 保留期限

- 未配置经业务批准的保留策略时，脚本和后台任务不得自动删除病案、版本、审计、质控缺陷、归档或索引。
- `cmd/caseassistant-retention` 仅清理超期导出文件、死信和已完成后台任务；默认 dry-run，只有同时配置 `CASEASSISTANT_RETENTION_DAYS` 和 `CASEASSISTANT_RETENTION_APPLY=true` 才执行。正式病历、签署、质控缺陷、归档和审计不自动清理。
- 归档快照不因文书修订而删除。修订只增加文书版本，正式归档仍保留原哈希和原内容。
- 演示数据用 `demo` 字段隔离，可在本地开发环境重建；任何正式环境清理必须先验证数据集为 `DEMO` 且产生审计。

## 5. 可观测性

病例助手暴露以下指标：

- `hospital_caseassistant_jobs_total{kind,outcome}`：文书生成、独立质控和导出的后台任务结果；
- `hospital_rpc_duration_seconds`：Kitex 业务调用延迟和业务错误码；
- 数据库连接池指标和进程探针。

`CaseAssistantBackgroundJobFailures` 告警会在后台任务进入 `error` 或 `model_failed` 时触发。`model_disabled` 是受支持的降级状态，不自动通过质控，也不自动归档。

## 6. 日志脱敏检查

在仓库根目录运行：

```bash
go test ./pkg/logx -run TestLoggerRedactsSensitiveFieldsAndValues -v
go test ./service/caseassistant/... -run 'Quality|Export|Archive'
```

任何新增日志都不得把患者身份、联系方式、文书正文、模型响应、导出内容或密钥作为字段或错误文本输出。
