package server

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestOrderEvents(t *testing.T) {
	a := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	b := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	none := pgtype.UUID{}
	for _, tc := range []struct {
		name       string
		c          orderChange
		member     string
		toManagers bool
	}{
		{"new pending order", orderChange{status: "pending", publisher: a}, "order_new", true},
		{"new unassigned order: managers only", orderChange{status: "pending", publisher: none}, "", true},
		{"arrives approved", orderChange{status: "approved", publisher: a}, "order_approved", true},
		{"arrives rejected: nothing", orderChange{status: "rejected", publisher: a}, "", false},
		{"becomes approved", orderChange{known: true, prevStatus: "pending", prevPublisher: a, status: "approved", publisher: a}, "order_approved", false},
		{"approved → paid: a status change", orderChange{known: true, prevStatus: "approved", prevPublisher: a, status: "paid", publisher: a}, "order_status", false},
		{"becomes rejected", orderChange{known: true, prevStatus: "pending", prevPublisher: a, status: "rejected", publisher: a}, "order_cancelled", false},
		{"assigned later while pending", orderChange{known: true, prevStatus: "pending", prevPublisher: none, status: "pending", publisher: a}, "order_new", false},
		{"reassigned approved", orderChange{known: true, prevStatus: "approved", prevPublisher: b, status: "approved", publisher: a}, "order_approved", false},
		{"pending → hold: a status change", orderChange{known: true, prevStatus: "pending", prevPublisher: a, status: "hold", publisher: a}, "order_status", false},
		{"unit status only (Chờ xử lý → Chờ giải ngân)", orderChange{known: true, prevStatus: "pending", prevPublisher: a, status: "pending", publisher: a, prevBiz: "cho_xu_ly", biz: "cho_giai_ngan"}, "order_status", false},
		{"unassigned order changes: nothing", orderChange{known: true, prevStatus: "pending", prevPublisher: none, status: "hold", publisher: none}, "", false},
	} {
		m, mg := orderEvents(tc.c)
		if m != tc.member || mg != tc.toManagers {
			t.Errorf("%s: got %q/%v want %q/%v", tc.name, m, mg, tc.member, tc.toManagers)
		}
	}
}
