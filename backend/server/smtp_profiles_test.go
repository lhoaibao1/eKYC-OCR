package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestSMTPRouting(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	main := smtpConfig{Host: "main.example", Port: 587, FromEmail: "no-reply@example.test"}
	hr := smtpProfile{ID: "p1", Name: "HR", smtpConfig: smtpConfig{Host: "hr.example", Port: 465, FromEmail: "hr@example.test"}}
	broken := smtpProfile{ID: "p2", Name: "Half", smtpConfig: smtpConfig{Host: "half.example"}}
	raw, _ := json.Marshal([]smtpProfile{hr, broken})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpProfilesKey, string(raw))
	routes, _ := json.Marshal(map[string]string{"invite": "p1", "reset": "p2", "verify": "gone"})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpRoutesKey, string(routes))
	cases := map[string]string{"invite": "hr.example", "reset": "main.example", "verify": "main.example", "email_change": "main.example"}
	for kind, host := range cases {
		if got := s.smtpFor(ctx, kind, main).Host; got != host {
			t.Errorf("%s → %s, want %s", kind, got, host)
		}
	}
}
