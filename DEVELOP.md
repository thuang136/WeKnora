# WeKnora 本地开发

以下命令在当前 WeKnora 仓库根目录执行。后端从本地环境文件读取数据库配置，并使用本地文件存储，控制台通过 Vite 代理访问后端。需要 Go、Node.js 和 npm。

## 1. 配置本地管理员邮箱

本地管理员登录名见本机 .env.local 中的管理员邮箱配置。

在仓库根目录的 `.env.local` 填入你准备注册的邮箱。该文件由 Git 忽略。

```dotenv
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=
```

后端启动时通过 `ENV_FILE` 读取该文件。控制台启动后用同一个邮箱注册并设置密码。邮箱环境变量只指定哪个账号获得首次系统管理员权限，注册步骤负责创建账号。

## 2. 启动后端

```bash
mkdir -p .local-data/files
export ENV_FILE="$PWD/.env.local"
export STORAGE_TYPE=local LOCAL_STORAGE_BASE_DIR="$PWD/.local-data/files"
export APP_PORT=8080 GIN_MODE=release
export DOCREADER_TRANSPORT=grpc DOCREADER_ADDR=127.0.0.1:50051
go run -ldflags="-X google.golang.org/protobuf/reflect/protoregistry.conflictPolicy=warn" ./cmd/server
```

当前本地环境使用 Docker 上的 PostgreSQL，先运行 `docker start candy-weknora-postgres`。连接参数在 `.env.local` 中，目标为 `127.0.0.1:55432` 的 `weknora_dev`。如另建 SQLite 开发环境，可在它自己的环境文件中配置 `DB_DRIVER=sqlite` 和 `DB_PATH`。保持后端终端运行。后端启动后，在另一个终端执行：

```bash
curl -fsS http://127.0.0.1:8080/health
```

预期返回 `{"status":"ok"}`。如果 macOS 链接器提示 SDK 不支持的架构，并且已安装下述 SDK，可在同一终端设置后重试：

```bash
export SDKROOT=/Library/Developer/CommandLineTools/SDKs/MacOSX15.4.sdk
export CGO_LDFLAGS="-isysroot $SDKROOT"
```

## 3. 启动控制台

在另一个终端，从仓库根目录执行：

```bash
cd frontend
npm ci
VITE_DEV_PROXY_TARGET=http://127.0.0.1:8080 npm run dev -- --host 127.0.0.1 --strictPort
```

打开 [WeKnora 控制台](http://127.0.0.1:5173/)。首次拉取代码或锁文件变更后运行 `npm ci`。停止服务时，在对应终端按 `Ctrl+C`。

这个流程可验证控制台和账号登录。实际文档解析需要启动并配置 DocReader，模型问答需要可用的模型配置。Candy 跨服务开通还需配置应用凭证并运行 Candy 后台任务。
