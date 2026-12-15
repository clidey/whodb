# WhoDB CLI

An interactive, production-ready command-line interface for WhoDB with a Claude Code-like experience.

## Features

- **Interactive TUI** - Terminal UI built with Bubble Tea
- **Multi-Database Support** - PostgreSQL, MySQL/MariaDB, SQLite, MongoDB, Redis, ClickHouse, ElasticSearch
- **Table Browser** - Navigate schemas and tables with visual grid layout
- **WHERE Builder** - Build AND-based filters for table browsing
- **SQL Editor** - Multi-line editor with schema-aware autocomplete
- **AI Chat** - Optional AI-assisted querying with consent gate (requires configured provider)
- **Responsive Data Viewer** - Paginated results with horizontal column scrolling
- **Column Selection** - Choose which columns are visible in results
- **Export Capabilities** - Export to CSV and Excel formats
- **Schema Diff** - Compare schema metadata across environments in the CLI and TUI
- **Cloud Discovery** - Inspect configured cloud providers and discovered cloud-managed resources from the CLI
- **Discovered Connect** - Prefill connect/save flows directly from discovered cloud resources
- **ERD Graph Output** - Inspect backend graph metadata from the CLI or TUI
- **Explain Plans** - Run database-native `EXPLAIN` from the CLI or TUI
- **Backend Query Suggestions** - Shared onboarding suggestions in the CLI and TUI editor
- **Bookmarks and Profiles** - Shared saved queries and connection profiles across CLI and TUI
- **Workspace Restore** - Resume your last reconnectable TUI session on startup
- **Query History** - Persistent history with re-execution
- **Shell Completion** - Bash/Zsh/Fish install plus PowerShell script generation
- **Programmatic Mode** - JSON/NDJSON/CSV/plain output plus streamed query/export paths for scripting and automation
- **Hosted Platform Commands** - Browser login, workspace selection, manifest inspection, and hosted source management
- **Agent Manifest** - Machine-readable command, source, MCP, workflow, and safety metadata
- **Database Doctor** - Redacted connection and metadata diagnostics for support and AI agents
- **Built-in Runbooks** - Repeatable workflows for connection checks, schema audits, and schema diffs
- **Assistant Integration Installer** - Install bundled WhoDB skills, agents, MCP configs, and rule files into local assistant directories
- **MCP Server** - Model Context Protocol server for AI assistants (Claude, Cursor, etc.)

## Installation

### Native Install (Recommended)

**macOS / Linux:**

```bash
curl -fsSL https://raw.githubusercontent.com/clidey/whodb/main/cli/install/install.sh | bash
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/clidey/whodb/main/cli/install/install.ps1 | iex
```

The native installer:
- Detects your OS and architecture
- Downloads the correct binary from GitHub releases
- Installs to `~/.local/bin` (macOS/Linux) or `%LOCALAPPDATA%\WhoDB\bin` (Windows)
- Adds to PATH if needed

> **Linux note:** if the WhoDB desktop snap is installed, it also provides a `whodb` command at `/snap/bin/whodb`. Which one runs depends on your PATH order.

> **Renamed from `whodb-cli`:** the command used to be `whodb-cli`. The installer, Homebrew formula, npm package, and Docker image all still provide a deprecated `whodb-cli` alias that prints a warning and forwards to `whodb`. The alias will be removed in a future release — update any scripts or configs to use `whodb`.

To install a specific version:

```bash
# macOS/Linux
curl -fsSL https://raw.githubusercontent.com/clidey/whodb/main/cli/install/install.sh | bash -s v0.62.0

# Windows
$env:WHODB_VERSION = "v0.62.0"; irm https://raw.githubusercontent.com/clidey/whodb/main/cli/install/install.ps1 | iex
```

### Homebrew (macOS/Linux)

```bash
brew install whodb-cli
```

The formula is named `whodb-cli` (the `whodb` name is used by the desktop app cask), but it installs the `whodb` command.

### npm

```bash
npm install -g @clidey/whodb
```

Or with npx (no install):

```bash
npx @clidey/whodb
```

### From Source

Requires Go 1.27.5+:

```bash
git clone https://github.com/clidey/whodb.git
cd whodb/cli
go build -o whodb .
```

Or using the Makefile:

```bash
cd cli
make build
make install  # installs to /usr/local/bin
```

### Using Docker

```bash
# Build the Docker image (from repo root)
docker build -t whodb-cli:latest -f cli/Dockerfile .

# Or pull pre-built
docker pull clidey/whodb-cli:latest
```

### Verify Installation

```bash
whodb --version
whodb --help
```

## Quick Start

For hosted WhoDB platform login and source management, see
[the hosted platform CLI guide](docs/hosted-platform.md).
For task-oriented MCP catalogs, unattended service-account jobs and security
ledger access, see [platform operations](docs/platform-operations.md).

### 1. Connect to a Database

If you omit required flags, the interactive connection form opens:

```bash
whodb connect
```

#### PostgreSQL

```bash
whodb connect \
  --type postgres \
  --host localhost \
  --port 5432 \
  --user postgres \
  --database mydb \
  --name my-postgres
```

#### PostgreSQL (non-interactive password)

```bash
printf "%s\n" "$PGPASSWORD" | whodb connect \
  --type postgres \
  --host localhost \
  --port 5432 \
  --user postgres \
  --database mydb \
  --name my-postgres \
  --password
```

#### PostgreSQL with SSL

```bash
whodb connect \
  --type postgres \
  --host localhost \
  --port 5432 \
  --user postgres \
  --database mydb \
  --ssl-mode verify-ca \
  --ssl-ca ./ca.pem
```

#### Discovered Cloud Resource

```bash
# Open the TUI form prefilled from discovery
whodb connect --discovered aws-prod-us-west-2/prod-db

# One-shot connect when you already know the missing credentials
whodb connect \
  --discovered aws-prod-us-west-2/prod-db \
  --user postgres \
  --database app
```

#### MySQL

```bash
whodb connect \
  --type mysql \
  --host localhost \
  --port 3306 \
  --user root \
  --database mydb \
  --name my-mysql
```

#### SQLite

```bash
whodb connect \
  --type sqlite \
  --user sqlite \
  --database /path/to/database.db \
  --name my-sqlite
```

#### MongoDB

```bash
whodb connect \
  --type mongodb \
  --host localhost \
  --port 27017 \
  --user admin \
  --database mydb \
  --name my-mongo
```

### 1b. Use Environment Profiles

Commands that accept `--connection` can also use environment profiles, for example `WHODB_POSTGRES='[{"alias":"prod","host":"localhost","user":"user","password":"pass","database":"mydb","port":"5432"}]'` or `WHODB_MYSQL_1='{"alias":"dev","host":"localhost","user":"user","password":"pass","database":"devdb","port":"3306"}'`. Each object supports `alias` (connection name), `host`, `user`, `password`, `database`, `port`, and optional `config` for advanced settings. `port` stays at the root level; the CLI also forwards it as the `Port` advanced key when building plugin credentials, so you do not need to include `Port` in `config`. Advanced `config` keys are plugin-specific; see `core/src/plugins/*/db.go` for the keys that are read.

```bash
# Array format (multiple profiles for a database type)
export WHODB_POSTGRES='[{"alias":"prod","host":"localhost","user":"user","password":"pass","database":"mydb","port":"5432"}]'

# Numbered format (one profile per variable)
export WHODB_MYSQL_1='{"alias":"dev","host":"localhost","user":"user","password":"pass","database":"devdb","port":"3306"}'
```

### 2. Start Interactive Mode

```bash
# Start the database TUI
whodb --tui
```

### 3. Execute a Quick Query

```bash
whodb query "SELECT * FROM users LIMIT 10" --connection my-postgres
```

## Commands

### Root Command (Interactive Mode)

Running `whodb` without arguments starts the interactive TUI.

```bash
whodb [flags]
```

Flags:

- `--debug`: Enable debug mode
- `--no-color`: Disable colored output

### connect

Connect to a database and optionally save the connection. If required flags are missing, the interactive connection form opens.

```bash
whodb connect [flags]
```

Flags:

- `--type`: Database type (postgres, mysql, sqlite, mongodb, redis, clickhouse, elasticsearch, mariadb)
- `--host`: Database host (default: localhost)
- `--port`: Database port (default varies by type)
- `--user`: Username
- `--database`: Database name
- `--schema`: Preferred schema (optional)
- `--name`: Connection name (saves for later use)
- `--password`: Read password from stdin when not using a TTY (pipe a single line)
- `--ssl-mode`: SSL mode for the selected database type
- `--ssl-ca`: Path to a CA certificate PEM file
- `--ssl-cert`: Path to a client certificate PEM file
- `--ssl-key`: Path to a client private key PEM file
- `--ssl-server-name`: Override server name used for SSL hostname verification

On a TTY, you will be prompted for the password with input hidden.

### query

Execute a SQL query directly. Use `-` to read SQL from stdin.

```bash
whodb query "SQL" [flags]
```

Flags:

- `--connection, -c`: Connection name to use (optional with one connection; specify a name in scripts when several are available)
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `ndjson`, `csv`
- `--stream`: Stream result rows incrementally (supported for `plain`, `json`, `ndjson`, and `csv`)
- `--quiet, -q`: Suppress informational messages

`auto` uses table output for terminals and plain output for pipes.
`ndjson` writes one JSON object per result row.

### suggestions

Show backend-generated query suggestions for a connection.

```bash
whodb suggestions --connection my-postgres
whodb suggestions --connection my-postgres --format json
```

Flags:

- `--connection, -c`: Connection name to use
- `--schema, -s`: Schema to use for suggestion generation
- `--format, -f`: Output format: `table`, `plain`, `json`, `ndjson`, `csv`
- `--quiet, -q`: Suppress informational messages

### completion

Generate or install shell completion scripts.

```bash
# Show help
whodb completion

# Print completion script to stdout
whodb completion bash
whodb completion zsh
whodb completion fish
whodb completion powershell

# Install completion (auto-detects shell)
whodb completion install

# Install for specific shell
whodb completion install bash

# Uninstall completion
whodb completion uninstall
```

Install paths (bash/zsh rc files updated automatically):

- Bash: `~/.local/share/bash-completion/completions/whodb`
- Zsh: `~/.zsh/completions/_whodb`
- Fish: `~/.config/fish/completions/whodb.fish`
- PowerShell: Manual install (see `whodb completion powershell`)

## Programmatic Commands

These commands output structured data for scripting, automation, and AI integration.

- Query and list commands such as `query`, `schemas`, `tables`, `columns`, `connections list`, and `history list/search` keep their existing raw JSON array output.
- Action and analysis commands such as `connections add/remove/test`, `history clear`, `audit`, `mock-data`, `diff`, `erd`, `bookmarks save/delete`, and `profiles save/delete` return a JSON envelope with `command`, `success`, and `data` when you pass `--format json`.
- `query --stream` supports `plain`, `json`, `ndjson`, and `csv`. `export --stream` supports CSV only.

### agent schema

Emit a machine-readable manifest of WhoDB's agent-facing surface. The manifest includes source types, connection fields, programmatic commands, MCP tools, platform MCP prompts/resources, safety modes, and built-in workflows.

```bash
whodb agent schema --format json
```

Flags:
- `--format, -f`: Output format: `json`

### doctor

Run redacted connection, schema, and metadata diagnostics for one connection.

```bash
whodb doctor --connection my-postgres
whodb doctor --connection my-postgres --schema public --format json
```

Flags:
- `--connection, -c`: Connection name to inspect
- `--schema, -s`: Schema override for metadata checks
- `--format, -f`: Output format: `table` or `json`
- `--quiet, -q`: Suppress informational messages

### runbooks

List, describe, and run built-in database workflows. Built-in runbooks are intentionally limited to WhoDB operations.

```bash
# List available workflows
whodb runbooks list

# Inspect a workflow
whodb runbooks describe schema-audit

# Show planned steps without executing
whodb runbooks run schema-audit --connection my-postgres --dry-run

# Run a schema audit
whodb runbooks run schema-audit --connection my-postgres --schema public --format json

# Compare two environments
whodb runbooks run schema-diff --from staging --to prod --format json
```

Built-in runbooks:
- `connection-doctor`: Runs the same diagnostics as `doctor`
- `schema-audit`: Loads storage units and runs data-quality checks
- `schema-diff`: Compares schema metadata between two connections

Flags:
- `--format, -f`: Output format: `table` or `json`
- `--quiet, -q`: Suppress informational messages
- `run --connection, -c`: Connection name for `connection-doctor` and `schema-audit`
- `run --schema, -s`: Schema override
- `run --from`: Source connection for `schema-diff`
- `run --to`: Target connection for `schema-diff`
- `run --from-schema`: Source schema override for `schema-diff`
- `run --to-schema`: Target schema override for `schema-diff`
- `run --dry-run`: Show planned steps without executing

### skills

List bundled WhoDB assistant skills and install native assistant integrations.

```bash
# List bundled skills and agents
whodb skills list
whodb skills list --format json

# Install all skills into an explicit skills directory
whodb skills install --target-dir ~/.codex/skills

# Install one skill
whodb skills install query-builder --target-dir ~/.codex/skills

# Install skills and bundled agents for Claude Code
whodb skills install --target claude-code --include-agents

# Install native MCP configuration for an assistant
whodb skills install --target cursor
whodb skills install --target vscode
whodb skills install --target gemini-cli

# Preview files without modifying disk
whodb skills install --target cursor --dry-run
```

Supported targets:

| Target | Files installed |
|--------|-----------------|
| `codex` | Skills under `~/.codex/skills` |
| `claude-code` | Skills under `~/.claude/skills`, plus Markdown agents under `~/.claude/agents` with `--include-agents` |
| `cursor` | `~/.cursor/mcp.json` |
| `vscode` | VS Code user `mcp.json` |
| `github-copilot` | GitHub Copilot CLI `~/.copilot/mcp-config.json` |
| `gemini-cli` | `~/.gemini/extensions/whodb/gemini-extension.json` and `GEMINI.md` |
| `windsurf` | `~/.codeium/mcp_config.json` |
| `opencode` | `~/.config/opencode/opencode.json` with `mcp.whodb` |
| `cline` | Cline MCP settings plus `~/Documents/Cline/Rules/whodb.md` |
| `zed` | `~/.config/zed/settings.json` with `context_servers.whodb` |
| `continue` | `~/.continue/config.yaml` |
| `aider` | `~/.aider.conf.yml` plus `~/.aider/whodb-conventions.md` |

Existing JSON and JSONC configuration files are merged in place and rewritten as formatted JSON.
Before an existing JSON or YAML assistant config is rewritten, the original file is saved beside it as `<filename>.whodb.bak`.
Use `--dry-run` to preview created or updated files and any backup paths without writing changes.

Flags:
- `--format, -f`: Output format: `table` or `json`
- `--quiet, -q`: Suppress informational messages
- `install --target`: Assistant target to install. Supported values are listed above
- `install --target-dir`: Directory where skills should be installed
- `install --agents-dir`: Directory where agents should be installed
- `install --include-agents`: Install bundled Markdown agents as well as skills. With `--target`, this is supported for `claude-code`; use `--agents-dir` for any custom agent destination
- `install --force`: Overwrite existing installed files
- `install --dry-run`: Show files that would be written without modifying disk

### explain

Run `EXPLAIN` using the current database plugin's native explain prefix.

```bash
whodb explain --connection my-postgres "SELECT * FROM users"
whodb explain --connection my-postgres --format json "SELECT * FROM users"
```

Flags:
- `--connection, -c`: Connection name to use
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `ndjson`, `csv`
- `--quiet, -q`: Suppress informational messages

### schemas

List database schemas.

```bash
whodb schemas --connection my-postgres --format json
```

Flags:
- `--connection, -c`: Connection name (optional with one connection; specify a name in scripts when several are available)
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `csv`
- `--quiet, -q`: Suppress informational messages

### tables

List tables in a schema.

```bash
whodb tables --connection my-postgres --schema public --format json
```

Flags:
- `--connection, -c`: Connection name (optional with one connection; specify a name in scripts when several are available)
- `--schema, -s`: Schema name (default varies by database)
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `csv`
- `--quiet, -q`: Suppress informational messages

### columns

Describe table columns.

```bash
whodb columns --connection my-postgres --table users --format json
```

Flags:
- `--connection, -c`: Connection name (optional with one connection; specify a name in scripts when several are available)
- `--table, -t`: Table name (required)
- `--schema, -s`: Schema name
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `csv`
- `--quiet, -q`: Suppress informational messages

### connections

Manage saved connections.

```bash
# List connections
whodb connections list --format json

# Test a connection
whodb connections test my-postgres --format json

# Add a connection
whodb connections add --name prod --type postgres --host db.example.com --port 5432 --user app --database mydb --format json

# Remove a connection
whodb connections remove prod --format json
```

Flags (applies to all subcommands):
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `csv`
- `--quiet, -q`: Suppress informational messages

### cloud

Inspect configured cloud providers and discovered resources.

Cloud provider support follows the shared provider flags:
- `WHODB_ENABLE_AWS_PROVIDER=true`
- `WHODB_ENABLE_AZURE_PROVIDER=true`
- `WHODB_ENABLE_GCP_PROVIDER=true`

```bash
# List configured providers
whodb cloud providers list

# Test or refresh providers
whodb cloud providers test aws-prod-us-west-2
whodb cloud providers refresh --all

# List discovered resources
whodb cloud connections list
whodb cloud connections list --provider aws-prod-us-west-2

# Use a discovered resource in the normal connect/save flows
whodb connect --discovered aws-prod-us-west-2/prod-db
whodb connections add --from-discovered aws-prod-us-west-2/prod-db --user alice --database app
```

### diff

Compare schema metadata between two connections.

By default, `diff` uses each connection's configured schema when one exists.
For database-scoped connections such as MySQL and MariaDB, it uses the
connection's configured database when no schema flag is provided.

```bash
# Compare two connections using their default schemas
whodb diff --from staging --to prod

# Compare the same schema on both sides
whodb diff --from staging --to prod --schema public

# Compare Postgres to MySQL using each connection's configured namespace
whodb diff --from dev-e2e_postgres-1 --to dev-e2e_mysql-1

# Emit machine-readable JSON
whodb diff --from staging --to prod --format json
```

Flags:
- `--from`: Source connection name (required)
- `--to`: Target connection name (required)
- `--schema`: Schema name to compare on both sides
- `--from-schema`: Source schema name
- `--to-schema`: Target schema name
- `--format, -f`: Output format: `table` or `json`
- `--quiet, -q`: Suppress informational messages

### erd

Render the same backend graph metadata used by the TUI ER diagram view.

```bash
whodb erd --connection my-postgres
whodb erd --connection my-postgres --schema public --format json
```

Flags:
- `--connection, -c`: Connection name to use
- `--schema, -s`: Schema name
- `--format, -f`: Output format: `text` or `json`
- `--quiet, -q`: Suppress informational messages

### export

Export table data or query results to file.

```bash
# Export to CSV
whodb export --connection my-postgres --table users --format csv --output users.csv

# Export to Excel
whodb export --connection my-postgres --table orders --format excel --output orders.xlsx

# Export query results
whodb export --connection my-postgres --query "SELECT * FROM users" --output users.csv
```

Flags:
- `--connection, -c`: Connection name (optional with one connection; specify a name in scripts when several are available)
- `--table, -t`: Table name (required unless using `--query`)
- `--query, -Q`: SQL query to export results from (use instead of `--table`)
- `--schema, -s`: Schema name
- `--format, -f`: Export format: `csv` or `excel` (auto-detected from filename if omitted)
- `--output, -o`: Output file path (required)
- `--delimiter, -d`: CSV delimiter (default: comma)
- `--stream`: Stream CSV exports incrementally to the output file
- `--quiet, -q`: Suppress informational messages

### history

Access query history.

```bash
# List recent queries
whodb history list --limit 20 --format json

# Search history
whodb history search "SELECT.*users"

# Clear history
whodb history clear --format json
```

Flags:
- `--limit, -l`: Limit number of results (0 = no limit)
- `--format, -f`: Output format: `auto`, `table`, `plain`, `json`, `csv`
- `--quiet, -q`: Suppress informational messages

### bookmarks

Manage the same saved query bookmarks used by the TUI editor.

```bash
whodb bookmarks list
whodb bookmarks save recent-users "SELECT * FROM users ORDER BY id DESC"
whodb bookmarks load recent-users
whodb bookmarks delete recent-users --format json
```

### profiles

Manage the same saved connection profiles used by the TUI.

```bash
whodb profiles list
whodb profiles save production --connection prod --theme Dracula --page-size 100 --timeout 30
whodb profiles show production --format json
whodb profiles delete production --format json
whodb --profile production
```

## Startup modes

Bare `whodb` shows saved platform login/workspace metadata and next commands;
`whodb status` checks the live login. Use `whodb --tui` for the existing database
terminal UI. Use `whodb status --all` to list saved accounts offline and
`whodb use --host URL` to resume one. Bare `whodb logout` prompts in a terminal.
Scripts must pass `whodb logout --host URL`.

Direct database commands use the sole connection automatically. With several
connections, choose one in the terminal or pass `--connection NAME` in scripts.
Use `whodb --profile NAME` to restore a connection and TUI preferences.

`whodb mcp setup` saves the modules and access settings used by `whodb mcp serve`.
Platform tools are enabled by default. Enable database-only tools or both modules
in setup; every configuration uses the same MCP command. `--database` remains an
advanced override for a database-only process, and `--platform` remains a
compatibility override for platform-only tools. Both modules support stdio and
HTTP transports; database-only does not imply that the database is local.

## Guided MCP setup

Run `whodb mcp setup` once. The wizard lets you choose modules, write access, hosts,
database connections, and optional restrictions. It previews the settings before
saving, offers browser sign-in for platform hosts, and can verify connections.
Existing settings are the defaults when you run the wizard again. You can also
choose an optional default platform workspace using canonical organization and
project IDs. Password entry is hidden and passwords are stored through the existing CLI credential store.

Keep one entry in your MCP client:

```json
{
  "mcpServers": {
    "whodb": {"command": "whodb", "args": ["mcp", "serve"]}
  }
}
```

### Agent-guided setup

**MCP is self-sufficient; skills are optional supplements.** The server supplies
startup instructions, tool descriptions, schemas, workflow guidance, and recovery
steps. If a WhoDB skill is installed, agents may use it as additional guidance;
no essential setup or usage instructions require it.

An agent with MCP access alone can call `whodb_mcp_setup`:

1. `action: "inspect"` returns saved settings, allowed target metadata, choices,
   schema, active process settings, and usage guidance.
2. `action: "preview", patch: {...}` validates changes without saving and returns
   the proposed settings and a confirmation token.
3. After showing the exact preview and obtaining user approval,
   `action: "apply", confirmation_token: "...", approved: true` saves that preview.
   Do not include a patch in apply. Tokens expire after five minutes, are consumed
   by apply, and are replaced by a newer preview. Changed saved settings invalidate
   the preview.
4. Restart the MCP connection after changes, then `action: "verify"` checks active
   host logins, workspaces, and database connections. Until restart, verification
   uses the original process settings.

The setup tool manages local MCP configuration, including access restrictions;
it always requires preview approval to save, even in allow-write mode. It follows
normal tool filters: include `whodb_mcp_setup` when using an explicit enabled-tool
list, or disable it to keep configuration management outside the agent. Changes
never relax the current process's controls. Startup flags still override saved
settings after restart. Browser sign-in and credential entry remain user actions;
agents can relay the required commands without needing shell access.

Agents with shell access can also use the non-interactive JSON commands:

```bash
whodb mcp setup inspect
whodb mcp setup validate --file setup.json
# After the user approves the proposed settings:
whodb mcp setup apply --file setup.json --yes
whodb mcp setup verify
```

`inspect` returns current settings, available target metadata, tool choices and a
settings schema. `validate` previews the merged settings without saving. `apply`
requires `--yes` and reports whether a restart is needed. `verify` checks the
configured host logins and database connections, reporting each failure and next
command. Authentication is separate: use `whodb login --host <url>` for browser
sign-in. Agents must not request passwords or tokens in chat or setup JSON.

Example `setup.json` enabling both modules with production read-only:

```json
{
  "modules": ["platform", "database"],
  "write_mode": "confirm",
  "platform_policy": {
    "allowed_hosts": ["https://uat.whodb.com", "https://app.whodb.com"],
    "read_only_hosts": ["https://app.whodb.com"]
  },
  "allowed_connections": ["development"]
}
```

Settings patches preserve omitted fields; arrays replace existing arrays. Use
`[]` to clear a tool/connection allowlist and `"platform_policy": null` to clear
platform restrictions. The empty allowlists mean unrestricted access. Unknown
fields are rejected. Settings are saved in the `mcp` section of WhoDB's existing
configuration file; applying a settings patch does not rewrite the credential or
connection section. Use `--file -` to supply a patch on stdin.

Restart an existing MCP connection after changing modules or access settings.
An optional `default_workspace` uses `{host, org, project}` with canonical IDs.
Explicit process flags or session environment variables replace that saved
default target; calls with `workspace` still override it. Platform policies apply
to platform tools; database tools use `allowed_connections` and the shared
`write_mode`.

Host/project targeting remains per-call: platform tools accept `workspace`,
database-only tools accept `connection`. You do not need another MCP entry or a
restart to target a different saved host/project. Read `whodb://mcp/configuration`
for the running server's active modules and restrictions. Explicit startup flags
override saved settings for that process without saving those overrides.

To keep one chat on one host (for example UAT in one Claude Code or Codex window
and production in another) without separate MCP entries, the agent calls
`whodb_platform_session_use` with `workspace {host, org, project}` once. That
default applies to later calls in that MCP session only, is never written to
disk, and is removed with `whodb_platform_session_clear`.
`whodb_platform_status` shows it as `session_scope`. Resolution order for a call
without `workspace`: session default, then process flags/environment, then the
saved CLI default. `whodb use` changes the saved default for every session, so
it is the wrong tool for switching a single chat.

## MCP Server

WhoDB can run as an MCP (Model Context Protocol) server, enabling AI assistants like Claude, Cursor, and others to query your databases.

### Access modes

The default supports reads and writes, with confirmation required before writes
execute. Platform tools always enforce the signed-in user's platform permissions.
For direct database tools, access is limited by the configured database account's
privileges; platform permissions do not apply to those connections.

- Default (`whodb mcp serve`): reads and confirmed writes.
- `--write-mode read-only`: restrict operations to reads.
- `--safe-mode`: read-only with strict security checks.
- `--write-mode allow`: execute writes without the MCP confirmation step, for trusted
  automation. Database and platform permissions still apply.

Saved setup settings can select a different default. Inspect them with
`whodb mcp setup inspect`; restart the MCP connection after changing access modes.

### Start the MCP Server

```bash
# Default: stdio transport (for Claude Desktop, Claude Code, etc.)
whodb mcp serve

# HTTP transport (for cloud deployments, Docker, Kubernetes)
whodb mcp serve --transport=http --port=3000
```

The platform module exposes `whodb_platform_*` tools. Enable the database module
in `whodb mcp setup` to expose the following tools in the same server:

| Tool | Description |
|------|-------------|
| `whodb_connections` | List available database connections |
| `whodb_schemas` | List schemas in a database (set `include_tables` for tables too) |
| `whodb_tables` | List tables in a schema (set `include_columns` for column details too) |
| `whodb_columns` | Describe table columns |
| `whodb_query` | Execute SQL queries (results include `column_types`) |
| `whodb_confirm` | Confirm pending write operations (only when confirm-writes is enabled) |
| `whodb_pending` | List pending write confirmations (only when confirm-writes is enabled) |
| `whodb_explain` | Run database-native `EXPLAIN` for a SQL query |
| `whodb_diff` | Compare schema metadata between two connections |
| `whodb_erd` | Inspect backend graph/ERD metadata |
| `whodb_audit` | Run data quality audits for a schema or table |
| `whodb_suggestions` | Get backend-generated starter queries |

Without saved settings, only the platform module is enabled. Setup can enable
either module or both together.
`--tools` and `--disable-tools` work in both modes. Platform mode uses full
`whodb_platform_*` names; database-only mode uses short names such as `query`.

### Platform access policy and tool selection

Save `platform_policy` through setup to restrict access independently of saved
logins. The advanced `--platform-policy policy.json` flag overrides that policy
for one process. For example, allow two hosts but keep production read-only:

```json
{
  "allowed_hosts": ["https://uat.whodb.com", "https://app.whodb.com"],
  "read_only_hosts": ["https://app.whodb.com"]
}
```

```bash
whodb mcp serve --platform-policy policy.json
whodb mcp serve --tools whodb_platform_hosts,whodb_platform_workspace_resolve,whodb_platform_sources
whodb mcp serve --disable-tools whodb_platform_source_delete,whodb_platform_delete
```

For project restrictions, add `allowed_workspaces` or `read_only_workspaces`:

```json
{
  "allowed_workspaces": [
    {"host": "https://uat.whodb.com", "org": "<org-id>", "project": "<project-id>"},
    {"host": "https://app.whodb.com", "org": "<org-id>", "project": "<project-id>"}
  ],
  "read_only_workspaces": [
    {"host": "https://app.whodb.com", "org": "<org-id>", "project": "<project-id>"}
  ]
}
```

Policy workspace entries require canonical organization and project IDs, not
names or slugs. Tool calls can still resolve names through `workspace`.
When a policy is configured, include matching `workspace.org` and
`workspace.project` when using tools with top-level `org` or `project` arguments. Host and workspace allowlists intersect; omitted or
empty allowlists impose no restriction. Read-only rules override `--write-mode allow`
and also apply when confirming an earlier preview. Global `--write-mode read-only` remains
stricter than any per-target setting. Discovery lists omit disallowed targets.
The policy is loaded at startup; restart MCP after changing it.

Tool disabling takes precedence over enabling. Unknown platform tool names are
rejected at startup. Include `whodb_platform_confirm` and `whodb_platform_pending`
when selecting tools that need write confirmation. Tool filtering controls tool
availability; generic write tools can support overlapping operations. Use
read-only policies to block all writes to a target. Platform authorization still
applies to every request.

`whodb://platform/schema` reports the active access policy and enabled tools.
Failed operations set MCP `isError` while preserving structured error details,
request IDs, scope, and recovery guidance when supplied by the handler.

### Per-call workspace targeting

`whodb mcp serve` exposes hosted platform tools. Sign in to each required host with
`whodb login --host <url>`. Start with `whodb_platform_hosts` to discover saved
hosts and accounts, then `whodb_platform_orgs` with `workspace: {host}` and
`whodb_platform_projects` with `workspace: {host, org}`.

Resolve the intended target with `whodb_platform_workspace_resolve`. Pass an
explicit `workspace: {host, org, project}` on subsequent tools when working across
UAT, production, or projects. Targets apply to one call, including parallel calls,
and never change saved defaults. Check the returned `scope`. Do not run `whodb use`
to switch another session's defaults. Omitted targets use process overrides, then
saved defaults. Read `whodb://platform/schema` for operations and payloads.

Writes return a preview bound to its host, account, organization, and project.
Confirm only after approval of that exact preview. Changing defaults does not
redirect a pending confirmation. Persisted workflow plans from before account
binding must be recreated before applying them. Ask for `whodb login --host <url>` when a host
needs authentication; no separate login is needed per project.

Example arguments for `whodb_platform_sources`:

```json
{"workspace":{"host":"https://uat.whodb.com","org":"acme","project":"analytics"}}
```

An explicit host uses that host's saved defaults. An explicit organization clears
any inherited project; project-scoped operations then require a project. Invalid
or ambiguous selectors fail instead of using another workspace. Host discovery
reads local metadata; it does not claim the saved login is still valid.

Hosted setup:

```bash
# Sign in to app.whodb.com
whodb login

# Optional: save a default for calls without an explicit workspace
whodb use --org <org> --project <project>

# Start stdio MCP for your MCP client
whodb mcp serve

# Read-only hosted platform MCP
whodb mcp serve --write-mode read-only

# Hosted writes without confirmation; use only for trusted automation
whodb mcp serve --write-mode allow
```

To capture an actual rendered app with its current data, use the app commands
or the `whodb_platform_app_views` and `whodb_platform_app_screenshot` MCP tools.
The MCP screenshot tool returns WebP image content directly to the model. Both
paths use the selected hosted workspace and are available in read-only mode.

```bash
whodb apps views "Clidey Sales" --org clidey-erp --project erp-demo --env dev
whodb apps screenshot "Clidey Sales" --org clidey-erp --project erp-demo \
  --env dev --tab Catalog --output sales-catalog.webp
whodb apps setup-capture
# Or install the optional browser on demand when taking a screenshot:
whodb apps screenshot "Clidey Sales" --install --org clidey-erp --project erp-demo
```

For a specific page or interactive state, list pages first, then pass `--page`.
Use `--click` for a visible app control, or `--actions` for an ordered sequence.
Selectors are Playwright selectors inside the app frame. Each action selector
must match one element; scope repeated text to a node or table row. `--js` evaluates a
JavaScript expression or IIFE in that frame after the actions; `--script-file`
reads the expression from a file. JSON output includes the screenshot path,
visible text, browser console errors, page errors, failed requests, HTTP error
responses, and the JavaScript result.
For content loaded after mount, include a `wait_for` action on an expected row
or control so the screenshot captures the loaded state.
An assertion in `--js` can throw an error. The command still saves the screenshot
and JSON diagnostics, sets `checks_passed` to `false`, and exits nonzero.
`checks_passed` confirms that actions ran and explicit `wait_for` or JavaScript
assertions passed; a click alone does not prove the app reached an intended view.

```bash
whodb apps views "Clidey Sales" --org clidey-erp --project erp-demo --env dev
whodb apps screenshot "Clidey Sales" --org clidey-erp --project erp-demo \
  --env dev --page main --click 'text=Orders' \
  --js '(() => ({ rows: document.querySelectorAll("tr").length }))()' \
  --output sales-orders.webp --format json

# Capture the same app with mobile viewport and touch behavior.
whodb apps screenshot "Clidey Sales" --mobile --org clidey-erp --project erp-demo \
  --output sales-orders-mobile.webp

# Capture a tablet in landscape orientation.
whodb apps screenshot "Clidey Sales" --tablet --orientation landscape \
  --org clidey-erp --project erp-demo --output sales-orders-tablet.webp
```

The MCP screenshot tool accepts the same `page`, `tab`, `actions`, `script`, `mobile`, `tablet`, and `orientation`
inputs, so an agent can click, fill, press, wait for a selector, or inspect DOM
state without creating a Playwright script. For example, use an action
`{"kind":"click","selector":"text=Orders"}` followed by a script
`"(() => document.querySelectorAll('tr').length)()"`.
Set `trace: true` to request an interaction trace from a compatible hosted runtime.

App capture needs Node.js and npm. `setup-capture` installs Playwright and
Chromium in the user's cache; `--install` does the same before capturing.
Without them, the command and MCP tool return setup instructions. Existing
Playwright installations in the WhoDB source checkout work without setup.
`apps screenshot` and the MCP screenshot tool only allow hosted GraphQL reads
by default. Use `--allow-writes` for a function call or another mutation.
`apps dev` and `apps verify` have their own write setting, described below.
Captures never upload or publish the image.
Inspect sample data and loading states before using a capture as product media.

### Build an app from a local folder

An app folder contains `app.json`, `pages/<page>/tree.json`, page scripts and
state, and optional `shared/` files. `app.json` declares `name`, `defaultPage`,
and optional `ontologies`, `readOnlyOntologies`, and `functions` arrays. Resource
entries use the ontology API name or function name; the CLI resolves them to IDs
in the selected project. App scripts use the normal `ctx.whodb` browser API for
ontology and function calls.

```bash
whodb apps init ./orders --name Orders
whodb apps check ./orders --format json

# Or start from an existing hosted app's draft files and bindings.
whodb apps init ./existing-orders --from <app-id-or-name> --org <org> --project <project>

# Create the hosted app identity and bind its resources without promoting it.
whodb apps publish ./orders --draft --org <org> --project <project>

# Files are read from disk on each reload; edits are not uploaded.
whodb apps dev ./orders --org <org> --project <project>

# Replay the generated scenario, save a WebP, and return a JSON flow trace.
whodb apps verify ./orders --scenario ./orders/scenarios/smoke.json \
  --output /tmp/orders.webp --format json --org <org> --project <project>

# Replay the same flow at a phone viewport.
whodb apps verify ./orders --mobile --scenario ./orders/scenarios/smoke.json \
  --output /tmp/orders-mobile.webp --format json --org <org> --project <project>

# Replay at the default tablet viewport.
whodb apps verify ./orders --tablet --scenario ./orders/scenarios/smoke.json \
  --output /tmp/orders-tablet.webp --format json --org <org> --project <project>

# Sync changed and deleted files, then promote the resulting app version.
whodb apps publish ./orders --message "Orders v1" --org <org> --project <project>
```

`apps check` validates file structure and handler references; it does not render
the app or verify scroll behavior.
`apps dev` and `apps verify` use the hosted app runner and its existing resource
permissions while replacing app files with the local folder in the browser.
For a desktop app with a sidebar that should stay visible, make the main pane
the scroll container: set the root `Row` to viewport height with hidden overflow,
the sidebar to full height with auto overflow, and the main `Col` to full height
with `minH: 0` and auto overflow. Test a page longer than the viewport by
scrolling the main pane; a full-height root with overflowing content makes a
sticky sidebar move with the outer app viewport.
`apps init --from` creates a new local folder from the selected app's readable
draft files, preserving existing `app.json` settings and writing resource names
for version control. It refuses to overwrite an existing folder. The hosted app
is unchanged; pass its ID with `--app` to `apps dev`, `apps verify`, or
`apps publish` if you rename the local app.

`apps dev` and `apps verify` require an app in the selected project with the same resource bindings as
`app.json`. Use `--app <id-or-name>` when the hosted name differs. Both commands
allow app actions to write to the selected project's data by default; pass
`--allow-writes=false` only when the preview needs GraphQL queries and no
function calls. Every `ctx.whodb.call()` uses a GraphQL mutation, including
reporting functions, and is blocked by that flag. Local app files are overlaid
in the browser, while ontology and function calls still use the selected hosted
project. Select an isolated development project for workflow tests, and keep
`--host`, `--org`, and `--project` aligned with the MCP workspace you inspected.
MCP read-only mode does not change the CLI preview's write setting. Both CLI
commands require Node.js and the optional capture browser (`apps setup-capture`
or `--install`).
`--mobile` on `apps screenshot` or `apps verify` uses a 390x844 viewport with
mobile and touch emulation. Pass `--width` and `--height` with it to test another
phone size. `--tablet` uses an 820x1180 touch viewport. Add `--orientation
landscape` to rotate either device preset; explicit `--width` and `--height`
can set another size. Default filenames include `-landscape` when applicable.
When testing a locally built app runtime, pass the directory containing
`sandbox.html`, `sandbox-kernel.js`, and `sandbox-kernel.css` with `--kernel-dir`
or `WHODB_APP_KERNEL_DIR`. Flow tracing requires a compatible runtime;
`apps dev` can use the hosted runtime for visual preview.

A scenario is JSON with an `actions` array. It accepts `click`, `fill`, `press`,
`wait_for`, `wait`, `expect_text`, and `expect_not_text` actions. Selectors run
inside the app frame; stable node IDs can be selected with
`[data-node-id='save-button']`. For text repeated in multiple tables, scope the
selector to a table, such as `[data-node-id='attention-table'] tbody tr:first-child`.
An empty `value` on `fill` clears an input. `apps verify` waits for handlers and bridge calls
to settle, then outputs visible text, browser diagnostics, and a trace of
handlers, state writes, navigation, and WhoDB calls. It exits nonzero on a failed
assertion or runtime error. `apps publish --dry-run` reports file changes without
writing them. File writes update the draft one at a time; an interrupted sync
can be completed by rerunning the command. Published file content changes only
after promotion; changes to the app's resource bindings take effect when the
draft metadata is updated.

MCP clients can read `whodb://platform/app-workflow` or request the
`whodb_platform_build_app_workflow` prompt for the app build sequence. The prompt
guides the agent through a brief-specific visual plan, real data and SDK contracts,
working interactions, and screenshot critique across viewports. MCP prompts are
client-requested; the server instructions point app-building agents to this prompt.
The `whodb_platform_workflow_recipe` tool also returns an app-specific plan. Hosted
MCP tools can inspect and edit hosted draft files and capture hosted views.
`whodb_platform_app_screenshot` accepts `trace: true` on runtimes that support
interaction tracing. `whodb_platform_app_components`,
`whodb_platform_app_component`, `whodb_platform_app_sdks`, and
`whodb_platform_app_sdk` read the same reference material as the in-app builder
when the hosted platform advertises that capability.
`whodb_platform_app_logic_graph` runs the builder's interaction and function
contract audit on an authorized hosted draft. A
client needs local filesystem and CLI access to use `apps init`, `apps dev`,
`apps verify`, and `apps publish` against a version-controlled folder.

Local or staging setup:

```bash
whodb login --host http://localhost:8080
whodb use --host http://localhost:8080 --org <org> --project <project>
whodb mcp serve
```

Recommended MCP client behavior:

1. Read `whodb://platform/tool-guide` to understand the active platform MCP
   mode, available tool categories, field projection guidance, and write
   behavior.
2. Call `whodb_platform_status` before project-scoped reads or writes.
3. Use `fields` on hosted read tools whenever supported. Start narrow, for
   example `["id", "name", "type"]`, and request heavier fields only when
   needed.
4. For writes in default mode, explain `confirmation_preview` to the user and
   call `whodb_platform_confirm` only after the user approves that exact
   preview.
5. In `--write-mode allow`, hosted writes execute immediately, so ask the user before
   calling the mutating tool itself.

Most hosted read tools accept a `fields` array. Agents should request only the
fields needed for the current answer, for example `["id", "name"]`, then call
again with additional fields only when needed. Backend permissions still decide
what the signed-in user can see or change.

Platform mode uses the same permission modes as local MCP. By default, hosted
create, update, delete, and action tools return confirmation tokens and do not
execute until approved with `whodb_platform_confirm`. `--write-mode read-only` and
`--safe-mode` hide hosted write tools entirely. `--write-mode allow` executes hosted
writes immediately without confirmation.

| Tool | Description |
|------|-------------|
| `whodb_platform_status` | Show hosted login and selected workspace |
| `whodb_platform_orgs` | List hosted organizations visible to the signed-in user |
| `whodb_platform_projects` | List hosted projects for an organization |
| `whodb_platform_sources` | List hosted sources in the selected project |
| `whodb_platform_source_types` | List hosted source types available for creation |
| `whodb_platform_source_fields` | List connection fields for one hosted source type |
| `whodb_platform_source_objects` | Browse hosted source objects |
| `whodb_platform_source_columns` | Inspect hosted source object columns |
| `whodb_platform_source_rows` | Preview hosted source object rows |
| `whodb_platform_source_constraints` | Inspect editable source field constraints |
| `whodb_platform_source_content` | Read hosted source object content when supported |
| `whodb_platform_source_config` | Inspect redacted hosted source config |
| `whodb_platform_source_test` | Test saved or draft hosted source connections |
| `whodb_platform_secrets` | List secret metadata without secret values |
| `whodb_platform_ai_providers` | List hosted AI provider metadata without API keys |
| `whodb_platform_ai_provider_models` | List models for one hosted AI provider |
| `whodb_platform_ontologies` | List hosted ontology object types |
| `whodb_platform_ontology` | Inspect one hosted ontology object type |
| `whodb_platform_ontology_fast_lookups` | List saved fast lookups for one ontology |
| `whodb_platform_ontology_fast_lookup_suggestions` | List suggested fast lookups |
| `whodb_platform_ontology_rows` | Preview rows for one ontology |
| `whodb_platform_ontology_follow_link` | Follow one ontology link from a row |
| `whodb_platform_ontology_describe` | Describe ontologies, fields and relationships in text and structure |
| `whodb_platform_ontology_query` | Filter, search, join, group and compute metrics over ontology rows (bounded scan) |
| `whodb_platform_ontology_aggregate` | Exact SQL COUNT/SUM/AVG/MIN/MAX over one ontology, grouped and filtered |
| `whodb_platform_ontology_stats` | Min, max, total and non-null counts for one property |
| `whodb_platform_ontology_similar` | Similarity search over an ontology with embeddings enabled |
| `whodb_platform_ontology_embedding_jobs` | Embedding backfill job status for one ontology |
| `whodb_platform_ontology_record_capabilities` | Readable/writable properties and allowed behavior actions for a record |
| `whodb_platform_ontology_action_preview` | Preview a behavior action without executing it |
| `whodb_platform_ontology_action_executions` | Behavior action execution history for a record |
| `whodb_platform_shared_ontologies` | Ontologies the project shares with other projects |
| `whodb_platform_discover_shared_ontologies` | Shared ontologies the project may reference |
| `whodb_platform_ontology_references` | Shared ontologies referenced by the project |
| `whodb_platform_ontology_reference_impact` | Dependents of one ontology reference |
| `whodb_platform_transform_preview` | Run a transform graph without saving it. Executes its script, AI and function nodes, so it needs write access |
| `whodb_platform_service_accounts` | Service accounts and key metadata (no secrets) |
| `whodb_platform_org_backup_status` | Organization backup jobs and permitted settings |
| `whodb_platform_org_backup_scope` | Content and dependencies a backup selection covers (owner only) |
| `whodb_platform_org_backup_notifications` | Backup failure notices addressed to the caller |
| `whodb_platform_lineage_providers` | OpenLineage providers for the project |
| `whodb_platform_user_owned_resources` | Resources owned by one member |
| `whodb_platform_user_resource_access` | Resources one member can access and why |
| `whodb_platform_share_dependents` | Resources that must be shared alongside a resource |
| `whodb_platform_org_package_installations` | Package installations across the organization |
| `whodb_platform_app_page_files` | Generated files for one app page |
| `whodb_platform_datasets` | List hosted datasets |
| `whodb_platform_dataset` | Inspect one hosted dataset |
| `whodb_platform_dataset_rows` | Preview hosted dataset rows |
| `whodb_platform_lineage` | Inspect lineage around one root node |
| `whodb_platform_lineage_neighbors` | Inspect immediate lineage neighbors |
| `whodb_platform_project_lineage` | Inspect project-level lineage |
| `whodb_platform_transforms` | List hosted transforms |
| `whodb_platform_transform_runs` | List recent runs for one transform |
| `whodb_platform_functions` | List hosted ontology functions |
| `whodb_platform_function` | Inspect one hosted ontology function |
| `whodb_platform_files` | List hosted project folders and files |
| `whodb_platform_file_preview` | Preview one hosted project file |
| `whodb_platform_file_search` | Search hosted project files |
| `whodb_platform_tabular_files` | List tabular hosted project files |
| `whodb_platform_storage_usage` | Show project storage usage in bytes |
| `whodb_platform_source_create` | Prepare hosted source creation for `whodb_platform_confirm` |
| `whodb_platform_source_update` | Prepare hosted source updates for `whodb_platform_confirm` |
| `whodb_platform_source_delete` | Prepare hosted source deletion for `whodb_platform_confirm` |
| `whodb_platform_create` | Prepare generic hosted resource creation |
| `whodb_platform_update` | Prepare generic hosted resource updates |
| `whodb_platform_delete` | Prepare generic hosted resource deletion |
| `whodb_platform_add_ontology_records` | Add many ontology rows at once with an idempotency key |
| `whodb_platform_action` | Prepare generic hosted actions such as upload, move, run, cancel_run, deploy, restore, purge, share, reembed, service account and package actions |
| `whodb_platform_pending` | List pending hosted platform confirmations |
| `whodb_platform_confirm` | Confirm pending hosted platform writes after user approval |

Hosted create, update, delete, and action tools return confirmation tokens by
default and do not execute until approved with `whodb_platform_confirm`. Use
`whodb_platform_pending` to recover active confirmation tokens. Agents should
explain the returned `confirmation_preview` to the user before confirming,
especially for delete, deploy, move, and source/object changes.

#### Answering data questions

Agents answer questions about ontology data without paging through rows:

1. `whodb_platform_ontology_describe` to learn entity and property names.
2. `whodb_platform_ontology_stats` to profile the properties involved.
3. `whodb_platform_ontology_aggregate` for exact totals and group-bys, or
   `whodb_platform_ontology_query` for filtered rows, free-text search, joins
   and in-memory metrics. The query scans at most `scan_limit` rows (default
   1000, max 5000) before filtering, so prefer the aggregate for large entities.
4. `whodb_platform_ontology_rows` or `whodb_platform_ontology_follow_link` to
   drill into the rows behind a number.

Every ontology read tool accepts the same `where` object: `{prop: value}`,
`{prop: {op: value}}` and `_and` / `_or` lists with operators `eq`, `neq`,
`gt`, `gte`, `lt`, `lte`, `contains`, `icontains`, `startswith`, `in`, `nin`,
`between` and `isnull`. The aggregate, stats and similarity tools translate it
to the platform `WhereCondition` for you; a raw `WhereCondition` object is still
accepted. Organization-scoped actions default `orgId` to the selected
organization, so it only needs to be passed when targeting another organization.

#### Bulk inserts, run control, restore and purge

- `whodb_platform_add_ontology_records` inserts many rows in one confirmation
  and accepts an `idempotency_key` so a retried call never duplicates rows.
- `whodb_platform_action` with resource `function_run` and action `cancel`,
  resource `transform` and action `cancel_run`, or resource `app` and action
  `cancel_generation` stops work that is still running.
- `whodb_platform_restore` now covers `project`, `file` and `folder`; the
  matching `purge` actions permanently delete soft-deleted resources, and
  `purge_data` on an `ontology` or `dataset` empties it while keeping the
  definition.
- Service accounts are managed through `whodb_platform_action` on the
  `organization` resource: `create_service_account`,
  `create_service_account_key` (the `rawKey` is returned once),
  `revoke_service_account_key` and `delete_service_account`.
- Ontologies are shared with `share` / `unshare` actions and consumed from
  another project through the `ontology_reference` resource.

The same capabilities are available from the CLI: `whodb ontologies
query|aggregate|stats|explain|similar`, `whodb ontologies records add-many`,
`whodb functions runs cancel`, `whodb transforms runs cancel`, `whodb projects
restore|purge`, `whodb service-accounts ...`, and generically `whodb resources
action <resource> <action>` or `whodb resources query <Operation>`.

Security model:

- The hosted platform remains the authorization boundary. The CLI sends the
  signed-in user's token and selected workspace; the backend still decides what
  that user may read or mutate.
- Workspace IDs are selectors, not proof of access. Pending confirmations store
  the host, organization, and project and re-check them before execution.
- Source config reads return redacted values, secret listing tools return
  metadata only, and confirmation previews include changed field names rather
  than credential values.

For source creation, agents should call `whodb_platform_source_types` and
`whodb_platform_source_fields` first so they use backend-published source type
ids and field names.

If no workspace is selected yet, agents should discover saved hosts with
`whodb_platform_hosts`, then call `whodb_platform_orgs` with `workspace: {host}`
and `whodb_platform_projects` with `workspace: {host, org}`. Resolve the chosen
target with `whodb_platform_workspace_resolve` and pass its canonical IDs in
`workspace` on subsequent calls. `whodb use` is optional for saving a default.
For single-workspace accounts, hosted `login` or `status` can select the only
organization/project automatically and report what was selected.

Example hosted platform MCP config:

```json
{
  "mcpServers": {
    "whodb-platform": {
      "command": "whodb",
      "args": ["mcp", "serve"]
    }
  }
}
```

For read-only access, save `{"write_mode":"read-only"}` through setup. The MCP
client entry remains the same:

```json
{
  "mcpServers": {
    "whodb-platform-readonly": {
      "command": "whodb",
      "args": ["mcp", "serve"]
    }
  }
}
```

Example local or staging platform MCP config:

```json
{
  "mcpServers": {
    "whodb-platform-local": {
      "command": "whodb",
      "args": ["mcp", "serve"]
    }
  }
}
```

One MCP server can use multiple saved host logins. Sign in to each host with
`whodb login --host <url>`, then pass `workspace: {host, org, project}` per tool
call to target local, UAT, or production workspaces without restarting the MCP
server or changing saved defaults. Without an explicit target, the server uses
its process overrides and then saved defaults.

Database-only MCP exposes these resources:

| Resource | Description |
|----------|-------------|
| `whodb://connections` | Available connection names |
| `whodb://agent/schema` | Machine-readable WhoDB agent capability manifest |

Platform MCP exposes these resources instead:

| Resource | Description |
|----------|-------------|
| `whodb://platform/schema` | Machine-readable platform MCP contract, enabled tools, platform prompts, and platform resources |
| `whodb://platform/workspace` | Current hosted login and selected workspace metadata |
| `whodb://platform/tool-guide` | Platform tool categories, recommended usage, field projection guidance, and write behavior |

The same metadata is available from `whodb agent schema --format json`.
Its `platform_mcp` section describes the default platform mode, default host,
login/workspace requirements, field projection support, platform-only tool
prefix, platform prompts/resources, and write behavior for confirm, read-only,
safe, and allow-write modes.

Write operations require confirmation by default. Use `--write-mode allow` to disable confirmations, or `--write-mode read-only` to block writes entirely.

#### Upload review and confirmation limitations

For file uploads, the write plan, confirmation preview, and pending-action list
show the full absolute source path, destination host and project, and folder ID
(`null` means the project root). The summary quotes the path and escapes control
characters. Relative paths are resolved against the MCP server's working
directory when the action is prepared; confirmation uses that stored absolute
path. A literal `~` is not expanded to the user's home directory.

The CLI reads file contents only when the upload executes. The preview approves
a path, not an immutable file snapshot: replacing the file or changing a symlink
before execution can change the uploaded contents. This flow does not sandbox
local file access; the CLI can read files permitted by its operating-system
identity.

**A confirmation token does not independently prove human approval.** The model
receives the token and can call `whodb_platform_confirm`. The assistant is
instructed to ask the user first, but an independent approval guarantee requires
the MCP host or another trusted interaction outside the model's control to
enforce that approval. Clear previews support informed review; they do not
prevent a malicious or prompt-injected model from calling available tools.
Use `--write-mode read-only` or `--safe-mode` to hide hosted write tools when writes are not
needed. `--write-mode allow` executes uploads without the CLI confirmation step.

Upload source paths are intentionally visible to the MCP client for review.
They are excluded from WhoDB upload telemetry; client-side logging and retention
are controlled by the MCP host. Other sensitive fields remain redacted, and
persisted workflow payloads still reject local file paths.

#### Organization backups

Organization backups are encrypted recovery archives of WhoDB-owned organization content. They
need a signed-in owner or admin; service accounts are refused. Commands print JSON and take
`--host` and `--org`.

```bash
whodb backups status --org my-org
whodb backups scope --org my-org --selection-file selection.json
whodb backups create --org my-org
whodb backups key generate --org my-org --out ./recovery-key.txt
whodb backups key confirm --org my-org --id <key-id>
whodb backups policy set --org my-org --file policy.json
whodb backups download --org my-org --id <backup-id> --out ./backup.age
whodb backups upload --org my-org --file ./backup.age --retention-days 30
whodb backups restore preview --org my-org --id <backup-id> --key-file ./recovery-key.txt --mode copy
whodb backups restore start --org my-org --id <restore-id> --digest <preview-digest> --yes
```

MCP has `whodb_platform_org_backup_status`, `_scope` and `_notifications` for reads and
`_create` and `_policy_set` as confirmed writes. Recovery keys, archive transfer and restore are
CLI and web UI only, so recovery material never enters a tool conversation.

### Transport Modes

**stdio (default)** - For local CLI integration with Claude Desktop, Claude Code, etc.

```bash
whodb mcp serve
```

**HTTP** - For cloud deployments, Docker, Kubernetes, or shared access.

```bash
whodb mcp serve --transport=http --listen=0.0.0.0 --port=8080
```

HTTP mode exposes:
- `/mcp` - MCP endpoint (streaming HTTP)
- `/health` - Health check endpoint

### Security Modes

| Mode | Flag | Description |
|------|------|-------------|
| Confirm-writes | *(default)* | Write operations require user approval |
| Safe mode | `--safe-mode` | Read-only + strict security (for demos/playgrounds) |
| Read-only | `--write-mode read-only` | Blocks all write operations |
| Allow-write | `--write-mode allow` | Full write access without confirmation |

### MCP Flags

**Security:**
- `--safe-mode`: Read-only + strict security (for demos/playgrounds)
- `--write-mode read-only`: Block all write operations
- `--write-mode allow`: Allow writes without confirmation (use with caution)
- `--allow-drop`: Allow DROP/TRUNCATE when running with `--write-mode allow`
- `--security`: Validation level (`strict`, `standard`, `minimal`)

**Query Limits:**
- `--timeout`: Query timeout (default 30s)
- `--max-rows`: Limit rows returned per query (0 = unlimited)
- `--allow-multi-statement`: Allow multiple SQL statements in one query

**Transport:**
- `--transport`: `stdio` (default) or `http`
- `--listen`: Bind address (default: localhost)
- `--port`: Listen port (default: 3000)

**Connection Scoping:**
- `--allowed-connections`: Comma-separated list of connections to allow (restricts access)
- `--default-connection`: Default connection when not specified (does not restrict access)

**Hosted Platform:**
- `--database`: Expose database-only MCP tools instead of platform tools.
- `--platform`: Compatibility alias for the default; prints a notice to stderr.

```bash
# Restrict AI to specific connections only
whodb mcp serve --database --allowed-connections prod,staging

# Set default without restricting access
whodb mcp serve --database --default-connection prod

# Combine: restrict to prod/staging, default to staging
whodb mcp serve --database --allowed-connections prod,staging --default-connection staging
```

When `--allowed-connections` is set:
- `whodb_connections` only shows allowed connections
- Queries to other connections are rejected
- First allowed connection becomes the default (unless `--default-connection` is set)

### Configure Connections

The MCP server uses the same connection sources as the CLI:

**Option 1: Environment Profiles** (recommended for production)

Use env profiles like `WHODB_POSTGRES='[{"alias":"prod","host":"host","user":"user","password":"pass","database":"dbname","port":"5432"}]'` or `WHODB_MYSQL_1='{"alias":"staging","host":"host","user":"user","password":"pass","database":"dbname","port":"3306"}'`. Each object supports `alias` (connection name), `host`, `user`, `password`, `database`, `port`, and optional `config`.

Use the JSON formats shown above. `alias` sets the connection name used in MCP tools.

```bash
# Array format
export WHODB_POSTGRES='[{"alias":"prod","host":"host","user":"user","password":"pass","database":"dbname","port":"5432"}]'

# Numbered format (one profile per variable)
export WHODB_MYSQL_1='{"alias":"staging","host":"host","user":"user","password":"pass","database":"dbname","port":"3306"}'
```

If `alias` is omitted, the CLI assigns a name like `postgres-1`.
Saved connections take precedence if names collide.

**Option 2: Saved Connections**

Use `whodb connect --name mydb ...` to save connections that the MCP server can access.

If a tool call omits `connection`, the MCP server uses the only available connection or returns an error if multiple are available.

### MCP Client Configuration (Example)

Example client entry with a database profile supplied through the environment:

```json
{
  "mcpServers": {
      "whodb": {
        "command": "whodb",
        "args": ["mcp", "serve"],
        "env": {
          "WHODB_POSTGRES_1": "{\"alias\":\"prod\",\"host\":\"localhost\",\"user\":\"user\",\"password\":\"pass\",\"database\":\"db\"}"
        }
      }
    }
  }
```

### Docker MCP Server

```bash
docker run -i --rm \
  -e WHODB_POSTGRES_1='{"alias":"prod","host":"host","user":"user","password":"pass","database":"db"}' \
  --network host \
  whodb-cli:latest mcp serve --database
```

## Interactive Mode Views

### 1. Connection View

Select and manage database connections.

| Key     | Action                       |
|---------|------------------------------|
| `↑/k/Shift+Tab` | Move up                    |
| `↓/j/Tab`       | Move down                  |
| `Enter`         | Connect to selected database |
| `n`             | New connection             |
| `d`             | Delete connection          |
| `Esc`           | Back (form) / press twice to quit (list) |
| `Ctrl+C`        | Force quit                 |

Form mode: `Tab`/`Shift+Tab` or `↑/↓` to move fields, `←/→` to change database type, `Enter` to connect.

### 2. Browser View

Navigate schemas and tables in a visual grid layout.

| Key                     | Action             |
|-------------------------|--------------------|
| `↑/k` `↓/j` `←/h` `→/l` | Navigate grid      |
| `/` or `f`              | Filter tables      |
| `Ctrl+S`                | Select schema      |
| `Enter`                 | View table data    |
| `Ctrl+E`                | Open SQL editor    |
| `Ctrl+H`                | View query history |
| `Ctrl+A`                | Open AI chat       |
| `Ctrl+R`                | Refresh table list |
| `Tab`                   | Next view          |
| `Esc`                   | Disconnect         |
| `Ctrl+C`                | Quit               |

### 3. Editor View

Write and execute SQL queries with schema-aware autocomplete.

| Key                              | Action               |
|----------------------------------|----------------------|
| `Alt+Enter` (`Option+Enter` Mac) | Execute query        |
| `Ctrl+Space` (`Ctrl+@`)     | Trigger autocomplete |
| `↑/↓` or `Ctrl+P/N`         | Navigate suggestions |
| `Enter`                     | Accept suggestion    |
| `Alt+L`                    | Clear editor         |
| `Tab`                       | Next view            |
| `Esc`                       | Back to browser      |

Features:

- Schema-aware autocomplete (tables, columns, keywords, snippets)
- Multi-line editing
- Error display

### 4. Results View

View query results in a responsive, paginated table.

| Key         | Action              |
|-------------|---------------------|
| `↑/k` `↓/j` | Navigate rows       |
| `←/h` `→/l` | Scroll columns      |
| `n`         | Next page           |
| `p`         | Previous page       |
| `s`         | Cycle page size     |
| `Shift+S`   | Custom page size    |
| `e`         | Export data         |
| `w`         | Add WHERE condition |
| `c`         | Select columns      |
| `Esc`       | Back                |

Features:

- Pagination (configurable, default 50 rows)
- Column selection
- Data export (CSV, Excel)

### 5. History View

Browse and re-execute past queries.

| Key         | Action                 |
|-------------|------------------------|
| `↑/k` `↓/j` | Navigate history       |
| `/`         | Filter history         |
| `Enter`     | Load query into editor |
| `r`         | Re-run query           |
| `Shift+D`   | Clear history          |
| `y`/`n`     | Confirm clear          |
| `Tab`       | Next view              |
| `Esc`       | Back                   |

### 6. AI Chat View

AI-assisted database chat (requires a configured provider and consent).

| Key           | Action                 |
|---------------|------------------------|
| `↑/↓`         | Cycle fields           |
| `←/→`         | Change selection       |
| `Ctrl+L`      | Load models            |
| `Ctrl+I`      | Focus message input    |
| `Ctrl+P/N`    | Select message         |
| `Enter`       | Confirm/send/view      |
| `Ctrl+R`      | Revoke consent         |
| `Esc`         | Back to browser        |

Consent gate: press `a` to accept or `Esc` to exit.

### 7. Export View

Export data to CSV or Excel format.

| Key         | Action                         |
|-------------|--------------------------------|
| `Tab`/`↑/↓` | Move between fields            |
| `←/→`       | Change format/delimiter/toggle |
| `Enter`     | Confirm export                 |
| `Esc`       | Cancel                         |

## Configuration

### Config File Location

WhoDB CLI stores data in the unified WhoDB config:

- macOS: `~/Library/Application Support/whodb/config.json`
- Linux: `$XDG_DATA_HOME/whodb/config.json` (default: `~/.local/share/whodb/config.json`)
- Windows: `%APPDATA%\\whodb\\config.json`

Development builds append `-dev` to the data directory name, and EE builds append `-ee`.

Query history is stored alongside the config as `history.json`.

### Config Structure

```json
{
  "cli": {
    "connections": [
      {
        "name": "local-postgres",
        "type": "Postgres",
        "host": "localhost",
        "port": 5432,
        "username": "postgres",
        "database": "mydb",
        "schema": "public"
      }
    ],
    "history": {
      "max_entries": 1000,
      "persist": true
    },
    "display": {
      "theme": "dark",
      "page_size": 50
    },
    "ai": {
      "consent_given": false
    },
    "query": {
      "timeout_seconds": 30
    }
  }
}
```

Database and SSH passwords are stored in the OS keyring. If it is unavailable,
saving passwords requires explicitly setting
`WHODB_CLI_ALLOW_PLAINTEXT_CREDENTIALS=true`; they are then written to
`config.json` (new files are created with `0600` permissions). A failed keyring
write aborts saving. Hosted login refresh tokens always require secure storage.

### Environment Variables

```bash
export WHODB_CLI_DEBUG=true
export WHODB_CLI_NO_COLOR=true
export NO_COLOR=1
```

## Docker Usage

### Run Interactively

```bash
docker run -it --rm whodb-cli:latest
```

### Connect to Host Database

```bash
docker run -it --rm --network host whodb-cli:latest connect \
  --type postgres \
  --host localhost \
  --user postgres \
  --database mydb
```

### Execute Query

```bash
docker run -it --rm --network host whodb-cli:latest query "SELECT version()"
```

### Persist Configuration

```bash
docker run -it --rm \
  -v ~/.local/share/whodb:/root/.local/share/whodb \
  --network host \
  whodb-cli:latest
```

### Environment Variables

- `TERM=xterm-256color` - Proper terminal colors (set by default)
- `WHODB_CLI_DEBUG` / `WHODB_CLI_NO_COLOR` / `NO_COLOR` - Control CLI output

## Keyboard Reference Card

### Global

| Key      | Action    |
|----------|-----------|
| `Ctrl+C` | Quit      |
| `Esc`    | Go back   |
| `?`      | Show help |

### Navigation (Vim-style)

| Key        | Action        |
|------------|---------------|
| `↑` or `k` | Up            |
| `↓` or `j` | Down          |
| `←` or `h` | Left          |
| `→` or `l` | Right         |
| `/`        | Filter/Search |

### Common Actions

| Key     | Action         |
|---------|----------------|
| `Enter` | Select/Execute |
| `r`     | Refresh/Re-run |
| `e`     | Edit/Export    |
| `n`     | New/Next       |
| `p`     | Previous       |
| `d`     | Delete         |

## Troubleshooting

### Connection Issues

**"Cannot connect to database"**

```bash
# Verify database is running
pg_isready -h localhost -p 5432  # PostgreSQL
mysql -h localhost -u root -p     # MySQL
```

**"Plugin not found"**

Supported database types: `postgres`, `mysql`, `sqlite`, `mongodb`, `redis`, `clickhouse`, `elasticsearch`, `mariadb`

### Display Issues

**"Garbled text / incorrect colors"**

```bash
# Set terminal type
export TERM=xterm-256color
```

Recommended terminals: iTerm2, Alacritty, Windows Terminal, Kitty

### Configuration Issues

**"Config not found"**

```bash
mkdir -p ~/.local/share/whodb
whodb connect --type postgres --host localhost --name test
```
Adjust the path for your OS (see Configuration).

**"Permissions error"**

```bash
chmod 700 ~/.local/share/whodb
chmod 600 ~/.local/share/whodb/config.json ~/.local/share/whodb/history.json
```

### Debug Mode

```bash
whodb --debug
```

## Architecture

```
cli/
├── cmd/                # CLI commands (Cobra)
│   ├── root.go         # Main entry, starts TUI
│   ├── connect.go      # Database connection
│   ├── query.go        # Direct query execution
│   ├── schemas.go      # List schemas
│   ├── tables.go       # List tables
│   ├── columns.go      # Describe columns
│   ├── connections.go  # Connection management
│   ├── agent.go        # Agent capability manifest
│   ├── doctor.go       # Connection diagnostics
│   ├── runbooks.go     # Built-in workflows
│   ├── skills.go       # Skill and assistant integration installer
│   ├── export.go       # Data export
│   ├── history.go      # Query history
│   ├── mcp.go          # MCP server command
│   └── completion.go   # Shell completion
├── internal/
│   ├── tui/            # Terminal UI (Bubble Tea)
│   │   ├── model.go
│   │   ├── connection_view.go
│   │   ├── browser_view.go
│   │   ├── editor_view.go
│   │   ├── results_view.go
│   │   ├── history_view.go
│   │   ├── chat_view.go
│   │   ├── export_view.go
│   │   ├── where_view.go
│   │   ├── columns_view.go
│   │   ├── schema_view.go
│   │   └── messages.go
│   ├── agentmanifest/  # Agent capability manifest builder
│   ├── config/         # Unified config.json + keyring storage
│   ├── database/       # Database manager
│   ├── doctor/         # Connection diagnostics
│   ├── runbooks/       # Built-in workflow execution
│   ├── skillinstaller/ # Bundled skill and assistant integration installation
│   └── history/        # Query history
├── pkg/
│   ├── mcp/            # MCP server implementation
│   │   ├── server.go   # Server setup
│   │   ├── tools.go    # Tool handlers
│   │   └── credentials.go # Connection resolution
│   ├── output/         # Programmatic output formatting
│   ├── styles/         # UI styling (Lipgloss)
│   ├── version/        # Build/version info
│   └── crash/          # Panic handler and crash report
├── skills/             # Claude Code skills
│   ├── whodb/          # Main database skill
│   ├── query-builder/  # Natural language → SQL
│   └── schema-designer/ # Schema design assistance
├── agents/             # Claude Code agents
│   ├── database-analyst.md
│   ├── query-optimizer.md
│   └── report-generator.md
└── plugin.json         # Plugin manifest
```

## Development

```bash
# Run in development mode
go run .

# Run tests
go test ./...

# Build with race detector
go build -race -o whodb .

# Lint
golangci-lint run ./...
```

## License

Apache License 2.0 - See LICENSE file for details.

### HTTP MCP authentication and credential storage

HTTP MCP listeners bound outside loopback require `--auth-token` or
`WHODB_MCP_AUTH_TOKEN`. Clients send that value as a bearer token on `/mcp`.
Loopback HTTP and stdio retain their local defaults.

Saving database or SSH passwords requires the OS keyring. If it is unavailable,
plaintext storage requires the explicit environment setting
`WHODB_CLI_ALLOW_PLAINTEXT_CREDENTIALS=true`; the config file has mode 0600.
A failed keyring write aborts saving instead of copying passwords to disk.
Hosted login refresh tokens always require secure storage.

Platform collection tools use server-side metadata pages when the host advertises
`PlatformResources`: 50 items by default, at most 100, with `offset` and
`truncated` indicating continuation. Filters run before pagination and access
checks run before rows are selected. Use the corresponding detail tool for full
source, schema, bindings, or usage. Explicit function, ontology, dataset, and app
fields can fetch details for the selected page. Older hosts retain their existing
list contract.

Platform wait tools return the latest observed running status with a warning when
their wait budget expires; repeat with the same run ID. Write idempotency keys are
limited to 200 bytes and scoped to the account, workspace, and operation. Matching
completed requests replay bounded identifiers/status for 30 days; secret values
and job output are never retained for replay. Conflicting payloads are rejected.
