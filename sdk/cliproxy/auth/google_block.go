package auth

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// BlockGoogleAccountsEnv names the environment variable that, when truthy,
// refuses every Google-backed credential (Gemini, Gemini CLI, Antigravity,
// AI Studio and Vertex). It is read from the process environment on purpose:
// unlike config.yaml it cannot be flipped through the management API.
const BlockGoogleAccountsEnv = "CLIPROXY_BLOCK_GOOGLE_ACCOUNTS"

// ErrGoogleAccountBlocked is returned when a Google-backed credential is
// refused because BlockGoogleAccountsEnv is enabled.
var ErrGoogleAccountBlocked = errors.New("google accounts are disabled on this server (" + BlockGoogleAccountsEnv + ")")

var googleAccountProviders = map[string]struct{}{
	"gemini":      {},
	"gemini-cli":  {},
	"antigravity": {},
	"aistudio":    {},
	"vertex":      {},
}

// GoogleAccountsBlocked reports whether Google-backed credentials are refused.
func GoogleAccountsBlocked() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(BlockGoogleAccountsEnv))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// IsGoogleAccountProvider reports whether provider is backed by a Google account.
func IsGoogleAccountProvider(provider string) bool {
	_, ok := googleAccountProviders[strings.ToLower(strings.TrimSpace(provider))]
	return ok
}

// CheckGoogleAccountAllowed returns ErrGoogleAccountBlocked when provider is a
// Google provider and Google accounts are blocked.
func CheckGoogleAccountAllowed(provider string) error {
	if GoogleAccountsBlocked() && IsGoogleAccountProvider(provider) {
		return fmt.Errorf("provider %q: %w", strings.TrimSpace(provider), ErrGoogleAccountBlocked)
	}
	return nil
}
