# WhoDB

WhoDB is a source-first data management tool. The public GraphQL API and frontend
are built around `SourceType`, `SourceContract`, `SourceObject`, `SourceObjectRef`
and `SourceSessionMetadata`; execution runs mostly through database plugins in
`core/src/plugins/`. If `ee/` is present, also read `ee/AGENTS.md`. CE code never
references `ee/`.

## Team Rules

<!-- team-rules:start -->
<!-- Generated from team-rules.md in the clidey workspace, the same in every repository. Don't edit between these markers; rules for this repository alone go after the end marker. -->
These apply in every clidey repository, for people and agents alike.

- **Commits:** ask once before the first commit. Once the user says yes, keep committing that work without asking again; push only when they've asked for it. Commit messages are one short subject line in the style of the repo's log, with no body.
- **No AI attribution, anywhere:** commits, PRs, issues, comments and releases carry no `Co-Authored-By:` for Claude, Codex or any other agent, and no "Generated with" lines.
- **External posts:** before posting anything outside this machine (GitHub issues, PRs, comments and reviews, advisory comments or edits, chat or email), show the user the exact text and wait for a yes.
- **Never, whatever the instruction:** publish packages or releases, push images, deploy to UAT or production, or change anything in production. Build images and run build scripts only locally, to test. Prepare the command and hand it to the user.
- **Cluster and cloud commands:** read-only `kubectl`, `helm` and `gcloud` commands run without asking. In UAT so do `kubectl` changes (`apply`, `patch`, `set`, `edit`, rollbacks, restarting a rollout, scaling, deleting pods, config maps and jobs, `exec`, `cp` and port-forwarding) and writes to a WhoDB organisation on UAT that delete nothing. Against production, only read-only commands, and only after showing the exact command and getting a yes. Anything else that writes, deletes or shows secret values (in UAT: other deletes, in the cluster or in an organisation, and changes to secrets or nodes), and anything that writes to a production WhoDB organisation, to Stripe or to the team's OpenDesign: show the exact command or call and wait for a yes. Stripe's MCP server is for the UAT test account only; never use it against the live account. Local stacks, disposable test organisations and e2e runs on this machine need no approval.
- **Branches and worktrees:** never create a branch or worktree, or switch branches, unless the user asked. If the work seems to need one, ask first; this is a required question.
- **Clean up after yourself:** put scratch files in `$TMPDIR`, not in the repos, and before you finish delete the scratch files, logs and build output you made. Keep verification output the user should look at, and say what you kept.
- **Untracked files:** ask before deleting untracked or gitignored files; they often hold secrets or local state.
- **pnpm only:** never npm, npx, yarn or bun.
- **Stay in the workspace:** use only the clones in the workspace; never read or run checkouts elsewhere, such as old ones in `~/Documents`.
- **The machine:** don't keep it awake or change power settings (`caffeinate`, `pmset`); recommend it to the user instead.
- **Agent replies:** lead with the answer or result. No preamble, no restating the question, no recap unless asked. Keep it short and explain only what isn't obvious; if you need something from the user, ask in one line.
- **Delegation:** Do the work in the current session. Launch subagents only when the user explicitly requests delegation or parallel agent work, or approves your proposal. If delegation or parallel agents would help, briefly explain what each agent would do and ask first. Continue without subagents if the user declines.
- **Clarify first:** before starting, ask about anything where a different answer would change the work: scope, behaviour, which repo or environment, or anything hard to undo. Ask all your questions at once, then wait. Don't ask what the code or docs already answer; for small choices that are easy to change later, pick one and say which in your reply.
- **Answers that raise questions:** if any of the user's answers to your questions is itself a question or a follow-up, answer it and wait. Don't start any of the work, including the parts they already answered, until every answer is settled and they're happy with it.
- **Stateful work:** when designing something with a state machine, lease, retry, queue or concurrent writer, offer to model-check the design first (a TLA+ spec checked with TLC), and do it only if the user says yes. When you change code that a spec under `specs/` covers, say so and offer to update and re-check the spec.
- **Work that grows with data:** when designing or changing something whose work grows with the amount of data (a backup, restore, import, export, migration, job, list or report), offer to check its cost first: what it holds in memory, how many statements it runs and which indexes they use, measured at the size it has to handle. Do it only if the user says yes. Where nothing bounds the size, don't read a whole file, response or table into memory, and don't page with `OFFSET`: stream, or page by key. Where something does bound it, say what in a comment on that line: `// bounded: <what limits the size>`.
- **Security review before "done":** after a commit or push, wait for its background security review to finish before telling the user the work is done or ready to build, release or deploy, and fix or answer what it finds first. For security-sensitive changes, review the diff yourself before committing.
<!-- team-rules:end -->

## Rules

1. New API surface goes through GraphQL (`core/graph/schema.graphqls`); plain HTTP only where GraphQL can't work, such as file downloads. Use the source-first queries (`SourceTypes`, `SourceObjects`, `SourceRows`, `RunSourceQuery`, ...); never add new `Database*` queries.
2. Never build SQL from strings with values in them. Identifiers go through `sqlident`; see `.agents/docs/sql-security.md`.
3. Database-specific logic lives in plugins: no `switch`/`if` on database type in shared code.
4. Exported Go and TypeScript symbols get doc comments (not lint-enforced).
5. User-facing text uses `t()` with YAML keys, no fallback strings; add `en_US` keys only.
6. Back claims about third-party behavior with docs or source code (`research-proof` skill).
7. "EE agent" means the in-app WhoDB AI agent, not coding agents.

## How we work

- No fallback logic or defensive handling for unrequested edge cases; ask first.
- Remove only the dead code your change created; mention other dead code.
- CSS: state the selector, property and value before editing; after two failed tries, ask.

## Where guidance lives

- `.agents/rules/<area>.md`: area rules (go-backend, react-frontend, graphql, localization, e2e-tests, plugin-architecture, analytics, cli, desktop, ci-cd). Claude Code loads them for matching files; in Codex, read the one for your area before editing.
- `.agents/skills/<name>/SKILL.md`: procedures. `new-plugin`, `new-graphql-field`, `new-frontend-page`, `add-translation`, `cli-feature`, `desktop-feature`, `platform-constrained-handler`, `review-checklist` (run before finishing), `research-proof`, `task-handoff`.
- `.agents/README.md`: index of all of the above.

## Commands

```bash
cd core && go run ./cmd/whodb          # backend; frontend: cd frontend && pnpm start; CLI: cd cli && go run .
cd core && ./lint.sh                   # builds the custom golangci binary, then lints
cd frontend && pnpm run build:ce       # typecheck + build; pnpm lint; pnpm generate (reads the schema file, no backend needed)
cd frontend && pnpm e2e:ce:headless    # Playwright E2E
bash dev/run-backend-tests.sh all      # Go unit + integration
bash dev/run-cli-tests.sh              # CLI tests (lint: cd cli && make lint)
```

## Architecture notes

- Plugins self-register in `init()` via `engine.RegisterPlugin`; the entry point's blank imports choose which register.
- Import cycle `src` → `router` → `graph` → `src`: `Run()` lives in `core/src/app/`; never import router or graph from `core/src/`.
- CE HTTP routes are set up in `core/graph` (`SetupHTTPServer`); add-ons register theirs with `graph.RegisterHTTPRoutes`. GraphQL is at `/api/query` (no `/graphql`); readiness is `GET /health` (no `/api/health`).
- The frontend renders from registries (`registerComponent`, `registerSourceTypeOverrides`, `registerIcons`, `registerSourceUtilities`); unregistered things don't show.
- `sdk/` is its own pnpm project; its wire cores are generated from `sdk/spec/`.
