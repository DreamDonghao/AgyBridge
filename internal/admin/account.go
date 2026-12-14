package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"agybridge/internal/agy"
	"agybridge/internal/openai"
)

func (app *Handler) accountAction(writer http.ResponseWriter, req *http.Request, route string) {
	cfg := app.store.Current().Settings
	auth := &app.account
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	send := func(value any) { json.NewEncoder(writer).Encode(value) }
	switch route {
	case "GET agy/status":
		online, version, err := cfg.Proxy.Status(ctx)
		if err != nil {
			openai.Fail(writer, 502, "无法检查 AGY 登录状态")
			return
		}
		send(map[string]any{"online": online, "version": version})
	case "POST agy/login":
		if err := auth.StartLogin(cfg.Proxy, app.service.Reset); err != nil {
			openai.Fail(writer, 409, "无法启动 AGY 授权，请检查 CLI 或取消已有任务")
			return
		}
		send(true)
	case "GET agy/login":
		state, link := auth.Status()
		send(map[string]string{"state": state, "url": link})
	case "POST agy/authorize":
		var data struct{ Code string }
		if json.NewDecoder(req.Body).Decode(&data) != nil || !auth.Submit(strings.TrimSpace(data.Code)) {
			openai.Fail(writer, 400, "授权码无效或授权已过期")
			return
		}
		send(true)
	case "POST agy/cancel":
		auth.CancelLogin()
		send(true)
	case "POST agy/logout":
		auth.CancelLogin()
		if cfg.Proxy.Logout(ctx) != nil {
			openai.Fail(writer, 502, "AGY 退出失败")
			return
		}
		app.service.Reset()
		send(true)
	case "GET agy/usage":
		items, err := cfg.Proxy.Usage(ctx)
		if err != nil {
			openai.Fail(writer, 502, "无法获取额度，请检查登录状态")
			return
		}
		if len(items) == 0 {
			openai.Fail(writer, 502, "当前账号暂无可识别的额度数据")
			return
		}
		send(items)
	default:
		openai.Fail(writer, 404, "Unknown endpoint")
	}
}

func testProxy(writer http.ResponseWriter, req *http.Request) {
	var proxy agy.Proxy
	if json.NewDecoder(req.Body).Decode(&proxy) != nil || !proxy.Valid() {
		openai.Fail(writer, 400, "请提供含协议和端口的代理地址，不要包含账号或密码")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	models, err := proxy.ListModels(ctx)
	if ctx.Err() != nil {
		openai.Fail(writer, 504, "AGY 查询超时，请检查代理地址和网络")
	} else if err != nil {
		openai.Fail(writer, 502, "AGY 无法获取模型列表，请检查代理、网络和账号登录状态")
	} else {
		json.NewEncoder(writer).Encode(map[string]int64{"count": int64(len(models)), "ms": time.Since(start).Milliseconds()})
	}
}
