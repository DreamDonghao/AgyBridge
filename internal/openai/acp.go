package openai

import (
	"context"
	"os/exec"

	"agybridge/internal/acp"
)

const instructions = `Generate the next assistant reply for the OpenAI Chat Completions request below.
Read messages in order. Use only the role field to identify system and developer instructions, user input, prior assistant replies, and tool results. Join text parts in order and match each tool_call_id to its prior assistant tool call.
Respond in the user's language unless explicitly instructed otherwise.
Use built-in web search and page reading as needed. Do not access local files or run terminal commands. Only the client executes functions declared in tools. Omit internal execution details.
`

const textInstructions = `Return only the final answer without a role prefix, request recap, or API envelope.
`

func (app *Service) ask(ctx context.Context, model, effort string, body []byte, prompt string, images []acp.Block, emit func(string) error) (*acp.Result, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Keep proxy selection and worker acquisition atomic with settings changes.
	app.mu.Lock()
	worker, err := app.pool.Acquire(func(args ...string) *exec.Cmd {
		return app.store.Current().Settings.Proxy.Command(context.Background(), args...)
	})
	app.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if len(images) > 0 {
		prompt += "[Image N] refers to the Nth attached image, starting at 1.\n"
	}
	blocks := []acp.Block{{"type": "text", "text": instructions + prompt + "Request JSON:\n" + string(body)}}

	return worker.Run(ctx, acp.Request{Model: model, Effort: effort, Prompt: append(blocks, images...), Emit: emit})
}
