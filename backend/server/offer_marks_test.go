package server

import "testing"

// A campaign's card tags keep only the known ones, each once; an unknown effect is refused.
func TestOfferMarksCleaned(t *testing.T) {
	o := emptyOffer()
	o.Highlights = []string{"hot", "bogus", "top_pay", "hot"}
	o.Effect = "fireworks"
	out, err := o.cleaned()
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Highlights) != 2 || out.Highlights[0] != "hot" || out.Highlights[1] != "top_pay" || out.Effect != "fireworks" {
		t.Fatalf("cleaned %v %q", out.Highlights, out.Effect)
	}
	o.Effect = "explosion"
	if _, err := o.cleaned(); err == nil {
		t.Fatal("an unknown effect was accepted")
	}
}
