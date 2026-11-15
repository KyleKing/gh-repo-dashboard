package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/kyleking/aragonite/tui/frame"
	"github.com/kyleking/aragonite/tui/keyhint"
	"github.com/kyleking/aragonite/tui/overlay"
)

// helpFromView is the view a legend documents. The filter and sort panels stand for the list.
func helpFromView(mode ViewMode) ViewMode {
	switch mode {
	case ViewModeRepoDetail, ViewModeBranchDetail, ViewModePRMap,
		ViewModeTasks, ViewModeTaskPreview, ViewModeTaskRun, ViewModeTaskLog, ViewModePalette:
		return mode
	default:
		return ViewModeRepoList
	}
}

func (m Model) openHelp() Model {
	m.helpFrom = helpFromView(m.viewMode)
	m.helpPath, m.helpAt = nil, 0
	m.viewMode = ViewModeHelp

	return m
}

func (m Model) closeHelp() Model {
	m.viewMode = m.helpFrom
	m.helpPath, m.helpAt = nil, 0

	return m
}

func (m Model) helpTree() []keyhint.Hint {
	switch m.helpFrom {
	case ViewModeRepoDetail:
		return detailHelpTree()
	case ViewModeBranchDetail:
		return branchHelpTree()
	case ViewModePRMap:
		return prMapHelpTree()
	case ViewModePalette:
		return paletteHelpTree()
	case ViewModeTasks:
		return tasksHelpTree()
	case ViewModeTaskPreview:
		return previewHelpTree()
	case ViewModeTaskRun:
		return runHelpTree()
	case ViewModeTaskLog:
		return logHelpTree()
	default:
		return listHelpTree()
	}
}

func (m Model) helpPage() []keyhint.Hint {
	page, ok := keyhint.At(m.helpTree(), m.helpPath)
	if !ok {
		return m.brighten(viewContext(m.helpFrom), m.helpTree())
	}

	return m.brighten(viewContext(m.helpFrom), page, m.helpPath...)
}

func (m Model) helpRows() []string {
	return keyhint.Column(legendStyles(), m.helpPage(), min(helpBoxWidth, m.viewWidth()-boxMargin))
}

func (m Model) helpTitle() string {
	if len(m.helpPath) == 0 {
		return "keys"
	}

	return strings.Join(m.helpPath, " then ") + " then"
}

func (m Model) helpScreen() screen {
	under := m
	under.viewMode = m.helpFrom
	base := under.baseScreen()

	rows := m.helpRows()
	body := padLines(strings.Split(base.body, "\n"), m.bodyHeight(), 0)
	inner := max(1, min(len(rows), m.bodyHeight()-boxBorder))
	box := overlay.Box(boxStyles(), m.helpTitle(), rows, inner, m.clampedHelpAt(len(rows), inner))

	x := max(m.viewWidth()-lipgloss.Width(box[0])-1, 0)
	base.body = strings.Join(overlay.Blit(body, box, x, len(body)-len(box)), "\n")
	base.hints = m.helpHints()
	base.facts = append([]frame.Fact{{Text: "help", Tone: frame.Accent}}, base.facts...)

	return base
}

func (m Model) clampedHelpAt(rows, inner int) int {
	return max(0, min(m.helpAt, rows-inner))
}

//nolint:mnd // the numbers are this footer's collapse order, not constants used elsewhere
func (m Model) helpHints() []keyhint.Hint {
	back := descClose
	if len(m.helpPath) > 0 {
		back = "up a page"
	}

	return []keyhint.Hint{
		{Key: keyNavPair, What: descScroll, Priority: 3},
		{Key: keyEsc + "/q", What: back, Priority: 5},
		{Key: "?", What: descClose, Priority: 4},
	}
}

// handleHelpKey swallows every key it does not use, so none acts on the view behind.
func (m Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	pressed := msg.String()

	if _, ok := keyhint.At(m.helpTree(), append(slices.Clone(m.helpPath), pressed)); ok {
		m.helpPath = append(slices.Clone(m.helpPath), pressed)
		m.helpAt = 0

		return m, nil
	}

	switch pressed {
	case keyEsc, "backspace":
		if len(m.helpPath) > 0 {
			m.helpPath = m.helpPath[:len(m.helpPath)-1]
			m.helpAt = 0

			return m, nil
		}

		return m.closeHelp(), nil
	case "?":
		return m.closeHelp(), nil
	case "q":
		return m.closeHelp(), nil
	case keyCtrlC:
		return m, tea.Quit
	case "j", keyDown:
		m.helpAt++
	case "k", "up":
		m.helpAt--
	case "pgup", "ctrl+u":
		m.helpAt -= m.bodyHeight() / halfPageDivisor
	case "pgdown", "ctrl+d":
		m.helpAt += m.bodyHeight() / halfPageDivisor
	case "home", "g":
		m.helpAt = 0
	case "end", "G":
		m.helpAt = pastEnd
	}

	m.helpAt = max(0, m.helpAt)

	return m, nil
}

const (
	legendHelp    = "this legend"
	legendRefresh = "refresh, clearing caches"
)

func objectHints() []keyhint.Hint {
	objects := textObjects()
	hints := make([]keyhint.Hint, 0, len(objects)+1)

	for _, obj := range objects {
		hints = append(hints, keyhint.Hint{Key: obj.Key, What: obj.Name})
	}

	return append(hints, keyhint.Hint{What: "the verb's own key again takes the whole filtered set"})
}

func operatorHints() []keyhint.Hint {
	objects := objectHints()

	hints := make([]keyhint.Hint, 0, len(operators()))
	for _, op := range operators() {
		hints = append(hints, keyhint.Hint{
			Key: strings.ToLower(op.Key), What: op.Task, Kids: objects,
		})
	}

	return hints
}

func actionHints(actions []panelAction) []keyhint.Hint {
	hints := make([]keyhint.Hint, 0, len(actions))
	for _, action := range actions {
		hints = append(hints, keyhint.Hint{Key: action.key, What: action.name})
	}

	return hints
}

func panelVerbHints() []keyhint.Hint {
	hints := make([]keyhint.Hint, 0, len(panelOrder))

	for _, id := range panelOrder {
		hints = append(hints, keyhint.Hint{What: panelTitles[id], Head: true})
		hints = append(hints, actionHints(panelActionsFor(id))...)
	}

	return hints
}

func listHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{What: "moving", Head: true},
		{Key: keyNavPair, What: "a row"},
		{Key: keysEnds, What: descEnds},
		{Key: keyEnter, What: "open the repo"},
		{Key: ";", What: "find a branch, stash, note, or PR: #12, b/s/n/r then a space, * fleet-wide"},
		{Key: "]", What: "parallel checkouts of this repo"},
		{Key: keyEsc, What: "close the region, then clear marks, search, and filters"},
		{What: "marking", Head: true},
		{Key: markToggleKey, What: "mark the row and step past it"},
		{Key: visualKey, What: "start a range of rows that every move extends"},
		{What: "narrowing", Head: true},
		{Key: "f", What: "filter panel: a mode key cycles it, * clears, esc closes"},
		{Key: "s", What: "sort panel: a mode key cycles it, [/] reorders the last, * resets"},
		{Key: "/", What: "search: r: b: p: t: n: c: scope it, * ? ^ $ glob or anchor"},
		{What: ":filter takes a boolean expression, like dirty and (ahead or behind)"},
		{What: "doing", Head: true},
		{Key: "v", What: "read the repo under the cursor in full"},
		{Key: actionLeader, What: "verbs for the marked rows, or for the fleet when none are marked", Kids: actionHints(listActions(false))},
		{Key: operatorLeader, What: "a batch task (F fetch, P prune, C cleanup, R refresh PRs), then which repos to run it on", Kids: operatorHints()},
		{Key: shellKey, What: "a shell in the repo under the cursor, back here on exit"},
		{Key: tabKeyTasks + "/" + keyTab, What: "the Tasks tab, on the task due for this repo"},
		{Key: "r", What: legendRefresh},
		{What: "commands", Head: true},
		{Key: ":", What: "command prompt, with :help listing them"},
		{Key: "@:", What: "repeat the last command"},
		{What: ":history lists recent commands, :prs maps open PRs to branches and checkouts"},
		{What: "general", Head: true},
		{Key: "?", What: legendHelp},
		{Key: "q", What: nameQuit},
		{What: "reading NEEDS", Head: true},
		{Key: "~3 ?1", What: "3 changed files and 1 untracked"},
		{Key: "↑2 ↓1", What: "2 commits not pushed, 1 behind the upstream"},
		{Key: "✗ ci 7/9", What: "7 of 9 default-branch workflows failing"},
		{Key: "… ci", What: "default-branch CI still running"},
		{Key: "⚠ shared", What: "the branch is also checked out in another clone or worktree"},
		{Key: "✎ note", What: "a notes file is present"},
		{Key: "≡2", What: "2 stashes"},
		{Key: "→ v0.16.0", What: "the copier template has a newer tag"},
		{Key: "⟳ gc", What: "a task is due on the repo"},
	}
}

func detailHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{What: "moving", Head: true},
		{Key: keyNavPair, What: "a row, crossing from one panel into the next"},
		{Key: keyTab + "/l", What: "the next panel"},
		{Key: "h", What: "the previous panel"},
		{Key: panelJumpKeys(), What: "jump to a panel, as bracketed in its title"},
		{Key: keyEnter, What: "into the detail pane, where j/k scroll and esc returns"},
		{Key: "O", What: "the selected branch full screen, or the checkout's repo"},
		{Key: "space", What: "find within this repo: #12, b/s/n/r then a space, * fleet-wide"},
		{Key: keyEsc + "/q", What: "back to the list"},
		{What: "doing", Head: true},
		{Key: shellKey, What: "a shell in the selected item's repo, back here on exit"},
		{Key: actionLeader, What: "verbs for the focused panel's selection", Kids: panelVerbHints()},
		{Key: "r", What: legendRefresh},
		{What: "general", Head: true},
		{Key: "?", What: legendHelp},
	}
}

func branchHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: "y", What: "copy the branch name"},
		{Key: "c", What: "switch to it"},
		{Key: "p", What: "push it with its tags"},
		{Key: "N", What: "open a PR for it"},
		{Key: "o", What: "open its PR in the browser"},
		{Key: "M", What: "squash-merge its PR and delete the branch"},
		{Key: "r", What: legendRefresh},
		{Key: keyEsc + "/q", What: "back to the repo"},
		{Key: "?", What: legendHelp},
	}
}

func paletteHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{What: "query line", Head: true},
		{What: "every key types, including a, g, and :"},
		{Key: "#12", What: "a pull request by number"},
		{Key: "b s n r", What: "plus a space narrows to branches, stashes, notes, or repos"},
		{Key: "*", What: "widens a repo-scoped find to the fleet"},
		{Key: keyEnter, What: "open the highlighted result where it lives"},
		{Key: keyTab + "/↓", What: "move focus into the results"},
		{Key: keyEsc, What: descClose},
		{What: "results", Head: true},
		{Key: keyNavPair, What: "a result"},
		{Key: markToggleKey, What: "mark the result and step past it"},
		{Key: actionLeader, What: "verbs for the marked results, or every match", Kids: paletteVerbHints()},
		{Key: "/", What: "back to the query line, as does i"},
		{Key: "q", What: descClose},
	}
}

func paletteVerbHints() []keyhint.Hint {
	actions := paletteActionsFor(findPR)

	hints := make([]keyhint.Hint, 0, len(actions))
	for _, action := range actions {
		hints = append(hints, keyhint.Hint{Key: action.key, What: action.name})
	}

	return hints
}

func tasksHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: keyNavPair, What: "a task"},
		{Key: keysEnds, What: descEnds},
		{Key: keyEnter, What: "preview the repos the task would run on: the marked rows, else its where"},
		{Key: tabKeyRepos + "/" + keyEsc, What: "back to the repos"},
		{Key: ":", What: ":run <task> opens the same preview from any screen"},
		{Key: "?", What: legendHelp},
		{Key: "q", What: nameQuit},
	}
}

func previewHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: keyNavPair, What: "a repo"},
		{Key: keyEnter, What: "run on every repo listed, after a prompt when the task asks first"},
		{Key: keyEsc + "/q", What: "back without running"},
		{Key: "?", What: legendHelp},
	}
}

func runHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: keyNavPair, What: "a repo"},
		{Key: keyEnter, What: "that repo's log"},
		{Key: keyCtrlC, What: "cancel the run: running repos stop and queued repos are canceled"},
		{Key: keyEsc + "/q", What: "back, once the run has finished"},
		{Key: "?", What: legendHelp},
	}
}

func logHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: keyNavPair, What: "scroll a line"},
		{Key: "pgup/pgdn", What: "scroll a page"},
		{Key: keysEnds, What: descEnds},
		{Key: keyEsc + "/q", What: "back to the run"},
		{Key: "?", What: legendHelp},
	}
}

func prMapHelpTree() []keyhint.Hint {
	return []keyhint.Hint{
		{Key: keyNavPair, What: "a row"},
		{Key: keysEnds, What: descEnds},
		{Key: keyEnter, What: "open the repo the row belongs to"},
		{Key: "o", What: "open the pull request in the browser"},
		{Key: keyEsc + "/q", What: "back to the list"},
		{Key: "?", What: legendHelp},
	}
}
