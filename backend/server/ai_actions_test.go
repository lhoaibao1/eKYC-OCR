package server

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestEmberTargetsNeverListOutsideScope(t *testing.T) {
	a, b, tl, am, outsider := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	lines := salesLines{pubName: map[uuid.UUID]string{a: "Lan", b: "Secret Outside"}, rd: map[uuid.UUID]string{a: "RD001"}, roles: map[uuid.UUID]string{tl: "team_lead", am: "am", outsider: "team_lead"}, names: map[uuid.UUID]memberName{tl: {Name: "TL Lan"}, am: {Name: "AM Lan"}, outsider: {Name: "Secret Leader"}}, teamName: map[uuid.UUID]string{tl: "Team A"}, areaName: map[uuid.UUID]string{am: "Nhánh A"}}
	scope := dataScope{Publishers: map[uuid.UUID]bool{a: true}, Members: map[uuid.UUID]bool{tl: true, am: true}}
	for _, kind := range []string{"member", "team", "branch"} {
		rows := aiTargetsInScope(scope, lines, kind, "")
		raw, _ := json.Marshal(rows)
		if len(rows) != 1 || strings.Contains(string(raw), "Secret") {
			t.Fatal(kind, string(raw))
		}
	}
	if len(aiTargetsInScope(scope, lines, "member", "rd001")) != 1 {
		t.Fatal("RD lookup failed")
	}
	if len(aiTargetsInScope(dataScope{}, lines, "member", "")) != 0 {
		t.Fatal("empty scope lists names")
	}
}
func TestEmberCreateLinkNeedsCurrentUserIntentAndPermission(t *testing.T) {
	for _, message := range []string{"Hướng dẫn tạo link VP", "Tôi muốn xem báo cáo", "Đừng tạo link", "Cách tạo link là gì?", "Do not create a link"} {
		if aiWantsLink(message) {
			t.Fatal("read-only message permits mutation", message)
		}
	}
	for _, message := range []string{"Tạo giúp tôi link VP", "Lấy link cho tôi", "Create a link for this campaign"} {
		if !aiWantsLink(message) {
			t.Fatal("explicit request not recognized", message)
		}
	}
	s := aiTestStore(t)
	r := aiTestRequest(uuid.New(), uuid.New(), "/")
	if _, err := s.aiCreateLink(r, aiToolArgs{Campaign: uuid.NewString()}); err == nil {
		t.Fatal("mutation without execution context")
	}
	r = aiExecutionRequest(r, "Tạo link", s.aiAccess(r))
	if _, err := s.aiCreateLink(r, aiToolArgs{Campaign: uuid.NewString()}); err == nil {
		t.Fatal("mutation without tracking permission")
	}
}
func TestEmberLegacyTranscriptMigratesOnceAndRevocationHidesIt(t *testing.T) {
	s := aiTestStore(t)
	tenant, member, id := uuid.New(), uuid.New(), uuid.New()
	r := aiTestRequest(tenant, member, "/")
	_, err := s.lite.db.Exec(`INSERT INTO ai_thread(id,tenant_id,member_id,access_key,title,mode,created_at,updated_at) VALUES(?,?,?,?,?,'support',1,1)`, id.String(), tenant.String(), member.String(), s.aiLegacyAccess(r), "Existing history")
	if err != nil {
		t.Fatal(err)
	}
	if !s.aiThreadOK(r, id.String()) {
		t.Fatal("legacy history lost on upgrade")
	}
	_, err = s.lite.db.Exec(`INSERT INTO user_permission_overrides(tenant_user_id,permission_key,effect) VALUES(?,'reports.read','allow')`, member.String())
	if err != nil {
		t.Fatal(err)
	}
	if s.aiThreadOK(r, id.String()) {
		t.Fatal("new action permission change replays old action context")
	}
}
func TestEmberToolsRejectTrailingJSONAndUnallowedTargets(t *testing.T) {
	s := aiTestStore(t)
	r := aiTestRequest(uuid.New(), uuid.New(), "/")
	for _, name := range []string{"sales_report", "report_targets", "create_tracking_link"} {
		value, source := s.aiTool(r, name, `{} {"target_id":"foreign"}`)
		raw, _ := json.Marshal(value)
		if source != nil || !strings.Contains(string(raw), "error") {
			t.Fatal(name, string(raw))
		}
	}
	if _, _, err := s.aiReportQuery(r, aiToolArgs{By: "branch", Target: uuid.NewString()}); err == nil {
		t.Fatal("reports without permission")
	}
}
func TestEmberCompletedWriteHasDeterministicFallback(t *testing.T) {
	r := aiExecutionRequest(aiTestRequest(uuid.New(), uuid.New(), "/"), "Tạo link", "test")
	state := r.Context().Value(aiExecutionKey{}).(*aiExecution)
	state.links["one"] = map[string]any{"url": "https://example.test/t/a"}
	if got := aiCreatedReply(r); !strings.Contains(got, "https://example.test/t/a") {
		t.Fatal(got)
	}
}
