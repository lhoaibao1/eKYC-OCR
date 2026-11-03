package server

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// Thông báo của Đối soát (owner, 2026-10-31: "Thông báo bên PowerBI thì lấy đơn làm gì … nó là thông báo của hệ
// thống đối soát thôi"; all four groups): statements and money received, payment orders, "tiền của tôi", manual
// cases. Rows go into the shared notifications table with kind "ds.<event>" — the Đối soát app lists only those and
// the HUB never shows them (inbox.go inboxScope). No phone push or Zalo: they belong to the report.

// dsNotify writes one notification per person (login user ids) in the background.
func (s *Server) dsNotify(tenant uuid.UUID, users []uuid.UUID, event, title, body, page string) {
	if len(users) == 0 {
		return
	}
	s.notifyWG.Add(1)
	goSafe("ds_notify:21", func() {
		defer s.notifyWG.Done()
		ctx := context.Background()
		link := "/bi"
		if page != "" {
			link += "?trang=" + page
		}
		sent := map[uuid.UUID]bool{}
		for _, u := range users {
			if u == uuid.Nil || sent[u] {
				continue
			}
			sent[u] = true
			if _, err := s.pool.Exec(ctx, `INSERT INTO notifications (tenant_id, user_id, title, body, link, kind) VALUES ($1, $2, $3, $4, $5, $6)`,
				tenant, u, title, strings.TrimSpace(body), link, "ds."+event); err != nil {
				s.logWarn("ds notify", err)
			}
		}
	})
}

// dsFinanceTeam: who runs the money — the unit's admins plus the people named Kế toán and Giám đốc.
func (s *Server) dsFinanceTeam(ctx context.Context, tenant uuid.UUID) []uuid.UUID {
	out := s.usersWithRoles(ctx, tenant, []string{"admin"})
	f := s.financeRoles(ctx, tenant)
	for _, m := range append(append([]string{}, f.Makers...), f.Approvers...) {
		out = append(out, s.memberUser(ctx, tenant, m))
	}
	return out
}

// dsApprovers: who approves payment orders (Giám đốc), or the admins when nobody is named.
func (s *Server) dsApprovers(ctx context.Context, tenant uuid.UUID) []uuid.UUID {
	f := s.financeRoles(ctx, tenant)
	if len(f.Approvers) == 0 {
		return s.usersWithRoles(ctx, tenant, []string{"admin"})
	}
	var out []uuid.UUID
	for _, m := range f.Approvers {
		out = append(out, s.memberUser(ctx, tenant, m))
	}
	return out
}

// memberUser: the login user of a tenant_user id (as text), or uuid.Nil.
func (s *Server) memberUser(ctx context.Context, tenant uuid.UUID, member string) uuid.UUID {
	id, err := uuid.Parse(member)
	if err != nil {
		return uuid.Nil
	}
	var u uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT user_id FROM tenant_users WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&u)
	return u
}

// publisherUser: the login user behind a publisher (member), or uuid.Nil.
func (s *Server) publisherUser(ctx context.Context, tenant, pub uuid.UUID) uuid.UUID {
	if m := s.publisherMember(ctx, tenant, pub); m != uuid.Nil {
		return s.memberUser(ctx, tenant, m.String())
	}
	return uuid.Nil
}
