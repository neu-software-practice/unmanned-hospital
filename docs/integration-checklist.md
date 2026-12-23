# 合并到 ai-triage 分支前的检查清单

- [ ] 确认当前本地 Git 工作区确实处于 `ai-triage`，且工作区干净。
- [ ] `git fetch origin` 后确认 `origin/ai-triage` 存在；不要 checkout/push `main`。
- [ ] 查看 `ai-triage` 分支中 `service/ai-triage` 的实际构建配置；本模块为 Spring Boot 3.4 / Java 21，不要覆盖不同技术栈的服务。
- [ ] 确认目标服务是否已经包含同一组检查调度表/API，避免重复添加。
- [ ] 确认 `hospital_triage` 已先执行 `schema/navigation-schema.sql` 并导入导航成本数据。
- [ ] 经数据库负责人批准后执行 `V1__exam_scheduling.sql`（等同交接包 `schema/exam-scheduling-schema.sql`）。
- [ ] 确认 `source_system`、外部患者 ID 到 `patient_id` 的映射、`exam_item_id` 字典、检查室 `location_id` 映射。
- [ ] 为所有检查项目和排队中的任务补齐 `estimated_service_s`，不要依赖默认服务时长。
- [ ] 确认队列服务提供 `WAITING` / `IN_SERVICE` / 终态、优先级、入队和服务开始时间。
- [ ] 确认网关可信注入 `X-Patient-Id`；客户端不得自行提交该 Header。
- [ ] 确认服务间令牌只在内网使用，不能进入小程序或医生 Web 前端。
- [ ] 将 `docs/openapi-exam-scheduling.yaml` 经三组审阅后合并到唯一 `api/openapi.yaml`，不要直接覆盖 OpenAPI。
- [ ] 在 `ai-triage` 分支运行单测、构建、接口冒烟和数据库回滚演练。
- [ ] 仅提交本模块和获批的 API/SQL 增量；提交前再次确认 `git branch --show-current` 输出 `ai-triage`。
