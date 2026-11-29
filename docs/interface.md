# Interface

## Keys

Press `?` for the legend of the view you are in. It is a scrolling box (`j`/`k`,
`pgup`/`pgdn`), and a key that waits on a second press, like `,` or `P`, opens its
own page that `esc` leaves. Trust it over this page, which lists only enough to
start.

| Key | Action |
|-----|--------|
| `j` / `k` | Move down / up |
| `enter` | Open the repo under the cursor |
| `esc` | Go back one level, never quit |
| `/` | Fuzzy search by name |
| `f` / `s` | Filter and sort panels, floating at the bottom right |
| `:` | Command mode |
| `r` / `ctrl+l` | Refresh, clearing caches |
| `space` / `V` | Check (mark) the row under the cursor / open a line-wise range motions extend |
| `,` | Verbs for what is checked, or for whatever the current view has selected |
| `!` | Shell in the repo, back here on `exit` |
| `Y` / `P` | Yank the selection's reference / publish it: `P` then `p` push, `n` new PR, `m` squash-merge |
| `T` / `R` / `tab` | Switch to the Tasks tab, back to Repos, or to the other tab |
| `K` | Show or hide the detail of the repo under the cursor |
| `g p` | Parallel checkouts of the repo under the cursor |
| `.` | Repeat the last `:command` |
| `?` | Help legend |
| `q` | Quit from the list or the Tasks tab, and go back or close elsewhere |

Batch operations are a menu verb plus a text object, so `, f` alone waits for a
scope when nothing is checked. `space` checks rows, and a verb run with rows checked
takes them without asking, so `space space space , f` fetches three repos you
pointed at. See [batch operations](./batch-operations.md).

Everything that writes lives behind `,` and `P` rather than on keys of its own, which
keeps the single-key namespace for moving around and means the verbs on offer
always match what is checked or selected. `,` then a letter runs one:

| Where | Verbs |
|---|---|
| Repo list | `f` fetch, `p` prune remote, `c` cleanup merged, `r` refresh PRs, each then a text object |
| Status | `f` fetch, `p` prune remote, `c` cleanup merged, `o` open on remote |
| Branches | `s` switch, `d` delete, `o` open on remote |
| Peers | `d` toggle the uncommitted diff |
| Stashes | `a` apply, `d` drop, `o` toggle the full diff |
| Notes | `e` edit in `$EDITOR` |

`Y` copies what the focused panel selects (a path, branch name, PR number, or run URL).
`P` is the publish chord on a branch or PR row: `P p` pushes, `P n` opens a PR, and
`P m` squash-merges. The branch view takes the same chord.

Anything that reaches the remote or destroys work asks first: push, new PR,
squash-merge, PR checkout, prune, cleanup, branch delete, and stash drop. Answer
with `y` or `enter` to go ahead, `n` or `esc` to back out. Switching, fetching,
and applying a stash run straight away, because each is recoverable: a failed
switch changes nothing and refuses branches already checked out here or in a
parallel checkout, and applying a stash leaves the stash in place.

## Views

The header line names the screen, carries its counts (`3 dirty` in the warning
color, `8 failing CI` in the error color, `2 your turn` in the accent, `15 behind
template` and `1 task due` muted, with zero counts left out; active filters and
marks in the accent), and shows the tab strip at its right. The footer is pinned to the last row with the keys on offer bracketed
inside their words, and a status message fades at its right end after three
seconds. A sort shows as `▴` or `▾` on its column title.

The repository list is the starting view. `enter` opens the focused repo view as one
surface. The header line carries the repo's identity and the same NEEDS tokens the list
does. The left column stacks sections split by labeled rules, with no boxes: Pull
requests, CI (one row per workflow, failing first), Branches, Peers, Stashes, and Notes.
Each section is as tall as its rows, and an empty one collapses to its rule. The view
opens with the cursor in the section that holds the repo's first NEEDS item (failing CI,
then a PR waiting on you, then local work, a shared branch, a note) and in Branches when
the repo is quiet. A jj repo has no Stashes section.

Behind one vertical rule the detail pane shows what the rows do not: a branch's recent
commits, a PR's failing checks and description, a workflow's failing jobs, a note's text.
The split never moves, and focus shows only as the accent on a section rule and the
cursor. Below 100 columns the detail pane stacks under the sections with at least six
rows guaranteed. Each rule carries its jump key at the right end (`1` to `6`, in the order
the sections stack), and `0` selects the repo itself, where the detail pane lists its identity
facts and `,` offers the repo-wide actions. `tab` and `l` move to the next section, `h`
to the previous, and `j`/`k` walk the column as one list, crossing from the last row of
one section into the first of the next.

`enter` hands the keyboard to the detail pane, where `j`/`k` scroll its text and
`esc` hands it back to the sections. `!` opens a shell in the repo (any row, in the list or here)
and returns to the dashboard on `exit`. `O` opens the selected branch in its own full-screen view.

`;` opens the universal find, scoped to the repo you are in and fleet-wide from
the list (`*` widens a repo-scoped query). The find opens with
focus on its query line, where every key types, including `,`, `g`, and `:`. Type
`#12` for a pull request number, `b`, `s`, `n`, or `r` plus a space to narrow to
branches, stashes, notes, or repos, or plain text to search everything. `enter`
opens the highlighted result where it lives.

`tab`, `down`, or `ctrl-n` moves focus into the results, where letters are
commands: `j`/`k` move, `space` checks a row, `tab` returns to the query line, and `,` offers verbs for the
marked set (or every match), including committing its repos to the marked-repos
text object so batch operators compose with the find. `/` or `i` returns to the
query line, and `?` shows this legend. `q` closes the find from the results, and `ctrl-c` quits from either focus.

Launched from inside a repository, the scan finds only that one repo and the
detail view opens straight away. `esc` still steps back to the one-row list.

## Tasks tab

`T` opens the Tasks tab beside Repos, and `R` or `esc` returns. It lists every
task, the ones in `config.toml` first and the built-ins after, with its
description, `where`, how many repos have it due, and the last run's age and
outcome. The cursor row's recent runs (the last 10) show beneath the list. When
the repo under the Repos cursor has a due task, `T` lands on that task, which is
what the `⟳` token in its NEEDS cell names.

`enter` on a task previews the repos it would run on: the rows you marked in the
list, or else every repo its `where` selects. Each row shows its branch, when the
task last ran there, and whether it is due. `esc` leaves without running. `enter`
runs it, after a prompt when the task has `confirm = true`. `:run <task>` opens
the same preview from any screen.

A run shows one row per repo with its status, exit code, duration, and what the
task reported, filling in as repos finish. `enter` on a row opens that repo's log
in a scrolling pane (`j`/`k`, `pgup`/`pgdn`, `gg`/`G`, and `esc` to return), and
`ctrl-c` cancels the run. `esc` returns to the task list once the run is over.

Filter (`f`), sort (`s`), and the verb menu (`,`) float as a which-key panel at the
bottom right of the list without moving a line of it. A filter key toggles its
filter and keeps the panel open, `*` clears every filter, and `esc` closes it. The
sort panel numbers the active sorts in priority order, and `<` and `>` move the sort
you pressed last. Active filters, the `:filter` predicate, and a `/` search show as
chips on the line above the table header, and the header reads "N of M repos".
![The filter panel over the list, with the detail of the selected repo](images/wide-filter.png)

The filter panel's `f` entry switches the scope between the directories you
launched from and the fleet, which is `scan_paths` limited to repos with a commit
by you in the last `fleet_active` (180 days by default). In the fleet scope a chip
reads `fleet · 71 active of 85`, so repos the activity filter hides are counted
rather than missing. With no `scan_paths` the entry is dimmed and says so. The
headless modes (`-cli`, `-script`, `run`) always cover all of `scan_paths`.

## Detail region

![The detail region beside the repo list](images/wide-detail.png)

One region shows the repo under the cursor, placed by width:

| Width | Placement |
|-------|-----------|
| 140 columns and up | Beside the table, which stops at 100 cells. Always shown |
| 100 to 139 | Below the table, 60% of the body. `K` shows and hides it |
| Under 100 | None. `enter` opens the focused view |

It holds the repo's NEEDS items in words, then the state behind them (changed
paths, the template's installed and latest tags, and local branches with unpushed
commits), pull requests, CI, the last five commits, and the repo's notes in full.
The heading names the repo as `owner/name`, with the owner taken from the origin
remote and lowercased (the parent directory when there is no remote). A fact with
nothing to say is left out, a section still loading says `reading…` rather than
`none`, and a note taller than its share has its middle elided so both ends
survive. A terminal too short to seat the region below the table says so in the
status line. `esc` closes it, then clears the search, then the filters.

Help (`?`) floats over the current view. A batch run replaces the view with a run screen, one row per repo,
until you leave it with `esc` after it finishes. `ctrl-c` cancels a run in
progress.

## Repo list columns

NAME, BRANCH, NEEDS, PRs, and MODIFIED. NEEDS is the one place the list says
what a repo asks of you, and it is blank for a quiet repo. Each token has its own
color, and the order never changes:

| Token | Meaning | Color |
|---|---|---|
| `~3 ?1` | 3 changed files and 1 untracked | warning |
| `↑2` | 2 commits not pushed | warning |
| `↓1` | 1 commit behind the upstream | muted |
| `✗ ci 7/9` | 7 of 9 default-branch workflows failing | error |
| `… ci` | default-branch CI still running | muted |
| `⚠ shared` | the branch is also checked out in a sibling clone or worktree | warning |
| `✎ note` | a notes file is present | accent |
| `≡2` | 2 stashes | muted |
| `→ v0.16.0` | the copier template has a newer tag | muted |
| `⟳ gc` | a [task](./configuration.md#tasks) is due on the repo | muted |

PRs counts the repo's open pull requests, whichever branch is checked out. When
one waits on you it adds `#31 ←you` in the accent: your pull request has changes
requested, or is approved with no failing check, or a review was requested of
you. `has_pr` matches any open pull request, and `branch_pr` matches a pull
request on the checked-out branch.

Rows fall into two groups under labeled rules. NEEDS YOU holds a repo with
uncommitted or unpushed work, a branch shared with another checkout, failing
default-branch CI, or a pull request waiting on you. It sorts failing CI first,
then unpushed, then dirty, then the rest, newest first within each. QUIET holds
the others by most recent change, with the names muted. Behind, notes, stashes,
template drift, and due tasks show in NEEDS but never move a repo up, so chores
do not bury real work. Sorting by anything else (`s`) turns the groups off.

Below 100 columns each repo is a two-line record. The first line holds the name,
branch, and PRs, and the second holds the NEEDS tokens with the age against the
right edge, so failing CI still shows. The records fit down to 50 columns. A
narrower terminal shows a resize message in place of the dashboard.

Pull requests and CI draw from the last cache the moment a repo's summary loads,
however old, and fresh reads replace them as they land. A value still waiting on a
fresh read draws muted, and a spinner shows only where nothing was cached.

## Branch list columns

BRANCH, UPSTREAM, STATUS, PR, CHECKS, CHECKED OUT, and LAST COMMIT.

PR shows the open pull request's number with `✓` for approved, `✗` for changes
requested, or `draft`. CHECKS rolls its CI up as `passing 3/3`. CHECKED OUT reads
`here` for the branch this working copy is on and `⧉ folder` for a branch another
checkout holds, and `c` refuses to switch to the latter until that folder frees
it.

## Loading marks

`·` marks a value still being read and `—` one the dashboard has read and found
empty, so a quiet repo can be told from an unread one. The header counts the same
thing twice over: `Loading 8/54` while the repos are being read, then `Fetching 31`
counting down the pull request, template, and CI reads that follow.

The list has no column for stash counts beyond `≡N`, worktree counts, or the
per-workflow CI breakdown. Those appear in the focused view's panels, and the
branch detail pane spells workflow status out as words, such as
`passing (3/4 passing)`. Selecting a pull request names its failing and
still-running checks, tallying the settled ones, so a red rollup can be read
without leaving the panel.

## Notes files

The dashboard collects every configured notes filename it finds at a repo root,
so a repo holding three of them shows all three. The defaults are `.doing`,
`doing.md`, `doing.txt`, and `TODO.md`, and
[configuration](./configuration.md) overrides the list. The dashboard only reads
them: the Notes panel's `, e` verb hands the file to `$EDITOR` and reloads the
repo when the editor exits, so any change is one your editor made.
