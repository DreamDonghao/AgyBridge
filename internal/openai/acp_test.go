package openai

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agybridge/internal/config"
)

func TestACP(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TRACE", filepath.Join(dir, "trace"))
	script := `#!/bin/sh
echo start >> "$TRACE"
while read -r line; do
 id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
 case "$line" in
 *'"method":"initialize"'*) result='{"protocolVersion":1}';;
 *'"method":"session/new"'*) echo new >> "$TRACE"; result='{"sessionId":"current","models":{"availableModels":[{"modelId":"example"}]}}';;
 *'"method":"session/close"'*) echo close >> "$TRACE"; result='{}';;
 *'"method":"session/prompt"'*)
 case "$line" in
 *'"mimeType":"image/png"'*)
 case "$line" in *data:image*) exit 2;; esac
 printf '{"method":"session/update","params":{"sessionId":"current","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"图"}}}}\n'
 text='片';;
 *STALL*) read -r ignored;exit;;
 *weather*) text='{\"tool_calls\":[{\"name\":\"weather\",\"arguments\":{}}]}';;
 *json_object*) text='{\"ok\":true}';;
 *) text='OK';;
 esac
 echo '{"jsonrpc":"2.0","id":"p","method":"session/request_permission","params":{}}'
 read -r reply
 case "$reply" in *cancelled*) ;; *) exit 1;; esac
 for kind in agent_thought_chunk agent_message_chunk;do
 printf '{"method":"session/update","params":{"sessionId":"current","update":{"sessionUpdate":"%s","content":{"type":"text","text":"%s"}}}}\n' "$kind" "$text"
 done
 result='{"stopReason":"end_turn","usage":{"inputTokens":2,"outputTokens":1,"totalTokens":3}}';;
 *) result='{}';;
 esac
 printf '{"id":%s,"result":%s}\n' "$id" "$result"
done
`
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGYBRIDGE_DATA", dir)
	store, err := config.Open()
	if err != nil {
		t.Fatal(err)
	}
	app := New(store, nil, "")
	defer app.pool.Reset()
	cfg := store.Current()
	cfg.Settings = config.Settings{Model: "example", Timeout: 5, Concurrency: 2}
	if err := app.Save(cfg); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ extra, want string }{
		{"", `"content":"OK"`},
		{`,"response_format":{"type":"json_object"}`, `"content":"{\"ok\":true}"`},
		{`,"tools":[{"type":"function","function":{"name":"weather"}}],"tool_choice":"required"`, `"finish_reason":"tool_calls"`},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"test"}]`+test.extra+"}"))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		app.chat(&record{ResponseWriter: out}, req)
		if !strings.Contains(out.Body.String(), test.want) || !strings.Contains(out.Body.String(), `"total_tokens":3`) {
			t.Fatal(out.Body.String())
		}
	}
	trace, err := os.ReadFile(os.Getenv("TRACE"))
	if err != nil || string(trace) != "start\n"+strings.Repeat("new\nclose\n", 3) {
		t.Fatal(string(trace), err)
	}
	for _, test := range []struct{ extra, want string }{
		{"", `"content":"OK"`},
		{`,"tools":[{"type":"function","function":{"name":"weather"}}]`, `"index":0,"type":"function"`},
		{`,"response_format":{"type":"json_object"}`, `"content":"{\"ok\":true}"`},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"test"}],"stream":true,"stream_options":{"include_usage":true}`+test.extra+"}"))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		app.chat(&record{ResponseWriter: out}, req)
		data := out.Body.String()
		if !out.Flushed || !strings.HasSuffix(data, "data: [DONE]\n\n") || strings.Count(data, test.want) != 1 || !strings.Contains(data, `"total_tokens":3`) || !strings.Contains(data, `"choices":[]`) {
			t.Fatal(data)
		}
	}
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	for _, url := range []string{png, "https://example.com/a.png", "data:image/png;base64,xx", strings.Replace(png, "png", "jpeg", 1)} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"stream":true,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"`+url+`"}},{"type":"text","text":"描述图片"}]}]}`))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		app.chat(&record{ResponseWriter: out}, req)
		if url != png {
			if out.Code != 400 || out.Flushed {
				t.Fatal(out.Code, out.Body.String())
			}
			continue
		}
		data := out.Body.String()
		if !strings.Contains(data, `"content":"图"`) || strings.Count(data, `"content":"片"`) != 1 || strings.Contains(data, `"usage"`) {
			t.Fatal(data)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := app.ask(ctx, "example", "", []byte("STALL"), "", nil, nil); err == nil || ctx.Err() == nil {
		t.Fatal("expected timeout")
	}
}
