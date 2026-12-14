package acp

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type requestLog struct{ bytes.Buffer }

func (*requestLog) Close() error { return nil }

func TestPromptUpdates(t *testing.T) {
	const input = `{"id":"permission","method":"session/request_permission"}
{"method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"unrelated"}}}}
{"method":"session/update","params":{"sessionId":"active","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"private"}}}}
{"method":"session/update","params":{"sessionId":"active","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"reply"}}}}
{"id":1,"result":{"stopReason":"end_turn"}}`
	for _, test := range []struct {
		name           string
		writeErr, want error
	}{
		{"success", nil, nil},
		{"disconnected", io.ErrClosedPipe, errProtocol},
	} {
		t.Run(test.name, func(t *testing.T) {
			log := new(requestLog)
			worker := workerProcess{in: log, lines: bufio.NewScanner(strings.NewReader(input))}
			var streamed strings.Builder
			turn := turnState{session: "active", emit: func(chunk string) error { streamed.WriteString(chunk); return test.writeErr }}
			err := worker.call("session/prompt", nil, nil, &turn)
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			if streamed.String() != "reply" || turn.output.String() != "reply" {
				t.Fatalf("unexpected assistant output %q / %q", streamed.String(), turn.output.String())
			}
			if !strings.Contains(log.String(), `"outcome":"cancelled"`) {
				t.Fatal("permission request was not rejected")
			}
		})
	}
}
