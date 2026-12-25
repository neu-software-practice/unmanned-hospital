# 问答质量看板

管理员通过 `GET /v1/admin/qa-quality/overview?from=YYYY-MM-DD&to=YYYY-MM-DD` 查看指定日期范围的统计。接口使用排班管理员身份，经统一网关鉴权。日期按 `Asia/Shanghai` 自然日解释，统计范围为半开区间 `[from, to)`，例如一周传周一和下周一。

## 统计口径

- **常见问题**合并就医帮助检索和健康问答记录。分组时忽略空白和标点，最多返回 20 项。
- **未解决问题**是就医帮助检索没有命中已发布知识条目的问题。未命中事件和原始问题会写入 `ai_triage_knowledge_queries`。
- **转人工次数**按成功创建的患者协助请求计数。
- **科室推荐情况**按推荐创建时间归属日期范围，统计推荐、关联预约、已完成就诊和患者反馈。合适率为评价合适的患者反馈数除以患者反馈总数，缺少患者反馈时返回 `null`。
- **问答总数**包含就医帮助检索记录和健康问答记录。未解决率为未命中就医帮助次数除以问答总数。

查询日志不记录未提交搜索词的页面打开或空查询，也不保存患者 ID。知识搜索记录在答案返回前保存，数据范围仅限患者实际提交的搜索。部署该功能前已有的知识搜索行为无法从历史知识内容中还原，因此日志表从启用后开始累计。

如果已有数据库是此日志表的早期版本并含有 `patient_id` 列，升级前执行一次 `ALTER TABLE ai_triage_knowledge_queries DROP COLUMN patient_id;`。新建数据库无需执行这条迁移。

## 数据来源

- `ai_triage_knowledge_queries` 记录就医帮助搜索词、命中数、命中状态和时间。
- `ai_triage_health_chat` 提供健康问答问题。
- `ai_triage_patient_assistance_requests` 提供人工协助请求。
- `ai_triage_recommendations`、`ai_triage_appointments`、`ai_triage_appointment_visits` 和 `ai_triage_recommendation_feedback` 提供导诊推荐、预约、就诊和反馈统计。

运行 `ai-triage` 时会按 `application.yaml` 自动创建查询日志表。管理端路由位于统一网关排班管理员业务组下，运维端口不提供此业务接口。

启用 `demo` 配置时，`qa-quality-demo-data.sql` 会为本周和上周按上海时间初始化虚构的检索、求助、科室推荐和就诊反馈记录。周初可切换到上周查看完整一周。脚本使用独立的患者 ID 和未发布的历史号源，同一周重复初始化不会重复计数。
