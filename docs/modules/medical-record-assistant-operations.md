# 病历助手与住院核心运维、备份和数据保护

> 适用于 `medicalrecordassistant` 的 `hospital_medicalrecordassistant` 数据库、`medicalrecordagent` 的 `hospital_medicalrecordagent` 数据库、归档和导出任务。

## 1. 数据库身份和升级

- 当前住院核心数据库固定为 `hospital_medicalrecordassistant`，默认服务账号为 `medicalrecordassistant`。
- 当前服务使用 `MEDICALRECORDASSISTANT_MYSQL_DSN` 或 Compose 注入的 `MYSQL_DSN`。`CASEASSISTANT_MYSQL_DSN` 只用于识别尚未完成升级的部署，服务会失败关闭，不会连接旧库。
- `make migrate` 仅在目标库为空时把 `hospital_caseassistant` 的基础表迁移到新库；两个库都非空时拒绝自动合并。
- 数据库、数据卷、备份、导出文件和生产凭据必须位于受控权限域。生产连接应使用 TLS，口令不得进入仓库、命令历史或日志。
- 备份和恢复必须使用新的 `MEDICALRECORDASSISTANT_DB_*` / `MEDICALRECORDASSISTANT_RESTORE_*` 数据库凭据，不得继续使用旧 `CASEASSISTANT_DB_*` 账号访问新库。

## 2. 备份

```bash
export MEDICALRECORDASSISTANT_BACKUP_KEY='由密钥管理服务注入的 Base64 32 字节密钥'
export MEDICALRECORDASSISTANT_DB_USER='medicalrecordassistant'
export MEDICALRECORDASSISTANT_DB_PASSWORD='由密钥管理服务注入'
bash deploy/backup-medicalrecordassistant.sh backups/hospital_medicalrecordassistant.enc
```

脚本使用 `mysqldump --single-transaction --routines --triggers`，通过服务二进制的分块 AES-256-GCM 加密输出，并生成 SHA-256 校验文件。旧 `CASEASSISTANT_BACKUP_KEY` 仅作为过渡期密钥别名保留；新部署应使用 `MEDICALRECORDASSISTANT_BACKUP_KEY`。

## 3. 恢复验证

```bash
export MEDICALRECORDASSISTANT_BACKUP_KEY='与备份时相同的密钥'
export MEDICALRECORDASSISTANT_RESTORE_DB='hospital_medicalrecordassistant_restore_20261226'
export MEDICALRECORDASSISTANT_RESTORE_USER='仅拥有恢复演练库权限的账号'
export MEDICALRECORDASSISTANT_RESTORE_PASSWORD='由密钥管理服务注入'
bash deploy/restore-medicalrecordassistant.sh backups/hospital_medicalrecordassistant.enc
```

恢复脚本先校验密文 SHA-256，再导入明确指定的恢复库。目标名必须是 `hospital_medicalrecordassistant_restore_*` 或过渡期的 `hospital_caseassistant_restore_*`；脚本拒绝覆盖在线库，并核对归档快照数量及哈希。演练结束后应销毁临时库和临时解密数据。

## 4. 保留策略

- 未配置经业务批准的保留策略时，不得自动删除正式病案、文书版本、签署、质控缺陷、归档或审计。
- `cmd/medicalrecordassistant-retention` 只清理超期导出文件、死信和已完成后台任务，默认 dry-run：

```bash
export MEDICALRECORDASSISTANT_RETENTION_DAYS=30
export MEDICALRECORDASSISTANT_RETENTION_APPLY=true
go run ./cmd/medicalrecordassistant-retention
```

- 归档快照不因文书修订删除。更正通过新版本完成，原归档保留。

## 5. 可观测性和日志

- `hospital_medicalrecordassistant_jobs_total{kind,outcome}` 记录文书生成、独立质控和导出任务结果。
- `hospital_inpatient_outbox_events` 和 `hospital_inpatient_outbox_delivery_total` 监控住院事件 Outbox、重试和死信。
- `hospital_medicalrecordagent_dead_letters_total`、`hospital_medicalrecordagent_operations_total` 和相关任务指标监控独立智能体。
- 审计只保存标识、原因、版本和摘要，不保存完整病案、模型原文、Token、图片 Base64 或密钥。结构化日志统一经过 `pkg/logx` 脱敏。

发布前至少验证：旧库迁移、空库全量迁移、备份恢复、归档哈希、权限撤销、停止接管、DLQ 告警和上述指标。
