package management

import "testing"

func TestNormalizeRoutingStrategyWeightedRoundRobin(t *testing.T) {
	for _, input := range []string{"weighted-round-robin", "weightedroundrobin", "wrr"} {
		got, ok := normalizeRoutingStrategy(input)
		if !ok || got != "weighted-round-robin" {
			t.Fatalf("normalizeRoutingStrategy(%q) = %q, %v; want weighted-round-robin, true", input, got, ok)
		}
	}
}

func TestNormalizeRoutingStrategyWeeklyBurn(t *testing.T) {
	for _, input := range []string{"weekly-burn", "weeklyburn", "wb"} {
		got, ok := normalizeRoutingStrategy(input)
		if !ok || got != "weekly-burn" {
			t.Fatalf("normalizeRoutingStrategy(%q) = %q, %v; want weekly-burn, true", input, got, ok)
		}
	}
	if _, ok := normalizeRoutingStrategy("soonest-reset"); ok {
		t.Fatal("normalizeRoutingStrategy(soonest-reset) accepted a name whose semantics differ")
	}
}
