package commission

import (
	"encoding/json"
	"errors"
	"math"
)

const (
	ModelFixed   = "fixed"
	ModelPercent = "percent"
	ModelTier    = "tier"
)

type Tier struct {
	MinSale int64 `json:"min_sale"`
	RateBps int32 `json:"rate_bps"`
}

type Side struct {
	Model          string           `json:"model"`
	FixedMinor     int64            `json:"fixed_minor,omitempty"`
	RateBps        int32            `json:"rate_bps,omitempty"`
	Tiers          []Tier           `json:"tiers,omitempty"`
	Groups         map[string]int32 `json:"groups,omitempty"`
	FixedGroups    map[string]int64 `json:"fixed_groups,omitempty"`
	MinSale        int64            `json:"min_sale,omitempty"`
	CustomerGroups []string         `json:"customer_groups,omitempty"`
}

type Spec struct {
	Advertiser Side `json:"advertiser"`
	Publisher  Side `json:"publisher"`
}

type Result struct {
	AdvertiserPayout     int64
	PublisherCommission  int64
	NetworkRevenue       int64
}

var (
	ErrSpec     = errors.New("invalid commission spec")
	ErrOverflow = errors.New("amount overflow")
	ErrNegative = errors.New("negative amount")
)

func Parse(raw string) (Spec, error) {
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return Spec{}, ErrSpec
	}
	if err := Validate(spec); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

func Validate(spec Spec) error {
	if err := validateSide(spec.Advertiser); err != nil {
		return err
	}
	return validateSide(spec.Publisher)
}

func validateSide(side Side) error {
	switch side.Model {
	case ModelFixed:
		if side.FixedMinor < 0 {
			return ErrSpec
		}
		for _, v := range side.FixedGroups {
			if v < 0 {
				return ErrSpec
			}
		}
	case ModelPercent:
		if err := validBps(side.RateBps); err != nil {
			return err
		}
		for _, v := range side.Groups {
			if err := validBps(v); err != nil {
				return err
			}
		}
	case ModelTier:
		if len(side.Tiers) == 0 {
			return ErrSpec
		}
		seen := map[int64]bool{}
		for _, tier := range side.Tiers {
			if tier.MinSale < 0 || seen[tier.MinSale] {
				return ErrSpec
			}
			seen[tier.MinSale] = true
			if err := validBps(tier.RateBps); err != nil {
				return err
			}
		}
	default:
		return ErrSpec
	}
	if side.MinSale < 0 {
		return ErrSpec
	}
	return nil
}

func validBps(v int32) error {
	if v < 0 || v > 10000 {
		return ErrSpec
	}
	return nil
}

// Calculate is the only money function. Fixed sides never read the sale.
// Percent and tier use integer basis points: amount * bps / 10000.
func Calculate(spec Spec, sale int64, publisherGroup, customerGroup string) (Result, error) {
	if sale < 0 {
		return Result{}, ErrNegative
	}
	if err := Validate(spec); err != nil {
		return Result{}, err
	}
	advertiser, err := sideAmount(spec.Advertiser, sale, publisherGroup, customerGroup)
	if err != nil {
		return Result{}, err
	}
	publisher, err := sideAmount(spec.Publisher, sale, publisherGroup, customerGroup)
	if err != nil {
		return Result{}, err
	}
	return Result{
		AdvertiserPayout:    advertiser,
		PublisherCommission: publisher,
		NetworkRevenue:      advertiser - publisher,
	}, nil
}

func sideAmount(side Side, sale int64, group, customer string) (int64, error) {
	if !customerAllowed(side, customer) || sale < side.MinSale {
		if side.Model == ModelFixed {
			// A fixed fee is not a percentage of the sale. The minimum sale
			// still gates whether the fee applies.
			return 0, nil
		}
		return 0, nil
	}
	switch side.Model {
	case ModelFixed:
		if v, ok := side.FixedGroups[group]; ok && group != "" {
			return v, nil
		}
		return side.FixedMinor, nil
	case ModelPercent:
		bps := side.RateBps
		if v, ok := side.Groups[group]; ok && group != "" {
			bps = v
		}
		return percent(sale, bps)
	case ModelTier:
		bps, ok := tierRate(side.Tiers, sale)
		if !ok {
			return 0, nil
		}
		if v, ok := side.Groups[group]; ok && group != "" {
			bps = v
		}
		return percent(sale, bps)
	default:
		return 0, ErrSpec
	}
}

func customerAllowed(side Side, customer string) bool {
	if len(side.CustomerGroups) == 0 {
		return true
	}
	for _, item := range side.CustomerGroups {
		if item == customer {
			return true
		}
	}
	return false
}

func tierRate(tiers []Tier, sale int64) (int32, bool) {
	var found bool
	var bestMin int64
	var rate int32
	for _, tier := range tiers {
		if sale < tier.MinSale {
			continue
		}
		if !found || tier.MinSale >= bestMin {
			found = true
			bestMin = tier.MinSale
			rate = tier.RateBps
		}
	}
	return rate, found
}

func percent(sale int64, bps int32) (int64, error) {
	if sale == 0 || bps == 0 {
		return 0, nil
	}
	if sale > math.MaxInt64/int64(bps) {
		return 0, ErrOverflow
	}
	return sale * int64(bps) / 10000, nil
}
