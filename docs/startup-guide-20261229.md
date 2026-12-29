# 拉取代码后的启动说明

配套仓库：后端 `unmanned-hospital`，前端 `yunnao-medical-v2`。两边拉取对应分支的最新提交；仅拉取其中一个可能造成字段、地点目录或页面不一致。功能变化见 [本轮改动说明](update-summary-20261229.md)。

## 1. 环境准备

- 启动 Docker Desktop（Linux 容器），安装 Docker Compose、Go（满足后端 `go.mod`）、GNU Make。Linux/macOS 的 Make 流程还使用 Bash、OpenSSL。
- 前端建议 Node.js 22.12+ 的 22 LTS 版本及 npm；小程序安装微信开发者工具。Java 服务在 Docker 内编译，一般不需要为 `make up` 另外安装本机 JDK/Maven。
- 已有环境保留后端 `deploy/.env`、`deploy/.env.local*` 和各前端 `.env.local`，无需删数据库或 Docker 数据卷。
- 新环境需要自定义配置时，复制后端 `deploy/.env.example` 为 `deploy/.env` 后填写；不要覆盖已有配置或提交真实密钥。管理员登录使用后端配置的 `SCHEDULE_ADMIN_USERNAME`、`SCHEDULE_ADMIN_PASSWORD_HASH`。

## 2. 后端：一个入口启动

在 **`unmanned-hospital` 根目录**执行：

```bash
git pull
make up
```

Windows 如未安装 Make，或旧版 `make.exe` 报 DLL 错误，使用等价入口：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\up.ps1
```

该流程会启动基础组件、初始化业务库与迁移、编译 Go、构建 Java 镜像、启动业务服务并预热缓存。默认业务网关为 `http://127.0.0.1:8080`。

**默认 demo 配置下，新库与已有演示库都不需要手工导入导航 SQL。** ai-triage 启动会执行建表及导航图、成本快照、地点介绍初始化；`make up` 会重新构建和创建应用容器，因此会带入本次更新。管理员已编辑的地点介绍按种子规则保留。单纯 `docker restart` 不会把仓库的新文件装进旧镜像。

这里依赖默认的 `TRIAGE_SPRING_PROFILES=demo`。改用其他 profile 或自建医院地图的环境需另行管理数据；`EXAM_INIT_NAVIGATION_DEMO=auto` 只控制独立 seed 容器，不能替代 demo profile 的更新流程。演示患者检查任务不会因为启动而自动创建、开始执行。

## 3. 患者端：微信小程序为主

在 **`yunnao-medical-v2` 根目录**先 `git pull`，再进入患者工程。新环境或依赖锁文件变化后运行 `npm ci`，已有依赖且未变化时可直接启动。

`patient-frontend/.env.local` 的本地配置：

```dotenv
VITE_PATIENT_API_MODE=unified
VITE_API_BASE_URL=http://127.0.0.1:8080
```

```bash
cd patient-frontend
npm ci
npm run dev:mp-weixin
```

微信开发者工具打开/导入该患者工程的 `dist/dev/mp-weixin`，等待编译完成。真机调试需把 API 地址改为手机可访问的局域网地址或已配置的 HTTPS 地址，不能使用手机自己的 `127.0.0.1`；录音、请求和上传还需满足小程序对应权限及域名配置。修改环境变量后重新编译。

可选 H5 联调：同一目录运行 `npm run dev:h5`，默认地址 `http://127.0.0.1:5177`。患者端没有通用的 `npm run dev` 命令。

## 4. 医生端、管理端及其他页面

按需要打开新终端启动，每个工程分别安装依赖：

| 工程 | `.env.local` 关键配置 | 安装与启动 | 默认访问地址 |
| --- | --- | --- | --- |
| `doctor-frontend` | `VITE_DOCTOR_API_MODE=unified`、`VITE_API_BASE_URL=http://127.0.0.1:8080` | `npm ci`，然后 `npm run dev -- --port 5178` | `http://127.0.0.1:5178/doctor/` |
| `admin-frontend` | `VITE_GATEWAY_URL=http://127.0.0.1:8080`、`VITE_ADMIN_GATEWAY_URL=http://127.0.0.1:8090` | `npm ci`，然后 `npm run dev` | `http://127.0.0.1:5174/operations` |

管理端使用默认联合模式，勿设成 `VITE_ADMIN_API_MODE=legacy`。登录后“地点资料”在 `/navigation-places`，“门诊排班”在 `/schedules`。

可选多端 H5 联调：在前端仓库根目录运行 `bash scripts/dev-clinic.sh`，会启动患者、医生、检验科、药房、自助机五端；它不包含管理员端，也不替代患者小程序编译。已安装过旧依赖时，先在对应工程运行 `npm ci`。

## 5. 启动后的快速验证

1. Docker 中 MySQL、ai-triage、exam-scheduling、gateway 等服务应健康；初始化容器成功退出是正常现象。启动命令报错时先处理错误，不把已有容器仍运行视为本次更新成功。
2. 患者退出导航页再进入：点击地点标签可查看介绍，普通导航可设起点/目的地，检查导航不允许替换既定终点。
3. 规划“便民服务点 → 内科候诊区”或“便民服务点 → 胸外科诊室”，应穿过大厅可通行部分并绕开中央半圆实体。当前快照为 `west-riverside-demo-v5-hall-obstacles`，122 地点、579 节点、1932 条边记录（含禁用边）、14884 条成本；旧检查计划可能需要重新规划。
4. 通过正常挂号就诊流程生成检查单，确认首页/检查页只显示当前预约关联项目；切换就诊、无当前就诊时，不混入历史项目。报到后显示候检，检验科完成采样后更新进度。
5. 管理端进入“地点资料”，修改一条介绍保存；患者重新进入后应看到更新。
6. 打开“我的处方”，应只展示处方相关药品订单，挂号费、检查费不混入；从旧链接进入非处方订单时，应提示查看相应缴费记录，不展示取药码。

## 6. 常见问题

- **Docker 拉取镜像或 Maven 下载依赖失败**：检查镜像仓库、Maven Central 的网络/代理后重试原启动命令。此前本机出现过 TLS 握手失败，未完成全栈重建；不是重复导入 SQL 能解决的问题。
- **前端有新功能但接口 404、地点不全**：确认两仓库都更新，并已重新构建后端及前端；不要继续运行旧镜像、旧小程序包。
- **端口不是 8080**：在后端配置 `GATEWAY_PORT`，并同步前端 API 地址；真机地址还需可从手机访问。
- **报到按钮受时间限制**：默认执行正常时间规则。确需临时全天演示时使用后端 `scripts/set-temporary-hours.ps1`，设置到期时间并同步前后端；无需为了测试永久放开校验。

以上为本地开发/演示启动流程。正常拉取更新不需要删除数据卷、手工改患者记录或重置检查任务。
