package server

import "testing"

func TestCleanDomainList(t *testing.T) {
	got, msg := cleanDomainList([]domainEntry{{Host: "https://Go.3rdvn.io.vn/abc"}, {Host: "pb.3rdvn.io.vn", Primary: true}, {Host: "go.3rdvn.io.vn"}}, 5)
	if msg != "" || len(got) != 2 || got[0].Host != "go.3rdvn.io.vn" || got[0].Primary || !got[1].Primary {
		t.Fatalf("%v %q", got, msg)
	}
	if _, msg := cleanDomainList([]domainEntry{{Host: "bad host"}}, 5); msg == "" {
		t.Fatal("bad host accepted")
	}
	if got, _ := cleanDomainList([]domainEntry{{Host: "a.vn"}, {Host: "b.vn"}}, 5); !got[0].Primary {
		t.Fatal("first should become primary")
	}
}
