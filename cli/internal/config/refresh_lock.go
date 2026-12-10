package config

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/clidey/whodb/core/src/common/filelock"
)

// WithPlatformRefreshLock serializes refresh-token rotation across CLI processes
// for the same hosted account. The lock file contains no credentials.
func (c *Config) WithPlatformRefreshLock(ctx context.Context, host, account string, refresh func() error) error {
	name := fmt.Sprintf("%x.lock", sha256.Sum256([]byte(host+"\x00"+account)))
	return withConfigLock(ctx, filepath.Join("refresh-locks", name), refresh)
}

// WithPlatformSettingsLock serializes changes to personal target selection across processes.
func WithPlatformSettingsLock(ctx context.Context, change func() error) error {
	return withConfigLock(ctx, "platform-settings.lock", change)
}

func withConfigLock(ctx context.Context, name string, change func() error) error {
	dir, err := GetConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return filelock.With(ctx, path, change)
}
