package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Project config files (owner, 2026-10-02): every partner reports differently, so each project's integration is
// written once from the partner's own document into config/projects/<CODE>.json (CODE = the campaign code) and
// is not mapped by hand on the web any more. The file decides:
//   - where data comes from: postback fields / extra postback parameters, the API sync (endpoint, paging, field
//     paths, member / click parameters, filters, value rewrites) and whether it runs,
//   - the partner's status values (and the group field), which the web then maps to the unit's statuses,
//   - which partner field fills each report column, and which report the project feeds (orders / deeplink).
// The web keeps what the owner runs day to day: name, code, on/off, partner link, dates, cap, status → unit
// status, prices / tiers / reconciliation, offer content, API key. A project without a file keeps its older
// settings (SQLite / integration_profiles) until its file is written.

const projectConfigDir = "config/projects"

type projectConfig struct {
	Code     string `json:"code"`
	Name     string `json:"name,omitempty"`
	Partner  string `json:"partner,omitempty"`
	Document string `json:"document,omitempty"` // the partner document this file follows
	Note     string `json:"note,omitempty"`
	Report   string `json:"report,omitempty"` // orders (default) | deeplink
	Postback *struct {
		Fields     map[string]string   `json:"fields,omitempty"`
		Parameters []postbackParameter `json:"parameters,omitempty"`
	} `json:"postback,omitempty"`
	Sync       *partnerSyncConfig  `json:"sync,omitempty"`
	Statuses   *projectConfigState `json:"statuses,omitempty"`
	LeadFields map[string]string   `json:"lead_fields,omitempty"` // report field → partner field
	// ApprovedTime: where the partner says when it approved an order, so "Duyệt lúc" is the partner's date and not
	// the moment the HUB recorded it (owner, 2026-10-07).
	ApprovedTime *approvedTimeConfig `json:"approved_time,omitempty"`
	// OrderDate: the partner sends no real update or approval time (owner, 2026-10-24: "ngày update tinvay là ngày
	// phát sinh đơn luôn"), so Ngày cập nhật, Ngày duyệt and the period an approved order counts in are its order date.
	OrderDate bool `json:"order_date,omitempty"`
	// PayoutPlan: the project pays members in two parts (FE Credit: 3 % weekly, the rest on the 20th next month).
	PayoutPlan *payoutPlan `json:"payout_plan,omitempty"`
	// Intake: an internal project — members type customers in, no partner link (intake_leads.go).
	Intake *intakeConfig `json:"intake,omitempty"`
	// Referral: the Mời CTV campaign (referral_reward.go, owner 2026-11-07) — the HUB itself puts an order on the
	// inviter when the person they invited qualifies; no partner, no postback, no partner reconciliation. Its
	// Bảng hoa hồng rows are order-value tiers. Exactly one such campaign in the unit, or Mời CTV stays off.
	Referral *struct{} `json:"referral,omitempty"`

	file string
	err  error
}

type projectConfigState struct {
	GroupField string                `json:"group_field,omitempty"`
	Values     []projectConfigStatus `json:"values"`
}

type projectConfigStatus struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

var projectConfigs = struct {
	sync.Mutex
	checked time.Time
	stamp   string
	byCode  map[string]*projectConfig
}{}

// loadProjectConfigs reads the directory again when a file was added, removed or changed (checked every 5 s).
func loadProjectConfigs() map[string]*projectConfig {
	projectConfigs.Lock()
	defer projectConfigs.Unlock()
	if projectConfigs.byCode != nil && time.Since(projectConfigs.checked) < 5*time.Second {
		return projectConfigs.byCode
	}
	projectConfigs.checked = time.Now()
	files, _ := filepath.Glob(filepath.Join(projectConfigDir, "*.json"))
	sort.Strings(files)
	var stamp strings.Builder
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			fmt.Fprintf(&stamp, "%s|%d|%d;", f, st.Size(), st.ModTime().UnixNano())
		}
	}
	if projectConfigs.byCode != nil && stamp.String() == projectConfigs.stamp {
		return projectConfigs.byCode
	}
	out := map[string]*projectConfig{}
	for _, f := range files {
		c := readProjectConfig(f)
		out[strings.ToUpper(strings.TrimSuffix(filepath.Base(f), ".json"))] = c
	}
	projectConfigs.byCode, projectConfigs.stamp = out, stamp.String()
	return out
}

func readProjectConfig(f string) *projectConfig {
	raw, err := os.ReadFile(f)
	if err != nil {
		return &projectConfig{file: f, err: err}
	}
	return parseProjectConfig(f, raw)
}

// parseProjectConfig reads one file's bytes the way the loader does (unknown keys refused, then validate); the web
// writer (project_config_write.go) checks a new version with it before the file is replaced.
func parseProjectConfig(f string, raw []byte) *projectConfig {
	c := &projectConfig{file: f}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		c.err = fmt.Errorf("%s: %w", filepath.Base(f), err)
		return c
	}
	c.err = c.validate(strings.ToUpper(strings.TrimSuffix(filepath.Base(f), ".json")))
	return c
}

func (c *projectConfig) validate(fileCode string) error {
	if campaignCode(c.Code) != fileCode {
		return fmt.Errorf("code %q khác tên file %s.json", c.Code, fileCode)
	}
	if c.Report != "" && c.Report != "orders" && c.Report != "deeplink" {
		return errors.New("report phải là orders hoặc deeplink")
	}
	if c.Postback != nil {
		if _, err := cleanPostbackParameters(c.Postback.Parameters); err != nil {
			return err
		}
	}
	if c.Sync != nil {
		switch c.Sync.Source {
		case "accesstrade", "json":
		default:
			return fmt.Errorf("sync.source %q không hỗ trợ", c.Sync.Source)
		}
		if c.Sync.Source == "json" {
			if err := validateGenericSync(c.Sync.API, c.Sync.Enabled); err != nil {
				return fmt.Errorf("sync.api: %w", err)
			}
		}
		if c.Sync.Source == "accesstrade" && c.Sync.Enabled && c.Sync.Merchant == "" {
			return errors.New("sync.merchant trống")
		}
	}
	if c.Statuses != nil {
		seen := map[string]bool{}
		for _, v := range c.Statuses.Values {
			if strings.TrimSpace(v.Value) == "" || seen[v.Value] {
				return fmt.Errorf("statuses: giá trị trống hoặc trùng %q", v.Value)
			}
			seen[v.Value] = true
		}
	}
	return nil
}

// projectConfigFor: the project's file, found through its campaign code; nil when the project has none (or several
// campaigns). A file that does not parse is returned with err set and is not applied.
func (s *Server) projectConfigFor(ctx context.Context, tenant, project uuid.UUID) *projectConfig {
	rows, err := s.pool.Query(ctx, `SELECT slug FROM campaigns WHERE tenant_id = $1 AND project_id = $2 LIMIT 2`, tenant, project)
	if err != nil {
		return nil
	}
	var codes []string
	for rows.Next() {
		var code string
		if rows.Scan(&code) == nil {
			codes = append(codes, code)
		}
	}
	rows.Close()
	if len(codes) != 1 {
		return nil
	}
	return loadProjectConfigs()[campaignCode(codes[0])]
}

// projectConfigOK: the file to apply, or nil (no file, or a broken one that is reported on the project page).
func (s *Server) projectConfigOK(ctx context.Context, tenant, project uuid.UUID) *projectConfig {
	if c := s.projectConfigFor(ctx, tenant, project); c != nil && c.err == nil {
		return c
	}
	return nil
}

func (s *Server) campaignProject(ctx context.Context, tenant, campaign uuid.UUID) uuid.UUID {
	var project uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT project_id FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, campaign).Scan(&project)
	return project
}

// fileOwned refuses a web change to something the project's config file decides.
func (s *Server) fileOwned(w http.ResponseWriter, r *http.Request, tenant, project uuid.UUID, what string) bool {
	c := s.projectConfigFor(r.Context(), tenant, project)
	if c == nil {
		return false
	}
	platformhttp.WriteError(w, r, http.StatusConflict, "config_file", what+" của dự án này nằm trong file "+c.file+", không sửa trên web")
	return true
}

// GET /projects/{id}/config — the project's config file (read only).
func (s *Server) getProjectConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	c := s.projectConfigFor(r.Context(), tenant, id)
	if c == nil {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"file": "", "config": nil})
		return
	}
	out := map[string]any{"file": c.file, "config": c, "uat": UATMode}
	if c.err != nil {
		out["error"] = c.err.Error()
	}
	// owner, 2026-11-13 (sync_tren_web): the stamp the editor sends back, whether this person may edit the sync
	// block here, and the last web edit.
	if s.featureOn(r.Context(), syncWebFeature) && !DoisoatApp {
		out["stamp"] = fileStamp(c.file)
		out["editable"] = s.syncEditable(r, c)
		// Merchant holds the partner's offer ids (Permate "offer_ids": "{merchant_ids}").
		out["merchant_ids"] = c.Sync != nil && c.Sync.Source == "json" && usesMerchantIDs(c.Sync.API)
		if last := s.syncLastEdit(r.Context(), tenant, id); last != nil {
			out["last_edit"] = last
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
