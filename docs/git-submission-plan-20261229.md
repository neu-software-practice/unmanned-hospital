# 前后端分批提交与推送命令

按 2026-12-29 当前工作区整理。本文件仅提供命令，尚未执行暂存、提交、拉取或推送。

后端：`C:\D\projects\unmanned-hospital`，分支 `ai-triage`，远端 `origin`。
前端：`C:\D\projects\yunnao-medical-v2`，分支 `ai-triage-frontend`，远端 `origin`。
检查时两个仓库的暂存区都为空。

建议各做三个提交，再各推送一次：先推后端三个提交，再推前端三个提交。两边需要配套拉取和部署。这里按模块整理当前已合并的最终状态；同一文件混有多项关联变更，不再用 `git add -p` 强行切开。没有逐个独立提交重新运行全量测试。

## 一、后端

```powershell
cd C:\D\projects\unmanned-hospital
git branch --show-current
git diff --cached --stat
```

确认分支是 `ai-triage`、暂存区为空后执行。

### B1：地点资料、就诊范围、检查状态及导航数据

这些内容配套提交：地点管理/检查室 API、预约与报到时间校验、按预约限定检查导航、检验进度同步、完整路网与成本矩阵、schema/seed、契约与回归测试。`deploy/docker-compose.yml` 和临时开放脚本包含在这里，保证时间配置能传入服务。

```powershell
git add -- `
  service/ai-triage/src `
  service/exam-scheduling/src `
  service/exam-scheduling/README.md `
  service/exam-scheduling/scripts/verify-navigation-flows.py `
  service/gateway/schedule_admin.go `
  service/gateway/schedule_admin_test.go `
  service/gateway/triage.go `
  service/gateway/triage_test.go `
  service/gateway/navigation_places_test.go `
  deploy/docker-compose.yml `
  scripts/clear-navigation-demo-note.sql `
  scripts/generate-navigation-connections.py `
  scripts/generate-navigation-places.py `
  scripts/publish-navigation-connections.py `
  scripts/set-temporary-hours.ps1 `
  scripts/verify-fresh-navigation.ps1 `
  scripts/verify-navigation-connections.py `
  docs/api/openapi.yaml `
  docs/cross-service-interface-spec.md `
  docs/exam-journey-api.md `
  docs/exam-journey-integration.md `
  docs/modules/navigation.md `
  docs/navigation-clinic-connectivity-review.md `
  docs/navigation-update-startup.md `
  docs/patient-exam-demo.md `
  docs/patient-flow-requirements.md

git diff --cached --check
git diff --cached --stat
git commit -m "feat(navigation): 完善地点管理、当前就诊检查流程与导航路网" `
  -m "新增地点资料和检查室接口，按预约限定检查导航并同步采样进度。统一预约及报到时间规则，更新导航图、成本快照、初始化资料、接口契约和回归测试。"
```

### B2：服务构建、启动编排与缓存预热

```powershell
git add -- `
  .gitignore Makefile README.md `
  deploy/build.ps1 deploy/up.ps1 deploy/warmup.sh `
  service/ai-triage/.dockerignore service/ai-triage/Dockerfile `
  test/compose_test.go `
  docs/build-and-start-windows.md docs/startup-guide-20261229.md

git diff --cached --check
git diff --cached --stat
git commit -m "build(deploy): 优化服务构建、启动编排与缓存预热" `
  -m "使用固定 Maven/JDK 镜像构建 Java 服务，统一启动与缓存预热入口。调整数据库迁移、应用构建和服务启动顺序，移除自动业务 seed，补充部署说明与 Compose 回归检查。"
```

### B3：改动说明与最终测试记录

测试记录仅提交下列已确认全部通过的最终汇总和成功日志，不包含失败、超时、中断或分析过程记录。`patient-test-retry.txt` 是最终 601/601 通过的日志，仅文件名保留了 retry。

```powershell
git add -- `
  docs/merge-review-20261229.md `
  docs/update-summary-20261229.md `
  docs/git-submission-plan-20261229.md `
  docs/test-results/2026-12-29-fixes/README.md `
  docs/test-results/2026-12-29-fixes/navigation-test.txt `
  docs/test-results/2026-12-29-fixes/patient-test-retry.txt `
  docs/test-results/2026-12-29-fixes/patient-type.txt `
  docs/test-results/2026-12-29-fixes/patient-build-h5.txt `
  docs/test-results/2026-12-29-fixes/patient-build-weixin.txt `
  docs/test-results/2026-12-29-fixes/snapshot-check.txt `
  docs/test-results/2026-12-29-fixes/vue-lines.txt

git diff --cached --check
git diff --cached --stat
git commit -m "docs(validation): 归档最终通过的测试结果与改动说明" `
  -m "汇总本轮接口、导航、启动和就诊流程变更，归档患者端 601 项测试、类型检查、H5 与小程序构建及 Vue 500 行检查结果。"
```

### 推送后端

```powershell
git status --short
git log -3 --oneline
git fetch origin
git log --oneline HEAD..origin/ai-triage
```

最后一条没有输出，表示已获取的远端分支没有当前本地缺失的提交，再执行：

```powershell
git push origin ai-triage
```

如最后一条列出新提交，先处理远端新增改动，再推送。不要强推覆盖组员代码。

## 二、前端

```powershell
cd C:\D\projects\yunnao-medical-v2
git branch --show-current
git diff --cached --stat
```

确认分支是 `ai-triage-frontend`、暂存区为空后执行。

### F1：患者端就诊流程与导航交互

患者端多个页面、API、composable 和测试共享就诊范围及导航状态，放在同一提交。包含处方订单筛选、过期号源/报到窗口、地点资料预览、按职责拆分、失败重试、测试路网快照与三楼家具避让修复。

```powershell
git add -- `
  patient-frontend/src `
  patient-frontend/docs/map-place-preview.md `
  patient-frontend/README.md `
  patient-frontend/.env.test `
  patient-frontend/vite.config.ts `
  scripts/sync-navigation-mock.mjs `
  demo-assets/blood-location-id.png

git diff --cached --check
git diff --cached --stat
git commit -m "feat(patient): 完善本次就诊、检查导航与地图地点预览" `
  -m "按预约和接诊关联检查提醒、账单及回诊入口，修正处方筛选与预约报到时段。完善地图地点说明和交互，拆分页面职责，修复知识请求重试与导航测试路网，补充回归测试。"
```

`.env.test` 仅包含已审阅的测试模式、本机地址和临时全天开放默认值 0；本命令不包含 `.env.local`。

### F2：管理端运营驾驶舱、地点维护与排班展示

路由、默认首页、导航菜单、新 API、图表与三维模型、依赖和 lock 文件一起提交，避免页面入口存在但组件或依赖缺失。

```powershell
git add -- `
  admin-frontend/src `
  admin-frontend/package.json `
  admin-frontend/package-lock.json `
  admin-frontend/tsconfig.app.json `
  admin-frontend/README.md

git diff --cached --check
git diff --cached --stat
git commit -m "feat(admin): 新增运营驾驶舱与地点资料管理" `
  -m "接入检查室、排班和问答统计，增加运营首页及地点介绍维护。支持知识条目关联服务地点，拆分排班分析结果组件，同步图表模型依赖、类型配置与测试。"
```

### F3：医生端重新开诊状态修复

```powershell
git add -- `
  doctor-frontend/src/views/doctor/OutpatientQueue.vue `
  doctor-frontend/src/tests/outpatient.test.js

git diff --cached --check
git diff --cached --stat
git commit -m "fix(doctor): 修复已有接诊记录的预约重新开诊状态" `
  -m "预约仍为 BOOKED 时，即使已有 encounter_id 也调用开诊接口，确保后端状态恢复为接诊中，并补充回归测试。"
```

### 推送前端

```powershell
git status --short
git log -3 --oneline
git fetch origin
git log --oneline HEAD..origin/ai-triage-frontend
```

最后一条没有输出时执行：

```powershell
git push origin ai-triage-frontend
```

## 三、留在本地的文件

- 后端 `local-backend-test.txt`、前端 `local-frontend-test.txt`：个人机器的原始终端转录，且部分命令输出不完整。
- 后端 `scripts/__pycache__/`：Python 运行缓存。
- 后端文件名含 `fix weekly schedule OpenAPI paths` 的异常文件：疑似误生成文件，不纳入业务提交，本次不删除。
- `docs/test-results/2026-12-29-full/`、`2026-12-29-analysis/`：中间过程、首次失败、环境报错及本机运行脚本。
- 最终修复目录中的 `navigation-first.txt`、`routing-test.txt`、`patient-test.txt`：早期失败或中止记录。

这些文件在最后的 `git status --short` 中继续显示为未跟踪是预期结果。不要为了清空状态追加 `git add .` 或 `git add -A`。

每一组 `git diff --cached --check` 均应通过后再提交；如果 add、检查或 commit 报错，先停止处理该错误。以上命令不执行 pull、rebase、强推或数据库操作。
