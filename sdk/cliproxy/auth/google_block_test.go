package auth

import (
	"context"
	"errors"
	"testing"
)

type googleBlockStore struct {
	items []*Auth
}

func (s *googleBlockStore) List(context.Context) ([]*Auth, error) { return s.items, nil }
func (s *googleBlockStore) Save(_ context.Context, auth *Auth) (string, error) {
	return auth.ID, nil
}
func (s *googleBlockStore) Delete(context.Context, string) error { return nil }

func TestCheckGoogleAccountAllowed(t *testing.T) {
	t.Setenv(BlockGoogleAccountsEnv, "")
	for _, provider := range []string{"gemini", "gemini-cli", "antigravity", "aistudio", "vertex", "claude"} {
		if err := CheckGoogleAccountAllowed(provider); err != nil {
			t.Fatalf("unset env: provider %q refused: %v", provider, err)
		}
	}

	t.Setenv(BlockGoogleAccountsEnv, "true")
	for _, provider := range []string{"gemini", "gemini-cli", " Antigravity ", "aistudio", "vertex"} {
		if err := CheckGoogleAccountAllowed(provider); !errors.Is(err, ErrGoogleAccountBlocked) {
			t.Fatalf("provider %q: got %v, want ErrGoogleAccountBlocked", provider, err)
		}
	}
	for _, provider := range []string{"claude", "codex", "xai", ""} {
		if err := CheckGoogleAccountAllowed(provider); err != nil {
			t.Fatalf("provider %q refused: %v", provider, err)
		}
	}
}

func TestManagerRefusesGoogleAccountsWhenBlocked(t *testing.T) {
	t.Setenv(BlockGoogleAccountsEnv, "1")
	ctx := context.Background()
	manager := NewManager(nil, &FillFirstSelector{}, nil)

	if _, err := manager.Register(ctx, &Auth{ID: "ag", Provider: "antigravity"}); !errors.Is(err, ErrGoogleAccountBlocked) {
		t.Fatalf("Register antigravity: got %v, want ErrGoogleAccountBlocked", err)
	}
	if _, err := manager.Update(ctx, &Auth{ID: "gm", Provider: "gemini"}); !errors.Is(err, ErrGoogleAccountBlocked) {
		t.Fatalf("Update gemini: got %v, want ErrGoogleAccountBlocked", err)
	}
	if _, err := manager.Register(ctx, &Auth{ID: "cl", Provider: "claude"}); err != nil {
		t.Fatalf("Register claude: %v", err)
	}
	if _, ok := manager.GetByID("ag"); ok {
		t.Fatal("antigravity auth was registered")
	}
}

func TestManagerLoadSkipsGoogleAccountsWhenBlocked(t *testing.T) {
	t.Setenv(BlockGoogleAccountsEnv, "on")
	store := &googleBlockStore{items: []*Auth{
		{ID: "ag", Provider: "antigravity"},
		{ID: "vx", Provider: "vertex"},
		{ID: "cx", Provider: "codex"},
	}}
	manager := NewManager(store, &FillFirstSelector{}, nil)
	if err := manager.Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, id := range []string{"ag", "vx"} {
		if _, ok := manager.GetByID(id); ok {
			t.Fatalf("blocked auth %q was loaded", id)
		}
	}
	if _, ok := manager.GetByID("cx"); !ok {
		t.Fatal("codex auth was not loaded")
	}
}
