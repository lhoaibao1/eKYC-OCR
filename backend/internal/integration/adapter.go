package integration

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

var ErrPayload = errors.New("invalid postback payload")

type Mapping struct {
	Fields map[string]string `json:"fields"`
	Status map[string]string `json:"status"`
}

type Normalized struct {
	ExternalOrderID  string
	Status           string
	SaleAmount       int64
	AdvertiserPayout *int64
	ClickID          string
	PublisherID      string
	CustomerGroup    string
	// Params is every field the partner sent, kept so its own macros (customer name, phone, product, …) can be
	// shown under the install's standard report fields.
	Params map[string]string
}

func DefaultMapping() Mapping {
	return Mapping{
		Fields: map[string]string{
			"external_order_id": "external_order_id",
			"status":            "status",
			"sale_amount":       "sale_amount",
		},
		Status: map[string]string{
			"pending":   "pending",
			"approved":  "approved",
			"rejected":  "rejected",
			"hold":      "hold",
			"cancelled": "cancelled",
			"success":   "approved",
			"failed":    "rejected",
		},
	}
}

func ParseMapping(raw string) (Mapping, error) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return DefaultMapping(), nil
	}
	var m Mapping
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return Mapping{}, err
	}
	base := DefaultMapping()
	for k, v := range m.Fields {
		base.Fields[k] = v
	}
	for k, v := range m.Status {
		base.Status[strings.ToLower(k)] = v
	}
	return base, nil
}

func Normalize(payload map[string]string, mapping Mapping) (Normalized, error) {
	if len(mapping.Fields) == 0 {
		mapping = DefaultMapping()
	}
	order := first(payload, mapping.Fields["external_order_id"], "external_order_id", "transaction_id", "order_id")
	if order == "" {
		return Normalized{}, ErrPayload
	}
	statusRaw := strings.ToLower(first(payload, mapping.Fields["status"], "status"))
	status := mapping.Status[statusRaw]
	if status == "" {
		status = DefaultMapping().Status[statusRaw]
	}
	switch status {
	case "pending", "approved", "rejected", "hold", "cancelled":
	default:
		return Normalized{}, ErrPayload
	}
	// A lead (CPL) carries no order value; a missing amount counts as 0, a malformed one is still rejected.
	amount, err := SaleAmount(payload, mapping.Fields["sale_amount"])
	if err != nil {
		return Normalized{}, err
	}
	var payout *int64
	if raw := first(payload, mapping.Fields["advertiser_payout"], "advertiser_payout"); raw != "" {
		n, err := parseMoney(raw)
		if err != nil {
			return Normalized{}, err
		}
		payout = &n
	}
	return Normalized{
		ExternalOrderID:  order,
		Status:           status,
		SaleAmount:       amount,
		AdvertiserPayout: payout,
		ClickID:          first(payload, mapping.Fields["click_id"], "click_id"),
		PublisherID:      first(payload, mapping.Fields["publisher_id"], "publisher_id"),
		CustomerGroup:    first(payload, mapping.Fields["customer_group"], "customer_group"),
		Params:           payload,
	}, nil
}

// SaleAmount reads the order value. field may name several fields, "topup_amt|cash_amt": the first one with a
// value other than 0 wins (FE Credit, owner 2026-10-07: the top-up amount when there is one, else the cash amount).
func SaleAmount(payload map[string]string, field string) (int64, error) {
	if strings.Contains(field, "|") {
		for _, f := range strings.Split(field, "|") {
			raw := strings.TrimSpace(payload[strings.TrimSpace(f)])
			if raw == "" {
				continue
			}
			n, err := parseMoney(raw)
			if err != nil {
				return 0, err
			}
			if n != 0 {
				return n, nil
			}
		}
		return 0, nil
	}
	raw := first(payload, field, "sale_amount", "amount")
	if raw == "" {
		return 0, nil
	}
	return parseMoney(raw)
}

func first(payload map[string]string, keys ...string) string {
	for _, key := range keys {
		if key == "" {
			continue
		}
		if v := strings.TrimSpace(payload[key]); v != "" {
			return v
		}
	}
	return ""
}

func parseMoney(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, ErrPayload
	}
	if strings.ContainsAny(raw, ".eE+") {
		return 0, ErrPayload
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, ErrPayload
	}
	return n, nil
}
