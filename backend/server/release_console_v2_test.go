package server

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const v2Sha = "0123456789abcdef0123456789abcdef01234567"

func v2Read(content string, err error) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if p != consoleUATDir+"/.release.json" {
			return nil, errors.New("wrong path " + p)
		}
		return []byte(content), err
	}
}

type v2Git struct {
	calls   [][]string
	exists  bool
	tagAt   string
	failAdd bool
}

func (g *v2Git) run(args ...string) (string, error) {
	g.calls = append(g.calls, args)
	switch args[0] {
	case "tag":
		if args[1] == "-l" {
			if g.exists {
				return args[2] + "\n", nil
			}
			return "", nil
		}
		if g.failAdd {
			return "", errors.New("boom")
		}
	case "rev-parse":
		return g.tagAt + "\n", nil
	}
	return "", nil
}

func TestPromoteV2DefaultOff(t *testing.T) {
	for _, env := range []string{"", "0", "true", "yes"} {
		g := &v2Git{}
		p, err := promotePlanFor(env, func(string) ([]byte, error) { t.Fatal("must not read"); return nil, nil }, g.run)
		if err != nil || p.Script != "promote-uat" || len(p.Extra.Args) != 0 || len(p.Extra.Env) != 0 || len(g.calls) != 0 {
			t.Fatalf("env %q: %+v %v git=%v", env, p, err, g.calls)
		}
	}
}

func TestPromoteV2Good(t *testing.T) {
	g := &v2Git{}
	p, err := promotePlanFor("1", v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0-uat.3"}`, nil), g.run)
	if err != nil {
		t.Fatal(err)
	}
	if p.Script != "promote-uat-v2" || !reflect.DeepEqual(p.Extra.Args, []string{"hub-v2.4.0"}) || !reflect.DeepEqual(p.Extra.Env, []string{"CONFIRM_PROD=hub-v2.4.0"}) {
		t.Fatalf("%+v", p)
	}
	last := g.calls[len(g.calls)-1]
	if !reflect.DeepEqual(last[:4], []string{"tag", "-a", "hub-v2.4.0", v2Sha}) {
		t.Fatalf("tag call %v", last)
	}
}

func TestPromoteV2TagExistsSameCommit(t *testing.T) {
	g := &v2Git{exists: true, tagAt: v2Sha}
	p, err := promotePlanFor("1", v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0-uat.3"}`, nil), g.run)
	if err != nil || p.Script != "promote-uat-v2" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, c := range g.calls {
		if c[0] == "tag" && c[1] == "-a" {
			t.Fatal("must not re-create the tag")
		}
	}
}

func TestPromoteV2Refusals(t *testing.T) {
	cases := map[string]func(string) ([]byte, error){
		"missing":   v2Read("", errors.New("nope")),
		"badjson":   v2Read("{", nil),
		"shortsha":  v2Read(`{"sha":"abc","hub_version":"2.4.0-uat.3"}`, nil),
		"uppersha":  v2Read(`{"sha":"`+strings.ToUpper(v2Sha)+`","hub_version":"2.4.0-uat.3"}`, nil),
		"nouat":     v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0"}`, nil),
		"injection": v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0-uat.3\n; rm"}`, nil),
		"twopart":   v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4-uat.3"}`, nil),
	}
	for name, rd := range cases {
		g := &v2Git{}
		_, err := promotePlanFor("1", rd, g.run)
		var pr *promoteRefusal
		if !errors.As(err, &pr) || pr.Code < 400 || pr.Code > 499 {
			t.Fatalf("%s: %v", name, err)
		}
		if len(g.calls) != 0 {
			t.Fatalf("%s: git touched", name)
		}
	}
}

func TestPromoteV2TagExistsDifferentCommit(t *testing.T) {
	g := &v2Git{exists: true, tagAt: strings.Repeat("a", 40)}
	_, err := promotePlanFor("1", v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0-uat.3"}`, nil), g.run)
	var pr *promoteRefusal
	if !errors.As(err, &pr) || pr.Code != 409 {
		t.Fatalf("%v", err)
	}
	for _, c := range g.calls {
		if c[0] == "tag" && c[1] == "-a" {
			t.Fatal("created tag despite mismatch")
		}
	}
}

func TestPromoteV2TagCreateFails(t *testing.T) {
	g := &v2Git{failAdd: true}
	_, err := promotePlanFor("1", v2Read(`{"sha":"`+v2Sha+`","hub_version":"2.4.0-uat.3"}`, nil), g.run)
	if err == nil {
		t.Fatal("expected refusal")
	}
}
