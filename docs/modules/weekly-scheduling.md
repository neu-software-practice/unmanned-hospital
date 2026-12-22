# 门诊周排班

管理员选择北京时间的自然周、一个科室与候选医生，输入自然语言规则。Spring AI 排班 Agent 先把规则转换为硬约束和软偏好，再调用服务端确定性求解器。固定出诊、不可排班、每半天最低出诊人数、每人每周最多班次和每场号源数属于硬约束，工作量均衡和避免连续日期出诊属于受支持的软偏好。程序求解并校验后生成草稿。无解时返回具体冲突，不保存部分班表。Agent 不会直接发布排班。

## 运行联合演示

在后端 `deploy/.env` 设置 `SCHEDULE_ADMIN_USERNAME` 和 `SCHEDULE_ADMIN_PASSWORD_HASH`。密码使用本机生成的 bcrypt 哈希，在 `.env` 中用单引号包裹，保留哈希中的 `$` 字符。清空这两个设置可关闭排班管理员入口。网关还需要可用的 `JWT_SECRET` 和门诊服务连接，`make up` 使用它为本机生成的网关签名和内部令牌配置。生成草稿使用 `TRIAGE_LLM_API_KEY`、`TRIAGE_LLM_BASE_URL`、`TRIAGE_LLM_MODEL`。 [环境变量示例](../../deploy/.env.example)

在前端 `admin-frontend/.env.local` 设置 `VITE_ADMIN_API_MODE=unified-scheduling`，`VITE_GATEWAY_URL` 设为本机联合网关地址。运行 `npm ci` 和 `npm run dev`，从开发服务器登录并进入「门诊排班」。

1. 选下一周、皮肤科与李舒雅、赵明哲。输入「周一上午和下午均至少安排 1 名医生。李舒雅周一上午必须出诊，周一下午不能出诊。每人每周最多 1 班，每场 5 个号源」。
2. 生成草稿，检查李舒雅在周一上午、赵明哲在周一下午。调整某场号源量，保存并核对版本递增。可另试将周一下午改为至少 2 名医生，查看无法满足的时段。
3. 发布后，在患者端用 `patient_zhang` 登录，选择皮肤科及对应日期，核对新班次和余号。也可按日期、科室和医生查号，再完成一笔预约。 [患者端查号接口](../api/openapi.yaml)

管理员对草稿不满意时，可以直接编辑班次和号源、锁定已确认的班次后重新生成，或在版本历史中查看快照、比较差异并恢复旧版。恢复操作会创建新的草稿版本，不会回退历史编号，也不会自动发布。锁定班次会作为硬约束传给求解器，重新生成时必须原样保留。

## 接入提案

| HTTP 方法和路径 | 用途 |
| --- | --- |
| `POST /v1/auth/schedule-admin/login` | 联合演示的排班管理员登录。最终账号来源和角色由架构组评审。 |
| `GET /v1/admin/doctors` | 带排班管理员令牌读取 `record.ListDoctors`，使用统一 `doctor_id` 和科室名称。 |
| `GET /v1/admin/schedules` | 按周读取周总表。指定 `department` 时读取该科室。 |
| `POST /v1/admin/schedules/draft` | 提交周、科室、候选医生与规则，生成草稿。 |
| `PUT /v1/admin/schedules/draft` | 提交修改后的草稿。程序再次检查硬约束。 |
| `GET /v1/admin/schedules/revisions` / `GET /v1/admin/schedules/revisions/{revision}` | 查看不可变版本历史和指定版本快照。 |
| `GET /v1/admin/schedules/diff` | 比较两个版本的新增、移除和变更班次。 |
| `POST /v1/admin/schedules/restore` | 复制历史版本为新的草稿版本。 |
| `POST /v1/admin/schedules/publish` | 发布当前版本到患者预约号源。 |

`week_start` 为北京时间周一，`date` 使用 `YYYY-MM-DD`，`time_slot` 为 `AM` 或 `PM`，`capacity` 为 1 到 10000 的整数。生成草稿时选择 1 至 40 位本科室医生，规则至少包含一个固定班次或最低覆盖要求，并明确每班默认容量。省略每周班次上限时按每人最多 14 班处理。可以手动调整单班容量，保存时仍校验规则。每科室每周拥有一份排班。`revision` 从 1 开始，重生成或保存成功后递增，更新或发布时对照版本。日期及医生视图以同一份周表筛选。

排班接口使用公共响应包体和 `snake_case`。按周总览返回 `{schedules, issues}`，指定科室返回 `{schedule, issues}`。草稿状态为 `DRAFT`，发布后为 `PUBLISHED`。生成或修改遇到规则冲突，返回 `code: 0`、`data.schedule: null` 和 `data.issues`，原草稿保留。生成成功时可返回 `agent_summary`，用于展示 Agent 对求解结果的说明。旧版本或尝试修改已发布周表返回 `40901`。同版本重复发布返回已有结果。

## 发布和预约

发布在 `hospital_triage` 的同一个短事务里写入患者预约号源并更新周表状态。门诊排班与导诊只查询已发布且有余号的时段，省略日期时默认从北京时间当天起查 14 天。已有预约的班次须保留，容量须至少覆盖已有预约人数。演示号源初始化会跳过已发布周表覆盖的科室和日期。模型和医生目录调用均在事务外执行。

联合评审事项包括排班管理员账号来源、`SCHEDULE_ADMIN` 角色和管理员医生目录路径。试点通过统一网关读取 `record.ListDoctors`，按联合医生编号和科室核对候选人。`record` 管理医生资料，`ai-triage` 管理周表、号源和预约。
