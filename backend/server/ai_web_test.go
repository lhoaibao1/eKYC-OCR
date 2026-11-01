package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAIWebPublicURLsAndQueryPrivacy(t *testing.T) {
	if len(aiToolsForMessages([]aiTurn{{Role: "user", Content: "Tra cứu hướng dẫn Python trên web"}})) != 2 {
		t.Fatal("public research unnecessarily includes HUB tools")
	}
	if len(aiToolsForMessages([]aiTurn{{Role: "user", Content: "Xuất báo cáo hoa hồng rồi tra cứu trên web"}})) != len(aiTools()) {
		t.Fatal("mixed scoped work lost its HUB tools")
	}
	for _, raw := range []string{"http://example.com", "https://localhost/test", "https://127.0.0.1/admin", "https://10.0.0.1", "https://[::1]/", "https://example.com:3410/", "https://user:pass@example.com/", "https://example.com/?api_key=secret", "javascript:alert(1)", "https://app.3rdvn.io.vn/api/v1/postbacks/pb_abcdefghi"} {
		if aiPublicURL(raw) {
			t.Fatalf("unsafe URL accepted: %s", raw)
		}
	}
	for _, raw := range []string{"https://www.vpbank.com.vn/", "https://example.com/news?q=traffic"} {
		if !aiPublicURL(raw) {
			t.Fatal(raw)
		}
	}
	for _, q := range []string{"email user@example.com", "khách 0912345678", "id 123e4567-e89b-12d3-a456-426614174000", "Bearer abcdefghijklmnop"} {
		if !aiWebPrivate.MatchString(q) {
			t.Fatalf("private query accepted: %s", q)
		}
	}
	if aiWebPrivate.MatchString("VPBank lãi suất tháng 10 năm 2026") {
		t.Fatal("public query blocked")
	}
}

func TestAIWebBridgeSearchThenReadUsesOnlyPublicArguments(t *testing.T) {
	s := aiTestStore(t)
	token := strings.Repeat("private-bridge-", 4)
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing private bridge authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/routing" {
			w.Write([]byte(`{"models":[],"local_enabled":false}`))
			return
		}
		if r.URL.Path != "/internal/web" {
			t.Error(r.URL.Path)
		}
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 {
			t.Fatal("unexpected data sent to web bridge", body)
		}
		if body["action"] == "search" {
			if body["query"] != "Python tutorial" {
				t.Error(body)
			}
			w.Write([]byte(`{"query":"Python tutorial","results":[{"title":"Python","url":"https://docs.python.org/3/tutorial/","snippet":"Official tutorial"},{"title":"Private","url":"https://127.0.0.1/admin"}],"retrieved_at":1}`))
			return
		}
		if body["url"] != "https://docs.python.org/3/tutorial/" {
			t.Error(body)
		}
		w.Write([]byte(`{"url":"https://docs.python.org/3/tutorial/","title":"Python","text":"Official tutorial","retrieved_at":1}`))
	}))
	defer remote.Close()
	original := emberStudioHTTP
	emberStudioHTTP = remote.Client()
	defer func() { emberStudioHTTP = original }()
	if err := s.ConnectEmberStudio(context.Background(), remote.URL, token); err != nil {
		t.Fatal(err)
	}
	r := aiExecutionRequest(httptest.NewRequest("POST", "/", nil), "Tra cứu hướng dẫn Python", "test-access")
	search, err := s.aiWebLookup(r, "search", aiToolArgs{Query: "Python tutorial"})
	if err != nil {
		t.Fatal(err)
	}
	if len(search.Results) != 1 || len(aiWebSources(search)) != 1 {
		t.Fatal(search)
	}
	page, err := s.aiWebLookup(r, "read", aiToolArgs{URL: search.Results[0].URL})
	if err != nil || page == nil || page.Text != "Official tutorial" {
		t.Fatal(page, err)
	}
}

func TestAIWebReadRequiresCurrentUserOrSearchProvenance(t *testing.T) {
	s := aiTestStore(t)
	r := aiExecutionRequest(httptest.NewRequest("POST", "/", nil), "Đọc https://example.com/article.", "test-access")
	state := r.Context().Value(aiExecutionKey{}).(*aiExecution)
	if !state.webURLs["https://example.com/article"] || state.webURLs["https://other.example/"] {
		t.Fatal(state.webURLs)
	}
	if _, err := s.aiWebLookup(r, "read", aiToolArgs{URL: "https://other.example/"}); err == nil {
		t.Fatal("model-chosen arbitrary URL allowed")
	}
	if _, err := s.aiWebLookup(r, "search", aiToolArgs{Query: "user@example.com"}); err == nil {
		t.Fatal("private search allowed")
	}
	sources := aiWebSources(&aiWebResult{Results: []aiWebItem{{Title: "Public", URL: "https://example.com/"}, {Title: "Bad", URL: "javascript:alert(1)"}}})
	if len(sources) != 1 || sources[0].Kind != "web" {
		t.Fatal(sources)
	}
}
