package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/clidey/whodb/cli/internal/config"
	"github.com/clidey/whodb/cli/internal/platform"
)

// Keycloak revokes the client session identified by the refresh token, which
// may be the same session the browser just used. Only revoke distinct grants.
func refreshSessionID(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		SID    string `json:"sid"`
		Legacy string `json:"session_state"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	if claims.SID == "" {
		return claims.Legacy
	}
	return claims.SID
}

// withSavedHost re-reads the user's selection while holding the settings lock.
func withSavedHost(ctx context.Context, current *config.Config, url string, change func(*config.Config, *config.PlatformHost) error) error {
	return config.WithPlatformSettingsLock(ctx, func() error {
		latest, err := config.LoadConfigWithoutSecrets()
		if err != nil {
			return err
		}
		before, existed := current.GetPlatformHost(url)
		host, exists := latest.GetPlatformHost(url)
		if exists != existed || (exists && before.AccountID != host.AccountID) {
			return fmt.Errorf("the saved account for %s changed; check whodb status --all and retry", url)
		}
		if err := change(latest, host); err != nil {
			return err
		}
		*current = *latest
		return nil
	})
}

func savePlatformLogin(ctx context.Context, cfg *config.Config, next config.PlatformHost, token string, activate bool) error {
	return withSavedHost(ctx, cfg, next.URL, func(latest *config.Config, prior *config.PlatformHost) error {
		install := func() error { return installPlatformLogin(ctx, latest, next, token, activate) }
		if prior != nil {
			before, _ := cfg.GetPlatformHost(next.URL)
			if prior.AccountID == next.AccountID && (before.DefaultOrgID != prior.DefaultOrgID || before.DefaultProjectID != prior.DefaultProjectID) {
				next.DefaultOrgID, next.DefaultOrgName = prior.DefaultOrgID, prior.DefaultOrgName
				next.DefaultProjectID, next.DefaultProjectName = prior.DefaultProjectID, prior.DefaultProjectName
			}
			if prior.AccountID != next.AccountID {
				return latest.WithPlatformRefreshLock(ctx, prior.URL, prior.AccountID, func() error {
					return latest.WithPlatformRefreshLock(ctx, next.URL, next.AccountID, install)
				})
			}
		}
		return latest.WithPlatformRefreshLock(ctx, next.URL, next.AccountID, install)
	})
}

func installPlatformLogin(ctx context.Context, cfg *config.Config, next config.PlatformHost, token string, activate bool) error {
	var prior config.PlatformHost
	var oldToken string
	if h, ok := cfg.GetPlatformHost(next.URL); ok && h.AccountID != "" {
		prior = *h
		var err error
		oldToken, err = cfg.GetPlatformRefreshToken(prior.URL, prior.AccountID)
		if err != nil && !config.IsKeyringNotFound(err) {
			return err
		}
	}
	sameAccount := prior.AccountID == next.AccountID
	if sameAccount && oldToken != "" && oldToken != token {
		oldSession, newSession := refreshSessionID(oldToken), refreshSessionID(token)
		if oldSession == "" || newSession == "" || oldSession == newSession {
			// An expired login can always be repaired. For an active grant
			// that cannot be revoked independently, keep its current credential.
			refreshed, err := platform.RefreshToken(ctx, prior.URL, oldToken)
			if err == nil {
				if refreshed.RefreshToken != "" {
					if err := cfg.SavePlatformRefreshToken(prior.URL, prior.AccountID, refreshed.RefreshToken); err != nil {
						return err
					}
				}
				return fmt.Errorf("the saved login is active and cannot be revoked independently of this sign-in; switch with whodb use --host %s, or run whodb logout --host %s before signing in again", prior.URL, prior.URL)
			}
			if !platform.IsInvalidGrant(err) {
				return err
			}
			oldToken = ""
		}
	}
	if err := cfg.SavePlatformRefreshToken(next.URL, next.AccountID, token); err != nil {
		return err
	}
	cfg.UpsertPlatformHost(next)
	if activate {
		cfg.SetDefaultPlatformHost(next.URL)
	}
	rollbackToken := func() error {
		if sameAccount && oldToken != "" {
			return cfg.SavePlatformRefreshToken(prior.URL, prior.AccountID, oldToken)
		}
		return cfg.DeletePlatformRefreshToken(next.URL, next.AccountID)
	}
	if err := cfg.SavePlatform(); err != nil {
		return errors.Join(err, rollbackToken())
	}
	var cleanupErr error
	if oldToken != "" && oldToken != token {
		if err := platform.Logout(ctx, prior.URL, oldToken); err != nil {
			// The issuer may have processed the request before its response was lost.
			cleanupErr = fmt.Errorf("new login saved, but revocation of the previous login could not be confirmed. Review sessions for the previous account at %s: %w", prior.URL, err)
		}
	}
	if prior.AccountID != "" && !sameAccount {
		if err := cfg.DeletePlatformRefreshToken(prior.URL, prior.AccountID); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("new login saved, but removing the previous local credential failed: %w", err))
		}
		if err := prior.RemoveManifestCache(); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("new login saved, but removing previous account metadata failed: %w", err))
		}
	}
	return cleanupErr
}
