package cmd

import (
	"strings"
	"testing"
)

func TestRetiredManagementRoutes(t *testing.T) {
	configureRuntime()
	for _, path := range []string{"backup-project", "restore-project", "export-project", "import-project", "clone-project", "resources export", "resources import", "resources diff", "workspace switch", "transforms get-run", "transforms cancel-run", "edge run", "setup", "packages preview-create", "packages preview-install", "packages preview-shared", "secrets describe", "ai-providers describe", "ontologies describe", "folders describe"} {
		if c, args, err := rootCmd.Find(strings.Fields(path)); err == nil && c.Runnable() && c.ValidateArgs(args) == nil {
			t.Errorf("retired route %q resolves to %s", path, c.CommandPath())
		}
	}
}
