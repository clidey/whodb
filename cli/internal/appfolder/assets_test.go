package appfolder

import "testing"

func TestRuntimeAssetsValidateCompleteExplicitDependencies(t *testing.T) {
	files := map[string]string{"shared/state.json": "{}", "shared/widgets/Grid.js": "()=>null"}
	workspace := &Workspace{Pages: []string{"main", "stock"}, Manifest: Manifest{Runtime: &RuntimeMetadata{SharedAssets: map[string][]string{"*": {"shared/state.json"}, "main": {}, "stock": {"shared/widgets/Grid.js"}}}}}
	if err := checkRuntimeAssets(workspace, files); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		assets map[string][]string
	}{
		{"missing page", map[string][]string{"main": {}}},
		{"unknown page", map[string][]string{"main": {}, "stock": {}, "other": {}}},
		{"missing asset", map[string][]string{"main": {}, "stock": {"shared/widgets/Missing.js"}}},
		{"traversal", map[string][]string{"main": {}, "stock": {"shared/../app.json"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace.Manifest.Runtime.SharedAssets = test.assets
			if err := checkRuntimeAssets(workspace, files); err == nil {
				t.Fatal("invalid dependencies accepted")
			}
		})
	}
	workspace.Manifest.Runtime = nil
	if err := checkRuntimeAssets(workspace, files); err != nil {
		t.Fatalf("legacy app rejected: %v", err)
	}
}

func TestRuntimeAssetsValidateLazyAssets(t *testing.T) {
	files := map[string]string{
		"shared/scripts/locale_fr.js": "({})", "shared/scripts/locale_de.js": "({})",
		"shared/scripts/nested/locale_es.js": "({})",
	}
	workspace := &Workspace{Pages: []string{"main"}, Manifest: Manifest{Runtime: &RuntimeMetadata{LazyAssets: []string{"shared/scripts/locale_*.js", "shared/scripts/nested/locale_es.js"}}}}
	if err := checkRuntimeAssets(workspace, files); err != nil {
		t.Fatal(err)
	}
	many := make([]string, maxLazyAssetEntries+1)
	for i := range many {
		many[i] = "shared/scripts/locale_fr.js"
	}
	for _, test := range []struct {
		name string
		lazy []string
	}{
		{"no match", []string{"shared/scripts/missing_*.js"}},
		{"wildcard does not cross a segment", []string{"shared/*/locale_es.js"}},
		{"outside shared", []string{"pages/main/tree.json"}},
		{"traversal", []string{"shared/../app.json"}},
		{"character class", []string{"shared/scripts/locale_[fd]*.js"}},
		{"too many entries", many},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace.Manifest.Runtime.LazyAssets = test.lazy
			if err := checkRuntimeAssets(workspace, files); err == nil {
				t.Fatal("invalid lazy assets accepted")
			}
		})
	}
}
