package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Decode only public answer text and function-call arguments. Reasoning deltas never reach the browser.
func emberReadDelta(reader io.Reader, emit func(string)) (aiTurn, error) {
	out := aiTurn{Role: "assistant"}
	scanner := bufio.NewScanner(io.LimitReader(reader, 1<<20))
	scanner.Buffer(make([]byte, 8192), 256<<10)
	finished := false
	deferred := false
	started := false
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			finished = true
			break
		}
		if data == "" {
			continue
		}
		var event struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
					Calls   []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				Finish *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			return out, errors.New("invalid AI stream")
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			return out, errors.New("AI stream failed")
		}
		if len(event.Choices) == 0 {
			continue
		}
		choice := event.Choices[0]
		if choice.Delta.Content != "" {
			out.Content += choice.Delta.Content
			if len(out.Content) > 64000 {
				return out, errors.New("AI answer too long")
			}
			if !started {
				trimmed := strings.TrimSpace(out.Content)
				if trimmed != "" && !strings.HasPrefix("<tool_call>", trimmed) && !strings.HasPrefix(trimmed, "<tool_call>") {
					started = true
					emit(out.Content)
				} else {
					deferred = true
				}
			} else {
				emit(choice.Delta.Content)
			}
		}
		for _, delta := range choice.Delta.Calls {
			if delta.Index < 0 || delta.Index > 3 {
				return out, errors.New("too many AI tools")
			}
			for len(out.Calls) <= delta.Index {
				out.Calls = append(out.Calls, aiCall{Type: "function"})
			}
			call := &out.Calls[delta.Index]
			if delta.ID != "" {
				call.ID = delta.ID
			}
			if delta.Type != "" {
				call.Type = delta.Type
			}
			call.Function.Name += delta.Function.Name
			call.Function.Arguments += delta.Function.Arguments
			if len(call.Function.Arguments) > 2000 {
				return out, errors.New("AI tool arguments too long")
			}
		}
		if choice.Finish != nil {
			finished = true
		}
	}
	if err := scanner.Err(); err != nil {
		return out, err
	}
	if !finished {
		return out, errors.New("AI stream interrupted")
	}
	normalized := aiNormalizeToolText(out)
	if deferred && !started && normalized.Content != "" {
		emit(normalized.Content)
	}
	return normalized, nil
}

func emberEvent(w http.ResponseWriter, event string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	_ = http.NewResponseController(w).Flush()
}
