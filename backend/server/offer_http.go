package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Offer content is catalog copy an admin writes by hand: banner, category, the commission table
// shown to publishers, and the six policy sections. It lives in SQLite with the other content.
// Money, clicks and orders stay in Postgres; the stats here are read from there, never stored.

var offerSectionKeys = []string{"intro", "commission_policy", "conditions", "cookies", "cancel_reasons", "traffic_rules"}

// offerRate is one commission level of the campaign's Bảng hoa hồng (what members are paid, commission_split.go
// tableOwn): a percent (rate_bps, 245 = 2.45 %) or a fixed amount in đồng (amount_minor).
// FromMinor / ToMinor: the order-value tier of the row, only on the Mời CTV campaign (owner, 2026-11-07: "đơn 1–5 tr
// được 20k …"); 0 / 0 everywhere else. ToMinor 0 = no upper bound (top row only).
type offerRate struct {
	Label       string `json:"label"`
	Channel     string `json:"channel"` // "", "web" or "app"
	Kind        string `json:"kind"`    // "percent" or "fixed"
	RateBps     int64  `json:"rate_bps"`
	AmountMinor int64  `json:"amount_minor"`
	FromMinor   int64  `json:"from_minor"`
	ToMinor     int64  `json:"to_minor"`
	Note        string `json:"note"`
}

// tieredTable: the table pays by order-value tiers (the Mời CTV campaign): some row has a "from".
func tieredTable(table []offerRate) bool {
	for _, r := range table {
		if r.FromMinor > 0 {
			return true
		}
	}
	return false
}

// pickTier: the one row of a tiered table an order value falls in (from ≤ v ≤ to, to 0 = no cap). Shared by the
// Mời CTV scan (an order below every tier waits) and orderLevel (which row pays), so both read the table alike.
func pickTier(table []offerRate, v int64) (offerRate, bool) {
	if v <= 0 {
		return offerRate{}, false
	}
	for _, r := range table {
		if r.FromMinor > 0 && v >= r.FromMinor && (r.ToMinor == 0 || v <= r.ToMinor) {
			return r, true
		}
	}
	return offerRate{}, false
}

const offerRateMax = 30

// offerArt is one gallery image: the display copy and the card thumbnail.
type offerArt struct {
	URL   string `json:"url"`
	Thumb string `json:"thumb"`
}

const offerGalleryMax = 10

type campaignOffer struct {
	BannerURL       string            `json:"banner_url"` // first gallery image, kept for older readers
	ThumbURL        string            `json:"thumb_url"`
	Banners         []offerArt        `json:"banners"`
	Category        string            `json:"category"`
	Badge           string            `json:"badge"`
	SettlementCycle string            `json:"settlement_cycle"`
	PaymentSchedule string            `json:"payment_schedule"`
	CommissionRates []offerRate       `json:"commission_rates"`
	Sections        map[string]string `json:"sections"`
	Labels          []offerLabel      `json:"labels"` // extra chips beside category and period, optionally linked
	// The card in the catalog (owner, 2026-10-10: "tab hoa hồng cao, nổi bật thiết lập ở đâu"; "hiệu ứng nằm từng
	// offer"): the tags the admin puts on it and the effect drawn inside it.
	Highlights []string `json:"highlights"` // hot | featured | top_pay | new | fast_order | fast_approve | fast_pay
	Effect     string   `json:"effect"`     // "" | fireworks | confetti
	// Referral: this is the Mời CTV campaign (config/projects/<CODE>.json "referral"); its table rows carry order-value
	// tiers (from_minor / to_minor). Set on reads only, never stored.
	Referral bool `json:"referral"`
}

// The admin's card tags; the last three (owner, 2026-10-23: "sao k có 1 phút lên đơn này kia") say how quick the offer is.
var offerHighlights = map[string]bool{"hot": true, "featured": true, "top_pay": true, "new": true, "fast_order": true, "fast_approve": true, "fast_pay": true}
var offerEffects = map[string]bool{"": true, "fireworks": true, "confetti": true}

type offerMarks struct {
	Highlights []string `json:"highlights"`
	Effect     string   `json:"effect"`
}

type offerLabel struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

func emptyOffer() campaignOffer {
	return campaignOffer{Banners: []offerArt{}, CommissionRates: []offerRate{}, Sections: map[string]string{}, Labels: []offerLabel{}, Highlights: []string{}}
}

func (l *liteDB) ensureOffer(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS campaign_offer (
  campaign_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  banner_url TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  badge TEXT NOT NULL DEFAULT '',
  settlement_cycle TEXT NOT NULL DEFAULT '',
  payment_schedule TEXT NOT NULL DEFAULT '',
  commission_table TEXT NOT NULL DEFAULT '',
  sections TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT ''
);`)
	if err != nil {
		return err
	}
	// The gallery column came after the first release of this table.
	var has int
	if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('campaign_offer') WHERE name = 'banners'`).Scan(&has); err != nil {
		return err
	}
	if has == 0 {
		if _, err = l.db.ExecContext(ctx, `ALTER TABLE campaign_offer ADD COLUMN banners TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('campaign_offer') WHERE name = 'labels'`).Scan(&has); err != nil {
		return err
	}
	if has == 0 {
		if _, err = l.db.ExecContext(ctx, `ALTER TABLE campaign_offer ADD COLUMN labels TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('campaign_offer') WHERE name = 'marks'`).Scan(&has); err != nil {
		return err
	}
	if has == 0 {
		_, err = l.db.ExecContext(ctx, `ALTER TABLE campaign_offer ADD COLUMN marks TEXT NOT NULL DEFAULT ''`)
	}
	return err
}

func (l *liteDB) Offer(ctx context.Context, campaign uuid.UUID) (campaignOffer, error) {
	out := emptyOffer()
	if err := l.ensureOffer(ctx); err != nil {
		return out, err
	}
	var table, sections, banners, labels, marks string
	err := l.db.QueryRowContext(ctx, `SELECT banner_url, banners, category, badge, settlement_cycle, payment_schedule, commission_table, sections, labels, marks FROM campaign_offer WHERE campaign_id = ?`, campaign.String()).
		Scan(&out.BannerURL, &banners, &out.Category, &out.Badge, &out.SettlementCycle, &out.PaymentSchedule, &table, &sections, &labels, &marks)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if table != "" {
		_ = json.Unmarshal([]byte(table), &out.CommissionRates) // the first free-form table shape simply reads as empty
	}
	if sections != "" {
		_ = json.Unmarshal([]byte(sections), &out.Sections)
	}
	if out.CommissionRates == nil {
		out.CommissionRates = []offerRate{}
	}
	if out.Sections == nil {
		out.Sections = map[string]string{}
	}
	if banners != "" {
		_ = json.Unmarshal([]byte(banners), &out.Banners)
	}
	if labels != "" {
		_ = json.Unmarshal([]byte(labels), &out.Labels)
	}
	if out.Labels == nil {
		out.Labels = []offerLabel{}
	}
	if marks != "" {
		var m offerMarks
		if json.Unmarshal([]byte(marks), &m) == nil {
			out.Highlights, out.Effect = m.Highlights, m.Effect
		}
	}
	if out.Highlights == nil {
		out.Highlights = []string{}
	}
	if len(out.Banners) == 0 && out.BannerURL != "" {
		out.Banners = []offerArt{{URL: out.BannerURL}}
	}
	if out.Banners == nil {
		out.Banners = []offerArt{}
	}
	out.syncCover()
	return out, nil
}

// syncCover keeps banner_url / thumb_url pointing at the first gallery image.
func (o *campaignOffer) syncCover() {
	o.BannerURL, o.ThumbURL = "", ""
	if len(o.Banners) > 0 {
		o.BannerURL = o.Banners[0].URL
		o.ThumbURL = o.Banners[0].Thumb
		if o.ThumbURL == "" {
			o.ThumbURL = o.BannerURL
		}
	}
}

func (l *liteDB) SaveOffer(ctx context.Context, campaign, tenant uuid.UUID, o campaignOffer) error {
	if err := l.ensureOffer(ctx); err != nil {
		return err
	}
	o.syncCover()
	table, _ := json.Marshal(o.CommissionRates)
	sections, _ := json.Marshal(o.Sections)
	banners, _ := json.Marshal(o.Banners)
	if o.Labels == nil {
		o.Labels = []offerLabel{}
	}
	labels, _ := json.Marshal(o.Labels)
	if o.Highlights == nil {
		o.Highlights = []string{}
	}
	marks, _ := json.Marshal(offerMarks{Highlights: o.Highlights, Effect: o.Effect})
	_, err := l.db.ExecContext(ctx, `
INSERT INTO campaign_offer(campaign_id, tenant_id, banner_url, banners, category, badge, settlement_cycle, payment_schedule, commission_table, sections, updated_at, labels, marks)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(campaign_id) DO UPDATE SET
  banner_url = excluded.banner_url,
  banners = excluded.banners,
  category = excluded.category,
  badge = excluded.badge,
  settlement_cycle = excluded.settlement_cycle,
  payment_schedule = excluded.payment_schedule,
  commission_table = excluded.commission_table,
  sections = excluded.sections,
  labels = excluded.labels,
  marks = excluded.marks,
  updated_at = excluded.updated_at`,
		campaign.String(), tenant.String(), o.BannerURL, string(banners), o.Category, o.Badge, o.SettlementCycle, o.PaymentSchedule,
		string(table), string(sections), time.Now().UTC().Format(time.RFC3339), string(labels), string(marks))
	return err
}

func (l *liteDB) SetOfferBanners(ctx context.Context, campaign, tenant uuid.UUID, banners []offerArt) (campaignOffer, error) {
	o, err := l.Offer(ctx, campaign)
	if err != nil {
		return o, err
	}
	o.Banners = banners
	if err := l.SaveOffer(ctx, campaign, tenant, o); err != nil {
		return o, err
	}
	return l.Offer(ctx, campaign)
}

func clip(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	return value, utf8.RuneCountInString(value) <= max
}

func (o campaignOffer) cleaned() (campaignOffer, error) { return o.cleanedFor(false) }

// cleanedFor: the offer as saved; referral = the Mời CTV campaign, whose table is order-value tiers.
func (o campaignOffer) cleanedFor(referral bool) (campaignOffer, error) {
	out := emptyOffer()
	var ok bool
	for _, f := range []struct {
		dst *string
		src string
		max int
	}{
		{&out.Category, o.Category, 80}, {&out.Badge, o.Badge, 40},
		{&out.SettlementCycle, o.SettlementCycle, 200}, {&out.PaymentSchedule, o.PaymentSchedule, 200},
	} {
		if *f.dst, ok = clip(f.src, f.max); !ok {
			return out, errString("text field is too long")
		}
	}
	if len(o.CommissionRates) > offerRateMax {
		return out, errString("at most 30 commission levels")
	}
	for _, rate := range o.CommissionRates {
		clean := offerRate{Kind: rate.Kind}
		if clean.Label, ok = clip(rate.Label, 120); !ok {
			return out, errString("commission label is too long")
		}
		if clean.Note, ok = clip(rate.Note, 200); !ok {
			return out, errString("commission note is too long")
		}
		switch rate.Channel {
		case "", "web", "app":
			clean.Channel = rate.Channel
		default:
			return out, errString("channel must be web, app or empty")
		}
		switch rate.Kind {
		case "percent":
			if rate.RateBps <= 0 || rate.RateBps > 10000 {
				return out, errString("percent must be above 0 and at most 100")
			}
			clean.RateBps = rate.RateBps
		case "fixed":
			if rate.AmountMinor <= 0 || rate.AmountMinor > 1_000_000_000_000 {
				return out, errString("amount must be above 0")
			}
			clean.AmountMinor = rate.AmountMinor
		default:
			return out, errString("commission kind must be percent or fixed")
		}
		if clean.Label == "" {
			return out, errString("each commission level needs a label")
		}
		if !referral && (rate.FromMinor != 0 || rate.ToMinor != 0) {
			return out, errString("Khoảng giá trị đơn chỉ dùng cho chiến dịch Mời CTV")
		}
		clean.FromMinor, clean.ToMinor = rate.FromMinor, rate.ToMinor
		out.CommissionRates = append(out.CommissionRates, clean)
	}
	if referral {
		tiers, err := cleanReferralTiers(out.CommissionRates)
		if err != nil {
			return out, err
		}
		out.CommissionRates = tiers
	}
	if len(o.Labels) > 5 {
		return out, errString("at most 5 labels")
	}
	for _, l := range o.Labels {
		text, ok := clip(l.Text, 60)
		if !ok {
			return out, errString("label text is too long")
		}
		link := strings.TrimSpace(l.URL)
		if link != "" && !httpURL(link) && !(strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//")) {
			return out, errString("label link must start with http(s):// or /")
		}
		if text != "" {
			out.Labels = append(out.Labels, offerLabel{Text: text, URL: link})
		}
	}
	for _, key := range offerSectionKeys {
		text, ok := clip(sanitizeRich(o.Sections[key]), 100000)
		if !ok {
			return out, errString("section text is too long")
		}
		if text != "" {
			out.Sections[key] = text
		}
	}
	seen := map[string]bool{}
	for _, h := range o.Highlights {
		if offerHighlights[h] && !seen[h] {
			seen[h] = true
			out.Highlights = append(out.Highlights, h)
		}
	}
	if !offerEffects[o.Effect] {
		return out, errString("unknown card effect")
	}
	out.Effect = o.Effect
	return out, nil
}

// offerStats reads the last 90 days from Postgres. Rates are nil when there is nothing to divide by,
// so the page can say "chưa có dữ liệu" instead of showing a made-up zero.
func (s *Server) offerStats(ctx context.Context, tenant, campaign uuid.UUID) (map[string]any, error) {
	var clicks, conversions, approved, decided, commission int64
	err := s.pool.QueryRow(ctx, `
SELECT
  (SELECT count(*) FROM clicks WHERE tenant_id = $1 AND campaign_id = $2 AND occurred_at > now() - interval '90 days'),
  count(*),
  count(*) FILTER (WHERE status IN ('approved', 'paid')),
  count(*) FILTER (WHERE status IN ('approved', 'paid', 'rejected', 'cancelled')),
  COALESCE(sum(publisher_commission) FILTER (WHERE status IN ('approved', 'paid')), 0)
FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND created_at > now() - interval '90 days'`, tenant, campaign).
		Scan(&clicks, &conversions, &approved, &decided, &commission)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"days": 90, "clicks": clicks, "conversions": conversions, "approved": approved, "cvr": nil, "epc_minor": nil, "approval_rate": nil}
	if clicks > 0 {
		out["cvr"] = float64(conversions) / float64(clicks)
		out["epc_minor"] = float64(commission) / float64(clicks)
	}
	if decided > 0 {
		out["approval_rate"] = float64(approved) / float64(decided)
	}
	return out, nil
}

func (s *Server) participantCounts(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT campaign_id, count(*) FROM campaign_memberships WHERE tenant_id = $1 AND status = 'approved' GROUP BY campaign_id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int64{}
	for rows.Next() {
		var id uuid.UUID
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (s *Server) campaignForOffer(w http.ResponseWriter, r *http.Request) (dbgen.GetCampaignRow, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return dbgen.GetCampaignRow{}, false
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: id, TenantID: tenantID})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return row, false
	}
	if err != nil {
		writeInternal(w, r, err)
		return row, false
	}
	return row, true
}

func (s *Server) putCampaignOffer(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok {
		return
	}
	var body campaignOffer
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	referral := s.isReferralCampaign(r.Context(), row.TenantID, row.ID)
	clean, err := body.cleanedFor(referral)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	current, err := s.lite.Offer(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	clean.Banners = current.Banners // the gallery only changes through upload / remove / order
	if err := s.lite.SaveOffer(r.Context(), row.ID, row.TenantID, clean); err != nil {
		writeInternal(w, r, err)
		return
	}
	// The table is what members are paid (commission_split.go tableOwn): unpaid orders follow a change at once.
	s.recomputeAfterPricing(row.TenantID, []uuid.UUID{row.ID})
	clean.Referral = referral
	platformhttp.WriteData(w, http.StatusOK, clean)
}

func (s *Server) offerArtDir() string {
	return filepath.Join(filepath.Dir(s.brandDir()), "campaign-art")
}

const (
	offerArtMax    = 12 << 20 // one image, before re-encoding
	offerUploadMax = 40 << 20 // one request, several images
)

func (s *Server) parseArtForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, offerUploadMax)
	if err := r.ParseMultipartForm(offerUploadMax); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "images are too large")
		return false
	}
	return true
}

// storeArt validates one uploaded image, re-encodes it (see renderArt) and writes the copies under
// data/campaign-art. It returns the public URLs and the paths written, so a caller can undo on failure.
func (s *Server) storeArt(fh *multipart.FileHeader, thumb bool) (offerArt, []string, error) {
	if fh.Size > offerArtMax {
		return offerArt{}, nil, errString("each image must be 8 MB or smaller")
	}
	file, err := fh.Open()
	if err != nil {
		return offerArt{}, nil, errString("file could not be read")
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, offerArtMax+1))
	if err != nil || len(buf) == 0 || len(buf) > offerArtMax {
		return offerArt{}, nil, errString("each image must be 8 MB or smaller")
	}
	if ext := sniffImage(buf); ext == "" || ext == "ico" {
		return offerArt{}, nil, errString("only png, jpeg, or gif")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil || cfg.Width < 64 || cfg.Height < 64 || cfg.Width*cfg.Height > artMaxPixels {
		return offerArt{}, nil, errString("image could not be read")
	}
	full, small, fullExt, err := renderArtExt(buf, thumb)
	if err != nil {
		return offerArt{}, nil, errString("image could not be read")
	}
	dir := s.offerArtDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return offerArt{}, nil, err
	}
	var out offerArt
	var written []string
	for _, part := range []struct {
		data []byte
		dst  *string
		ext  string
	}{{full, &out.URL, fullExt}, {small, &out.Thumb, "jpg"}} {
		if part.data == nil {
			continue
		}
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			s.removeFiles(written)
			return offerArt{}, nil, err
		}
		name := hex.EncodeToString(raw[:]) + "." + part.ext
		path := filepath.Join(dir, name)
		if err := s.putFile(context.Background(), areaArt, name, part.data, 0o640); err != nil {
			s.removeFiles(written)
			return offerArt{}, nil, err
		}
		written = append(written, path)
		*part.dst = "/api/v1/campaign-art/" + name
	}
	return out, written, nil
}

// removeFiles undoes stored uploads, locally and on RustFS.
func (s *Server) removeFiles(paths []string) {
	for _, p := range paths {
		if a, ok := s.areaOfPath(p); ok {
			s.deleteFile(context.Background(), a, filepath.Base(p))
			continue
		}
		_ = os.Remove(p)
	}
}

// artError answers a storeArt failure: validation messages as 400, anything else as 500.
func artError(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := err.(errString); ok {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", string(e))
		return
	}
	writeInternal(w, r, err)
}

// uploadCampaignBanner appends every multipart "file" to the campaign gallery, up to offerGalleryMax.
func (s *Server) uploadCampaignBanner(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok || !s.parseArtForm(w, r) {
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "file is required")
		return
	}
	current, err := s.lite.Offer(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(current.Banners)+len(files) > offerGalleryMax {
		badRequest(w, r, "at most 10 images per campaign")
		return
	}
	gallery := append([]offerArt{}, current.Banners...)
	var written []string
	for _, fh := range files {
		art, paths, err := s.storeArt(fh, true)
		if err != nil {
			s.removeFiles(written)
			artError(w, r, err)
			return
		}
		written = append(written, paths...)
		gallery = append(gallery, art)
	}
	o, err := s.lite.SetOfferBanners(r.Context(), row.ID, row.TenantID, gallery)
	if err != nil {
		s.removeFiles(written)
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, o)
}

// deleteCampaignBanner removes the gallery image whose display URL is ?url=.
func (s *Server) deleteCampaignBanner(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok {
		return
	}
	target := r.URL.Query().Get("url")
	current, err := s.lite.Offer(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	kept := []offerArt{}
	var gone *offerArt
	for i, art := range current.Banners {
		if art.URL == target && gone == nil {
			gone = &current.Banners[i]
			continue
		}
		kept = append(kept, art)
	}
	if gone == nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "image not found")
		return
	}
	o, err := s.lite.SetOfferBanners(r.Context(), row.ID, row.TenantID, kept)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.removeOfferArt(gone.URL)
	s.removeOfferArt(gone.Thumb)
	platformhttp.WriteData(w, http.StatusOK, o)
}

// orderCampaignBanners puts the gallery in the order of body.urls; the first one is the cover.
func (s *Server) orderCampaignBanners(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok {
		return
	}
	var body struct {
		URLs []string `json:"urls"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	current, err := s.lite.Offer(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	byURL := map[string]offerArt{}
	for _, art := range current.Banners {
		byURL[art.URL] = art
	}
	if len(body.URLs) != len(current.Banners) {
		badRequest(w, r, "order must list every image once")
		return
	}
	next := make([]offerArt, 0, len(body.URLs))
	for _, u := range body.URLs {
		art, ok := byURL[u]
		if !ok {
			badRequest(w, r, "order must list every image once")
			return
		}
		delete(byURL, u)
		next = append(next, art)
	}
	o, err := s.lite.SetOfferBanners(r.Context(), row.ID, row.TenantID, next)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, o)
}

func (s *Server) removeOfferArt(url string) {
	name := strings.TrimPrefix(url, "/api/v1/campaign-art/")
	if name == url || !assetNameOK(name) {
		return
	}
	s.deleteFile(context.Background(), areaArt, name)
}

func (s *Server) getCampaignArt(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if strings.Contains(name, "/") || strings.Contains(name, "..") || !assetNameOK(name) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	if !s.serveFile(w, r, areaArt, name) {
		w.Header().Del("Cache-Control")
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
	}
}
