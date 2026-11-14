package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AccesstradeMerchants (CLI `api at-merchants`, owner 2026-11-13: "tnex vay, home credit … k về đơn … bên ngta có mà
// bên t k có"): read-only. Lists the merchant names ACCESSTRADE really returns on our key for the last N days, with
// the number of transactions each, so a project's sync.merchant can be set to the exact name. Writes nothing.
func (s *Server) AccesstradeMerchants(ctx context.Context, tenantSlug, campaignCode string, days int) (string, error) {
	var tenant, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT c.tenant_id, c.project_id FROM campaigns c JOIN tenants t ON t.id = c.tenant_id WHERE t.slug = $1 AND upper(c.slug) = upper($2)`, tenantSlug, campaignCode).Scan(&tenant, &project); err != nil {
		return "", fmt.Errorf("campaign %s: %w", campaignCode, err)
	}
	var adv uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT advertiser_id FROM projects WHERE id = $1 AND tenant_id = $2`, project, tenant).Scan(&adv); err != nil {
		return "", err
	}
	key, err := s.advertiserAPIKey(ctx, adv)
	if err != nil {
		return "", errors.New("advertiser chưa có API key")
	}
	list, total, err := atMerchantList(ctx, &http.Client{Timeout: 30 * time.Second}, atTransactionsURL, key, days, 20, 6*time.Second)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d giao dịch trong %d ngày, %d merchant:\n", total, days, len(list))
	for _, m := range list {
		fmt.Fprintf(&b, "%6d  %-24s %s → %s\n", m.Count, m.Code, m.First, m.Last)
	}
	return b.String(), nil
}

const atTransactionsURL = "https://api.accesstrade.vn/v1/transactions"

// atMerchant: one merchant code ACCESSTRADE returned on a key, with its transactions in the window read.
type atMerchant struct {
	Code  string   `json:"code"`
	Count int      `json:"count"`
	First string   `json:"first"`
	Last  string   `json:"last"`
	Used  []string `json:"used_by,omitempty"` // campaign codes whose config file syncs this merchant
}

// atMerchantList reads up to maxPages pages (100 rows each) of the key's transactions over the last days and
// groups them by merchant, most transactions first. The wait between pages follows ctx (owner, 2026-11-13: the
// web picker calls it too).
func atMerchantList(ctx context.Context, client *http.Client, endpoint, key string, days, maxPages int, delay time.Duration) ([]atMerchant, int, error) {
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	counts := map[string]int{}
	first, last := map[string]string{}, map[string]string{}
	total := 0
	for page := 0; page < maxPages; page++ {
		if page > 0 && delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, total, ctx.Err()
			case <-timer.C:
			}
		}
		q := url.Values{}
		q.Set("since", since.UTC().Format(time.RFC3339))
		q.Set("until", until.UTC().Format(time.RFC3339))
		q.Set("limit", "100")
		q.Set("offset", strconv.Itoa(total))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
		if err != nil {
			return nil, total, err
		}
		req.Header.Set("Authorization", "Token "+key)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, total, errors.New("Không kết nối được API ACCESSTRADE")
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, total, fmt.Errorf("ACCESSTRADE trả %d", resp.StatusCode)
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, total, errors.New("ACCESSTRADE trả dữ liệu lạ")
		}
		for _, t := range out.Data {
			m := str(t["merchant"])
			if m == "" {
				continue
			}
			counts[m]++
			at := str(t["transaction_time"])
			if len(at) >= 10 {
				at = at[:10]
			}
			if first[m] == "" || at < first[m] {
				first[m] = at
			}
			if at > last[m] {
				last[m] = at
			}
		}
		total += len(out.Data)
		if len(out.Data) < 100 {
			break
		}
	}
	list := make([]atMerchant, 0, len(counts))
	for n, c := range counts {
		list = append(list, atMerchant{Code: n, Count: c, First: first[n], Last: last[n]})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].Code < list[j].Code
	})
	return list, total, nil
}
