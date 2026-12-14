# AgyBridge

## Docker Compose

在项目目录中启动服务，首次使用时在容器中登录：

```sh
docker compose up -d --build
docker compose exec agybridge agy login --no-browser
docker compose exec agybridge agy login --status
docker compose exec agybridge agy models
```

在浏览器中打开终端给出的授权链接，只把授权码粘贴回该终端。
容器使用非 root 用户，命名卷 `agy-home` 挂载到 `/home/agy`，可能包含登录信息和聊天记录，请勿共享。
普通 `docker compose down` 保留卷，添加 `-v` 会删除卷。退出登录用 `docker compose exec agybridge agy logout`。

客户端使用 `http://127.0.0.1:7779/v1`，模型名取自上述列表，关闭流式输出。
可在项目的 `.env` 中设置 `AGYBRIDGE_PORT=18080` 修改宿主机端口。
默认不开启鉴权，仅限可信本机使用。要启用鉴权，在项目的 `.env` 中设置非空的
`AGYBRIDGE_API_KEY`，再执行 `docker compose up -d`。本地直接运行则设置同名环境变量。
启用后所有接口都需要 `Authorization: Bearer <密钥>`。这是桥接服务的密钥，不是 Google 凭据。
不建议公开端口；带有非空 Origin 的浏览器请求仍会被拒绝。

查看日志：`docker compose logs -f agybridge`。
升级 [AGY CLI](https://antigravity.google/docs/getting-started/) 时执行
`docker compose build --pull --no-cache && docker compose up -d`，然后重新检查登录状态。

## 非流式接口

- `GET /v1/models` 调用 `agy models`，成功结果缓存 5 分钟。模型创建时间未知，`created` 填 0。
- `POST /v1/chat/completions` 支持 system、developer、user、assistant 和 tool。content 可以是字符串或非空的
  `[{"type":"text","text":"你好"}]`。不接收图片、音频或文件。角色通过单条提示词模拟。
- 请求上限 4 MiB，聊天超时 5 分钟。错误返回 `error.message/type/param/code`。不支持流式响应。

以下示例假定终端已设置 `AGYBRIDGE_API_KEY`（未启用鉴权可省略 Authorization），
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
