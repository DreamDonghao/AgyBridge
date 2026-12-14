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
服务没有 API 鉴权，只应在可信本机使用，不要公开端口或接入不可信容器网络。

查看日志：`docker compose logs -f agybridge`。
升级 [AGY CLI](https://antigravity.google/docs/getting-started/) 时执行
`docker compose build --pull --no-cache && docker compose up -d`，然后重新检查登录状态。

## 工具调用

支持 `tools` 中的函数及 `tool_choice` 的 `auto`、`none`、`required` 和指定函数形式：
`{"type":"function","function":{"name":"get_weather"}}`。工具由客户端执行，服务只返回调用请求。

函数参数按各自的 JSON Schema 校验，允许文档内引用，不加载外部文件或网址。省略 `parameters` 表示无参数。
无效工具定义或选择返回 400。模型输出格式、函数选择或参数不合规时，服务在原超时内额外请求一次 AGY，可能消耗额外额度；仍不合规返回 502。
