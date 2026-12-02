# gh-repo-dashboard

![demo](https://raw.githubusercontent.com/kyleking/gh-repo-dashboard/main/.github/assets/demo.gif)

![The repo list, grouped by what needs you](docs/images/wide-list.png)

![The focused repo view](docs/images/wide-focused.png)

See the status of every git and jj repository under a directory in one dashboard,
with GitHub pull request and CI state beside the local status. Fetch, prune, and
delete merged branches across all of them at once, but you probably want to use one
of these instead:

| Name | Notes |
| --- | --- |
| [gh-dash](https://github.com/dlvhdr/gh-dash) | "A rich terminal UI for GitHub that doesn't break your flow" |
| [ghorg](https://github.com/gabrie30/ghorg) | "Quickly clone or backup massive amounts of org/users repositories into one directory" |
| [git-xargs](https://github.com/gruntwork-io/git-xargs) | "git-xargs is a command-line tool (CLI) for making updates across multiple Github repositories with a single command" |
| [gita](https://github.com/nosarthur/gita) | "Manage many git repos with sanity" |
| [gr](https://github.com/mixu/gr) | "Multiple git repository management tool" |
| [lazygit](https://github.com/jesseduffield/lazygit) | "simple terminal UI for git commands" (single repo, not a multi-repo dashboard) |
| [mani](https://github.com/alajmo/mani) | "CLI tool to help you manage repositories" |
| [meta](https://github.com/mateodelnorte/meta) | "tool for turning many repos into a meta repo" |
| [mu-repo](https://github.com/fabioz/mu-repo) | "Tool to help in dealing with multiple git repositories" |
| [myrepos](https://myrepos.branchable.com/) | "a tool to manage all your version control repositories" |
| [repo](https://android.googlesource.com/tools/repo) | Google's tool for checking out and syncing the many Git repositories behind a single Android build |
| [Sourcegraph](https://sourcegraph.com) | "Universal code search" (Closed source) |
| [tsrc](https://github.com/your-tools/tsrc) | "Manage groups of git repositories" |
| [vcstool](https://github.com/dirk-thomas/vcstool) | "Vcstool is a command line tool designed to make working with multiple repositories easier" |

## Installation

```bash
# GitHub CLI extension
gh extension install kyleking/gh-repo-dashboard
# from source
go build -o gh-repo-dashboard ./cmd/gh-repo-dashboard
```

### Homebrew

```bash
brew install --cask kyleking/tap/gh-repo-dashboard
```

## Quick start

Pass the directories that hold your repositories:

```bash
gh repo-dashboard -depth 2 ~/Developer
```

Move with `j` and `k`, press `K` to show the repo under the cursor without
leaving the list (from 140 columns it is always there), `space` to check it, `enter` to
open it, `T` for the Tasks tab, and `?` for the keymap. It scans the directory you
launch it from. `scan_paths` in the [config file](./docs/configuration.md) names
the fleet that `run` and `-cli` cover, and `f` then `f` switches the list to it,
limited to repos you committed to recently.

Run it inside a repository and it opens that repo directly, listing each branch
with its pull request, CI checks, and which sibling checkout or worktree
currently holds it. `space` checks rows, `V` opens a range, and `,` offers the verbs
for whatever is marked: switch branch, push with `--follow-tags`, open a pull
request, squash-merge one, apply a stash, or open a notes file in `$EDITOR`.
Anything that reaches the remote or destroys work asks for confirmation first.

The TUI logs which command keys you press, per screen, to `~/Sync/.gh-repo-dashboard/usage/`
(or `$GH_REPO_DASHBOARD_USAGE_DIR`), and nothing is logged without one of the two.
Typed search, command, and find text never reaches the log. `gh-repo-dashboard keys`
reads it back as the keys you never press, the ones gone stale, keys pressed where
nothing is bound, and keys that mean different things on different screens. Legends
draw a key brighter the longer it has gone unpressed.
Every run also logs the subcommand and flag names it was given (never their values or
positional arguments), so `keys` reports unused flags the same way.

## What it does not do

- Commit, stage, rebase, or resolve conflicts on its own. The built-in writes are
  `fetch`, remote prune, deleting a branch, applying or dropping a stash,
  switching branch, pushing, and creating or squash-merging a pull request. A
  `[[tasks]]` entry runs whatever shell command you give it
- Replace a single-repo client. Use lazygit or gitui for staging, hunk-level
  work, and history surgery
- Replace `gh`. Pull request data comes from the `gh` CLI, and every non-GitHub
  column still works when `gh` is missing or logged out
- Edit your notes files itself. It reads them, and hands one to `$EDITOR` on
  request so the writing stays yours
- Run as a server or daemon. `--cli`, `--script`, and `run` are one-shot headless runs
- Schedule anything. A task's `every` only marks it due, and `run --due` runs when
  you or your own cron invoke it

Full docs: [./docs](./docs)

## License

MIT
