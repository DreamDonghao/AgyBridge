# AgyBridge

## Docker Compose

在项目目录中启动服务：

```sh
docker compose up -d --build
docker compose logs agybridge
```

1. 打开 [管理控制台](http://127.0.0.1:7779/)。首次输入最新启动日志中的一次性初始化码，并设置至少 10 位管理员密码。首次设置完成后初始化码失效。管理会话有效期 12 小时，重新登录或重启会使旧会话失效。
2. 在「账号管理」点击登录 Google，在 Google 页面授权并将授权码粘回控制台（5 分钟内）。凭据由官方 CLI 管理。若 CLI 无法交互，可在终端运行 `docker compose exec agybridge agy login --no-browser`，完成后刷新控制台。
3. 从「API 密钥」复制 Base URL 和密钥，在「模型与额度」复制模型名。可在「接口测试」发送真实消息，消耗账号额度。

**升级注意：** `/v1` 现在默认强制使用 `Authorization: Bearer <密钥>`。没有配置密钥的旧客户端需更新。
首次运行自动生成持久密钥，重置立即失效旧密钥。非空 `AGYBRIDGE_API_KEY` 优先于自动密钥；
使用环境变量时请修改环境并重新创建容器，面板不能重置该密钥。管理员密码和 API 密钥互不通用。

容器使用非 root 用户，命名卷 `agy-home` 挂载到 `/home/agy`，可能包含登录信息和聊天记录，请勿共享。
普通 `docker compose down` 保留卷，添加 `-v` 会删除卷。退出登录用 `docker compose exec agybridge agy logout`。

客户端使用 `http://127.0.0.1:7779/v1`，关闭流式输出。
可在项目的 `.env` 中设置 `AGYBRIDGE_PORT=18080` 修改宿主机端口。
仅供可信本机使用；远程建议用 SSH 端口转发。管理 API 仅接受同源浏览器访问，`/v1` 拒绝非空 Origin。

查看日志：`docker compose logs -f agybridge`。
升级 [AGY CLI](https://antigravity.google/docs/getting-started/) 时执行
`docker compose build --pull --no-cache && docker compose up -d`，然后重新检查登录状态。

## 本地构建与管理

需要 Go 1.26+、Node.js 24 和 PATH 中的官方 agy。先构建前端，再编译 Go：

```sh
npm ci --prefix web
npm run build --prefix web
go run .
```

前端资源编译进 Go 可执行文件，运行时不需要 Node.js。默认监听 `127.0.0.1:7779`，可设置 `AGYBRIDGE_ADDR`。
数据默认保存在系统用户配置目录下的 `agybridge`，可用 `AGYBRIDGE_DATA` 覆盖。Docker 中为 `/home/agy/.config/agybridge`。
`config.json` 含管理员密码哈希和可复制的 API 密钥，须保护好目录和备份。
`history.db` 存储经鉴权的聊天请求与面板测试的时间、模型、耗时、状态、Token 数和简短错误，不存对话内容。
概览按服务端时区汇总最近七天，日志页面显示最近 200 条，数据库未自动清理。AGY 自身历史由 CLI 管理。

系统设置即时生效：默认模型和思考强度仅补充省略的参数；单层别名映射到实际 AGY 模型，
客户端响应保留请求的模型名。并发默认 4（1–64），超限返回 429；超时默认 300 秒（5–3600）。

## 非流式接口

- `GET /v1/models` 调用 `agy models`，成功结果缓存 5 分钟。模型创建时间未知，`created` 填 0。
- `POST /v1/chat/completions` 支持 system、developer、user、assistant 和 tool。content 可以是字符串或非空的
  `[{"type":"text","text":"你好"}]`。不接收图片、音频或文件。角色通过单条提示词模拟。
- 请求上限 4 MiB。错误返回 `error.message/type/param/code`。不支持流式响应。

以下示例假定终端已设置 `AGYBRIDGE_API_KEY`，
并将 `MODEL` 设置为模型列表返回的 ID：

```sh
curl -H "Authorization: Bearer $AGYBRIDGE_API_KEY" http://127.0.0.1:7779/v1/models
curl http://127.0.0.1:7779/v1/chat/completions \
  -H "Authorization: Bearer $AGYBRIDGE_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"'"$MODEL"'","messages":[{"role":"user","content":"用 JSON 返回中国的首都，字段为 city"}],"response_format":{"type":"json_object"}}'
```

`response_format.type` 默认为 `text`。使用 `json_object` 或
`{"type":"json_schema","json_schema":{"name":"city","schema":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}`
时，服务使用 AGY 的 `--json-schema`，并校验最终对象。结果仍是 `message.content` 中的 JSON 字符串。
只支持对象根节点。即使 strict 为 false 也会执行本地校验。可用的 Schema 关键字受 AGY 限制。

## 工具调用

支持 `tools` 中的函数及 `tool_choice` 的 `auto`、`none`、`required` 和指定函数形式：
`{"type":"function","function":{"name":"get_weather"}}`。工具由客户端执行，服务只返回调用请求。

函数参数按各自的 JSON Schema 校验，允许文档内引用，不加载外部文件或网址。省略 `parameters` 表示无参数。
`parallel_tool_calls` 默认允许多个调用，设为 false 时每轮最多一个。历史 assistant.tool_calls 的 ID 须唯一，
每个调用后须在下一条非 tool 消息前用相应的 tool_call_id 回传一次结果，多个结果可以乱序。

工具模式由 AGY 约束外层 JSON，Go 校验函数和参数。如同时设置 response_format，仅对最终回答正文应用格式校验。
无效工具定义、历史或选择返回 400。成功生成但格式、函数选择或参数不合规时，服务在原超时内额外请求一次 AGY，
可能消耗额外额度；仍不合规返回 502。CLI 进程失败不重试。
