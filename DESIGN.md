# Design

Project-specific architecture, design decisions, and domain context for
gh-repo-dashboard. Generic Go and workflow conventions live in [AGENTS.md](AGENTS.md);
setup and task commands live in [CONTRIBUTING.md](CONTRIBUTING.md).

## Overview

K9s-inspired Bubble Tea TUI for managing multiple git and jj repositories with
progressive loading, filtering, GitHub PR integration, and batch maintenance tasks.
Besides the TUI, three headless modes share the same internals: `run <task>`
runs a configured shell task over repos (see `internal/tasks`), `--cli` prints repo
summaries as JSON (optionally narrowed by `--filter <predicate>`) and `--script`
replays `:command` lines from a file or stdin. A script runs every line even
after one fails and exits nonzero at the end, so a rejected command or an
unparsable predicate cannot pass for success.

- Framework: Bubble Tea (Go TUI framework)
- Theme: aragonite's Ink skin with a Sapphire accent
- Philosophy: minimal color, single unified background, one header line and a pinned footer, vim-style keybindings

## Architecture

Three front ends share one set of internals. The TUI is the only one with an
event loop, so it reads progressively through messages while `--cli` and
`--script` read the same data synchronously.

```mermaid
flowchart TB
    main["cmd: flags, config, roster"] --> disc[discovery]
    main --> app["app: TUI"]
    main --> cli["cli: JSON"]
    main --> script["app: --script"]

    disc --> paths([repo paths])
    paths --> app & cli & script

    app -.->|tea.Cmd per repo| read
    cli & script --> read

    subgraph read["vcs.ReadSummary and the per-repo fetches"]
        vcs["vcs: git, jj"]
        gh["github: PRs, workflows"]
        copier["copier: template tag"]
    end

    read --> cache[("cache: TTL, stamp, disk")]
    cache --> models[models.RepoSummary]
    models -->|"*LoadedMsg"| app
    models --> cli & script

    app --> filters
    filters --> view["view_*.go, sized by aragonite tui/table"]
```

Everything network-derived goes through `cache`, keyed by upstream so parallel
checkouts of one remote share a read (see
[cache-identity-and-invalidation.md](docs/design/cache-identity-and-invalidation.md)).
`vcs` is the only package that shells out to git or jj, `models` holds the
shapes all three front ends render, aragonite's `tui/table` sizes every table,
and its `tui/markdown` flattens the markdown and raw HTML a pull request body
carries into terminal lines, folding `<details>` blocks to their summary so a bot's
changelog costs a pane one line instead of hundreds.

## VCS Abstraction

An interface-based abstraction supports multiple version control systems.

- `Operations` (in `vcs/operations.go`) composes three narrower interfaces: `StatusReader`
  (summary-level queries), `DetailReader` (branch/stash/worktree/commit drill-downs), and
  `Mutator` (write operations)
- `GitOperations` and `JJOperations` implement it
- `DetectVCSType()` auto-detects by directory presence (`.git` or `.jj`)
- `GetOperations()` returns the appropriate implementation
- Colocated repos (both `.git` and `.jj`) prefer jj

### Git vs JJ concept mapping

| Concept | Git | JJ (Jujutsu) | Notes |
|---------|-----|--------------|-------|
| Current location | HEAD | @ (working copy) | jj always has a working copy change |
| Branch | branch | bookmark | jj bookmarks are similar to git branches |
| Staged changes | index/staging | N/A | jj automatically tracks all changes |
| Uncommitted | unstaged + staged | working copy | Different mental model |
| Ahead/behind | ahead/behind | ahead/behind | Similar concept |
| Remote tracking | upstream branch | tracking bookmark | Similar |
| Stash | stash | N/A | jj can create changes instead |
| Worktree | worktree | workspace | jj workspaces are more powerful |

Read operations include `GetRepoSummary`, `GetCurrentBranch`, `GetBranchList`,
`GetStashList` (git only), `GetWorktreeList`, `GetCommitLog`, and `GetAheadBehind`.
File-status counts are computed internally by `GetRepoSummary` rather than exposed
as separate interface methods. `models.BranchInfo` carries a `Head` tip-OID field
(git `for-each-ref`'s `%(objectname)`, jj's bookmark target commit id) used to
detect squash-merged branches whose tip matches a merged PR's head OID even though
the branch itself was never merged. Every `Mutator` method returns
`(success bool, message string)` alongside an error, so the UI can report a
per-repo outcome even where the operation itself did not error. Beyond the batch
tasks (`FetchAll`, `PruneRemote`, `CleanupMergedBranches`) it covers the
single-item writes the focused view's panels offer: `SwitchBranch`,
`PushBranch`, `DeleteBranch`, `ApplyStash`, and `DropStash`. `DeleteBranch`
refuses an unmerged branch unless the caller passes `force`, which only a caller
that has verified the branch is squash-merged should do. jj has no stash, so its
`ApplyStash` and `DropStash` report that rather than pretending to work.
`CleanupMergedBranches(ctx, repoPath, squashMerged
[]string)` additionally takes the caller-verified squash-merged branch names: git
deletes them with `-D` alongside true-merges deleted with `-d`, reports per-branch
failures in the result message, and returns success only when every deletion
succeeded. Both paths skip the current branch and anything checked out in a
worktree. Merged branches come from `for-each-ref --merged`, not `git branch
--merged`, whose porcelain marks (`* `, `+ `, and a detached-HEAD line) are not
branch names. `GitOperations` and
`JJOperations` each also expose a `PreviewMergedBranches` method (outside the
`Mutator` interface, since it's read-only) that reports what cleanup would delete
without deleting anything, backing the `:cleanup --dry-run` command.

### GitHub CLI integration

GitHub integration works for both git and jj via the `gh` CLI. For git repos and
colocated jj repos it uses the `.git` directory; for non-colocated jj repos it sets
`GIT_DIR` to `.jj/repo/store/git`. The `GetGitHubEnv()` helper in `vcs/factory.go`
handles this transparently. If `gh` is missing, PR columns show a dash rather than failing.

`GetPRsForRepo` reads the list as two filtered pages rather than one unfiltered
page. The `statusCheckRollup`, `comments`, and `reviews` fields are each walked
per pull request, so the cost is linear in the page size, and a repo with enough
open pull requests takes GitHub's GraphQL gateway past its own timeout and
returns 504. Thirty per page fits with room to spare. The pages are split by
author (`-author:@me` and `--author @me`) because a repo whose pull requests all
belong to a bot has nothing on the operator's page, while the operator's older
work has already fallen off a busy repo's recent list, so neither page alone
covers both. Results merge by number, newest first. A failed fetch is never
cached: an empty list would otherwise read as "this repo has no pull requests"
for the whole TTL and hide the panel on the strength of a timeout.

## Glossary

This app's own vocabulary: the two top-level views, the Repos list's columns,
and the five panels the single-repo view opens into. Skips anything a git or
GitHub user already knows (upstream, ahead/behind, worktree, and so on); see
the [git vs jj mapping](#git-vs-jj-concept-mapping) above for those.

### Views

| Term | Meaning |
|------|---------|
| Repos tab | The default view: one row per scanned repo. Pressing `v` on a row opens the expand region, an inline detail block for that one repo (its branches and pull requests) without leaving the list. Pressing enter opens the single-repo view. |
| PR map (`:prs`) | Every open pull request across the scanned repos, joined against each repo's local branches so a PR with no local checkout and a local branch with no PR are both visible in one table (`prmap.go`). |
| Single-repo view | Opened by selecting a repo from the Repos tab: a header naming the repo, and a grid of panels beside a detail pane. |
| Panel | One of the five boxes in the single-repo view's left column: Status (`s`), Branches (`b`), Peers (`e`), Stashes (`t`), Notes (`n`). Each panel's own key both jumps to it and, in the collapsed grid, shows its row count. A jj repo has no Stashes panel. |
| Detail pane / full preview | The pane to the right of the panel column. It always shows the focused panel's selected row in full; for Status, that full preview is the repo's identity facts (vcs, protocol, detached/dirty state, PR, checkouts, config drift) that don't fit the panel's own two-line collapsed view. |

### Repos list columns

| Column | Meaning |
|--------|---------|
| NAME | The checkout's directory name, muted when the repo needs nothing. |
| BRANCH | The branch currently checked out, plus `+N` for the repo's other local branches (read once per repo as soon as its summary lands). Muted on a default branch. |
| NEEDS | Every attention signal as colored glyph-and-count tokens in a fixed order, blank for a quiet repo: uncommitted and untracked files, unpushed and behind commits, failing or running default-branch CI, a branch shared with a peer checkout, notes, stashes, template drift, and a due task. `docs/interface.md` lists them. |
| PRs | The repo's count of open pull requests regardless of branch, plus `#N ←you` when one waits on the signed-in user. |
| MODIFIED | The repo's most recent change, muted. |

A repo promotes into the NEEDS YOU group on local work (dirty, unpushed, shared
branch), failing default-branch CI, or a pull request whose turn is the
signed-in user's. Drift, notes, stashes, behind, and due tasks show in NEEDS but
never promote (`needs.go`).

### Why branch loading is slower in the single-repo view than the list

Branch enumeration itself is not the expensive part: `GetBranchList` reads
every local branch's name, upstream, and ahead/behind count with one
`for-each-ref` call regardless of branch count, and the Repos list's BRs
column runs that same one call per repo. What is expensive is opening or
switching branches in the single-repo detail view, which chains roughly ten
sequential subprocess spawns (`for-each-ref`, `stash list`, `worktree list`,
plus the seven separate git calls inside `GetRepoSummary`) and two GitHub
API round trips, one after another with nothing running concurrently.
Selecting a different branch re-runs the whole `GetRepoSummary` chain again
rather than reusing the summary the detail view already loaded, so every
branch click pays that cost a second time. None of this is a per-branch
cost; it is a long serial chain that runs once per view a fleet with many
branches happens to make more often.

## Batch Tasks

`internal/tasks` is the one engine for maintenance work. A `config.Task` is either a
shell command from `config.toml` (`Run`) or a built-in function (`Func`), and
`tasks.Run` executes either over a set of repos, at most `Concurrency` at a time,
writing each repo's log and last-run stamp and appending the run to the task's
history. It reports each repo through a progress callback and honors context
cancellation, so the TUI, `run <task>`, and `--script` all drive the same code.
Failures are highlighted, not fatal.

`tasks.Builtins` lists fetch, prune, cleanup, cleanup-preview, and refresh-prs, and
`tasks.Registry` puts them after the configured tasks, rejecting a configured name
that shadows one. Scope is always explicit: operator keys and `:commands` take the
filtered or marked set. A task with `Confirm` is parked behind `ViewModeConfirm`
first, naming the repos and the count.

The app starts a run through `RunEngine`, a function type that tests replace with a
fake. `startRun` opens the run view, and a command drains a buffered channel one
message at a time (`RunProgressMsg`, then `RunDoneMsg`), so the engine never waits on
the UI. `ctrl-c` cancels the run's context.

`cleanup` and `cleanup-preview` detect squash-merged branches by comparing
`internal/github.GetMergedPRHeads` (cached merged PR head OIDs) against
`GetBranchList`'s `Head` field, reading through swappable `getMergedPRHeads`/
`getOperations` package-level seams (`internal/tasks/export_test.go`) so tests can
stub gh/git access without shelling out. `cleanup-preview` backs `:cleanup
--dry-run`: it runs the same detection plus each VCS's `PreviewMergedBranches` and
reports what would be deleted without calling `CleanupMergedBranches`.

Adding a built-in task:

1. Add the method to the `Mutator` interface (`vcs/operations.go`)
2. Implement it in both `GitOperations` (`vcs/git.go`) and `JJOperations` (`vcs/jj.go`)
3. Add a function and a `Builtins` entry in `internal/tasks/builtin.go`
4. Give it an operator key in `app/textobject.go` or a `:command` in `app/command.go`
5. Add tests in `internal/tasks/builtin_test.go`

## Copier Template Info

`internal/copier` reads a repo's `.copier-answers.yml` (copier's default
answers-file name) for `_src_path` and `_commit`, exposed as
`models.RepoSummary.TemplateInfo` (nil for non-copier repos). When `_commit`
parses as a semver tag, it's compared against the template's latest upstream
tag (`git ls-remote --tags --refs <_src_path>`); when it doesn't (a raw commit
SHA or branch ref), currency can't be judged, so the TUI just flags it as
non-tag rather than guessing. The latest-tag lookup is cached in
`cache.CopierLatestTagCache` keyed by `_src_path` rather than by repo path, so
every repo generated from the same template shares one network call. The pull
request and workflow caches follow the same shape through `cache.RemoteScope`. The repo
list's NEEDS cell shows `→ latest` when the installed tag is behind.

## Filtering Architecture

Filtering is compositional: `FilterMode -> SearchText -> SortMode -> Display`. For
example, the `DIRTY` filter plus an `api` search yields dirty repos containing "api".

- Filter modes: `ALL`, `DIRTY`, `AHEAD`, `BEHIND`, `HAS_PR`, `HAS_STASH`, `HAS_NOTES`, `GIT` (multi-filter with AND logic). The `f` which-key panel floats one row per mode over the list, marks the applied ones (`NOT` for an inverted one), and shows a live "if on" count: the fleet-wide total that mode would produce combined with every other filter, the predicate, and the search already active, not that mode evaluated alone.
- Sort modes: `ATTENTION` (the default, which also draws the NEEDS YOU and QUIET groups), `NAME`, `MODIFIED`, `STATUS`, `BRANCH`, with multi-field priority and ASC/DESC direction
- Search: matches repo name or checked-out branch by default, updating in real time; falls back to fuzzy matching (`sahilm/fuzzy`) on the name when nothing matches as a substring/glob. Scope prefixes: `r:` name, `b:` branch, `p:` PR number/title, `t:` copier template source, `n:` note body content (only searches notes already loaded; a repo whose notes haven't fetched yet just doesn't match), `c:` commit recency (`c:<7d` within, `c:>30d` older than, bare `c:7d` defaults to within). Every scope supports glob syntax via `filters.GlobMatch`: a bare query matches anywhere, `^`/`$` anchor an edge (both together for an exact match), `*`/`?` are wildcards within the query, and `\` escapes a literal `^`, `$`, `*`, or `?`.
- `filters.Predicate[T]` is generic over its subject type, so the same `and`/`or`/`not`/parens parser (`filters.ParsePredicate`) serves any atom map. `filters.RepoAtoms()` is the one in use: `ahead`, `behind`, `clean` = `not dirty`, `dirty`, `has_pr` (any open pull request), `branch_pr` (one on the checked-out branch), `has_stash`, `has_notes`, `git`, plus panel-absent `jj`, `https`, `ssh`, `has_upstream`, `config_override`, `error`, `template_drift`.
- `:filter <expr>` layers a `RepoAtoms` predicate on top of the panel's filters as an extra AND term; it shows as a chip above the table and as its own row in the `f` panel when set, cleared independently with `x` (the panel's `*` resets everything, filters and predicate alike).

Adding a filter mode: add the const to `models/enums.go`, a filter function in
`filters/filter.go`, a case in `FilterRepos()`, and tests in `filters/filter_test.go`. A
boolean criterion doesn't need a panel row to be usable — it can live as a
`:filter`-only predicate atom in `filters/predicate.go`'s `RepoAtoms()` map
instead; promote one to the panel only when
it is common enough to earn permanent screen space.

## UI Design

Every screen draws through aragonite's `tui/frame`: one header line (title, state
facts, tab strip at the right), a body padded to the footer, and a footer pinned to
the last row. Key hints sit on the footer's left and `keyhint.Fit` sheds the
lowest-priority hints first as the line runs out of room. A status message takes
the footer's right end and fades after three seconds, so it never covers a key.
The help legend (`?`) is a per-view `keyhint` tree in a scrolling box over the view
it documents, and a chord key opens its own page. The command bar's candidates
float in the same kind of box.

Styles come from `skin.New(theme.Ink(), Sapphire)` in `internal/ui/styles`. Ink is
used whatever the terminal's background, and the accent tells this tool from its
siblings (second-look uses Lavender). Color goes to what asks for action: a clean
tree renders blank, a default branch renders Muted, and the row under the cursor carries the
selection tint across every cell (reverse video under `NO_COLOR`). The one-cell
gutter that opens each row holds the batch mark.

| Role | Skin face | Hex |
|------|-----------|-----|
| Background | Base | `#1e2128` |
| Selection tint | Selection | accent over Base |
| Body text | Body | `#c8ced8` |
| Counts, hints | Subtitle | `#a3abb8` |
| Quiet text, default branch | Muted | `#848d9c` |
| Accent, cursor, filters | Accent | `#5fb8e0` |
| Headings | Heading | `#7aa8ff` |
| Success, open PRs | Success | `#5fd497` |
| Dirty, unpushed | Warning | `#e8c35a` |
| Failing | Error | `#f27a86` |

### View hierarchy

`ViewModeRepoList` (initial) lists repositories with
Name/Branch/Status/Peers/PR/Template/Modified columns. A linked checkout whose parent
was discovered too is left out of that list: a git worktree or jj workspace is a place
inside its parent repo, and the parent's Peers panel already names it. Scanned on its
own it has no parent in the set and stays listed. `v` opens one region beneath the
table for the repo under the cursor, carrying its peers, local branches, open pull
requests, and notes; the region takes a fixed share of the body, so the frame's
height never depends on which repo the cursor is on or on what is still loading.
`ViewModeRepoDetail` (Enter) is a
grid of panels (Status, Branches, Peers, Stashes, Notes, less the ones with nothing
to list) beside a detail pane rendering whatever the cursor sits on; when discovery finds exactly one repo
it opens directly, and esc still falls back to the one-row list. `ViewModePalette`
(`;`) is the universal find.
`ViewModeFilter` (f) and `ViewModeSort` (s), like the `,` verb menu, float a which-key panel (`keyhint.Panel` placed by `overlay.BottomRight`) over the bottom right of the body, `ViewModeHelp` (?) floats a legend over the view,
`ViewModeConfirm` gates every write action, and `ViewModeTaskRun` shows one row per repo
during a task run. The Tasks tab adds `ViewModeTasks` (the list), `ViewModeTaskPreview`
(the repos a task would run on), and `ViewModeTaskLog` (one repo's log under the run).
`R` and `T` switch tabs through `frame.Tabs`, and `currentTab` reads the view an overlay
sits over.

### Panel grid

`internal/app/panels.go` holds the panel model and the vertical size math;
`view_panels.go` builds each panel's rows from the Model and renders the grid.
Below the compact breakpoint the grid becomes a single stack that scrolls to
keep the focused panel and its detail on screen.

Height is shared in three passes: every panel that wants them gets up to an
equal share, the focused panel is then filled to its own content, and a
relevance score derived from cached data splits what is left. The equal share
comes first so relevance cannot starve one list beside a busier one. No panel
drops below its border plus one line, and lines nothing claims stay unspent, so
the column ends where its content does instead of padding boxes with blank rows.

A panel with nothing to list is dropped rather than drawn around the word
"none": a jj repo has no Stashes panel, and neither does a repo with no pull
requests. Everything stays on screen while `detailLoading` is set, so the grid
settles once instead of reflowing under the cursor as data lands, and
`statusAbsences` puts what was dropped on one Status line so an absence is still
reported. `snapFocusToShownPanel` runs wherever a message replaces those lists,
because a cursor parked on a panel that is not drawn would render nothing.

Jump keys live in `panelKeys`, fixed per panel rather than per grid position so
hiding one cannot move another out from under the fingers, and `panelTitle`
brackets each inside the panel's own border (`[B]ranches`) instead of naming
them in a footer legend. The column reads as one vertical list: `moveDetailCursor`
carries a move off either end of a panel into its neighbor, so a panel holding
one row (or none, as Status does) cannot swallow `j`/`k`.

Write actions live behind the `,` leader (`panelActionsFor` in `actions.go`),
the same key the universal find uses to act on a result set. Yank and publish are
roles on those verbs, run by `Y` and `P` and drawn outside the menu. Scoping the verbs
to the focused panel keeps them mnemonic without spending a top-level key each,
and leaves the single-key namespace for movement and panel jumps. Adding one is
a row in `panelActionsFor` plus a method with the `func(Model) (tea.Model,
tea.Cmd)` shape; anything that reaches the remote or destroys work routes
through `confirmAction` first.

### Universal find

`internal/app/palette.go` parses the query grammar (`#12` a PR number, a
one-letter prefix for branches/stashes/notes/repos, `*` to widen the scope, bare
text for everything) and `view_palette.go` answers it from cache-resident data
only, so no keystroke costs a fetch. The palette has two focus states, held in
`Model.paletteResults`. The query line has focus on open and every key types,
because a find is mostly typing and a letter that doubles as a command would eat
queries like `calc`. `tab`, `down`, or `ctrl-n` moves focus into the results,
where letters are commands: `space` checks rows, `,` opens the verbs for the target
set, and `/` or `i` returns to the query. Selecting a repo set commits it to the
selected-repos text object so `F`/`P`/`C`/`R` compose with a find. The palette is
routed before the chord keys (`gg`, `:`), which would otherwise swallow those
characters of a query. The input's placeholder spells
the grammar out (`find... (#12, r/b/s/n, *)`) so it is visible the moment the
palette opens rather than living only behind `?`; the Repos list's own `/`
search carries the matching hint for its narrower `r:`/`b:` scope prefix.

Adding a view mode: add the const in `app/app.go`, rendering in a `view_*.go`
file (dispatched from `renderView` in `view.go`), update handling in
`update.go`, and enter/exit navigation.

## Bubble Tea Patterns

The `Model` holds view state (mode, loading, cursor), data (repo paths, filtered
paths, summaries map), and UI dimensions. `Update` switches on message type and
returns an updated model plus an optional command. Long-running work runs in Tea
commands that return messages (for example `loadRepoSummary` returns
`RepoSummaryLoadedMsg` or `RepoSummaryErrorMsg`). Views render with Lipgloss, reusing
cached style objects.

Adding a keybinding: register it in `keymap.go`, handle it in `handleKey()`
(`update.go`), update help text in `view_modals.go`, and add a test in `app_test.go`.

## Key Features

- Progressive loading: the repo list appears immediately with placeholder data while goroutines load each `RepoSummary` concurrently and the table updates incrementally via Tea messages, never blocking on slow git operations. `internal/app/fetching.go` owns the difference between a cell still being fetched and one known to be empty, keyed by repo path and fetch kind: a pending cell renders `·` against `—` for absent, a pending section says `reading…`, and the spinner runs while anything is outstanding. Discovery counts up against a total it knows (`Loading 8/54`) and the per-repo fetches it starts count down (`Fetching 31`), because CI is only asked for the rows on screen and a combined fraction would move its own denominator as the user scrolls
- Caching: a generic TTL cache with mutex protection backs the pull request, branch, commit, and workflow lookups; refresh clears all caches. A key names who else may read the value, so anything read off the remote is keyed by `cache.RemoteScope` (the `host/owner/repo` identity `vcs.RemoteIdentity` derives, which every checkout of that remote shares), and anything relative to a HEAD (branch list, commit log, working tree status, stashes) by the checkout path, because a worktree borrows its parent's refs but reads them from its own HEAD. A checkout with no resolvable remote falls back to its own path rather than pooling with every other remoteless repo
- Cache invalidation: `vcs.Stamp` fingerprints a checkout's ref state (HEAD's OID, the branch and its upstream, the upstream's remote-tracking OID, and the mtimes of `packed-refs`, `FETCH_HEAD`, and the ref trees) without spawning a subprocess, and the cache takes it as an opaque comparable value. It cuts both ways. A value derived from local state (branch list, commit log) is proven correct by an unchanged stamp, so `Fresh` serves it however old it is and the TTL never evicts it; a value derived from the remote (pull requests, merged heads, workflow runs) can never be proven fresh locally, because someone else can merge a pull request without touching this working copy, so `Get` keeps the TTL as the ceiling and lets a moved stamp (a push above all) evict early. The stamp records which checkout it came from, so one checkout's commit does not evict the entry its peers share. A checkout that cannot be stamped (a jj workspace with no colocated `.git`) keeps its local values uncached rather than serving them off a timer
- Cache persistence: with `cache_to_disk` left on (`internal/cache.DiskCache`), the pull request list, the per-branch pull request, the default-branch CI, and the merged-PR head map outlive the process in one JSON file per upstream under `os.UserCacheDir()/gh-repo-dashboard`, so a cold start on a fleet renders without one `gh pr list` per repo. A file is read on the miss that needs it rather than at startup, carries a schema version that drops it on a mismatch, and is published by renaming a temp file from the same directory so concurrent sessions never expose a half-written one. Every failure (corrupt, truncated, unreadable) is a miss the user never sees. The store holds counts, states, numbers, titles, and workflow and job names at mode 0600 under a 0700 directory; bodies and comment text stay in memory. It is capped by total bytes and evicts least recently used, and refresh drops it along with the memory caches
- Notes detection (surfacing as a Notes panel in the focused view): every configured notes filename (`.doing`, `doing.md`, `doing.txt`, `TODO.md` by default; overridable via config) present at a repo root is collected as a `models.NoteFile`, not just the first match; surfaces as a count badge in the Status column, the full text in the region `v` opens on the repo list, the focused view's Notes panel with the file body in the detail pane, and the `has_notes` filter/predicate with the `nr` text object; detection is a plain file check outside the VCS abstraction. The Notes panel's `!e` verb hands the file to `$EDITOR` through `tea.ExecProcess`, which is the only path by which the dashboard causes a notes file to be written
- Configuration: optional TOML at `$XDG_CONFIG_HOME/gh-repo-dashboard/config.toml` (`internal/config`) supplies scan paths, depth, notes filenames, cache TTLs, and the `cache_to_disk` opt-out; flags take precedence
- Command history: `ExecuteCommand` records recognized commands (capped at 50), shared by the command bar, `:history`, the `@:` repeat key, and `--script` runs
- Parallel checkouts: repos sharing a remote (`RepoSummary.RemoteRepo`, derived from the remote URL) are peers of each other, as are a repo's own worktrees/workspaces; `models.FindPeerCheckouts` and `models.WorktreeCheckouts` build the full set, surfacing unfiltered as a repo-detail header badge, the branch list's CHECKED OUT column, and a branch-detail line, so branch-conflict detection always sees every peer regardless of what GitHub knows about it. A repo with no known remote never peers with anything, since an empty remote would group every unrelated local-only repo. The repo list's `⚠ shared` token flags a repo whose branch another checkout holds, and the `v`-expand Peers row narrows the set further, to `relevantPeers` in `internal/app/peerpr.go`: a peer only counts there if one of its local branches (any of them, not just the one currently checked out) tracks the upstream ref of one of the repo's own open pull requests, matched by `PRInfo.MatchesUpstream` rather than by local branch name so a peer that renamed the branch still counts. Each relevant peer names its own full path rather than just its folder, since a worktree's folder name alone does not say which directory holds it, and is tagged when discovery found it under a different configured scan path than the repo currently open
- Universal find: `;` opens a typed-prefix palette over cache-resident data; `space` checks rows, `,` runs a verb on the set, and a repo set commits to the selected-repos text object so batch operators compose with it
- Panel verbs: the focused view's write actions sit behind the `,` leader, scoped to the focused panel (`panelActionsFor` in `internal/app/actions.go`) so the letters stay mnemonic without each costing a top-level key. Everything that touches the remote or destroys work is parked behind `ViewModeConfirm` rather than running on the keypress; switching and branch deletion are refused up front when the branch is already checked out here or held by a parallel checkout, and a stash is applied rather than popped so the stash survives a mistake. Results arrive as `ActionResultMsg` and reload the repo's summary and detail
- Detail pane: renders whatever the panel cursor sits on, from data the panel load already holds. A pull request lists its failing and in-flight checks by name with the settled ones tallied, capped so a wall of failures cannot cost a frame; a stash shows its diffstat, with `!o` swapping in the full patch under a line cap, rendered by whatever external diff command git or `[diff] external` names (difftastic and friends) and printed with the viewer's own styling intact. Both are bounded because `panelDetailLines` is rebuilt several times per frame
- Cancellation: use `context.Context` and cancel when leaving views or quitting to avoid goroutine leaks

## Testing

The strategy is a layered pyramid: direct state-transition tests as the base, a thin
teatest golden-file layer for visual regression on stable screens, and fixture-based
command sequences (`internal/app/testdata/fixtures/*.fix`) that also generate
`docs/USAGE.md` via `mise run docs:usage`. Golden-file tests run under a build tag
(`go test -tags=golden ./...`, add `-update` to refresh snapshots).

## External Dependencies

- git and jj CLIs are needed only for the VCS types you actually manage; each is assumed to be on `PATH`
- gh (GitHub CLI) is optional and enables PR features for both git and jj repos; non-colocated jj repos get `GIT_DIR` set automatically

## Release Checklist

1. `go test ./...` and `go test -race ./...`
2. Manually test with real git and jj repositories, including batch operations (fetch, prune, cleanup)
3. Update `README.md` if features changed
4. Tag a conventional-commit-driven release (commitizen bump)
