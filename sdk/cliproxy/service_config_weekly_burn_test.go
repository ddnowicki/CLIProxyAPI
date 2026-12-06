package cliproxy

import (
	"testing"

	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestWeeklyBurnRoutingSelector(t *testing.T) {
	for _, alias := range []string{"weekly-burn", "weeklyburn", "wb", "Weekly-Burn"} {
		state := normalizedRoutingRuntimeState(&internalconfig.Config{
			Routing: internalconfig.RoutingConfig{Strategy: alias},
		})
		if state.strategy != "weekly-burn" {
			t.Fatalf("%q: strategy = %q, want weekly-burn", alias, state.strategy)
		}
		if _, ok := newRoutingSelector(state).(*coreauth.WeeklyBurnSelector); !ok {
			t.Fatalf("%q: selector type = %T, want *auth.WeeklyBurnSelector", alias, newRoutingSelector(state))
		}
	}
}

func TestWeeklyBurnRoutingSelectorReplacesFillFirst(t *testing.T) {
	fillFirst := newRoutingSelector(normalizedRoutingRuntimeState(&internalconfig.Config{
		Routing: internalconfig.RoutingConfig{Strategy: "fill-first"},
	}))
	state := normalizedRoutingRuntimeState(&internalconfig.Config{
		Routing: internalconfig.RoutingConfig{Strategy: "weekly-burn"},
	})
	if _, ok := newRoutingSelectorWithExisting(state, fillFirst).(*coreauth.WeeklyBurnSelector); !ok {
		t.Fatal("hot reload from fill-first did not install the weekly-burn selector")
	}
}
