# Roadmap

Where gh-repo-dashboard is going, and the shape of what it already has.
Architecture and domain context live in [DESIGN.md](DESIGN.md); Go and workflow
conventions live in [AGENTS.md](AGENTS.md); the design docs the shipped work was
built from live in `docs/design/`, alongside
[selection-and-verbs.md](docs/design/selection-and-verbs.md).

The column engine lives in aragonite's `tui/table` and every table is sized by it.
The repo list is one full-width table of NAME, BRANCH, NEEDS, PRs, and MODIFIED,
grouped into NEEDS YOU and QUIET by `needs.go`, with an expanded region `v` opens
beneath it that is as tall as its content (`internal/app/view_repolist.go`). The focused repo view is a panel grid
(`panels.go`, `view_panels.go`) and the universal find is `palette.go` and
`view_palette.go`. The `:prs` fleet map lives in `internal/app/prmap.go`. The
Tasks tab (`tasktab.go`, `view_tasks.go`) and the run view (`taskrun.go`,
`view_run.go`) sit on `internal/tasks`, which runs the built-in and configured
tasks for the TUI and for `run <task>`.
Open pull requests and default-branch CI draw from aragonite's stale cache at
once and refresh behind it (`Model.freshness`). The live CI read stays lazy for
visible rows, tracked by `Model.ciRequested`, so a repo scrolled past with nothing
cached has no CI until it is seen.

## Vision

Grow the dashboard into a composable, vim-paradigm TUI: text objects (dirty repos,
repos with PRs), operators (fetch, prune, cleanup), and composition (`Fdr` fetches
dirty repos) driven either by keys or a `:command` mode with predicates
(`:filter dirty and has_pr`). The composable command layer is also the seam that
makes behavior testable without keyboard simulation, documentable from fixtures,
and scriptable headlessly.

The 2026-08 direction adds a second axis: the same data at two densities. A
compact narrow layout with its own UX, and the standard table, which keeps
growing into whatever width the terminal has, with a focused single-repo view
that answers "what is the state of the repo I am standing in" without any
drilling.

The external `tui-commander` package extraction is deferred until a second TUI
actually shares the code (extract on second use).

## Testing strategy

A layered pyramid:

- Direct state-transition tests are the base layer: fast, dependency-free, and
  where most new tests land
- teatest golden files are a thin regression layer over a few stable screens.
  The golden set is per breakpoint (80x24, 120x35, 220x50) rather than per view
  at one size. Run under a build tag (`go test -tags=golden ./...`, `-update`
  to refresh)
- Fixture-based tests (`internal/app/testdata/fixtures/*.fix`) script command
  sequences and generate `docs/USAGE.md` (`mise run docs:usage`);
  `TestUsageDocsCurrent` fails CI when the docs go stale

M1 through M20 landed through 2026-08-05 and are not tracked here; `CHANGELOG.md`
and `git log` are the record. The lists below are the whole backlog.

## Replacing mani (handoff, 2026-12-01)

Goal: retire `mani` from the chezmoi dotfiles (`dot_config/my_config/private_sync.sh.tmpl`
runs `mani sync` and `mani run git-pull`/`git-ahead-behind` in `back-pull-all` and
`back-stat-all`) by running the same work through `gh-repo-dashboard run`, over
`~/Developer/coverbasedev` and `~/Developer/kyleking` (plus `executablebooks`, which
is outside `scan_paths`).

Already in place: `~/.config/gh-repo-dashboard/config.toml` (not yet in chezmoi) defines
`git-pull`, `git-prune`, `gpoi`, `uv-update`, and `copier-auto-update`, and `run` already
parallelizes, logs per repo, and records history. Nothing below has been run or built.

### Gaps, in build order

1. Tasks run under plain `sh -c` (`internal/tasks/run.go`), so a multi-line script
   reports only its last command. `copier-auto-update` ends in `git status` and passes
   when copier fails, and `git-pull` hides errors with `|| true`. Run tasks as
   `sh -euc` (or require `set -eu`), and drop the `|| true`
2. Add a `skipped` result status with a reason (dirty, wrong branch, nothing to do),
   separate from `ok` and `failed`
3. `run` passes a nil progress callback (`internal/cli/run.go`), so it prints nothing
   until every repo finishes. Print one line per repo as it finishes, and print the
   tail of each failed log under the final table. In the TUI, `openRunLog`
   (`internal/app/tasktab.go`) refuses a row until it is done, so a running log cannot
   be followed
4. Parallelism is per task (`concurrency`, default 8). Add `run --jobs N`. `run` takes
   one task name, so write a single `sync` task instead of adding task chaining
5. No `mani sync` equivalent: `-mani` (`internal/discovery/mani.go`) reads only project
   names and paths and ignores `url`, so missing repos are never cloned. Keep
   `mani.yaml` as the repo list for now, because `executable_mani_manager.py` and the
   `freshen` skill's `assess.sh` also read it
6. Chezmoi switch: pull becomes `gh-repo-dashboard run sync --yes <dirs>`. Status can
   become `-cli -fetch <dirs>` but prints JSON, so it needs a table output. Call the bare
   binary, not the `gh repo-dashboard` extension (installed v1.24.0, current is 2.0.1)

### The `sync` task

The old one-liner is `gco main && gpoi && gl --prune` (jj: `jj new main`, `gh poi`,
`jj git fetch`). Run across `coverbasedev`, it would move about 25 clones of `irm`,
`hq`, and `watch-doggo` that are probably holding in-progress branches.

| Checkout state | Action |
|---|---|
| git, dirty | fetch only, `skipped: dirty` |
| git, clean, on the default branch | `git pull --ff-only --prune`, then branch cleanup |
| git, clean, on a merged branch (passes the patch check) | switch to the default branch, fast-forward, delete the branch |
| git, clean, on any other branch | fast-forward the default branch, leave the checkout alone |
| jj | `jj git fetch`, then move to `trunk()` only when `@` is empty |

- Read the default branch from `origin/HEAD` instead of assuming `main`
- The current `gpoi` task counts branches with `git branch` even in jj repos
- Cap `sync` concurrency near 4, because every repo that calls GitHub spends the
  shared API budget

Decided: `sync` respects the checked-out branch unless that branch is merged. For a clean
checkout whose branch has a merged PR and passes the patch check below, switch to the
default branch, fast-forward it, then delete the branch. Any other branch stays checked
out and only the default branch is fast-forwarded. With the default branch not checked
out, use `git fetch origin <default>:<default>`, which refuses a non-fast-forward. With it
checked out, git refuses that form, so use `git pull --ff-only`. jj needs no step for the
fast-forward, because `jj git fetch` moves an untouched local bookmark.

### Stacked-PR branches that `gh poi` cannot remove

Cause confirmed by the user as rebased or rewritten history (they currently delete these
branches without checking). The mechanism, from reading `squashMergedBranches` in
`internal/tasks/builtin.go`: a branch counts as squash-merged only when a merged PR has
the same head ref name and `heads[name] == b.Head`, an exact tip match. Any local drift
after the PR head was recorded (an amend, a rebase onto the retargeted base, a commit
pushed from another clone) breaks the match, and stacked PRs rebase often. The
upstream-gone signal (`[gone]` after a prune) is not used at all.

Confirm first: run `cleanup-preview` in one affected repo and list the survivors with
`git for-each-ref --format='%(refname:short) %(upstream:track)' refs/heads`, then
compare each survivor's tip against `gh pr list --state merged --head <name>`.

Decided direction, replacing the unchecked deletes. Untested against real branches.
Rebasing changes the tip but usually not the patches, so compare patches, not tips.
Delete a local branch when all of these hold:

- A merged PR exists whose head ref name equals the branch name
- `git cherry <pr-head> <tip>` lists no `+` commits, where `<pr-head>` comes from
  fetching `refs/pull/<n>/head`. Every local patch then exists in the merged PR, even
  after a rebase
- The tip is logged on deletion so `git branch <name> <oid>` restores it

A commit whose conflict resolution changed its patch still shows as `+`. Report the
branch as `skipped: unmatched commits` and list them, and leave the call to the user. Add the `[gone]` upstream
as a second, weaker signal that only widens what `cleanup-preview` reports.

### Is `gh poi` still needed

Decided: no, the user is dropping `gpoi` and exposing the dashboard CLI for the same job. `cleanup` already deletes merged and squash-merged branches and bookmarks,
and the merged-PR head map is cached per upstream, so the seven `hq` clones share one
read where `gh poi` calls GitHub once per clone. What `gh poi` adds is the checkout
and pull that `sync` does itself. The stacked-PR rule above is the only gap, so extend
`cleanup`, then drop `gpoi` from `config.toml`, from the `squash-me` and
`pr-merge-watch` shell functions in `private__git.sh`, and from the `gh poi` extension
list. Branch pinning (the deferred item below) is the one `gh poi` feature to keep.

### Installing local builds after a pull

- `go install ./cmd/second-look` is right: it builds the working tree with no release
- `GOBIN` is `~/.local/share/mise/installs/go/1.26.6/bin`, so a Go upgrade through mise
  orphans every installed tool. Point `GOBIN` at a fixed directory on `PATH` such as
  `~/.local/bin` (the mise setting that stops it overriding `GOBIN` is unchecked)
- Give each tool repo a mise `install` task (`doneram` and `jj-diff` have one,
  `second-look` does not), and end `sync` with `mise run install` for an explicit list
  of repos
- Never run every repo's `install` task after a pull. It would execute newly fetched
  code, including teammates' code under `coverbasedev`. Predicates cannot select by repo
  name or path today, so add that, or a per-repo opt-in in config
- The Brewfile snapshots list a `go` entry for this tool, and a gh extension is also
  installed, so pick one install method per tool

## Deferred features

Low priority; pick up when convenient.

- The copier template update from my_go_template v0.9.1 to v0.11.3. The `ci`
  job's GOROOT fix (`d41265c`) lives in a template-managed file, and mise and
  `actions/setup-go` disagree about `GOROOT` when both run in one job, which
  goes red the moment mise's `go = "latest"` resolves past `go.mod`. Confirm the
  newer template carries the fix before accepting its `ci.yml`
- Motion policy: the app has zero animation (static discovery text, static
  run view). Decide deliberate restraint or add a spinner
- Deep-DRY items from the code-health survey, to do opportunistically when work
  next touches these files: a shared repo-enrichment path for `cli.loadRepo`,
  `app.newScriptModel`, and app's summary/detail loading, and guard/update
  helpers for the five `*LoadedMsg` handlers
- Surface deletable-branch counts in the repo list from cache-resident data and
  a `has_deletable` predicate (M9 leftovers), plus gh-poi-style branch pinning
- `internal/app`'s test files stay whitebox (`package app`,
  `//nolint:testpackage`); revisit only if tests are rewritten to drive `Model`
  through its exported surface
- Command-mode completion (a completion list under the `:` prompt); M13 ships
  discoverability hints only
- A vcs-doctor view surfacing local git/jj config that has drifted from
  global defaults, so a repo behaving oddly is diagnosable from the
  dashboard instead of by hand-checking config files. Candidates:
  `.git/info/exclude` entries not in the global excludes file, `rerere`
  disabled locally when global has it on (already surfaced in today's
  summary), and any other per-repo override worth flagging (hooks,
  divergent remote settings). Needs a decision on scope: read-only
  diagnostic panel first, with a "fix" operator only if the diagnostics
  prove useful enough to act on

## Parked ideas

Captured from earlier planning, not on the line:

- Macro registers (`:record @a` / `:replay @a`); persistence and
  record-while-recording edge cases cost more than scripts deliver
- Watch/auto-refresh mode
- Claude session awareness (badging repos with recent agent sessions);
  revisit if parallel-agent workflows make it earn a column
