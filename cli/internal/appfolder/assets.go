package appfolder

import (
	"fmt"
	"path"
	"strings"
)

// RuntimeMetadata declares explicitly loaded shared resources for each page.
// A nil SharedAssets map keeps the existing all-shared-resources behavior.
// LazyAssets lists shared files that ship with no page; the app loads them
// on demand with ctx.loadAsset. An entry may use "*" within one path segment.
type RuntimeMetadata struct {
	SharedAssets map[string][]string `json:"sharedAssets,omitempty"`
	LazyAssets   []string            `json:"lazyAssets,omitempty"`
}

const maxLazyAssetEntries = 200

func checkRuntimeAssets(workspace *Workspace, files map[string]string) error {
	if workspace.Manifest.Runtime == nil {
		return nil
	}
	if err := checkLazyAssets(workspace.Manifest.Runtime.LazyAssets, files); err != nil {
		return err
	}
	if workspace.Manifest.Runtime.SharedAssets == nil {
		return nil
	}
	declarations := workspace.Manifest.Runtime.SharedAssets
	pages := make(map[string]bool, len(workspace.Pages))
	for _, page := range workspace.Pages {
		pages[page] = true
	}
	for page, assets := range declarations {
		if page != "*" && !pages[page] {
			return fmt.Errorf("app.json: shared assets refer to unknown page %q", page)
		}
		for _, asset := range assets {
			if _, ok := files[asset]; !ok || !strings.HasPrefix(asset, "shared/") || path.Clean(asset) != asset {
				return fmt.Errorf("app.json: shared asset %q for %q must identify an existing shared file", asset, page)
			}
		}
	}
	for _, page := range workspace.Pages {
		if _, ok := declarations[page]; !ok {
			return fmt.Errorf("app.json: shared assets must explicitly declare page %q", page)
		}
	}
	return nil
}

// checkLazyAssets mirrors the platform's publish-time rules: clean shared/
// paths, "*" only within a segment, at most 200 entries, and every entry
// matching at least one file.
func checkLazyAssets(entries []string, files map[string]string) error {
	if len(entries) > maxLazyAssetEntries {
		return fmt.Errorf("app.json: lazy assets allow at most %d entries", maxLazyAssetEntries)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry, "shared/") || path.Clean(entry) != entry ||
			strings.ContainsAny(entry, "\\?[]\x00") || strings.Contains(entry, "**") {
			return fmt.Errorf("app.json: lazy asset %q must be a clean shared/ path; only * is allowed as a wildcard", entry)
		}
		matched := false
		for name := range files {
			if ok, err := path.Match(entry, name); err == nil && ok {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("app.json: lazy asset %q matches no shared file", entry)
		}
	}
	return nil
}
