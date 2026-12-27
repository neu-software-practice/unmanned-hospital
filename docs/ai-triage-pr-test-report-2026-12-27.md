# AI 导诊分支 PR 验收测试报告

**测试日期：2026-12-27**　**测试目标：提交 PR 前的功能回归及接口兼容性验收（非生产级审计）**

## 1. 测试对象和结论

| 仓库 | 分支 | 本次测试提交 |
| --- | --- | --- |
| unmanned-hospital | `ai-triage` | `95addc1`（含演示患者 seed 密码修复） |
| yunnao-medical-v2 | `ai-triage-frontend` | `9b1f14c`（本地领先远端 1 个提交） |
| 后端合并目标参考 | 本地 `origin/main` | `4ab3c16` |

本报告记录 `ai-triage` 分支及用户本机复测结果。产品端验收范围为患者端、医生端、管理员端；其他独立端不纳入本轮前端验收。GitHub 远端 main 的最新状态未在本轮重新确认，分支比较以已记录的本地引用为准。

**最终结论：本轮约定的患者端、医生端、管理员端及后端回归验收通过。** OpenAPI 文档已修复并通过契约测试；Go 全量测试、两条 lint 命令及完整 `make smoke` 均通过；患者端真实流程 E2E 通过；医生端自动化测试 291/291 通过；管理员端登录及排班、知识库、QA 页面读取通过。真实 LLM 推理未执行（服务未配置模型，实时评估为 opt-in）；界面降级提示已验证。冻结 Thrift RPC 契约未修改。

## 2. 接口契约及合并影响

| 检查内容 | 结果 | 说明 |
| --- | --- | --- |
| 冻结 `idl/*.thrift`、`kitex_gen/` | 通过（静态） | 相对共同祖先无修改，与其他组的 RPC 接口无直接改动冲突。 |
| 语音导航新增接口 | 静态检查通过 | 患者端、网关及 exam-scheduling 均使用 `POST /v1/ai-triage/navigation/transcriptions`；multipart `file`、患者身份和内部令牌链路匹配。 |
| 智能排班历史分析 | 静态检查通过 | 三层使用 `GET /v1/admin/schedules/analytics`，`week_start`、`history_weeks`（1–12）一致；联合草稿新增 `history_aware`、`history_weeks` 为可选字段。 |
| 手动排班草稿保存 | 通过（文档已修复） | OpenAPI `PUT /v1/admin/schedules/draft` 与网关和前端一致。 |
| OpenAPI 文档结构 | 通过（已修复） | YAML 可解析，`TestCaseAssistantM1M2OpenAPIContract` 通过。 |
| 其他组新增 HTTP 端点 | 未发现新端点冲突（静态） | 对共同祖先与本地 main 的 OpenAPI operationId/方法/路径做差异比对，导诊新增的两个端点未与 main 新增端点重名或同方法同路径。 |
| 删除医生反馈、知识审核接口 | 兼容性提醒 | 当前前端源码中未找到实际调用，但已公开契约发生移除，需告知维护者。见 P2-01。 |
| 联合演示患者账号 | 兼容性提醒 | `P10001` 保持不变，登录名由 `patient_zhang` 改为 `patient`。见 P2-02。 |
| Git diff --check | 通过 | 当前后端提交相对共同祖先未检出空白错误。 |

### P1-01：接口文档不可解析，且排班操作路径错误（已修复）

- 位置：`docs/api/openapi.yaml:1031`，`history_weeks` 查询参数定义外层映射缺少 `}`；Python PyYAML 解析报错：`expected ',' or '}', but got '<scalar>'`（下一行 `responses`）。本地 `origin/main` 的文档可解析。
- 同文件第 1033 行起：`operationId: saveWeeklyScheduleDraft` 的 `put` 被置于 `/v1/admin/schedules/analytics` 下，实际路由见 `service/gateway/schedule_admin.go:77` 为 `PUT /v1/admin/schedules/draft`；前端 `admin-frontend/src/api/scheduling.ts` 亦请求 `/v1/admin/schedules/draft`。
- 复现：用任何 YAML 解析器打开该 OpenAPI；仅在内存中补齐缺失括号，解析成功且未发现重复映射键或无法解析的内部 `$ref`，但 operationId 的路径差异仍存在。
- 修复：补齐 schema 结束花括号，并将 `PUT saveWeeklyScheduleDraft` 移至 `/v1/admin/schedules/draft`。YAML 解析、路径/方法核对及 Go OpenAPI 契约测试均通过。

### P2-01：旧 HTTP API 移除（确认预期后告知仓库维护者）

相对共同祖先删除 5 个操作：

- `GET` / `PUT /v1/ai-triage/doctor/appointments/{id}/triage-feedback`
- `GET /v1/ai-triage/doctor/knowledge`
- `POST /v1/ai-triage/doctor/knowledge/{id}/review`
- `POST /v1/admin/knowledge/{id}/submit`

对应 Java Controller、Gateway 及文档均同步移除；当前独立前端 HEAD 未检出这些 API 的实际业务调用。若其他组依赖旧契约，则请求会失效。需求已经改为患者反馈及管理员直接发布，应说明接口废弃并确认无外部消费者；不建议未经需求确认恢复旧流程。

### P2-02：联合演示账号更名（联调需同步，不是患者 ID 变更）

`cmd/seed-records/main.go` 将 `P10001` 的演示登录名从 `patient_zhang` 调整为 `patient`，保留原 ID；分支内的 smoke test 和自带 demo 前端已同步。目标 main 仍有旧账号引用；独立前端部分测试 Mock 也使用旧账号。合并时确认演示统一使用新账号，避免其他组误认为登录接口故障；并验证已有数据升级以及新库 seed 均可成功。如果已有不同患者占用 `patient`，seed 会拒绝更名/验收，不应覆盖该患者。

### 合并说明（由仓库维护者处理）

本地 `origin/main` 与 `ai-triage` 分别独有 19、11 个提交。只读三方合并模拟发现实际冲突文件：`docs/api/openapi.yaml`、`service/record/handler/mysql_test.go`、`test/compose_test.go`。没有发现导诊业务实现文件本身的文本冲突。main 也有其他组独立的 IDL/网关改动，合并后需保留 main 的新契约与导诊 HTTP 改动；本次不代替维护者解决合并冲突。

## 3. 自动化测试和构建

| 测试项目 | 结果 | 证据/限制 |
| --- | --- | --- |
| 后端自带 `frontend`：`npm test` | 通过 | 7/7，包括登录鉴权、会话流程、支付幂等等。 |
| 独立前端 `admin-frontend`：`npm test` | 通过 | 10 个测试文件、69/69 用例，包含排班、知识库及 QA 接口。 |
| `admin-frontend`：`npm run build` | 通过 | TypeScript 检查和 Vite 生产构建成功；存在大包体及第三方注释告警，不作为 PR 阻塞。 |
| Java `ai-triage` 定向 | 通过 | 12/12，`MedicinePackageTextTest`（5）、`JointScheduleSolverTest`（6）、`ScheduleHistoryServiceTest`（1）。 |
| Java `ai-triage` 全量 | 通过 | 133/133，无失败、错误或跳过；初次动态代理附加权限受限，改用命令行预加载 Byte Buddy Java agent 后完成全量回归（无源码修改）。 |
| Java `exam-scheduling` 全量 | 通过 | 72/72，无失败、错误或跳过；同样预加载 agent 后完成，覆盖检查旅程、普通/语音导航、地点别名、排程和数据库初始化等。POM 重复声明 validation starter 为已有构建告警，不影响本轮测试。 |
| Go `go test ./...` | 通过（修复后） | 用户本机全量结果输出到 `test` 包，未见 `FAIL`；OpenAPI 契约测试通过。另新增 seed 密码单测通过。修复前失败记录见第 5 节。 |
| Go lint（Makefile 两条 lint 命令） | 通过 | 用户本机运行两条 `golangci-lint` 命令，均显示 `0 issues`。 |
| Compose 三份配置 `config --quiet` | 通过 | 包含主 Compose、检查排程 overlay、语音 overlay。 |
| Python STT / OCR | 语法通过 | 两个 `app.py` 使用 `ast.parse` 校验成功；未执行实际模型推理。 |
| 独立前端 `doctor-frontend` | 通过 | 用户最新结果为 31/31 测试文件、291/291 用例通过；先前两个超时用例本次均通过。 |
| 独立前端 `patient-frontend` | 通过 | 45 个测试文件、514/514 用例通过；`npm run build:h5` 构建成功。 |
| 其他前端（lab、pharmacy、dispenser） | 范围外 | 用户确认系统只验收管理员端、患者端和医生端；其余独立前端不纳入本轮测试。 |
| 患者端定向集成 E2E | 通过 | `make seed`、`make warmup` 后，用户运行 `go test -tags=integration -count=1 -timeout 3m -run '^TestEndToEndFlow$' -v ./test`，`TestEndToEndFlow` 通过。 |
| `make smoke` 完整集成冒烟 | 通过 | warmup 加载 30 个药品；`TestBackendE2E`、`TestTTHeader`（record/pharmacy/billing/consult/caseassistant）、`TestHTTP`、`TestEndToEndFlow` 均通过。两个实时 LLM 评估测试按配置跳过。 |

医生端首轮完整测试的两个失败项均为超时（并非已确认的接口或断言错误），后续复测已通过：

- `src/tests/router/caseAssistantRoutes.test.js:38`：未登录访问病历助手时，应重定向登录页并携带 `next`；5 秒测试超时。
- `src/tests/views/CaseAssistantPages.smoke.test.js:327`：病案、住院、文书、首页、护理、归档对话框；30 秒测试超时。

后续用户在医生端运行完整 Vitest，31/31 文件、291/291 用例通过；两个早期超时用例均包含在通过结果中。早期失败记录保留作测试历史，不代表最终结果。

## 4. 修复后的回归测试清单（验收范围参考）

以下清单是回归场景参考。已完成项目的最终结果见第 8 节；该清单中未覆盖的集成场景仍需与报告中的通过项区分。

| 优先级 | 场景 | 期望 |
| --- | --- | --- |
| P0 | 患者、医生、管理员登录，患者档案初次初始化 | 角色正确隔离；新演示账号对应 P10001；正常账号不受影响。 |
| P0 | 文本/语音导诊 → 推荐科室/医生 → 预约挂号 → 预问诊 → 到院报到、叫号 | 鉴权及返回字段一致；号源正确扣减；无重复挂号；非报到时段规则生效。 |
| P0 | 门诊问诊 → 开检查 → 缴费 → 检查任务 → 导航（普通、语音）→ 到达/完成 → 医生看结果 | 网关正确传递身份；地点 ID/路径/检查室匹配；流程状态一致。 |
| P0 | 开处方 → 患者缴费 → 药房取药码/核销 → 订单/病历状态 | 不破坏其他组原有支付、取药及病历功能；重复操作保持幂等。 |
| P1 | 管理员历史排班分析、联合草稿生成、人工编辑保存、发布、恢复版本 | GET analytics 与 PUT draft 分离；旧客户端省略新参数仍可工作。 |
| P1 | 医院知识草稿/发布、患者检索与反馈、药品知识管理/识别/问答、QA 看板 | 现有发布和查询不受影响；错误输入有正常提示；OCR/语音服务 unavailable 时功能合理降级。 |
| P1 | 病历/住院、在线问诊、药房、检验端的已有功能 | 其他组已提供的接口及角色无回归，尤其是共用网关与认证调用。 |

建议复测命令：

```powershell
# 后端仓库（Go）
go test ./...
make lint
# Windows 无 make 时按 Makefile 执行
golangci-lint run ./...
golangci-lint run --build-tags=integration ./test ./service/pharmacy/biz ./service/billing/handler ./service/record/handler ./service/caseassistant/dal
# Java 服务：分别在 service/ai-triage 和 service/exam-scheduling 中执行
mvn test
# 两仓库各现有前端子项目
npm test
npm run build
# patient-frontend 用 npm run build:h5
# Docker 可用且确认是联调用数据库后，按仓库文档启动并执行
make smoke
```

通过标准：关键接口文档可解析，实际路径、方法、鉴权及核心字段一致；前后端关键链路能够走通；修复后既有业务不回归；仓库维护者处理冲突后的合并版本仍通过 Go/Java 及受影响前端测试。无需追求生产级压力或极端异常测试，但未执行项不可记为通过。

## 5. Go 全量回归补测（2026-12-27）

### 5.1 执行结果

使用隔离的 Go 构建缓存（复制现有缓存以避免沙箱写入限制），在后端当前分支 `ai-triage` / `aa4e6be` 上连续完成两轮，不依赖历史测试结果缓存：

~~~powershell
go test -p 6 -count=1 -timeout 3m ./...
go test -p 6 -count=1 -timeout 3m -json ./...
~~~

历史结果（OpenAPI 修复前）：两次均返回退出码 1，且唯一失败测试一致。第二轮 JSON 统计如下（“测试节点”包括子测试，不等同于独立顶层用例数量）：

| 项目 | 通过 | 跳过/无测试 | 失败 |
| --- | ---: | ---: | ---: |
| 测试节点 | 409 | 3 | 1 |
| Go 包 | 31 | 28 | 1 |

唯一失败：

~~~text
--- FAIL: TestCaseAssistantM1M2OpenAPIContract
    caseassistant_openapi_test.go:21: yaml: line 1030: did not find expected ',' or '}'
FAIL github.com/neu-software-practice/unmanned-hospital/test
~~~

该错误即前文 P1-01，已通过文档修复消除。修复后的用户本机全量 Go 测试结果见第 7.2 节和第 8 节，OpenAPI 定向契约测试及全量测试均未再报告该失败。

### 5.2 关键回归证据

| 测试/模块 | 结果 | 说明 |
| --- | --- | --- |
| Go Gateway、Record、Billing、Pharmacy、Consult、CaseAssistant | 通过 | 各业务包的常规全量测试均已结束，未发现额外失败。 |
| `TestFrozenIDL` | 通过 | 冻结 RPC 契约门禁。 |
| `TestNoNetworkCallsInsideDBTransactions` | 通过 | 数据库短事务门禁。 |
| Kafka DLQ `TestProcessBatch...`（3 个） | 通过 | 消费失败/死信相关测试。 |
| `TestBackendE2E` | 通过 | 仓库原生集成测试，真实 Go 网关与 RPC 服务协作，使用 SQLite、miniredis、模拟支付/LLM、进程内事件桥接。不是独立前端与完整 Docker 后端 E2E。 |

本次 Go 全量测试通过；原生 Go E2E 使用进程内服务和模拟依赖，不能替代 Docker 服务栈验证。独立 `make smoke` 的最终状态另见第 8 节。

### 5.3 前后端联调状态（初测记录，后续结果见第 8 节）

- Docker Engine API 在当前测试环境返回 permission denied，网关 8080/8090 和其他相关本机端口初次探测不可用。
- 临时 Java H2 隔离启动尝试遇到 MySQL DDL 与 H2 的类型/约束兼容差异，未取得有效端到端结果；不将此记为业务缺陷，也不将其算作联调通过。
- 初测时用户尚未启动完整服务；之后患者端和管理端真实页面测试、患者定向 smoke 已取得结果，见第 6、8 节。

本节保留初测时的环境状态；用户后续已完成患者端与管理员端实际页面测试，且患者定向集成 E2E 通过，详见第 6、8 节。

## 7. 后续管理端联调及 OpenAPI 修复

### 7.1 管理端实际页面

按用户确认的范围仅继续患者端和管理员端，未测试医生端。通过本地管理端使用用户提供的演示管理员账号登录，验证页面及实际服务数据：

| 功能 | 结果 | 实测证据及范围 |
| --- | --- | --- |
| 管理员登录及会话 | 通过 | 页面显示 `schedule-admin` 和“门诊排班管理员”，跳转后仍保持登录。 |
| 门诊排班读取 | 通过 | 读取 2026-12-28 至 2027-01-03 周排班；显示多科室和医生班次。没有改动、保存或发布排班。 |
| 医院知识库 | 通过（只读） | 读取 6 条内容，包括已发布和草稿状态；没有编辑或发布。 |
| 药品知识库 | 页面通过，内容为空 | 页面正常加载，但当前显示“暂无药品知识”，因此没有可验证的药品条目编辑、发布流程。 |
| 问答质量 | 通过（空态） | 统计及列表加载正常；选定周的问答、未解决问题、转人工和导诊推荐记录均为 0。 |
| 排班历史分析独立页面 | 未单独验证 | 直接访问 `/schedules/analytics` 仍显示排班页面；该管理端没有可见的单独分析页入口。文档中保留对应 HTTP GET 接口定义。 |

### 7.2 OpenAPI 文档修复及验证

本仓库没有名为 `openai.yml` 的文件。此前报告所指的是 `docs/api/openapi.yaml`：补齐历史排班分析 `history_weeks` 参数 schema 的结束花括号，并将 `saveWeeklyScheduleDraft` 的 `PUT` 操作移到 `/v1/admin/schedules/draft`，与实际网关路由一致。分析路径 `/v1/admin/schedules/analytics` 现在只描述 `GET`。

独立 YAML 解析验证通过：解析出 197 个 paths；`/v1/admin/schedules/draft` 含 `POST`、`PUT`，`/v1/admin/schedules/analytics` 仅含 `GET`。`git diff --check` 通过。用户随后在本机重跑 Go 测试：定向 `TestCaseAssistantM1M2OpenAPIContract` 明确 `PASS`；全量 `go test -p 6 -count=1 -timeout 3m ./...` 截图列出包级结果直至 `test` 包（7.186s），未见 `FAIL`，据截图结果判为通过。截图未包含 PowerShell 最终提示符/退出码，记录证据为测试输出完成且无失败行。Go 输出有 `dynamicgo` 仅支持 amd64 与 Go 1.17–1.24 的性能兼容警告；该提示不是测试失败。

本次仅修改 OpenAPI 文档和本报告；未更改业务实现、测试断言或演示数据。真实患者端的前次测试结果参见第 6 节，本轮未重复患者端全流程。

## 6. 真实部署前后端联调补测（2026-12-27）

用户启动后端和前端；通过浏览器访问实际运行的网关 `127.0.0.1:8080`、患者端 `localhost:5177` 和管理端 `localhost:5174`。网关响应自身的 JSON 404（公网路由未注册 /livez，非健康检查成功）；实际患者接口随后验证可用。由于命令行沙箱仍无法连宿主机 8080、Docker Engine 权限受限，未执行完整 Docker smoke；前端页面联调使用原始实现及实际数据，并非 Mock。用户将验收范围调整为患者端和管理员端，不再要求医生端真实页面联调。

### 6.1 患者端

使用独立演示账户 `qa_ui_1227_01`，不使用真实患者数据。在真实网关与服务上实际操作：

| 功能 | 结果 | 实测证据 |
| --- | --- | --- |
| 账号注册与会话 | 通过 | 注册成功，自动返回已认证首页，后续多个业务功能能读取凭证，刷新页面不丢会话。 |
| 科室、医生、排班和号源 | 通过 | 展示真实科室、医生、可预约日期；选择 2026-12-28 上午门诊后显示对应医生及 5 个剩余号源。 |
| 预约创建、查询、非时段报到限制、取消 | 通过 | 创建 APPT_8e813b1c-447e-43d7-a057-3544118ad2f5；详情显示待就诊、预约日期及医生；未到预约时段，报到按钮禁用；取消成功，返回挂号历史、重新查询仍为已取消。 |
| 常规院内导航 | 通过 | 地点目录 77 项，选择 1F 门诊大厅到 2F CT 检查，规划约 66 米路线；切换电梯偏好后路线指引由楼梯变为电梯，模拟导航进度开始更新。 |
| 检查导航 | 部分通过 | 新账户无检查项目，正常显示 0/0；地图区域同时出现“所选方式无法到达，请更换跨楼层方式”，为空态提示轻微不一致，未影响正常路线规划。实际检查单驱动的完整旅程尚未验证。 |
| 就医帮助 | 通过 | 返回 5 篇演示知识文章；搜索“初诊”得到对应文章，含来源、更新时间。 |
| 用药助手资料查询 | 通过 | 搜索阿莫西林、返回药品列表，确认药品后展示详细资料。 |
| AI 导诊文本 | 环境阻塞，降级提示通过 | 能进入会话页面，发送合成症状后明确提示“AI 导诊尚未配置模型，请使用手动挂号”；手动预约已实际通过。未验证模型推理及推荐。 |
| 用药问答 | 环境阻塞，降级提示通过 | 已确认药品后提交测试问题，显示“用药问答尚未配置模型”。未验证模型问答推理；非接口不一致的直接证据。 |
| 预存钱包 | 通过 | 初始余额 0；模拟充值 10 元，显示成功及收支；模拟提现 10 元，余额恢复 0，并显示两笔账本记录。不涉及真实资金。 |
| 门诊缴费、处方、检查报告 | 空态通过 | 独立新账号显示 0 笔订单、0 张处方、0 项检查，无错误提示。非空数据、实际收费和取药状态未测试。 |
| 智能随访、危急值 | 空态通过 | 0 项随访及预警，正常展示业务空态。 |
| 就诊后反馈 | 前置条件通过 | 未完成就诊时提示完成就诊后才可提交反馈。 |

测试数据处理：测试预约已取消；模拟充值已经等额提现，测试钱包余额恢复为 0；合成患者账号、预约取消记录及模拟收支账本作为测试证据留存。不删除或修改其他患者数据，不更改源代码。

### 6.2 管理员端

后续用户提供本地演示管理员凭证后，已登录管理端并验证排班页面读取、多科室班次显示、医院知识库条目读取及 QA 质量统计空态。页面级检查通过；未在本轮实际编辑或发布排班/知识条目，药品知识库当前为空。

### 6.3 真实 HTTP 全流程脚本

`test/joint_workflow.py` 的完整检查、取药及病历联动流程没有取得本轮运行结果，不计入通过项。患者和医生核心在线问诊、过敏拦截及处方结算链路由定向 `TestEndToEndFlow` 覆盖并通过，见第 8 节。

## 8. 用户本机复测结果及范围更新

本轮验收只覆盖管理员端、患者端、医生端及后端 Go 相关测试；lab、pharmacy、dispenser 独立前端不属于验收范围。

| 项目 | 最终结果 | 用户提供的证据 |
| --- | --- | --- |
| Go 全量测试 | 通过 | `go test -p 6 -count=1 -timeout 3m ./...` 输出完整至 `test` 包，无 `FAIL`。修复后 OpenAPI 契约测试通过。 |
| Go lint | 通过 | 两条 `golangci-lint run` 命令均输出 `0 issues`。 |
| Go seed 患者密码测试 | 通过 | `TestResetDemoPatientPassword` 通过；只重置确认属于 `P10001` 的本地演示账号 `patient`。 |
| 患者登录与业务定向 E2E | 通过 | 登录探测返回 `code=0`；`make warmup` 加载 30 个药品后，定向 `TestEndToEndFlow` 通过，覆盖登录、过敏拦截及处方结算链路。 |
| 患者端前端 | 通过 | 45 个测试文件、514/514 用例通过，H5 构建成功。 |
| 医生端前端 | 通过 | 31/31 测试文件、291/291 用例通过。 |
| 管理员端前端 | 通过 | 10 个测试文件、69/69 用例通过，生产构建通过。 |
| 管理员端实际页面 | 通过（已验证读取流程） | 登录成功；排班、医院知识库和 QA 质量页面加载实际服务数据。未执行排班/知识条目的编辑发布操作；药品知识库为空态。 |
| Java AI 导诊及检查排程 | 通过 | `ai-triage` 133/133、`exam-scheduling` 72/72。 |
| 完整 `make smoke` | 通过 | 最新完整输出先 warmup 并加载 30 个药品；`TestBackendE2E`、全部 5 个 `TestTTHeader` 子项、`TestHTTP`、`TestEndToEndFlow` 均通过，命令以 `PASS` 和 `ok .../test 8.867s` 结束。两个实时 LLM 评估测试因未设置 opt-in 环境变量而跳过。 |

患者 seed 登录曾因旧演示账号密码哈希未更新而返回 401；`cmd/seed-records` 现会在验证 `patient` 对应 `P10001` 后重置本地演示密码。caseassistant demo seed 现为 `DOC_DEMO_01` 写入演示病区授权。`make smoke` 依赖 warmup 前置步骤刷新 pharmacy Redis 镜像。用户最新运行中 warmup 加载 30 个药品，完整 smoke 所有检查通过。

Go 输出中的 `dynamicgo` 架构/Go 版本提示是性能兼容警告，不是测试失败。两个实时 LLM 评估用例仍需显式设置环境变量才会执行，不包含在本次全绿结论中。

