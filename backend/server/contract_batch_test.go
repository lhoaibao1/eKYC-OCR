package server

import "testing"

func TestContractNoInName(t *testing.T) {
	for name, want := range map[string]string{
		"Hop-dong-PUCN-079096001234-Nguyen-Van-A.docx":             "079096001234",
		"Hop-dong-PUCN-079096001234-lan-2-Nguyen-Van-A_signed.pdf": "079096001234",
		"PUCN_048199004567 (da ky).pdf":                            "048199004567",
		"hop dong.pdf":                                             "",
	} {
		got := ""
		if m := contractNoInName.FindStringSubmatch(name); m != nil {
			got = m[1]
		}
		if got != want {
			t.Fatalf("%s → %q, want %q", name, got, want)
		}
	}
}
