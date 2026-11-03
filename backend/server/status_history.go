package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lịch sử trạng thái đơn (owner, 2026-10-23: "có lịch sử trạng thái rồi thời gian thay đổi … bên mình có thể tự lưu
// lại"): a trigger on conversions writes a row whenever an order's money state, unit status (_biz_status) or the
// partner's own status changes — whatever path changed it (postback, API sync, FE rounds, a person, a CLI). Orders
// older than the log start with one row at their last update. FE Credit also sends its own dated history
// (params.status_histories); the order's history shows both.
func (s *Server) ensureStatusHistory(ctx context.Context) {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS conversion_status_history (
  id bigserial PRIMARY KEY,
  tenant_id uuid NOT NULL,
  conversion_id uuid NOT NULL,
  status text NOT NULL,
  biz_status text NOT NULL DEFAULT '',
  partner_status text NOT NULL DEFAULT '',
  sale_amount bigint NOT NULL DEFAULT 0,
  at timestamptz NOT NULL DEFAULT now(),
  seeded boolean NOT NULL DEFAULT false)`,
		// The partner's own update time sent with that state (update_time, changed_timestamp …), as sent.
		`ALTER TABLE conversion_status_history ADD COLUMN IF NOT EXISTS partner_time text NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS conversion_status_history_conv ON conversion_status_history (conversion_id, at)`,
		// A stored partner time read as a moment (same forms as stepPartnerTime); NULL when it cannot be read.
		`CREATE OR REPLACE FUNCTION hub_partner_ts(v text) RETURNS timestamptz LANGUAGE plpgsql IMMUTABLE AS $f$
BEGIN
  v := btrim(coalesce(v, ''));
  IF v ~ '^\d{13}$' THEN RETURN to_timestamp(v::bigint / 1000.0); END IF;
  IF v ~ '^\d{4}-\d\d-\d\d[ T]\d\d:\d\d:\d\d.*(Z|[+-]\d\d:?\d\d)$' THEN RETURN v::timestamptz; END IF;
  IF v ~ '^\d{4}-\d\d-\d\d[ T]\d\d:\d\d:\d\d' THEN RETURN left(replace(v, 'T', ' '), 19)::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh'; END IF;
  RETURN NULL;
EXCEPTION WHEN others THEN RETURN NULL;
END $f$`,
		`CREATE OR REPLACE FUNCTION conversion_status_log() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
  np jsonb; op jsonb;
  nb text; ob text; nps text; ops text;
BEGIN
  BEGIN np := NEW.metadata::jsonb -> 'params'; EXCEPTION WHEN others THEN np := NULL; END;
  nb := coalesce(np ->> '_biz_status', '');
  nps := concat_ws(' · ', nullif(np ->> 'eligibility', ''), nullif(np ->> 'status', ''));
  IF TG_OP = 'UPDATE' THEN
    BEGIN op := OLD.metadata::jsonb -> 'params'; EXCEPTION WHEN others THEN op := NULL; END;
    ob := coalesce(op ->> '_biz_status', '');
    ops := concat_ws(' · ', nullif(op ->> 'eligibility', ''), nullif(op ->> 'status', ''));
    IF NEW.status IS NOT DISTINCT FROM OLD.status AND nb = ob AND nps = ops THEN
      RETURN NEW;
    END IF;
  END IF;
  INSERT INTO conversion_status_history (tenant_id, conversion_id, status, biz_status, partner_status, sale_amount, partner_time)
  VALUES (NEW.tenant_id, NEW.id, NEW.status, nb, nps, coalesce(NEW.sale_amount, 0),
    coalesce(nullif(np ->> 'update_time', ''), nullif(np ->> 'changed_timestamp', ''), nullif(np ->> 'conversion_modified_time', ''), nullif(np ->> 'notified_at', ''), ''));
  RETURN NEW;
END $f$`,
		`DROP TRIGGER IF EXISTS conversion_status_log ON conversions`,
		`CREATE TRIGGER conversion_status_log AFTER INSERT OR UPDATE OF status, metadata ON conversions FOR EACH ROW EXECUTE FUNCTION conversion_status_log()`,
		// Orders from before the log: their state at their last update.
		`INSERT INTO conversion_status_history (tenant_id, conversion_id, status, biz_status, partner_status, sale_amount, at, seeded)
SELECT c.tenant_id, c.id, c.status, coalesce(p ->> '_biz_status', ''), concat_ws(' · ', nullif(p ->> 'eligibility', ''), nullif(p ->> 'status', '')), coalesce(c.sale_amount, 0), c.updated_at, true
FROM conversions c, LATERAL (SELECT CASE WHEN c.metadata ~ '^\s*\{' THEN c.metadata::jsonb -> 'params' END AS p) m
WHERE NOT EXISTS (SELECT 1 FROM conversion_status_history h WHERE h.conversion_id = c.id)`,
		// The starting rows take the partner time the order carries.
		`UPDATE conversion_status_history h SET partner_time = coalesce(nullif(p ->> 'update_time', ''), nullif(p ->> 'changed_timestamp', ''), nullif(p ->> 'conversion_modified_time', ''), nullif(p ->> 'notified_at', ''), '')
FROM conversions c, LATERAL (SELECT CASE WHEN c.metadata ~ '^\s*\{' THEN c.metadata::jsonb -> 'params' END AS p) m
WHERE h.conversion_id = c.id AND h.seeded AND h.partner_time = ''`,
		// Permate's postback_time is when the order happened, not a change: not a step time.
		`UPDATE conversion_status_history h SET partner_time = ''
FROM conversions c, LATERAL (SELECT CASE WHEN c.metadata ~ '^\s*\{' THEN c.metadata::jsonb -> 'params' END AS p) m
WHERE h.conversion_id = c.id AND h.partner_time <> '' AND h.partner_time = p ->> 'postback_time'`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			slog.Warn("status history setup", "err", err.Error())
			return
		}
	}
}

type statusStep struct {
	At      time.Time  `json:"at"`
	Source  string     `json:"source"` // hub | partner
	Status  string     `json:"status,omitempty"`
	Biz     string     `json:"biz_status,omitempty"`
	Partner string     `json:"partner_status,omitempty"`
	Amount  *int64     `json:"sale_amount,omitempty"`
	Seeded  bool       `json:"seeded,omitempty"`
	HubAt   *time.Time `json:"hub_at,omitempty"` // when HUB saw it, when the step time is the partner's
}

// stepPartnerTime reads a stored partner time: local Vietnam text, RFC 3339 or Unix milliseconds.
func stepPartnerTime(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false
	}
	if ms, err := strconv.ParseInt(v, 10, 64); err == nil && ms > 1e12 {
		return time.UnixMilli(ms), true
	}
	if t, ok := partnerTimeOf(&approvedTimeConfig{Field: "t"}, map[string]string{"t": v}); ok && !t.After(time.Now().Add(time.Minute)) {
		return t, true
	}
	return time.Time{}, false
}

// GET /conversions/{id}/history — the order's status steps, newest first, for whoever may see the order.
func (s *Server) conversionHistory(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "conversions", "conversions.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var pub pgtype.UUID
	var project uuid.UUID
	var meta string
	if err := s.pool.QueryRow(ctx, `SELECT publisher_id, project_id, metadata FROM conversions WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&pub, &project, &meta); err != nil || !s.dataScope(r).Order(pub, project) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không tìm thấy đơn")
		return
	}
	s.writeConversionHistory(w, r, tenant, id, project, meta)
}

// GET /reconcile/cases/{id}/history — Lịch sử xử lý in the Đối soát app (owner, 2026-10-31: "tất cả đều xem được
// Lịch sử xử lý"): everyone who may read Đối soát sees every case there, so they see its status steps too.
func (s *Server) reconcileCaseHistory(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenant := s.tenantOf(r)
	var project uuid.UUID
	var pub pgtype.UUID
	var meta, status string
	// Approved / paid cases are open to every reader; the other orders (tab Conversion) follow the person's reach.
	if err := s.pool.QueryRow(r.Context(), `SELECT project_id, publisher_id, metadata, status FROM conversions WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&project, &pub, &meta, &status); err != nil ||
		(status != "approved" && status != "paid" && !s.dataScope(r).Order(pub, project)) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không tìm thấy case")
		return
	}
	s.writeConversionHistory(w, r, tenant, id, project, meta)
}

// writeConversionHistory answers with an order's status steps; the caller has checked who may see it.
func (s *Server) writeConversionHistory(w http.ResponseWriter, r *http.Request, tenant, id, project uuid.UUID, meta string) {
	ctx := r.Context()
	steps := []statusStep{}
	var seededRows []int
	rows, err := s.pool.Query(ctx, `SELECT at, status, biz_status, partner_status, sale_amount, seeded, partner_time FROM conversion_status_history WHERE conversion_id = $1 AND tenant_id = $2 ORDER BY at, id`, id, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var st statusStep
		var amount int64
		var ptime string
		if rows.Scan(&st.At, &st.Status, &st.Biz, &st.Partner, &amount, &st.Seeded, &ptime) == nil {
			st.Source, st.Amount = "hub", &amount
			// The step's time is the partner's update time sent with it, when there is one (2026-10-24).
			// A live row is never dated after HUB saw it; a starting row's own time is HUB's bookkeeping, so its
			// partner time stands (set from the order and the 2026-10-23 backup, capped at when HUB first saw it).
			if t, ok := stepPartnerTime(ptime); ok {
				if st.Seeded || t.Before(st.At) {
					st.HubAt, st.At = &st.At, t.UTC()
				}
			} else if st.Seeded {
				// A starting row was dated by HUB's own last touch, which is not when the partner changed it.
				seededRows = append(seededRows, len(steps))
			}
			steps = append(steps, st)
		}
	}
	rows.Close()
	// The partner's own dated history (FE Credit: status_histories), each step read through the project's map.
	var m struct {
		Params map[string]string `json:"params"`
	}
	_ = json.Unmarshal([]byte(meta), &m)
	if len(seededRows) > 0 {
		at, ok := partnerUpdatedAt(m.Params)
		if !ok {
			ok = s.pool.QueryRow(ctx, `SELECT created_at FROM conversions WHERE id = $1`, id).Scan(&at) == nil
		}
		for _, i := range seededRows {
			if ok {
				hub := steps[i].At
				steps[i].HubAt, steps[i].At = &hub, at.UTC()
			}
		}
	}
	if raw := m.Params["status_histories"]; strings.HasPrefix(strings.TrimSpace(raw), "[") {
		var hist []map[string]any
		if json.Unmarshal([]byte(raw), &hist) == nil {
			psm := s.projectStatuses(ctx, tenant, project)
			group := strings.TrimSpace(m.Params[psm.GroupField])
			for _, h := range hist {
				at, err := time.Parse(time.RFC3339, str(h["received_at"]))
				status := strings.TrimSpace(str(h["status"]))
				if err != nil || status == "" {
					continue
				}
				st := statusStep{At: at.UTC(), Source: "partner", Partner: status}
				for _, k := range []string{group + " · " + status, status} {
					if v := lookupStatus(psm.Map, k); v != "" {
						st.Biz = v
						break
					}
				}
				steps = append(steps, st)
			}
		}
	}
	// The partner's own steps are the history when it sends them (owner, 2026-10-24: "đối tác trả xong tới HUB trả" —
	// no doubles): HUB's log adds only a later change into a state the partner's newest step is not in.
	var newest *statusStep
	for i := range steps {
		if steps[i].Source == "partner" && (newest == nil || steps[i].At.After(newest.At)) {
			newest = &steps[i]
		}
	}
	if newest != nil {
		last := *newest
		kept := steps[:0]
		for _, st := range steps {
			if st.Source == "partner" || (st.At.After(last.At) && st.Biz != last.Biz) {
				kept = append(kept, st)
			}
		}
		steps = kept
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].At.After(steps[j].At) })
	platformhttp.WriteData(w, http.StatusOK, steps)
}

// statusSince: for each order, when its partner status last changed — the history row that starts the current run
// of that status, dated by the partner's time sent with it but never later than when HUB saw it live. A starting
// row stands on its partner time alone (its own time is HUB's bookkeeping); without one the order is left out.
func (s *Server) statusSince(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) map[uuid.UUID]time.Time {
	out := map[uuid.UUID]time.Time{}
	rows, err := s.pool.Query(ctx, `SELECT conversion_id, at, status, partner_status, seeded, partner_time FROM conversion_status_history WHERE tenant_id = $1 AND conversion_id = ANY($2) ORDER BY conversion_id, at, id`, tenant, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	type step struct {
		at             time.Time
		status, ps, pt string
		seeded         bool
	}
	starts := map[uuid.UUID]step{}
	last := map[uuid.UUID]step{}
	for rows.Next() {
		var id uuid.UUID
		var st step
		if rows.Scan(&id, &st.at, &st.status, &st.ps, &st.seeded, &st.pt) != nil {
			continue
		}
		prev, seen := last[id]
		if !seen || st.ps != prev.ps || (st.ps == "" && st.status != prev.status) {
			starts[id] = st
		}
		last[id] = st
	}
	for id, st := range starts {
		t, ok := stepPartnerTime(st.pt)
		switch {
		case ok && (st.seeded || t.Before(st.at)):
			out[id] = t
		case !st.seeded:
			out[id] = st.at
		}
	}
	return out
}

// statusLastChange: for each order, when HUB last saw it really change after it came in — a live (not seeded)
// history step whose status, partner status or amount differs from the step before, dated by the partner's time
// sent with it when that is earlier. Orders that never changed are left out: their Ngày cập nhật is the day they
// came in (owner, 2026-10-31: "Lên đơn ngày nào cập nhật ngày đó, đến thời điểm mà phát sinh thêm thời gian cập
// nhật và để lưu lịch sử lại" — batch jobs that re-stamp orders without a change no longer move it).
func (s *Server) statusLastChange(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) map[uuid.UUID]time.Time {
	out := map[uuid.UUID]time.Time{}
	rows, err := s.pool.Query(ctx, `SELECT conversion_id, at, status, biz_status, partner_status, sale_amount, seeded, partner_time FROM conversion_status_history
WHERE tenant_id = $1 AND conversion_id = ANY($2) ORDER BY conversion_id, at, id`, tenant, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	type step struct {
		status, biz, ps string
		amount          int64
	}
	last := map[uuid.UUID]step{}
	for rows.Next() {
		var id uuid.UUID
		var at time.Time
		var st step
		var seeded bool
		var pt string
		if rows.Scan(&id, &at, &st.status, &st.biz, &st.ps, &st.amount, &seeded, &pt) != nil {
			continue
		}
		prev, seen := last[id]
		last[id] = st
		if !seen || seeded || prev == st {
			continue
		}
		if t, ok := stepPartnerTime(pt); ok && t.Before(at) {
			at = t
		}
		out[id] = at.UTC()
	}
	return out
}
