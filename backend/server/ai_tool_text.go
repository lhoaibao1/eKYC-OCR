package server

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var aiTextCall = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*</tool_call>`)
var aiTextFunction = regexp.MustCompile(`(?s)^<function=([a-z_][a-z_0-9]*)>\s*(.*?)\s*</function>$`)
var aiTextParam = regexp.MustCompile(`(?s)<parameter=([a-z_][a-z_0-9]*)>\s*(.*?)\s*</parameter>`)

// Some compatible providers return their tool template in content instead of native tool_calls.
// Accept only a whole tool-only turn; ordinary examples/quoted text never execute. aiTool still validates
// every name and argument, scope and current-user consent before any action.
func aiNormalizeToolText(turn aiTurn) aiTurn {
	text := strings.TrimSpace(turn.Content)
	if len(turn.Calls) > 0 || len(text) > 16000 || !strings.HasPrefix(text, "<tool_call>") {
		return turn
	}
	blocks := aiTextCall.FindAllStringSubmatch(text, -1)
	if len(blocks) == 0 || len(blocks) > 4 || strings.TrimSpace(aiTextCall.ReplaceAllString(text, "")) != "" {
		return turn
	}
	calls := []aiCall{}
	for _, block := range blocks {
		var fn struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal([]byte(block[1]), &fn) != nil {
			match := aiTextFunction.FindStringSubmatch(strings.TrimSpace(block[1]))
			if match == nil {
				return turn
			}
			fn.Name = match[1]
			params := aiTextParam.FindAllStringSubmatch(match[2], -1)
			if strings.TrimSpace(aiTextParam.ReplaceAllString(match[2], "")) != "" {
				return turn
			}
			args := map[string]string{}
			for _, p := range params {
				if _, exists := args[p[1]]; exists {
					return turn
				}
				args[p[1]] = strings.TrimSpace(p[2])
			}
			fn.Arguments, _ = json.Marshal(args)
		}
		known := false
		for _, tool := range aiTools() {
			known = known || tool["function"].(map[string]any)["name"] == fn.Name
		}
		var object map[string]json.RawMessage
		if !known || len(fn.Arguments) > 2000 || json.Unmarshal(fn.Arguments, &object) != nil || object == nil {
			return turn
		}
		call := aiCall{ID: "ember_" + strings.ReplaceAll(uuid.NewString(), "-", ""), Type: "function"}
		call.Function.Name = fn.Name
		call.Function.Arguments = string(fn.Arguments)
		calls = append(calls, call)
	}
	turn.Content = ""
	turn.Calls = calls
	return turn
}
