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

func weeklyBurnClaudeAuth(id string, observedAt time.Time, signals map[string]string) *Auth {
	return &Auth{ID: id, Provider: "claude", Status: StatusActive, Quota: QuotaState{ObservedAt: observedAt, Signals: signals}}
}

func weeklyBurnCodexAuth(id string, observedAt time.Time, signals map[string]string) *Auth {
	return &Auth{ID: id, Provider: "codex", Status: StatusActive, Quota: QuotaState{ObservedAt: observedAt, Signals: signals}}
}

func weeklyBurnPick(t *testing.T, now time.Time, provider string, auths ...*Auth) string {
	t.Helper()
	sel := &WeeklyBurnSelector{nowFunc: func() time.Time { return now }}
	got, err := sel.Pick(context.Background(), provider, "model", cliproxyexecutor.Options{}, auths)
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	return got.ID
}

func unixIn(now time.Time, d time.Duration) string {
	return strconv.FormatInt(now.Add(d).Unix(), 10)
}

func TestWeeklyBurnSelector_StaleObservationIsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	stale := weeklyBurnClaudeAuth("auth-stale", now.Add(-20*time.Hour), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.98",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 100*time.Hour),
		"Anthropic-Ratelimit-Unified-7d-Status":      "rejected",
	})
	busy := weeklyBurnClaudeAuth("auth-busy", now.Add(-5*time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.50",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 120*time.Hour),
	})
	if got := weeklyBurnPick(t, now, "claude", busy, stale); got != "auth-stale" {
		t.Fatalf("Pick() = %q, want auth-stale (1.0/168h beats 0.5/120h)", got)
	}
}

func TestWeeklyBurnSelector_PassedWeeklyResetIsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	reset := weeklyBurnClaudeAuth("auth-reset", now.Add(-time.Hour), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.98",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, -30*time.Minute),
		"Anthropic-Ratelimit-Unified-7d-Status":      "rejected",
	})
	busy := weeklyBurnClaudeAuth("auth-busy", now.Add(-5*time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.50",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 120*time.Hour),
	})
	urgent := weeklyBurnClaudeAuth("auth-urgent", now.Add(-5*time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 12*time.Hour),
	})
	if got := weeklyBurnPick(t, now, "claude", busy, reset); got != "auth-reset" {
		t.Fatalf("Pick() = %q, want auth-reset", got)
	}
	if got := weeklyBurnPick(t, now, "claude", reset, busy, urgent); got != "auth-urgent" {
		t.Fatalf("Pick() = %q, want auth-urgent", got)
	}
}

func TestWeeklyBurnSelector_UnobservedAccountIsProbedFirst(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	seat2 := weeklyBurnClaudeAuth("seat2", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.56",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 110*time.Hour),
	})
	seat3 := weeklyBurnClaudeAuth("seat3", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.38",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 98*time.Hour),
	})
	restarted := weeklyBurnClaudeAuth("restarted", time.Time{}, nil)
	if got := weeklyBurnPick(t, now, "claude", seat2, seat3, restarted); got != "restarted" {
		t.Fatalf("Pick() = %q, want the account without an observation", got)
	}

	restarted.Quota = QuotaState{ObservedAt: now, Signals: map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 30*time.Hour),
	}}
	if got := weeklyBurnPick(t, now, "claude", seat2, seat3, restarted); got != "restarted" {
		t.Fatalf("Pick() = %q, want restarted once observed with the soonest reset", got)
	}
	restarted.Quota.Signals["Anthropic-Ratelimit-Unified-7d-Reset"] = unixIn(now, 160*time.Hour)
	if got := weeklyBurnPick(t, now, "claude", seat2, seat3, restarted); got != "seat3" {
		t.Fatalf("Pick() = %q, want seat3 once restarted is observed with a distant reset", got)
	}
}

func TestWeeklyBurnSelector_TieKeepsFirstCandidate(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	a := weeklyBurnClaudeAuth("auth-a", time.Time{}, nil)
	b := weeklyBurnClaudeAuth("auth-b", time.Time{}, nil)
	if got := weeklyBurnPick(t, now, "claude", a, b); got != "auth-a" {
		t.Fatalf("Pick() = %q, want auth-a", got)
	}
}

func TestWeeklyBurnSelector_ExhaustedAccountsGoLast(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	distant := weeklyBurnClaudeAuth("claude-distant", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.90",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 160*time.Hour),
	})
	rejected := weeklyBurnClaudeAuth("claude-rejected", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.40",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 2*time.Hour),
		"Anthropic-Ratelimit-Unified-7d-Status":      "rejected",
	})
	if got := weeklyBurnPick(t, now, "claude", rejected, distant); got != "claude-distant" {
		t.Fatalf("Pick() = %q, want claude-distant", got)
	}

	codexHealthy := weeklyBurnCodexAuth("codex-healthy", now.Add(-time.Minute), map[string]string{
		"X-Codex-Secondary-Used-Percent": "90",
		"X-Codex-Secondary-Reset-At":     unixIn(now, 160*time.Hour),
	})
	for name, signals := range map[string]map[string]string{
		"limit-reached": {"X-Codex-Secondary-Used-Percent": "10", "X-Codex-Secondary-Reset-At": unixIn(now, 2*time.Hour), "X-Codex-Limit-Reached": "true"},
		"not-allowed":   {"X-Codex-Secondary-Used-Percent": "10", "X-Codex-Secondary-Reset-At": unixIn(now, 2*time.Hour), "X-Codex-Allowed": "false"},
	} {
		blocked := weeklyBurnCodexAuth("codex-"+name, now.Add(-time.Minute), signals)
		if got := weeklyBurnPick(t, now, "codex", blocked, codexHealthy); got != "codex-healthy" {
			t.Fatalf("%s: Pick() = %q, want codex-healthy", name, got)
		}
	}
}

func TestWeeklyBurnSelector_CodexShortWindowGuardrail(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	urgent := weeklyBurnCodexAuth("codex-urgent", now.Add(-time.Minute), map[string]string{
		"X-Codex-Primary-Used-Percent":     "90",
		"X-Codex-Primary-Window-Minutes":   "300",
		"X-Codex-Primary-Reset-At":         unixIn(now, time.Hour),
		"X-Codex-Secondary-Used-Percent":   "10",
		"X-Codex-Secondary-Window-Minutes": "10080",
		"X-Codex-Secondary-Reset-At":       unixIn(now, 10*time.Hour),
	})
	healthy := weeklyBurnCodexAuth("codex-healthy", now.Add(-time.Minute), map[string]string{
		"X-Codex-Primary-Used-Percent":     "20",
		"X-Codex-Primary-Window-Minutes":   "300",
		"X-Codex-Secondary-Used-Percent":   "50",
		"X-Codex-Secondary-Window-Minutes": "10080",
		"X-Codex-Secondary-Reset-At":       unixIn(now, 150*time.Hour),
	})
	if got := weeklyBurnPick(t, now, "codex", urgent, healthy); got != "codex-healthy" {
		t.Fatalf("Pick() = %q, want codex-healthy", got)
	}
}

func TestWeeklyBurnSelector_CodexWeeklyOnlyPrimaryWindow(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	nearlySpent := weeklyBurnCodexAuth("codex-a", now.Add(-time.Minute), map[string]string{
		"X-Codex-Primary-Used-Percent":   "95",
		"X-Codex-Primary-Window-Minutes": "10080",
		"X-Codex-Primary-Reset-At":       unixIn(now, 100*time.Hour),
	})
	fresh := weeklyBurnCodexAuth("codex-b", now.Add(-time.Minute), map[string]string{
		"X-Codex-Primary-Used-Percent":   "40",
		"X-Codex-Primary-Window-Minutes": "10080",
		"X-Codex-Primary-Reset-At":       unixIn(now, 100*time.Hour),
	})
	score := scoreAuthForWeeklyBurn(nearlySpent, now)
	if score.tier != 0 || score.remainingWeekly > 0.051 {
		t.Fatalf("score = %+v, want tier 0 with 5%% weekly remaining", score)
	}
	if got := weeklyBurnPick(t, now, "codex", nearlySpent, fresh); got != "codex-b" {
		t.Fatalf("Pick() = %q, want codex-b", got)
	}
}

func TestWeeklyBurnSelector_FloatResetTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	auth := weeklyBurnCodexAuth("codex-a", now.Add(-time.Minute), map[string]string{
		"X-Codex-Secondary-Used-Percent": "50",
		"X-Codex-Secondary-Reset-At":     strconv.FormatInt(now.Add(10*time.Hour).Unix(), 10) + ".0",
	})
	score := scoreAuthForWeeklyBurn(auth, now)
	if want := 0.5 / 10; score.burnRate < want-1e-9 || score.burnRate > want+1e-9 {
		t.Fatalf("burnRate = %v, want %v", score.burnRate, want)
	}
}

func TestManagerWeeklyBurnSelectorBypassesSchedulerFastPath(t *testing.T) {
	now := time.Now()
	manager := NewManager(nil, &WeeklyBurnSelector{}, nil)
	manager.executors["claude"] = schedulerTestExecutor{}
	manager.auths["auth-a"] = weeklyBurnClaudeAuth("auth-a", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.10",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 150*time.Hour),
	})
	manager.auths["auth-b"] = weeklyBurnClaudeAuth("auth-b", now.Add(-time.Minute), map[string]string{
		"Anthropic-Ratelimit-Unified-7d-Utilization": "0.30",
		"Anthropic-Ratelimit-Unified-7d-Reset":       unixIn(now, 10*time.Hour),
	})
	if manager.useSchedulerFastPath() {
		t.Fatal("useSchedulerFastPath() = true, want false for weekly-burn")
	}
	for i := 0; i < 4; i++ {
		got, _, err := manager.pickNext(context.Background(), "claude", "", cliproxyexecutor.Options{}, map[string]struct{}{})
		if err != nil {
			t.Fatalf("pickNext() #%d error = %v", i, err)
		}
		if got == nil || got.ID != "auth-b" {
			t.Fatalf("pickNext() #%d = %v, want auth-b every time", i, got)
		}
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
