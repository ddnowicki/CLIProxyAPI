package auth

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

const (
	weeklyBurnMaxSignalAge       = 12 * time.Hour
	weeklyBurnMinHoursToReset    = 0.5
	weeklyBurnMaxHoursToReset    = 168.0
	weeklyBurnDefaultWindowHrs   = 168.0
	weeklyBurnNearLimit5hRatio   = 0.85
	weeklyBurnMinRemainingRatio  = 0.01
	weeklyBurnMinWeeklyWindowMin = 6 * 24 * 60
)

// WeeklyBurnSelector selects the available credential with the highest weekly
// quota burn urgency (remaining weekly allowance divided by time until weekly
// reset), while avoiding credentials whose 5-hour window is near exhaustion.
//
// When combined with SessionAffinitySelector, established sessions keep their
// prompt-cache binding until TTL or quota failover, while new sessions are
// routed to the account most at risk of wasting weekly allowance before reset.
type WeeklyBurnSelector struct {
	nowFunc func() time.Time
}

type weeklyBurnScore struct {
	tier            int     // 0 = healthy, 1 = 5h near limit, 2 = exhausted/rejected
	burnRate        float64 // remainingWeekly / hoursToReset
	remainingWeekly float64 // [0.0, 1.0]
}

// Pick selects the available credential with the highest weekly burn score.
func (s *WeeklyBurnSelector) Pick(ctx context.Context, provider, model string, opts cliproxyexecutor.Options, auths []*Auth) (*Auth, error) {
	_ = opts
	now := time.Now()
	if s != nil && s.nowFunc != nil {
		now = s.nowFunc()
	}
	available, err := getSelectorAvailableAuths(ctx, auths, provider, model, now)
	if err != nil {
		return nil, err
	}
	available = preferCodexWebsocketAuths(ctx, provider, available)
	if len(available) == 1 {
		return available[0], nil
	}

	best := available[0]
	bestScore := scoreAuthForWeeklyBurn(best, now)
	for _, candidate := range available[1:] {
		candidateScore := scoreAuthForWeeklyBurn(candidate, now)
		if weeklyBurnScoreBetter(candidateScore, bestScore) {
			best = candidate
			bestScore = candidateScore
		}
	}
	return best, nil
}

func weeklyBurnScoreBetter(a, b weeklyBurnScore) bool {
	if a.tier != b.tier {
		return a.tier < b.tier
	}
	const eps = 1e-9
	if math.Abs(a.burnRate-b.burnRate) > eps {
		return a.burnRate > b.burnRate
	}
	if math.Abs(a.remainingWeekly-b.remainingWeekly) > eps {
		return a.remainingWeekly > b.remainingWeekly
	}
	return false
}

func scoreAuthForWeeklyBurn(auth *Auth, now time.Time) weeklyBurnScore {
	if auth == nil {
		return weeklyBurnScore{tier: 2}
	}
	quota := auth.Quota
	if len(quota.Signals) == 0 || isQuotaObservationStale(quota.ObservedAt, now) {
		return weeklyBurnUnobservedScore()
	}

	provider := strings.ToLower(strings.TrimSpace(auth.Provider))
	switch provider {
	case "claude":
		return scoreClaudeWeeklyBurn(quota, now)
	case "codex":
		return scoreCodexWeeklyBurn(quota, now)
	default:
		// Try Claude headers first, then Codex headers if provider is custom/mixed.
		if _, ok := quotaSignal(quota.Signals, "Anthropic-Ratelimit-Unified-7d-Utilization"); ok {
			return scoreClaudeWeeklyBurn(quota, now)
		}
		if _, ok := quotaSignal(quota.Signals, "X-Codex-Secondary-Used-Percent"); ok {
			return scoreCodexWeeklyBurn(quota, now)
		}
		if _, ok := quotaSignal(quota.Signals, "X-Codex-Primary-Used-Percent"); ok {
			return scoreCodexWeeklyBurn(quota, now)
		}
		return weeklyBurnScore{
			tier:            0,
			burnRate:        1.0 / weeklyBurnDefaultWindowHrs,
			remainingWeekly: 1.0,
		}
	}
}

func scoreClaudeWeeklyBurn(quota QuotaState, now time.Time) weeklyBurnScore {
	util7d, hasUtil7d := parseSignalFloat(quota.Signals, "Anthropic-Ratelimit-Unified-7d-Utilization")
	reset7d, hasReset7d := parseSignalUnixTime(quota.Signals, "Anthropic-Ratelimit-Unified-7d-Reset")
	status7d := strings.ToLower(signalString(quota.Signals, "Anthropic-Ratelimit-Unified-7d-Status"))
	status5h := strings.ToLower(signalString(quota.Signals, "Anthropic-Ratelimit-Unified-5h-Status"))
	util5h, hasUtil5h := parseSignalFloat(quota.Signals, "Anthropic-Ratelimit-Unified-5h-Utilization")
	reset5h, hasReset5h := parseSignalUnixTime(quota.Signals, "Anthropic-Ratelimit-Unified-5h-Reset")

	stale := isQuotaObservationStale(quota.ObservedAt, now)
	weeklyExpired := hasReset7d && !reset7d.After(now)
	shortExpired := hasReset5h && !reset5h.After(now)

	remainingWeekly := 1.0
	if hasUtil7d && !stale && !weeklyExpired {
		remainingWeekly = clamp01(1.0 - util7d)
	}

	tier := 0
	if !stale && !weeklyExpired {
		if status7d == "rejected" || remainingWeekly <= weeklyBurnMinRemainingRatio {
			tier = 2
		}
	}
	if tier == 0 && !stale && !shortExpired {
		if status5h == "rejected" {
			tier = 2
		} else if status5h == "allowed_warning" || (hasUtil5h && util5h >= weeklyBurnNearLimit5hRatio) {
			tier = 1
		}
	}

	hoursToReset := weeklyBurnDefaultWindowHrs
	if !stale && hasReset7d && reset7d.After(now) {
		hoursToReset = clampHours(reset7d.Sub(now).Hours())
	}

	burnRate := remainingWeekly / hoursToReset
	if tier == 2 {
		burnRate = 0
	}
	return weeklyBurnScore{
		tier:            tier,
		burnRate:        burnRate,
		remainingWeekly: remainingWeekly,
	}
}

type codexQuotaWindow struct {
	usedPct  float64
	hasUsed  bool
	reset    time.Time
	hasReset bool
	isWeekly bool
}

func readCodexQuotaWindow(quota QuotaState, name string, weeklyByDefault bool) codexQuotaWindow {
	prefix := "X-Codex-" + name + "-"
	w := codexQuotaWindow{isWeekly: weeklyByDefault}
	w.usedPct, w.hasUsed = parseSignalFloat(quota.Signals, prefix+"Used-Percent")
	w.reset, w.hasReset = parseCodexResetTime(quota.Signals, prefix+"Reset-At", prefix+"Reset-After-Seconds", quota.ObservedAt)
	if minutes, ok := parseSignalFloat(quota.Signals, prefix+"Window-Minutes"); ok && minutes > 0 {
		w.isWeekly = minutes >= weeklyBurnMinWeeklyWindowMin
	}
	return w
}

// classifyCodexWindows maps the primary/secondary windows to weekly and short
// windows by Window-Minutes, falling back to secondary=weekly, primary=short.
func classifyCodexWindows(quota QuotaState) (weekly, short codexQuotaWindow) {
	primary := readCodexQuotaWindow(quota, "Primary", false)
	secondary := readCodexQuotaWindow(quota, "Secondary", true)
	for _, w := range []codexQuotaWindow{secondary, primary} {
		if w.hasUsed && w.isWeekly && !weekly.hasUsed {
			weekly = w
		}
	}
	for _, w := range []codexQuotaWindow{primary, secondary} {
		if w.hasUsed && !w.isWeekly && !short.hasUsed {
			short = w
		}
	}
	return weekly, short
}

func scoreCodexWeeklyBurn(quota QuotaState, now time.Time) weeklyBurnScore {
	weekly, short := classifyCodexWindows(quota)
	limitReached := strings.EqualFold(signalString(quota.Signals, "X-Codex-Limit-Reached"), "true")
	allowed := signalString(quota.Signals, "X-Codex-Allowed")

	stale := isQuotaObservationStale(quota.ObservedAt, now)
	weeklyExpired := weekly.hasReset && !weekly.reset.After(now)
	shortExpired := short.hasReset && !short.reset.After(now)

	remainingWeekly := 1.0
	if weekly.hasUsed && !stale && !weeklyExpired {
		remainingWeekly = clamp01(1.0 - weekly.usedPct/100.0)
	}

	tier := 0
	if !stale && !weeklyExpired && remainingWeekly <= weeklyBurnMinRemainingRatio {
		tier = 2
	}
	if tier == 0 && !stale && !shortExpired {
		if limitReached || strings.EqualFold(allowed, "false") {
			tier = 2
		} else if short.hasUsed && short.usedPct/100.0 >= weeklyBurnNearLimit5hRatio {
			tier = 1
		}
	}

	hoursToReset := weeklyBurnDefaultWindowHrs
	if !stale && weekly.hasReset && weekly.reset.After(now) {
		hoursToReset = clampHours(weekly.reset.Sub(now).Hours())
	}

	burnRate := remainingWeekly / hoursToReset
	if tier == 2 {
		burnRate = 0
	}
	return weeklyBurnScore{
		tier:            tier,
		burnRate:        burnRate,
		remainingWeekly: remainingWeekly,
	}
}

// weeklyBurnUnobservedScore ranks a credential without a current observation
// first, so one request refreshes its signals instead of leaving it unused.
func weeklyBurnUnobservedScore() weeklyBurnScore {
	return weeklyBurnScore{tier: 0, burnRate: math.Inf(1), remainingWeekly: 1.0}
}

func isQuotaObservationStale(observedAt, now time.Time) bool {
	if observedAt.IsZero() {
		return false
	}
	return now.Sub(observedAt) > weeklyBurnMaxSignalAge
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampHours(h float64) float64 {
	if h < weeklyBurnMinHoursToReset {
		return weeklyBurnMinHoursToReset
	}
	if h > weeklyBurnMaxHoursToReset {
		return weeklyBurnMaxHoursToReset
	}
	return h
}

func quotaSignal(signals map[string]string, name string) (string, bool) {
	if len(signals) == 0 {
		return "", false
	}
	if val, ok := signals[name]; ok {
		return strings.TrimSpace(val), true
	}
	for k, v := range signals {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func signalString(signals map[string]string, name string) string {
	val, _ := quotaSignal(signals, name)
	return val
}

func parseSignalFloat(signals map[string]string, name string) (float64, bool) {
	raw, ok := quotaSignal(signals, name)
	if !ok || raw == "" {
		return 0, false
	}
	raw = strings.TrimSuffix(raw, "%")
	val, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	return val, true
}

func parseSignalUnixTime(signals map[string]string, name string) (time.Time, bool) {
	raw, ok := quotaSignal(signals, name)
	if !ok || raw == "" {
		return time.Time{}, false
	}
	if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 && !math.IsInf(sec, 0) {
		whole, frac := math.Modf(sec)
		return time.Unix(int64(whole), int64(frac*1e9)).UTC(), true
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed.UTC(), true
	}
	if parsed, err := http.ParseTime(raw); err == nil {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

func parseCodexResetTime(signals map[string]string, atKey, afterKey string, observedAt time.Time) (time.Time, bool) {
	if t, ok := parseSignalUnixTime(signals, atKey); ok {
		return t, true
	}
	if afterSec, ok := parseSignalFloat(signals, afterKey); ok && afterSec >= 0 && !observedAt.IsZero() {
		return observedAt.Add(time.Duration(afterSec * float64(time.Second))), true
	}
	return time.Time{}, false
}
