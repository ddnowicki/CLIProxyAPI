package auth

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestWeeklyBurnSelector_ClaudeSoonestResetWins(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	sel := &WeeklyBurnSelector{nowFunc: func() time.Time { return now }}

	// auth-a: 85% remaining, resets in 5 days -> burnRate = 0.85 / 120 = 0.00708
	// auth-b: 70% remaining, resets in 14 hours -> burnRate = 0.70 / 14 = 0.05000 (should win)
	auths := []*Auth{
		{
			ID:       "auth-a",
			Provider: "claude",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-5 * time.Minute),
				Signals: map[string]string{
					"Anthropic-Ratelimit-Unified-7d-Utilization": "0.15",
					"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(120*time.Hour).Unix(), 10),
					"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
					"Anthropic-Ratelimit-Unified-5h-Utilization": "0.10",
					"Anthropic-Ratelimit-Unified-5h-Status":      "allowed",
				},
			},
		},
		{
			ID:       "auth-b",
			Provider: "claude",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-10 * time.Minute),
				Signals: map[string]string{
					"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
					"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(14*time.Hour).Unix(), 10),
					"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
					"Anthropic-Ratelimit-Unified-5h-Utilization": "0.20",
					"Anthropic-Ratelimit-Unified-5h-Status":      "allowed",
				},
			},
		},
	}

	got, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", cliproxyexecutor.Options{}, auths)
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if got.ID != "auth-b" {
		t.Fatalf("Pick() = %q, want auth-b", got.ID)
	}
}

func TestWeeklyBurnSelector_Claude5hGuardrail(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	sel := &WeeklyBurnSelector{nowFunc: func() time.Time { return now }}

	// auth-urgent has higher weekly burn rate, but its 5h window is at 90% -> tier 1.
	// auth-healthy has lower weekly burn rate, but 5h is healthy -> tier 0 -> wins.
	auths := []*Auth{
		{
			ID:       "auth-urgent",
			Provider: "claude",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-2 * time.Minute),
				Signals: map[string]string{
					"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
					"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(12*time.Hour).Unix(), 10),
					"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
					"Anthropic-Ratelimit-Unified-5h-Utilization": "0.90",
					"Anthropic-Ratelimit-Unified-5h-Reset":       strconv.FormatInt(now.Add(2*time.Hour).Unix(), 10),
					"Anthropic-Ratelimit-Unified-5h-Status":      "allowed_warning",
				},
			},
		},
		{
			ID:       "auth-healthy",
			Provider: "claude",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-2 * time.Minute),
				Signals: map[string]string{
					"Anthropic-Ratelimit-Unified-7d-Utilization": "0.20",
					"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(96*time.Hour).Unix(), 10),
					"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
					"Anthropic-Ratelimit-Unified-5h-Utilization": "0.25",
					"Anthropic-Ratelimit-Unified-5h-Status":      "allowed",
				},
			},
		},
	}

	got, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", cliproxyexecutor.Options{}, auths)
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if got.ID != "auth-healthy" {
		t.Fatalf("Pick() = %q, want auth-healthy", got.ID)
	}
}

func TestWeeklyBurnSelector_CodexSecondaryAndResetAfter(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	sel := &WeeklyBurnSelector{nowFunc: func() time.Time { return now }}

	auths := []*Auth{
		{
			ID:       "codex-a",
			Provider: "codex",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-1 * time.Hour),
				Signals: map[string]string{
					"X-Codex-Secondary-Used-Percent":        "10",
					"X-Codex-Secondary-Reset-After-Seconds": "432000", // 120h from observedAt
					"X-Codex-Primary-Used-Percent":          "15",
				},
			},
		},
		{
			ID:       "codex-b",
			Provider: "codex",
			Status:   StatusActive,
			Quota: QuotaState{
				ObservedAt: now.Add(-5 * time.Minute),
				Signals: map[string]string{
					"X-Codex-Secondary-Used-Percent": "40",
					"X-Codex-Secondary-Reset-At":     strconv.FormatInt(now.Add(10*time.Hour).Unix(), 10),
					"X-Codex-Primary-Used-Percent":   "20",
				},
			},
		},
	}

	got, err := sel.Pick(context.Background(), "codex", "gpt-5.3-codex", cliproxyexecutor.Options{}, auths)
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if got.ID != "codex-b" {
		t.Fatalf("Pick() = %q, want codex-b", got.ID)
	}
}

func TestWeeklyBurnSelector_StaleAndMissingSignals(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	sel := &WeeklyBurnSelector{nowFunc: func() time.Time { return now }}

	// auth-stale has old snapshot whose reset already passed, so it is treated as
	// fresh unknown (1.0 / 168h = 0.00595).
	// auth-busy has 50% remaining and 120h to reset (0.50 / 120h = 0.00417).
	// Stale/reset account should win over busy distant-reset account, but lose to
	// an account with urgent upcoming reset (0.70 / 12h = 0.0583).
	authStale := &Auth{
		ID:       "auth-stale",
		Provider: "claude",
		Status:   StatusActive,
		Quota: QuotaState{
			ObservedAt: now.Add(-20 * time.Hour),
			Signals: map[string]string{
				"Anthropic-Ratelimit-Unified-7d-Utilization": "0.98",
				"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(-2*time.Hour).Unix(), 10),
				"Anthropic-Ratelimit-Unified-7d-Status":      "rejected",
			},
		},
	}
	authBusy := &Auth{
		ID:       "auth-busy",
		Provider: "claude",
		Status:   StatusActive,
		Quota: QuotaState{
			ObservedAt: now.Add(-5 * time.Minute),
			Signals: map[string]string{
				"Anthropic-Ratelimit-Unified-7d-Utilization": "0.50",
				"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(120*time.Hour).Unix(), 10),
				"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
			},
		},
	}

	got, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", cliproxyexecutor.Options{}, []*Auth{authBusy, authStale})
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if got.ID != "auth-stale" {
		t.Fatalf("Pick() = %q, want auth-stale", got.ID)
	}

	authUrgent := &Auth{
		ID:       "auth-urgent",
		Provider: "claude",
		Status:   StatusActive,
		Quota: QuotaState{
			ObservedAt: now.Add(-5 * time.Minute),
			Signals: map[string]string{
				"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
				"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(12*time.Hour).Unix(), 10),
				"Anthropic-Ratelimit-Unified-7d-Status":      "allowed",
			},
		},
	}
	got, err = sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", cliproxyexecutor.Options{}, []*Auth{authStale, authBusy, authUrgent})
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if got.ID != "auth-urgent" {
		t.Fatalf("Pick() = %q, want auth-urgent", got.ID)
	}
}

func TestWeeklyBurnSelector_WithSessionAffinity(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	sel := NewSessionAffinitySelector(&WeeklyBurnSelector{nowFunc: func() time.Time { return now }})

	authA := &Auth{
		ID:       "auth-a",
		Provider: "claude",
		Status:   StatusActive,
		Quota: QuotaState{
			ObservedAt: now.Add(-5 * time.Minute),
			Signals: map[string]string{
				"Anthropic-Ratelimit-Unified-7d-Utilization": "0.10",
				"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(120*time.Hour).Unix(), 10),
			},
		},
	}
	authB := &Auth{
		ID:       "auth-b",
		Provider: "claude",
		Status:   StatusActive,
		Quota: QuotaState{
			ObservedAt: now.Add(-5 * time.Minute),
			Signals: map[string]string{
				"Anthropic-Ratelimit-Unified-7d-Utilization": "0.25",
				"Anthropic-Ratelimit-Unified-7d-Reset":       strconv.FormatInt(now.Add(10*time.Hour).Unix(), 10),
			},
		},
	}

	opts1 := cliproxyexecutor.Options{Headers: http.Header{"X-Session-ID": []string{"sess-1"}}}
	picked1, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", opts1, []*Auth{authA, authB})
	if err != nil {
		t.Fatalf("Pick(sess-1) error = %v", err)
	}
	if picked1.ID != "auth-b" {
		t.Fatalf("Pick(sess-1) = %q, want auth-b", picked1.ID)
	}

	// Even if auth-a later becomes more urgent, sess-1 stays pinned to auth-b.
	authA.Quota.Signals["Anthropic-Ratelimit-Unified-7d-Reset"] = strconv.FormatInt(now.Add(2*time.Hour).Unix(), 10)
	picked1Again, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", opts1, []*Auth{authA, authB})
	if err != nil {
		t.Fatalf("Pick(sess-1 again) error = %v", err)
	}
	if picked1Again.ID != "auth-b" {
		t.Fatalf("Pick(sess-1 again) = %q, want auth-b (session affinity)", picked1Again.ID)
	}

	// A new session picks auth-a now that auth-a has the higher burn rate.
	opts2 := cliproxyexecutor.Options{Headers: http.Header{"X-Session-ID": []string{"sess-2"}}}
	picked2, err := sel.Pick(context.Background(), "claude", "claude-sonnet-4-5", opts2, []*Auth{authA, authB})
	if err != nil {
		t.Fatalf("Pick(sess-2) error = %v", err)
	}
	if picked2.ID != "auth-a" {
		t.Fatalf("Pick(sess-2) = %q, want auth-a", picked2.ID)
	}
}
