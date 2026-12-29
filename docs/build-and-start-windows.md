# Windows 可复用构建与启动命令

在 `C:\D\projects\unmanned-hospital` 执行：

```powershell
make up
```

该命令更新基础设施、幂等数据库结构迁移、构建 Go Linux 程序、使用容器内固定 Maven 3.9.9/JDK 17 构建导诊服务，并构建/启动检查调度及其他后端服务，最后预热缓存。不会运行 seed，也不删除数据库卷。本机无需安装 Maven/JDK 来执行此命令，但需要 Go、Docker Desktop 与 Docker Compose。首次构建需要联网下载依赖。

如果本机旧版 GnuWin32 make 无法运行，可直接调用同一入口：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\up.ps1
```

以后后端修改代码后仍使用同一命令。`make build` 仅编译 Go 程序；Java 服务由 `make up` 的容器构建阶段打包。

患者微信小程序在 `C:\D\projects\yunnao-medical-v2\patient-frontend` 执行：

```powershell
$env:UNI_OUTPUT_DIR = Join-Path (Get-Location) 'dist/dev/mp-weixin'
npm run build:mp-weixin
Remove-Item Env:UNI_OUTPUT_DIR
```

然后在微信开发者工具打开或重新编译 `dist/dev/mp-weixin`。该命令会重新读取本地环境配置；只点击开发者工具的编译按钮不能代替源码构建。

患者 H5 构建：`npm run build:h5`。医生端、检验科端和管理端分别进入对应 `doctor-frontend`、`lab-frontend`、`admin-frontend` 目录执行 `npm run build`。依赖发生变化时先运行各目录的 `npm ci`。

Kafka 创建已存在主题时的命名 warning 不代表启动失败，最终以命令退出码与容器健康状态为准。原 Windows 启动中的 Bash 路径解析与本机 Maven 插件兼容问题已通过原生 PowerShell 入口及容器 Java 构建消除。

## 当前机器的镜像源阻塞

本次真实运行 `make up` 已通过 Windows 入口、数据库结构迁移和 Go 构建，但 Docker 基础镜像解析被当前镜像源 `docker.1panel.live` 拒绝（HTTP 403）。这与 Maven 插件兼容错误无关。

需要在 Docker Desktop → Settings → Docker Engine 检查 `registry-mirrors`，移除或替换返回 403 的镜像源。应用 Docker Engine 设置会重启 Docker，先确认本机其他容器可以中断。镜像下载恢复后，再运行本文的同一条 `make up`，无需改源码或清理数据库。

验证下载可用性：

```powershell
docker pull maven:3.9.9-eclipse-temurin-17
docker pull eclipse-temurin:17-jre
docker pull maven:3.9.9-eclipse-temurin-21
docker pull eclipse-temurin:21-jre
```

## 只重试缓存预热

如果服务已 Healthy，仅最后缓存预热失败，不必重新构建全部服务。在后端根目录运行：

```powershell
make warmup
```

Windows 也可直接执行 `powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\up.ps1 -WarmupOnly`。预热命令保存在容器内执行的 shell 文件中，避免 Windows PowerShell 5.1 破坏 HTTP 请求头引号；令牌只在容器内读取，不在宿主机输出。
