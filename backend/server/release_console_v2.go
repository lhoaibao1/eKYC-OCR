package server

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Release console -> scripts/promote-uat-v2 (owner authorised, "miễn an toàn").
//
// HUB_PROMOTE_V2 (env of the release-console process) selects the promote script for the HUB (Desktop/PWA) promote:
//   - unset / anything but "1": today's behaviour, byte for byte (script promote-uat, no extra args, no extra env).
//   - "1": the handler reads $UAT/.release.json, makes sure the annotated tag hub-v<version> points at its sha and runs
//     promote-uat-v2 <tag> with CONFIRM_PROD=<tag>.
//
// HUB_PROMOTE_V2 MUST STAY UNSET until promote-uat-v2 has been dry-run on UAT. Do not set it on the Prod console unit
// before that. The Đối soát promote path never looks at it.

const (
	consoleUATDir   = "/opt/3rdvn-uat"
	consolePromote1 = "promote-uat"
	consolePromote2 = "promote-uat-v2"
)

var (
	promoteShaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	promoteVerRe = regexp.MustCompile(`^(\d+\.\d+\.\d+)-uat\.\d+$`)
	promoteTagRe = regexp.MustCompile(`^hub-v\d+\.\d+\.\d+$`)
)

// consoleExtra: optional extra script arguments and systemd-run --setenv entries (KEY=VALUE) for consoleStart.
type consoleExtra struct {
	Args []string
	Env  []string
}

// promotePlan is what the promote handler runs.
type promotePlan struct {
	Script string
	Extra  consoleExtra
}

// promoteRefusal carries the HTTP status and Vietnamese message for a refused V2 promote.
type promoteRefusal struct {
	Code int
	Msg  string
}

func (e *promoteRefusal) Error() string { return e.Msg }

func promoteRefuse(code int, msg string) error { return &promoteRefusal{code, msg} }

// promoteTagFor validates .release.json content and returns the sha and tag.
func promoteTagFor(raw []byte) (sha, tag string, err error) {
	var rel struct {
		Sha        string `json:"sha"`
		HubVersion string `json:"hub_version"`
	}
	if json.Unmarshal(raw, &rel) != nil {
		return "", "", promoteRefuse(409, "UAT: .release.json không đọc được")
	}
	if !promoteShaRe.MatchString(rel.Sha) {
		return "", "", promoteRefuse(409, "UAT: sha trong .release.json không hợp lệ")
	}
	m := promoteVerRe.FindStringSubmatch(rel.HubVersion)
	if m == nil {
		return "", "", promoteRefuse(409, "UAT: phiên bản trong .release.json không dạng 2.1.4-uat.N")
	}
	tag = "hub-v" + m[1]
	if !promoteTagRe.MatchString(tag) {
		return "", "", promoteRefuse(409, "UAT: tên tag không hợp lệ")
	}
	return rel.Sha, tag, nil
}

// promotePlanFor builds the plan. readFile and git are injectable (git gets the args after `git -c safe.directory=…`).
func promotePlanFor(v2Env string, readFile func(string) ([]byte, error), git func(args ...string) (string, error)) (promotePlan, error) {
	if v2Env != "1" {
		return promotePlan{Script: consolePromote1}, nil
	}
	raw, err := readFile(consoleUATDir + "/.release.json")
	if err != nil {
		return promotePlan{}, promoteRefuse(409, "UAT chưa có .release.json (dựng bằng deploy-uat-v2)")
	}
	sha, tag, err := promoteTagFor(raw)
	if err != nil {
		return promotePlan{}, err
	}
	have, err := git("tag", "-l", tag)
	if err != nil {
		return promotePlan{}, promoteRefuse(500, "git tag lỗi: "+err.Error())
	}
	if strings.TrimSpace(have) != "" {
		at, err := git("rev-parse", "-q", "--verify", "refs/tags/"+tag+"^{commit}")
		if err != nil {
			return promotePlan{}, promoteRefuse(500, "git rev-parse lỗi: "+err.Error())
		}
		if strings.TrimSpace(at) != sha {
			return promotePlan{}, promoteRefuse(409, "Tag "+tag+" đã có nhưng trỏ vào commit khác bản UAT")
		}
	} else if _, err := git("tag", "-a", tag, sha, "-m", "Phát hành "+tag+" (nút Phát hành)"); err != nil {
		return promotePlan{}, promoteRefuse(500, "Không tạo được tag "+tag+": "+err.Error())
	}
	return promotePlan{Script: consolePromote2, Extra: consoleExtra{Args: []string{tag}, Env: []string{"CONFIRM_PROD=" + tag}}}, nil
}

// promoteGitExec runs git in uatRepo with an argument list (no shell).
func promoteGitExec(args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-c", "safe.directory=" + uatRepo, "-C", uatRepo}, args...)...).CombinedOutput()
	if err != nil {
		return string(out), errors.New(strings.TrimSpace(string(out)) + " (" + err.Error() + ")")
	}
	return string(out), nil
}

// consolePromotePlan is the production entry point used by the promote handler.
func consolePromotePlan() (promotePlan, error) {
	return promotePlanFor(os.Getenv("HUB_PROMOTE_V2"), os.ReadFile, promoteGitExec)
}
