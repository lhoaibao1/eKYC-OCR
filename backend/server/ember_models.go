package server

import (
	"net/http"
	"sync"
	"sync/atomic"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

type emberModel struct {
	ID    string
	Label string
}

var emberGroqModels = []emberModel{
	{ID: "openai/gpt-oss-20b", Label: "GPT-OSS 20B"},
	{ID: "openai/gpt-oss-120b", Label: "GPT-OSS 120B"},
	{ID: "qwen/qwen3.8-27b", Label: "Qwen 3.8"},
}

func emberGroqAllowed(id string) bool {
	for _, m := range emberGroqModels {
		if m.ID == id {
			return true
		}
	}
	return false
}

var emberTurns sync.Map // tenant -> atomic turn counter, shared by all its members
// Rotate once per question. Tool calls for the same question keep the selected model and context.
func emberNextModel(tenant string) string {
	value, _ := emberTurns.LoadOrStore(tenant, &atomic.Uint64{})
	index := value.(*atomic.Uint64).Add(1) - 1
	return emberGroqModels[index%uint64(len(emberGroqModels))].ID
}
func (s *Server) getEmberModels(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.aiConfig(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, 200, map[string]any{"automatic": true, "model_count": len(emberGroqModels), "ready": cfg.SealedKey != ""})
}
