package cmd

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var helpOnlyGroups = []*cobra.Command{
	workspaceCmd, projectsCmd, resourcesCmd, packagesCmd, mcpCmd,
	transformsCmd, transformRunsCmd, edgeCmd, edgeRunsCmd,
	secretsCmd, aiProvidersCmd, ontologiesCmd, foldersCmd,
}

func configureCatalog() {
	for _, command := range []*cobra.Command{projectsExportCmd, projectsImportCmd, projectsCloneCmd, packagesCreateCmd, packagesDeployCmd, packagesDeployReleaseCmd, projectsCreateCmd} {
		command.Args = cobra.NoArgs
	}
	// Cobra otherwise prints help and exits successfully for unknown operands of a command group.
	for _, group := range helpOnlyGroups {
		group.Args = cobra.NoArgs
		group.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	}
	groupChildren(appsCmd, []helpFamily{
		{"folder", "Develop a local folder", "init check dev sync-plan publish"},
		{"lifecycle", "Manage hosted apps", "list access views clone undo-clone"},
		{"capture", "Verify and capture", "verify screenshot setup-capture"},
	})
	for _, parent := range []*cobra.Command{sourcesCmd, datasetsCmd, filesCmd, ontologiesCmd} {
		groupChildren(parent, []helpFamily{
			{"discovery", "Discover and inspect", "list get describe schema config types fields objects columns search tabular inspect storage-usage data-status behavior explain fast-lookups fast-lookup-suggestions"},
			{"read", "Sample and query", "rows query aggregate stats similar follow-link download preview"},
			{"manage", "Manage resources", "create update delete clone export test upload rename move promote-to-dataset behaviors records"},
		})
	}
	groupChildren(packagesCmd, []helpFamily{
		{"release", "Create and distribute releases", "create get share revoke-share delete deploy deploy-release"},
		{"installation", "Manage project installations", "list install install-shared uninstall update customizations"},
		{"copy", "Import customer-owned copies", "import import-shared"},
	})
	groupChildren(rootCmd, []helpFamily{
		{"daily", "Everyday commands", "login logout use status"},
		{"accounts", "Accounts and workspaces", "whoami workspace orgs projects"},
		{"database", "Direct databases and terminal", "connect connections profiles query schemas tables columns explain suggestions erd diff audit doctor import export mock-data bookmarks history cloud runbooks guide"},
		{"data", "Platform data", "sources datasets ontologies files folders lineage analysis"},
		{"apps", "Apps and execution", "app apps functions transforms edge scripts agent-sessions"},
		{"admin", "Administration", "service-accounts usage ai-providers secrets backups packages security-audit"},
		{"advanced", "Assistants and automation", ""},
	})
}

type helpFamily struct{ id, title, names string }

func groupChildren(parent *cobra.Command, groups []helpFamily) {
	for _, g := range groups {
		parent.AddGroup(&cobra.Group{ID: g.id, Title: g.title + ":"})
		for _, child := range parent.Commands() {
			if slices.Contains(strings.Fields(g.names), child.Name()) || (g.names == "" && child.GroupID == "") {
				child.GroupID = g.id
			}
		}
	}
}

func installedCommandIndex(root *cobra.Command) []map[string]any {
	var index []map[string]any
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		var flags []string
		collect := func(f *pflag.Flag) {
			if !f.Hidden {
				flags = append(flags, "--"+f.Name)
			}
		}
		c.NonInheritedFlags().VisitAll(collect)
		c.InheritedFlags().VisitAll(collect)
		slices.Sort(flags)
		index = append(index, map[string]any{
			"path":        strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), root.Name())),
			"usage":       c.Use,
			"description": c.Short,
			"flags":       flags,
			"aliases":     c.Aliases,
			"hidden":      c.Hidden,
			"runnable":    c.Runnable() && !slices.Contains(helpOnlyGroups, c),
		})
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(root)
	return index
}
