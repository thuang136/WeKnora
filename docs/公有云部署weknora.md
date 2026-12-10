# 公有云部署 WeKnora

本文记录 2026 年 12 月 6 日在阿里云华东 2（上海）部署 WeKnora 标准版及其 Candy 集成的过程。实例标识、IP、邮箱和凭据均使用占位符。

## 部署拓扑与版本

| 项目 | 本次部署 |
| --- | --- |
| WeKnora | 独立 ECS，Alibaba Cloud Linux 3，x86_64，2 核，系统可见内存约 1.8 GiB，4 GiB Swap，40 GB 系统盘 |
| Candy | 同地域轻量应用服务器，计划在 WeKnora 完成模型与资料验收后接入 |
| 应用版本 | WeKnora 集成分支 `codex/weknora-app-integrations` 的 `bd6c90bd4`，应用、管理界面和文档解析均由此提交构建 |
| 容器 | `app`、`frontend`、`docreader`、`postgres`、`redis` |
| 存储 | Compose 持久卷，ParadeDB/PostgreSQL 17 存储业务与检索数据，文件使用本地持久卷 |
| 网络 | API 初始绑定 ECS 的 `127.0.0.1:8080`，管理界面绑定 `127.0.0.1:8081`，通过 SSH 本地转发访问管理界面 |

WeKnora 是 Candy 孩子空间开通、资料入库与按科目问答的上游。先准备 WeKnora，再接 Candy 的 API 与 Worker，最后验收小程序。标准版文档建议 4 核 8 GB 起步。本次 2C2G 已验证启动，资料导入和并发负载仍需实测。首期采用 PostgreSQL 检索和远程模型，未启用独立向量数据库、MinIO 或本地模型服务。 [安装与硬件要求](../website-docs/01-getting-started/02-installation.md)

## 1. 在 Mac 安装 Workbench CLI

使用阿里云官方安装脚本。本次安装到用户目录，校验通过后验证版本为 `v1.0.6`。在 Mac 运行 `workbench config`，选择 RAM 用户的 AK 模式，按提示输入凭据。 [安装及授权说明](https://help.aliyun.com/zh/ecs/user-guide/install-and-configure-workbench-cli-credentials)

```bash
curl -fsSL https://workbench-cli.oss-cn-hangzhou.aliyuncs.com/install.sh -o /tmp/workbench-install.sh
bash /tmp/workbench-install.sh --dir "$HOME/.local/bin"
"$HOME/.local/bin/workbench" version
"$HOME/.local/bin/workbench" config
```

| 检查或报错 | 本次处理 |
| --- | --- |
| ECS 首次连接报 `NoPermission.CreateWorkbenchSLR` | 由管理员在 ECS 控制台确认创建 `AliyunServiceRoleForECSWorkbench` |
| ECS 直连报 `Forbidden.Unauthorized` | 给 CLI 使用的 RAM 用户补齐 `ecs-workbench:LoginECSInstance` |
| 轻量服务器查询或直连报 403 | 给该 RAM 用户附加轻量服务器策略，包含 `swas-open:ListInstances`、`swas-open:LoginInstance` 和 `swas-open:EndInstanceSession` |

授权后继续使用原凭据。工作台登录成功后先确认系统版本、架构、内存和空间。 [ECS 控制台首次连接](https://help.aliyun.com/en/ecs/user-guide/workbench-overview/) · [轻量服务器 CLI 最小权限](https://help.aliyun.com/zh/simple-application-server/user-guide/connect-to-a-lightweight-application-server-through-workbench-cli)

```bash
workbench exec --product ecs -i '<ECS_INSTANCE_ID>' -r cn-shanghai \
  -c 'uname -m && nproc && free -h && df -h / && head -5 /etc/os-release'
```

## 2. 在 WeKnora ECS 安装 Docker

通过 Workbench 登录 ECS，以下在服务器执行。安装包下载曾超时，重试后完成。实测 Docker Engine 26.1.3、Compose v2.27.0、Buildx v0.14.0。 [阿里云 Docker 安装说明](https://help.aliyun.com/en/ecs/user-guide/install-and-use-docker)

```bash
curl -fsSL https://mirrors.aliyun.com/docker-ce/linux/centos/docker-ce.repo \
  -o /etc/yum.repos.d/docker-ce.repo
dnf -y install dnf-plugin-releasever-adapter --repo alinux3-plus
dnf -y install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
systemctl enable --now docker
docker version
docker compose version
docker buildx version
systemctl is-active docker
systemctl is-enabled docker
```

## 3. 在本地构建并导出离线包

从集成提交导出干净的构建目录。Mac 使用 Apple Silicon，构建和导出均显式指定 `linux/amd64`。将以下三条构建命令放在导出的源码根目录执行。

```bash
docker buildx build --platform linux/amd64 --load -f docker/Dockerfile.app \
  --build-arg COMMIT_ID_ARG=bd6c90bd4 -t weknora-candy-app:bd6c90bd4 .
docker buildx build --platform linux/amd64 --load -f docker/Dockerfile.docreader \
  --build-arg COMMIT_ID_ARG=bd6c90bd4 -t weknora-candy-docreader:bd6c90bd4 .
docker buildx build --platform linux/amd64 --load \
  --build-arg VITE_FRONTEND_COMMIT=bd6c90bd4 -t weknora-candy-ui:bd6c90bd4 frontend
```

本次默认镜像加速器返回 403，Docker Hub 直连超时。构建使用临时 Dockerfile 从可用的镜像中转下载基础镜像，保留原有固定摘要。应用运行依赖曾在 Debian 源下载超时，使用阿里云 Debian HTTPS 镜像重试成功。源码仓库中的 Dockerfile 未修改。

导出应用、文档解析及依赖三份镜像包。第三份包含管理界面、`paradedb/paradedb:v0.25.11-pg17` 和 `redis:7.0-alpine`。导出前用 `docker image inspect --platform linux/amd64` 核验架构，特别是多架构数据库镜像。使用 `docker image save --platform linux/amd64` 导出，再用 gzip 压缩。

随镜像包交付对应提交的源码与配置压缩包，含 `docker-compose.yml`、`.env.example`、`config/config.yaml` 和部署覆盖文件 `compose.candy.yml`。覆盖文件使用以下配置。

```yaml
services:
  app:
    image: weknora-candy-app:bd6c90bd4
    pull_policy: never
    ports: !override
      - "${WEKNORA_API_BIND_IP:-127.0.0.1}:8080:8080"
  frontend:
    image: weknora-candy-ui:bd6c90bd4
    pull_policy: never
    ports: !override
      - "127.0.0.1:8081:80"
  docreader:
    image: weknora-candy-docreader:bd6c90bd4
    pull_policy: never
```

本地用合成配置启动五个容器，API 健康检查和前端 HTTP 均通过。对镜像归档、配置包和部署说明生成 `SHA256SUMS`。本次上传文件约 2.5 GB。

## 4. 上传、校验与离线加载

在 ECS 创建 `/opt/weknora-artifacts/bd6c90bd4/`。在 Mac 的产物目录中逐个上传文件，以下以应用镜像为例。

```bash
workbench upload app-image.tar.gz /opt/weknora-artifacts/bd6c90bd4/ \
  -i '<ECS_INSTANCE_ID>' -r cn-shanghai
```

在 ECS 上校验、加载和解压。完整加载后系统盘剩余约 19 GB。

```bash
cd /opt/weknora-artifacts/bd6c90bd4
sha256sum -c SHA256SUMS
docker load -i support-images.tar.gz
docker load -i app-image.tar.gz
docker load -i docreader-image.tar.gz
tar -xzf weknora-bd6c90bd4-config.tar.gz
cd weknora-bd6c90bd4
umask 077
cp -n .env.example .env
```

## 5. 配置并启动 WeKnora

在 ECS 的 `.env` 中设置下表配置，保留模板中 PostgreSQL、Redis 和 docreader 的容器网络地址。

| 变量 | 用途 |
| --- | --- |
| `DB_DRIVER=postgres`、`RETRIEVE_DRIVER=postgres` | 业务数据和检索由 PostgreSQL 提供 |
| `STORAGE_TYPE=local`、`OLLAMA_OPTIONAL=true` | 本地卷存储资料，模型配置使用远程服务 |
| `DB_PASSWORD`、`REDIS_PASSWORD` | 分别生成独立随机密码 |
| `SYSTEM_AES_KEY` | 用 `openssl rand -hex 16` 生成一次，备份并在升级时沿用 |
| `CANDY_INTEGRATION_ID`、`CANDY_PROVISIONING_TOKEN` | 指定集成实例和随机服务令牌，后者与 Candy 的 `WEKNORA_PROVISIONING_TOKEN` 一致 |

```bash
docker compose -f docker-compose.yml -f compose.candy.yml config --quiet
docker compose -f docker-compose.yml -f compose.candy.yml up -d \
  --no-build --pull never --wait postgres redis docreader app frontend
docker compose -f docker-compose.yml -f compose.candy.yml ps
curl -fsS http://127.0.0.1:8080/health
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8081/
free -h
docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'
```

启动后 API 返回 `{"status":"ok"}`，管理页面返回 HTTP 200。空载快照显示系统可用内存约 931 MiB，Swap 已用约 37 MiB。应用约 248 MiB，文档解析约 128 MiB，PostgreSQL 约 107 MiB。

## 6. 通过 SSH 隧道进入管理界面

首次 SSH 连接通过 Workbench 在 ECS 执行 `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`，核对本机终端显示的指纹。本次 root 连接失败时，服务器关闭了密码认证且 root 未配置公钥。

通过 Workbench 创建专用非 root 用户 `weknora-tunnel`，登录 shell 为 `/sbin/nologin`。为它配置独立 SSH 公钥，私钥保留在 Mac。公钥行使用 `restrict,port-forwarding,permitopen="127.0.0.1:8081",command="/bin/false"`。服务器额外按用户限制转发，禁止建立远程 shell、PTY 和反向转发。

```text
Match User weknora-tunnel
    AllowTcpForwarding local
    AllowStreamLocalForwarding no
    PermitOpen 127.0.0.1:8081
    PermitTTY no
    PermitTunnel no
    MaxSessions 0
```

修改 SSH 配置前保留备份，通过 `sshd -t` 后再重载。确认 `sshd -T -C user=weknora-tunnel,host=localhost,addr=127.0.0.1` 输出符合预期。然后在 Mac 建立隧道并保持终端开启。

```bash
ssh -N -o IdentitiesOnly=yes -o ExitOnForwardFailure=yes \
  -i ~/.ssh/weknora_shanghai_tunnel \
  -L 127.0.0.1:18081:127.0.0.1:8081 \
  weknora-tunnel@'<ECS_PUBLIC_IP>'
```

浏览器访问 [本机 WeKnora 管理界面](http://127.0.0.1:18081/)。本次通过隧道请求返回 HTTP 200。

## 7. 首次管理员、模型及 Candy 联调

1. 在 ECS 的 `.env` 设置 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL` 为管理员邮箱，仅重建应用容器。之后用指定邮箱在管理界面注册或登录。本次已确认应用容器读到配置，重建后健康检查通过。
2. 在管理界面添加并测试一个远程语言模型和一个 Embedding 模型，启用共享并分别设为默认模型。Candy 开通新孩子空间时使用可用的共享模型，缺少任一类型会返回 `409 integration_models_required`。
3. 通过私网互通将 Candy 主机接到 WeKnora ECS。确认网络可达后，将 `WEKNORA_API_BIND_IP` 设置为 ECS 私网 IP，仅允许 Candy 来源访问 8080。Candy API 与 Worker 配置 `WEKNORA_URL`、匹配的 `WEKNORA_PROVISIONING_TOKEN`、Candy 自己的 `WEKNORA_ENCRYPTION_KEY`。
4. 以合成孩子空间做开通和回执，对同一空间 ID 重试并确认复用，再用脱敏小文档验证上传、解析、科目问答和出处。记录解析期间的峰值内存、Swap 和容器重启情况。定期备份数据库、文件卷和密钥，并验证恢复。

```bash
docker compose -f docker-compose.yml -f compose.candy.yml up -d \
  --no-deps --no-build --pull never --wait app
```

## 已验收与待验证

| 项目 | 状态 |
| --- | --- |
| Workbench 两台上海实例连接、ECS Docker 安装与自启 | 已验证 |
| 五份运行镜像的 amd64 架构、归档 SHA-256、ECS 离线加载 | 已验证 |
| WeKnora 启动、API 健康、管理界面与 SSH 隧道 | 已验证 |
| 首次管理员引导邮箱生效、应用重新健康 | 已验证配置，管理员实际权限需以页面为准 |
| 远程语言模型和 Embedding 模型、文档解析入库、检索和带出处的问答 | 部署负责人确认通过 |
| Candy 私网、孩子空间开通与回执、微信真机 | 待验证 |
| 2C2G 解析峰值、持久数据恢复 | 待验证 |
