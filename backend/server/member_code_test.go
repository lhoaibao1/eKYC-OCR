package server

import "testing"

func TestMemberSubCode(t *testing.T) {
	for in, want := range map[string]string{
		"3RDVNRD260147":   "RD260147",
		"3rdvnrd260147":   "RD260147",
		"3RDVN_RD260147":  "RD260147",
		"RD260076_NNF006": "RD260076",
		"rd26001":         "RD26001",
		"3RDVNNNF006":     "NNF006",
	} {
		if got := memberSubCode(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}
