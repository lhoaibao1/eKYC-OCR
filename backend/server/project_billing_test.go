package server

import (
	"testing"
	"time"
)

func TestBillingTiers(t *testing.T) {
	b := projectBilling{Unit: "fixed", Basis: "count", TierMode: "whole", Tiers: []billingTier{{0, 50000}, {100, 60000}, {300, 70000}}}
	if a, _, r := b.estimate(150, 0); a != 150*60000 || r != 60000 {
		t.Fatalf("whole %v %v", a, r)
	}
	b.TierMode = "step"
	if a, _, _ := b.estimate(150, 0); a != 100*50000+50*60000 {
		t.Fatalf("step %v", a)
	}
	p := projectBilling{Unit: "percent", Basis: "revenue", TierMode: "whole", Tiers: []billingTier{{0, 1}, {1e9, 1.5}}}
	if a, _, _ := p.estimate(10, 2e9); a != 2e9*1.5/100 {
		t.Fatalf("percent %v", a)
	}
	if a, _, _ := (projectBilling{Unit: "fixed", Basis: "count", Tiers: []billingTier{{10, 1}}}).estimate(5, 0); a != 0 {
		t.Fatal("below first level should be 0")
	}
}

func TestBillingPeriods(t *testing.T) {
	b := projectBilling{Period: "month", ReconcileDay: 10, PaymentDays: 15}
	ps := b.periodsOf(time.Date(2026, 9, 1, 0, 0, 0, 0, vnZone))
	if len(ps) != 1 || ps[0].To != "2026-09-30" || ps[0].Reconcile != "2026-10-10" || ps[0].PayBy != "2026-10-25" {
		t.Fatalf("%+v", ps)
	}
	b.Period, b.PaymentDay = "half_month", 20
	ps = b.periodsOf(time.Date(2026, 9, 1, 0, 0, 0, 0, vnZone))
	if len(ps) != 2 || ps[0].To != "2026-09-15" || ps[1].From != "2026-09-16" || ps[0].PayBy != "2026-10-20" {
		t.Fatalf("%+v", ps)
	}
}

func TestBillingCategory(t *testing.T) {
	b := projectBilling{Kind: "cps", Unit: "fixed", Basis: "category", TierMode: "whole", CountStatus: "approved", Period: "month", ReconcileDay: 10,
		CategoryField: "product_category", CategoryRates: []categoryRate{{Category: "High", Unit: "percent", Value: 2}, {Category: "Medium", Unit: "fixed", Value: 300000}}}
	clean, msg := b.cleaned()
	if msg != "" {
		t.Fatal(msg)
	}
	if c, ok := clean.categoryRateFor(" high "); !ok || c.Value != 2 {
		t.Fatal("case-insensitive category")
	}
	if _, ok := clean.categoryRateFor("Low"); ok {
		t.Fatal("unpriced category must not match")
	}
	b.CategoryRates = nil
	if _, msg := b.cleaned(); msg == "" {
		t.Fatal("category basis needs rates")
	}
}
