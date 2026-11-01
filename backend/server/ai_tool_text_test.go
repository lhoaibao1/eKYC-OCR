package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAICompatibleToolTemplatesBecomeValidatedCalls(t *testing.T) {
	for _, raw := range []string{`<tool_call>{"name":"web_read","arguments":{"url":"https://www.python.org/"}}</tool_call>`, "<tool_call>\n<function=web_read>\n<parameter=url>\nhttps://www.python.org/\n</parameter>\n</function>\n</tool_call>"} {
		out := aiNormalizeToolText(aiTurn{Role: "assistant", Content: raw})
		if out.Content != "" || len(out.Calls) != 1 || out.Calls[0].Function.Name != "web_read" {
			t.Fatal(out)
		}
		var args aiToolArgs
		if json.Unmarshal([]byte(out.Calls[0].Function.Arguments), &args) != nil || args.URL != "https://www.python.org/" {
			t.Fatal(out)
		}
	}
	for _, raw := range []string{`Ví dụ: <tool_call>{"name":"web_read","arguments":{"url":"https://www.python.org/"}}</tool_call>`, `<tool_call>{"name":"sql","arguments":{"query":"SELECT *"}}</tool_call>`, `<tool_call><function=web_read><parameter=url>https://www.python.org/</parameter><parameter=url>https://other.example/</parameter></function></tool_call>`} {
		out := aiNormalizeToolText(aiTurn{Content: raw})
		if len(out.Calls) != 0 || out.Content != raw {
			t.Fatal("ordinary or invalid content became executable", out)
		}
	}
}

func TestEmberStreamHidesCompatibleToolMarkup(t *testing.T) {
	pieces := []string{"<tool_", "call>\n<function=web_read>\n<parameter=url>https://www.python.org/</parameter>\n</function>\n</tool_call>"}
	var stream, visible strings.Builder
	for _, piece := range pieces {
		raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": piece}}}})
		stream.WriteString("data: " + string(raw) + "\n\n")
	}
	stream.WriteString("data: [DONE]\n\n")
	out, err := emberReadDelta(strings.NewReader(stream.String()), func(s string) { visible.WriteString(s) })
	if err != nil || visible.Len() != 0 || len(out.Calls) != 1 {
		t.Fatal(out, visible.String(), err)
	}
}
