package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/clidey/whodb/cli/internal/config"
	"github.com/clidey/whodb/cli/internal/connections"
	"github.com/clidey/whodb/cli/internal/platform"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func interactiveInput(cmd *cobra.Command) bool {
	in, inputFile := cmd.InOrStdin().(*os.File)
	out, outputFile := cmd.OutOrStdout().(*os.File)
	return inputFile && outputFile && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd()))
}
func pickTarget(cmd *cobra.Command, title, hint string, labels []string) (int, error) {
	if len(labels) == 0 {
		return 0, fmt.Errorf("no available targets")
	}
	if !interactiveInput(cmd) {
		return 0, fmt.Errorf("%s", hint)
	}
	fmt.Fprintln(cmd.ErrOrStderr(), title)
	for i, label := range labels {
		fmt.Fprintf(cmd.ErrOrStderr(), "  %d. %s\n", i+1, label)
	}
	fmt.Fprint(cmd.ErrOrStderr(), "Choose a number (Enter to cancel): ")
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil {
		return 0, err
	}
	i, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || i < 1 || i > len(labels) {
		return 0, fmt.Errorf("selection cancelled")
	}
	return i - 1, nil
}

type savedHostRow struct {
	Host    string `json:"host"`
	Account string `json:"account"`
	Org     string `json:"org"`
	Project string `json:"project"`
	Active  bool   `json:"active"`
}

func savedHostRows(cfg *config.Config) []savedHostRow {
	rows := []savedHostRow{}
	for _, h := range platformHostsWithLogin(cfg) {
		account := h.Email
		if account == "" {
			account = h.AccountID
		}
		org, project := h.DefaultOrgName, h.DefaultProjectName
		if org == "" {
			org = h.DefaultOrgID
		}
		if project == "" {
			project = h.DefaultProjectID
		}
		rows = append(rows, savedHostRow{Host: h.URL, Account: account, Org: org, Project: project, Active: h.URL == cfg.Platform.DefaultHost})
	}
	return rows
}
func (r savedHostRow) label() string {
	s := r.Host + "  " + r.Account
	if r.Org != "" || r.Project != "" {
		s += "  " + r.Org + " / " + r.Project
	}
	if r.Active {
		s += "  (saved default)"
	}
	return s
}
func pickHost(cmd *cobra.Command, cfg *config.Config, title string) (string, error) {
	rows := savedHostRows(cfg)
	if len(rows) == 0 {
		return "", fmt.Errorf("no saved logins; run whodb login --host URL")
	}
	labels := make([]string, len(rows))
	for i, r := range rows {
		labels[i] = r.label()
	}
	i, err := pickTarget(cmd, title, "specify the login with --host URL", labels)
	if err != nil {
		return "", err
	}
	return rows[i].Host, nil
}
func selectConnection(cmd *cobra.Command, conns []config.Connection) (*config.Connection, error) {
	if len(conns) == 1 {
		return &conns[0], nil
	}
	names := make([]string, len(conns))
	for i, c := range conns {
		names[i] = c.Name
	}
	i, err := pickTarget(cmd, "Select a database connection", "specify --connection NAME; available: "+strings.Join(names, ", "), names)
	if err != nil {
		return nil, err
	}
	return &conns[i], nil
}
func doctorTarget(cmd *cobra.Command, name string) (string, error) {
	if name != "" {
		return name, nil
	}
	resolver, err := connections.NewResolver(false)
	if err != nil {
		return "", err
	}
	candidates := resolver.List()
	if len(candidates) == 0 {
		return "", fmt.Errorf("no connections available")
	}
	selected, err := selectConnection(cmd, candidates)
	if err != nil {
		return "", err
	}
	return selected.Name, nil
}

func personalSettingsOnly(cmd *cobra.Command) error {
	if cmd.Flags().Changed("host") && strings.TrimSpace(platformHost) == "" {
		return fmt.Errorf("--host requires a nonempty URL")
	}
	if _, ok := os.LookupEnv(platform.APIKeyEnv); ok {
		return fmt.Errorf("service accounts use process-scoped credentials; unset %s to change personal settings", platform.APIKeyEnv)
	}
	return nil
}

func completeSavedHosts(_ *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
	cfg, err := config.LoadConfigWithoutSecrets()
	var hosts []string
	if err == nil {
		for _, row := range savedHostRows(cfg) {
			if strings.HasPrefix(row.Host, prefix) {
				hosts = append(hosts, row.Host)
			}
		}
	}
	return hosts, cobra.ShellCompDirectiveNoFileComp
}

func pickLogoutHost(cmd *cobra.Command, cfg *config.Config) (string, error) {
	rows := savedHostRows(cfg)
	if len(rows) != 1 || !interactiveInput(cmd) {
		return pickHost(cmd, cfg, "Choose the account to sign out")
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Sign out of %s? [y/N] ", rows[0].label())
	answer, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil {
		return "", err
	}
	if !isAffirmativeConfirmation(answer) {
		return "", fmt.Errorf("logout cancelled")
	}
	return rows[0].Host, nil
}

func showShellOverrides(cmd *cobra.Command) {
	scope := platform.SessionScopeFromEnvironment()
	if scope.Host != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), "Shell host override:", scope.Host)
	}
	if scope.HasWorkspace() {
		fmt.Fprintf(cmd.ErrOrStderr(), "Shell workspace override: %s / %s\n", scope.Org, scope.Project)
	}
}
