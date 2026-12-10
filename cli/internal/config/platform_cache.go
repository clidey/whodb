package config

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Cache platform capabilities independently of the user's selected targets.
// A status check in another shell may finish after the user switches hosts.
func (h *PlatformHost) manifestPath() (string, error) {
	dir, err := GetConfigDir()
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(h.URL + "\x00" + h.AccountID))
	return filepath.Join(dir, fmt.Sprintf("manifest-%x.json", key)), nil
}

// ReadManifestCache overlays a newer per-account manifest on legacy inline data.
func (h *PlatformHost) ReadManifestCache() {
	path, err := h.manifestPath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cached PlatformManifestCache
	if json.Unmarshal(data, &cached) != nil || len(cached.Raw) == 0 {
		return
	}
	if h.Manifest != nil {
		savedAt, _ := time.Parse(time.RFC3339Nano, h.Manifest.FetchedAt)
		cacheAt, _ := time.Parse(time.RFC3339Nano, cached.FetchedAt)
		if savedAt.After(cacheAt) {
			return
		}
	}
	h.Manifest = &cached
}

// WriteManifestCache atomically saves capability metadata for this host and account.
func (h *PlatformHost) WriteManifestCache() error {
	path, err := h.manifestPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(h.Manifest)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// RemoveManifestCache removes capability metadata for a login that was removed.
func (h *PlatformHost) RemoveManifestCache() error {
	path, err := h.manifestPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
