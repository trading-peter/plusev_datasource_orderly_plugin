package main

import (
	"reflect"
	"testing"
	"time"

	m "github.com/plusev-terminal/go-plugin-common/v2/meta"
)

// wantRules pins the manifest rules table to Orderly's published budgets
// (retrieved 2026-10-31; per-page source URLs in network.go). Burst stays
// 0 (= full window, SDK default) everywhere except kline-history, whose
// burst 2 keeps the non-trading share of the bucket inside Orderly's
// per-rolling-window count (see network.go). Methods stays nil on rules
// covering every method; paths whose budget differs per method are split
// into one rule per budget, each carrying the uppercase methods it
// matches.
var wantRules = []m.RateLimitRule{
	{ID: "public-info", Limit: 10, WindowMs: time.Second.Milliseconds(), Paths: []string{"/v1/public/info"}},
	{ID: "kline", Limit: 10, WindowMs: time.Second.Milliseconds(), Paths: []string{"/v1/kline"}},
	{ID: "kline-history", Limit: 5, WindowMs: (10 * time.Second).Milliseconds(), Burst: 2, Paths: []string{"/v1/tv/kline_history"}},
	{ID: "orders", Limit: 10, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/order", "/v1/client/order"}},
	{ID: "algo-order-create", Limit: 1, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/algo/order"}, Methods: []string{"POST"}},
	{ID: "algo-orders", Limit: 5, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/algo/order", "/v1/algo/orders", "/v1/algo/client/order"}, Methods: []string{"GET", "DELETE"}},
	{ID: "batch-order", Limit: 1, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/batch-order"}, Methods: []string{"POST"}},
	{ID: "batch-order-cancel", Limit: 10, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/batch-order"}, Methods: []string{"DELETE"}},
	{ID: "batch-client-order", Limit: 1, WindowMs: time.Second.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/client/batch-order"}},
	{ID: "positions", Limit: 30, WindowMs: (10 * time.Second).Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/positions"}},
	{ID: "client-info", Limit: 10, WindowMs: time.Minute.Milliseconds(), Scope: m.RateLimitScopeCredential, Paths: []string{"/v1/client/info"}},
}

// TestManifestRateLimits pins the rate-limit declarations on the Orderly
// REST network targets so the numbers can't silently drift.
func TestManifestRateLimits(t *testing.T) {
	targets := productionNetworkTargets()

	byPattern := map[string]*m.NetworkTargetRule{}
	for i := range targets {
		byPattern[targets[i].Pattern] = &targets[i]
	}

	for _, pattern := range []string{
		"https://api.orderly.org/*",
		"https://testnet-api.orderly.org/*",
	} {
		t.Run(pattern, func(t *testing.T) {
			target := byPattern[pattern]
			if target == nil {
				t.Fatalf("missing network target %s", pattern)
			}
			if len(target.Limits) != len(wantRules) {
				t.Fatalf("expected %d limit rules, got %d", len(wantRules), len(target.Limits))
			}
			for i, want := range wantRules {
				got := target.Limits[i]
				if got.ID != want.ID || got.Limit != want.Limit || got.WindowMs != want.WindowMs {
					t.Errorf("rule %d drifted: got %+v, want id=%s limit=%d windowMs=%d", i, got, want.ID, want.Limit, want.WindowMs)
				}
				if got.Burst != want.Burst || got.PerKeyEnabled || got.CostWeighted {
					t.Errorf("rule %d shape drifted (want burst %d, not per-key, not weighted): %+v", i, want.Burst, got)
				}
				if got.Scope != want.Scope {
					t.Errorf("rule %d scope drifted: got %q, want %q", i, got.Scope, want.Scope)
				}
				if !reflect.DeepEqual(got.Paths, want.Paths) {
					t.Errorf("rule %d paths drifted: got %v, want %v", i, got.Paths, want.Paths)
				}
				if !reflect.DeepEqual(got.Methods, want.Methods) {
					t.Errorf("rule %d methods drifted: got %v, want %v", i, got.Methods, want.Methods)
				}
			}
			if target.TradingReserve == nil || *target.TradingReserve != 0.3 {
				t.Errorf("expected trading reserve 0.3, got %+v", target.TradingReserve)
			}
		})
	}

	for _, pattern := range []string{
		"wss://ws-evm.orderly.org/*",
		"wss://testnet-ws-evm.orderly.org/*",
	} {
		if target := byPattern[pattern]; target == nil || len(target.Limits) != 0 {
			t.Errorf("websocket target %s must stay unlimited", pattern)
		}
	}

	// Manifest limits replace the legacy per-command limiter: explicit
	// empty-slice opt-out, keeping the export alive.
	if limits := (&OrderlyPlugin{}).GetRateLimits(); len(limits) != 0 {
		t.Errorf("GetRateLimits must opt out with an empty slice, got %d entries", len(limits))
	}
}

// Rule IDs are a wire/UI contract, and the per-method split is what keeps a
// background GET /v1/algo/orders poll on the 5 req/s read budget instead of
// the single token of the 1 req/s placement budget it used to share.
func TestManifestRateLimitMethodSplit(t *testing.T) {
	tests := []struct {
		id      string
		limit   int
		paths   []string
		methods []string
	}{
		{"algo-order-create", 1, []string{"/v1/algo/order"}, []string{"POST"}},
		{"algo-orders", 5, []string{"/v1/algo/order", "/v1/algo/orders", "/v1/algo/client/order"}, []string{"GET", "DELETE"}},
		{"batch-order", 1, []string{"/v1/batch-order"}, []string{"POST"}},
		{"batch-order-cancel", 10, []string{"/v1/batch-order"}, []string{"DELETE"}},
		{"batch-client-order", 1, []string{"/v1/client/batch-order"}, nil},
	}

	byID := map[string]m.RateLimitRule{}
	for _, rule := range orderlyRestLimits() {
		byID[rule.ID] = rule
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			got, ok := byID[tt.id]
			if !ok {
				t.Fatalf("rule %q is missing from the manifest", tt.id)
			}

			if !reflect.DeepEqual(got.Methods, tt.methods) {
				t.Errorf("methods = %v, want %v", got.Methods, tt.methods)
			}

			if !reflect.DeepEqual(got.Paths, tt.paths) {
				t.Errorf("paths = %v, want %v", got.Paths, tt.paths)
			}

			if got.Limit != tt.limit || got.WindowMs != time.Second.Milliseconds() {
				t.Errorf("budget = %d per %dms, want %d per %dms", got.Limit, got.WindowMs, tt.limit, time.Second.Milliseconds())
			}

			if got.Scope != m.RateLimitScopeCredential {
				t.Errorf("scope = %q, want %q", got.Scope, m.RateLimitScopeCredential)
			}
		})
	}
}
