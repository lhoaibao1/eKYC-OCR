package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"regexp"
	"strings"
)

type postbackParameter struct {
	Name  string `json:"name"`
	Macro string `json:"macro"`
}

var postbackParameterName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)

func postbackParametersKey(project uuid.UUID) string {
	return "postback_parameters:" + project.String()
}
func cleanPostbackParameters(in []postbackParameter) ([]postbackParameter, error) {
	if len(in) > 64 {
		return nil, fmt.Errorf("Tối đa 64 tham số bổ sung")
	}
	out := make([]postbackParameter, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p.Name, p.Macro = strings.TrimSpace(p.Name), strings.TrimSpace(p.Macro)
		if p.Name == "" && p.Macro == "" {
			continue
		}
		if !postbackParameterName.MatchString(p.Name) || secretParam(p.Name) {
			return nil, fmt.Errorf("Tên tham số không hợp lệ: %s", p.Name)
		}
		if seen[p.Name] {
			return nil, fmt.Errorf("Trùng tên tham số: %s", p.Name)
		}
		if p.Macro == "" || len(p.Macro) > 120 || strings.ContainsAny(p.Macro, "&?#=\r\n") {
			return nil, fmt.Errorf("Macro của %s phải có và không chứa &, ?, # hoặc =", p.Name)
		}
		seen[p.Name] = true
		out = append(out, p)
	}
	return out, nil
}
func (s *Server) postbackParameters(ctx context.Context, tenant, project uuid.UUID) ([]postbackParameter, error) {
	out := []postbackParameter{}
	if f := s.projectConfigOK(ctx, tenant, project); f != nil {
		if f.Postback != nil {
			out = append(out, f.Postback.Parameters...)
		}
		return out, nil
	}
	raw, err := s.lite.TenantSetting(ctx, tenant, postbackParametersKey(project))
	if err != nil || raw == "" {
		return out, err
	}
	err = json.Unmarshal([]byte(raw), &out)
	return out, err
}
