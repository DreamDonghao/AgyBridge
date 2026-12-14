# AgyBridge

[![Docker](https://github.com/DreamDonghao/AgyBridge/actions/workflows/docker.yml/badge.svg)](https://github.com/DreamDonghao/AgyBridge/actions/workflows/docker.yml)

AgyBridge 封装了 Google 官方的 Antigravity CLI（`agy`），让你可以用 OpenAI Chat Completions 格式的请求调用 AGY 中可用的模型。

推理通过官方 `agy acp --stdio` 运行。支持流式和非流式对话、图片输入、工具调用和结构化输出。你可以在 Web 管理面板中登录 AGY、查看模型额度、管理 API 密钥和配置代理。

AgyBridge 是非官方项目。请先阅读 [Google 对第三方软件的说明](https://antigravity.google/docs/faq/)。Google 允许第三方界面通过 ACP 使用原版 AGY，也允许委派任务给 AGY。禁止将其作为外部代理循环的原始模型代理或推理后端，禁止多人共享、汇集或转售个人权益。协议兼容不代表具体用途获准。
使用者需自行登录 AGY，遵守账号适用的使用条款和额度限制。镜像不包含登录数据或 API 密钥。

## 请求如何处理

AgyBridge 把请求 JSON 和英文适配提示词放进一条 ACP 用户消息。它保留用户原文，要求 AGY 默认用用户的语言回答。比如，中文提问默认用中文回答，也可以明确要求「请用英文回答」。

- **对话上下文**由客户端提供。每个请求新建独立会话，多轮对话请在 `messages` 中带上所需历史。各角色由提示词引导 AGY 解析，不能依赖原生角色隔离。
- **内置联网**由 AGY 按需决定。提示词允许搜索和读取网页，实际可用性取决于 AGY 和权限。即使没传 `tools`，也可能发生联网。请勿把 `tool_choice: "none"` 当作禁止联网的开关。
- **外部函数**由客户端执行。只有请求中声明的函数才会出现在 `tool_calls` 中。响应和请求日志不提供 AGY 内置搜索的调用明细。
- **图片**以独立的 ACP 图片块发送，原位置用 `[Image 1]` 等标记对应。图片的 Base64 数据不会作为提示词文本发送。

## 直接运行 Docker 镜像

支持 Linux AMD64 和 ARM64。以下命令仅绑定本机，默认将登录数据和配置保存在命名卷中。

```sh
docker pull ghcr.io/dreamdonghao/agybridge:latest
docker run -d --name agybridge --init --restart unless-stopped \
  -p 127.0.0.1:7779:7779 -v agybridge_agy-home:/home/agy \
  ghcr.io/dreamdonghao/agybridge:latest
docker logs agybridge
```

打开 [管理控制台](http://127.0.0.1:7779/)，按照下方步骤初始化。已有 Compose 部署请继续使用原来的卷，不要同时运行两个实例。

GitHub Actions 在主分支推送时发布 `latest` 和 `sha-<完整提交哈希>`，推送 `v*` 标签时另发布同名版本。
PR 仅构建验证，不发布。构建会拉取官方 AGY CLI，并检查管理页和未授权访问，不需要 Google 凭据。

## Docker Compose

在项目目录中启动服务：

```sh
docker compose up -d --build
docker compose logs agybridge
```

1. 打开 [管理控制台](http://127.0.0.1:7779/)。首次输入最新启动日志中的一次性初始化码，并设置至少 10 位管理员密码。首次设置完成后初始化码失效。管理会话有效期 12 小时，重新登录或重启会使旧会话失效。
2. 在「账号管理」点击登录 Google，在 Google 页面授权并将授权码粘回控制台（5 分钟内）。凭据由官方 CLI 管理。若 CLI 无法交互，可在终端运行 `docker compose exec agybridge agy login --no-browser`，完成后运行 `docker compose restart agybridge` 再刷新控制台。
3. 从「API 密钥」复制 Base URL 和密钥，在「模型与额度」复制模型名。可在「接口测试」发送真实消息，消耗账号额度。

**升级注意：** `/v1` 现在默认强制使用 `Authorization: Bearer <密钥>`。没有配置密钥的旧客户端需更新。
首次运行自动生成持久密钥，重置立即失效旧密钥。非空 `AGYBRIDGE_API_KEY` 优先于自动密钥；
使用环境变量时请修改环境并重新创建容器，面板不能重置该密钥。管理员密码和 API 密钥互不通用。

容器使用非 root 用户，命名卷 `agy-home` 挂载到 `/home/agy`，可能包含登录信息和聊天记录，请勿共享。
普通 `docker compose down` 保留卷，添加 `-v` 会删除卷。建议在控制台退出 AGY 账号，以便同时清空进程池。

客户端使用 `http://127.0.0.1:7779/v1`。
可在项目的 `.env` 中设置 `AGYBRIDGE_PORT=18080` 修改宿主机端口。
管理 API 仅接受同源浏览器访问，`/v1` 拒绝非空 Origin。

### 外部访问

Compose 默认仅绑定本机。要监听宿主机所有 IPv4 接口，在项目 `.env` 中添加
`AGYBRIDGE_BIND=0.0.0.0`，再执行 `docker compose up -d`。直接运行镜像时将上面的
`-p 127.0.0.1:7779:7779` 替换为 `-p 0.0.0.0:7779:7779`。

该端口同时提供管理页面和 API，默认使用明文 HTTP。公网部署建议保留回环绑定，通过宿主机
HTTPS 反向代理只发布 `/v1/`，管理页面通过 SSH 隧道访问。监听所有接口不等于公网可达，
还取决于公网 IP、云安全组、防火墙和路由器端口转发。

查看日志：`docker compose logs -f agybridge`。
升级 [AGY CLI](https://antigravity.google/docs/getting-started/) 时执行
`docker compose build --pull --no-cache && docker compose up -d`，然后重新检查登录状态。

## 本地构建与管理

需要 Go 1.26+、Node.js 24 和 PATH 中支持 ACP 的官方 agy（本地验证版本 1.5.30）。先构建前端，再编译 Go：

```sh
npm ci --prefix web
npm run build --prefix web
go run ./cmd/agybridge
```

前端资源编译进 Go 可执行文件，运行时不需要 Node.js。默认监听 `127.0.0.1:7779`，可设置 `AGYBRIDGE_ADDR`。
数据默认保存在系统用户配置目录下的 `agybridge`，可用 `AGYBRIDGE_DATA` 覆盖。Docker 中为 `/home/agy/.config/agybridge`。
`config.json` 含管理员密码哈希和可复制的 API 密钥，须保护好目录和备份。
`history.db` 存储经鉴权的聊天请求与面板测试的时间、模型、耗时、状态、Token 数和简短错误，不存对话内容。
概览按服务端时区汇总最近七天，日志页面显示最近 200 条，数据库未自动清理。AGY 自身历史由 CLI 管理。

系统设置即时生效：默认模型和思考强度仅补充省略的参数；单层别名映射到实际 AGY 模型，
客户端响应保留请求的模型名。并发默认 4（1–64），超限返回 429；超时默认 300 秒（5–3600）。

## 开发与测试

| 修改内容 | 入口 |
| --- | --- |
| 程序入口、路由与依赖组装 | `cmd/agybridge/main.go`、`internal/server/` |
| 管理后台、会话认证 | `internal/admin/` |
| CLI 登录、代理和模型查询 | `internal/agy/` |
| 持久配置、SQLite 请求历史 | `internal/config/`、`internal/storage/` |
| 请求、图片、工具、结构化输出、SSE | `internal/openai/` |
| ACP 进程池、JSON-RPC、会话 | `internal/acp/` |
| 控制台、静态资源嵌入 | `web/App.vue`、`web/ChatTest.vue`、`web/api.ts`、`web/embed.go` |

前端由 Go 嵌入，首次运行测试前先按上节构建前端。修改前端后需重新构建才能在服务中看到变化。

```sh
gofmt -l cmd internal web/embed.go
go vet ./...
go test -race ./...
```

测试使用模拟 AGY 和内存中的协议消息，无需 Google 账号。只改 ACP 协议时可以单独运行 `go test ./internal/acp`。CI 通过上述检查后才开始构建镜像。

## AGY 网络代理

在「系统设置 → AGY 网络代理」选择连接方式。保存后对新启动的 AGY 登录、模型查询、额度和聊天进程生效，
并清除模型列表缓存。进行中的授权或聊天继续使用原配置。不会修改浏览器、系统或单独运行的 CLI。

- 继承服务环境变量（默认）：沿用 AgyBridge 进程的代理环境变量，不主动读取 macOS 系统设置。
- 直连：清除子进程常用的代理环境变量，不影响 VPN、透明代理或 CLI 自身的网络设置。
- 自定义：例如 `http://127.0.0.1:10808` 或 `socks5://127.0.0.1:10808`，也支持 HTTPS 代理。
  需指定端口，不接受账号、密码、路径或查询参数。设置大小写 HTTP_PROXY、HTTPS_PROXY、ALL_PROXY，
  NO_PROXY 放行本机回环地址。仅使用信任的代理。

Docker Desktop 连接宿主机代理可填 `http://host.docker.internal:10808`；容器内 127.0.0.1 指容器自身。
Linux Docker Engine 可配置 `extra_hosts: ["host.docker.internal:host-gateway"]`，并确保代理允许容器网络访问。
「测试连接」使用未保存的选项直接运行 `agy models`，不使用服务缓存、不发送聊天。需先登录；
未登录时可先保存，再去「账号管理」发起授权。测试成功表示模型列表可用，不代表所有流量都经过代理。

## ACP 会话

首次请求按需启动 AGY，后续请求复用空闲进程。每次调用新建独立会话和临时工作目录，结束时调用 `session/close`。每个进程同时处理一个任务，空闲 10 分钟后回收。超时、断开连接或协议异常会丢弃对应进程。在控制台登录或退出 AGY 账号成功后清空进程池，进行中的调用也会中断。通过外部终端切换账号后请重启服务。

模型列表、账号、额度仍使用官方 CLI 管理命令。模型 ID 由当前会话校验，`reasoning_effort` 通过 `thought_level` 设置，档位取决于模型。ACP 启用 `--sandbox` 并关闭默认自定义配置，拒绝客户端权限请求，不提供文件和终端能力。仍建议用独立容器运行，只向可信客户端授权。

服务仅转发当前会话的回答文本，过滤 ACP 思考片段。用量来自 AGY。未收到用量时，非流式响应省略 `usage`，流式用量块中 `usage` 为 `null`，历史记录按 0 计。复用进程不会复用会话上下文，也不保证节省 Token。

## 对话接口

- `GET /v1/models` 调用 `agy models`，成功结果缓存 5 分钟。模型创建时间未知，`created` 填 0。
- `POST /v1/chat/completions` 支持 system、developer、user、assistant 和 tool。content 可以是字符串或非空的
  `[{"type":"text","text":"你好"}]`。用户消息还支持下述图片格式。角色通过单条提示词模拟。
- 默认非流式。`stream: true` 返回 SSE，普通文本逐块发送，工具调用和结构化响应在完成校验后发送。最后发送 `[DONE]`。启用 `stream_options.include_usage` 可在结束前接收用量块。反向代理需关闭响应缓冲。
- 用户消息可混排文本和最多 16 张图片。支持 PNG、JPEG、WebP、GIF 的 Base64 数据地址，不抓取远程链接。图片按顺序作为 ACP 原生内容块传递，识别能力取决于所选模型。整个请求上限 20 MiB，去掉图片后上限 4 MiB。管理面板「接口测试」可选择图片和响应方式。
- 请求失败时返回 `error.message/type/param/code`，已开始的流通过 SSE 返回错误。

### 查询模型并发送第一条消息

在 Bash 或 Zsh 中运行以下命令。密钥从控制台「API 密钥」复制，模型 ID 从第一条请求的返回结果中选择。

```sh
AGYBRIDGE_API_KEY='替换为你的密钥'
curl -H "Authorization: Bearer $AGYBRIDGE_API_KEY" http://127.0.0.1:7779/v1/models

MODEL='替换为模型 ID'
curl -N http://127.0.0.1:7779/v1/chat/completions \
  -H "Authorization: Bearer $AGYBRIDGE_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"'"$MODEL"'","stream":true,"messages":[{"role":"user","content":"用一句话介绍杭州。"}]}'
```

### 图片输入与流式响应

沿用上面的变量。请先安装 `jq`，并在当前目录准备 `image.png`。

```bash
jq -n --arg model "$MODEL" --rawfile img <(base64 < image.png) '
  {model:$model,stream:true,stream_options:{include_usage:true},
   messages:[{role:"user",content:[
     {type:"text",text:"描述这张图"},
     {type:"image_url",image_url:{url:("data:image/png;base64," + ($img|gsub("\\s";"")))}}
   ]}]}' | curl -N http://127.0.0.1:7779/v1/chat/completions \
  -H "Authorization: Bearer $AGYBRIDGE_API_KEY" -H 'Content-Type: application/json' --data-binary @-
```

### 非流式结构化输出

```sh
curl http://127.0.0.1:7779/v1/chat/completions \
  -H "Authorization: Bearer $AGYBRIDGE_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"'"$MODEL"'","messages":[{"role":"user","content":"用 JSON 返回中国的首都，字段为 city"}],"response_format":{"type":"json_object"}}'
```

`response_format.type` 默认为 `text`。使用 `json_object` 或
`{"type":"json_schema","json_schema":{"name":"city","schema":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}`
时，服务通过提示词要求 JSON 输出，并在本地校验最终对象。结果仍是 `message.content` 中的 JSON 字符串。
只支持对象根节点。即使 strict 为 false 也会执行本地校验。ACP 不提供原 CLI 的强制输出约束，生成结果可能校验失败。

## 外部工具调用

支持 `tools` 中的函数及 `tool_choice` 的 `auto`、`none`、`required` 和指定函数形式：
`{"type":"function","function":{"name":"get_weather"}}`。客户端执行后，将带有 `tool_calls` 的 assistant 消息和对应的 tool 结果一起放入下一次请求。

函数参数按各自的 JSON Schema 校验，允许文档内引用，不加载外部文件或网址。省略 `parameters` 表示无参数。
`parallel_tool_calls` 默认允许多个调用，设为 false 时每轮最多一个。历史 assistant.tool_calls 的 ID 须唯一，
每个调用后须在下一条非 tool 消息前用相应的 tool_call_id 回传一次结果，多个结果可以乱序。

工具模式通过提示词约定外层 JSON，Go 校验函数和参数。如同时设置 response_format，仅对最终回答正文应用格式校验。
无效工具定义、历史或选择返回 400。成功生成但格式、函数选择或参数不合规时，服务在原超时内额外请求一次 AGY，
可能消耗额外额度；仍不合规返回 502。CLI 进程失败不重试。
