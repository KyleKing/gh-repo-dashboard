package app

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/kyleking/aragonite/cache"
	"github.com/kyleking/aragonite/forge"
	"github.com/kyleking/aragonite/forge/github"
	"github.com/kyleking/aragonite/tui/handoff"
	"github.com/kyleking/aragonite/tui/split"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/filters"
	"github.com/kyleking/gh-repo-dashboard/internal/models"
)

const (
	textObjectKeyLen     = 2
	branchDetailLogLimit = 20
	statusClearDelay     = 3 * time.Second
)

// Update dispatches msg, then asks for whatever the detail region of the repo
// under the cursor still lacks, wherever the message moved the cursor from.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		next tea.Model
		cmd  tea.Cmd
	)

	if loaded, isCommitLog := msg.(CommitLogLoadedMsg); isCommitLog {
		m.commitLog[loaded.Path] = loaded.Commits
		m.finishFetch(loaded.Path, fetchCommitLog)
		next = m
	} else {
		next, cmd = m.dispatch(msg)
	}

	updated, ok := next.(Model)
	if !ok {
		return next, cmd
	}

	if detail := updated.requestDetail(); detail != nil {
		cmd = tea.Batch(cmd, detail)
	}

	return updated, cmd
}

// dispatch hands an incoming tea.Msg to the handler for its message type.
//
//nolint:gocyclo,cyclop,funlen // flat message-type dispatch; complexity is the case count, not nesting
func (m Model) dispatch(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.help.SetWidth(msg.Width)

		return m, tea.Batch(m.visibleCICmds()...)

	case spinner.TickMsg:
		return m.handleSpinnerTick(msg)

	case tea.KeyMsg:
		return m.routeKeyMsg(msg)

	case ReposDiscoveredMsg:
		return m.handleReposDiscovered(msg)

	case GHAuthCheckedMsg:
		if msg.Message == "" {
			return m, nil
		}

		return m.withFadingStatus(msg.Message)

	case RepoSummaryLoadedMsg:
		return m.handleRepoSummaryLoaded(msg)

	case PRLoadedMsg:
		m.settleSummary(msg.Path, fetchPR, func(s *models.RepoSummary) { s.PRInfo = msg.PRInfo })

		return m, m.snapshotCmd(msg.Path)

	case WorkflowLoadedMsg:
		return m.handleWorkflowLoaded(msg)

	case OpenPRsLoadedMsg:
		return m.handleOpenPRsLoaded(msg)

	case ViewerLoadedMsg:
		m.viewer = msg.Login
		m.resortKeepingCursor()

		return m, nil

	case DueTasksLoadedMsg:
		m.due[msg.Path] = msg.Tasks
		m.resortKeepingCursor()

		return m, m.snapshotCmd(msg.Path)

	case ChangedPathsLoadedMsg:
		m.changedPaths[msg.Path] = msg.Paths
		m.finishFetch(msg.Path, fetchChangedPaths)

		return m, m.snapshotCmd(msg.Path)

	case CopierInfoLoadedMsg:
		return m.handleCopierInfoLoaded(msg)

	case DetailLoadedMsg:
		return m.handleDetailLoaded(msg)

	case NotesContentLoadedMsg:
		return m.handleNotesContentLoaded(msg)

	case BranchDetailLoadedMsg:
		if msg.Path == m.selectedRepo {
			m.branchDetailLoading = false
			m.branchDetail = msg.Detail
		}

		return m, nil

	case PRListLoadedMsg:
		if msg.Path == m.selectedRepo {
			m.prs = msg.PRs
			m = m.snapFocusToShownPanel()
		}

		return m, nil

	case handoff.DoneMsg:
		return m.handleHandoffDone(msg)

	case PRDetailLoadedMsg:
		if msg.Path == m.selectedRepo && msg.Error == nil {
			m.prDetail = msg.Detail
		}

		return m, nil

	case StashDiffLoadedMsg:
		if msg.Path == m.selectedRepo {
			m.stashDiff = withStashText(m.stashDiff, msg.Index, msg.Diff)
		}

		return m, nil

	case StashDiffstatLoadedMsg:
		if msg.Path == m.selectedRepo {
			m.stashDiffstat = withStashText(m.stashDiffstat, msg.Index, msg.Diffstat)
		}

		return m, nil

	case UncommittedDiffLoadedMsg:
		m.uncommittedDiff = withPathText(m.uncommittedDiff, msg.Path, msg.Diff)

		return m, nil

	case UncommittedDiffstatLoadedMsg:
		m.uncommittedDiffstat = withPathText(m.uncommittedDiffstat, msg.Path, msg.Diffstat)

		return m, nil

	case ActionResultMsg:
		return m.handleActionResult(msg)

	case PRMapLoadedMsg:
		m.prMap[msg.Path] = msg
		m.finishFetch(msg.Path, fetchPRMap)

		return m, nil

	case BranchCountLoadedMsg:
		m.branchCount[msg.Path] = msg.Count
		m.finishFetch(msg.Path, fetchBranchCount)

		return m, m.snapshotCmd(msg.Path)

	case CopySuccessMsg:
		return m.withFadingStatus("Copied to clipboard: " + msg.Text)

	case URLOpenedMsg:
		return m.withFadingStatus("Opened in browser: " + msg.URL)

	case StatusMsg:
		return m.withFadingStatus(msg.Message)

	case ClearStatusMsg:
		m.statusMessage = ""
		return m, nil

	case RefreshCompleteMsg:
		return m.withFadingStatus("Data refreshed")

	case RunProgressMsg:
		return m.handleRunProgress(msg)

	case RunDoneMsg:
		return m.handleRunDone(msg)

	case RunLogLoadedMsg:
		return m.handleRunLogLoaded(msg)

	case TaskHistoryLoadedMsg:
		m.taskHistory = msg.History

		return m, nil

	case ErrorMsg:
		return m, nil
	}

	return m, nil
}

// settleSummary applies a fetch's result to path's summary when the list still
// holds one, and marks the fetch settled either way, so a value arriving for a
// repo that has since gone stops reading as in flight.
func (m *Model) settleSummary(path string, kind fetchKind, apply func(*models.RepoSummary)) {
	m.applyToSummary(path, apply)
	m.finishFetch(path, kind)
}

func (m *Model) applyToSummary(path string, apply func(*models.RepoSummary)) {
	if summary, ok := m.summaries[path]; ok {
		apply(&summary)
		m.summaries[path] = summary
	}
}

// withFadingStatus shows text and schedules its own removal, which is what
// every message reporting a finished action wants.
func (m Model) withFadingStatus(text string) (tea.Model, tea.Cmd) {
	m.statusMessage = text

	return m, clearStatusAfterDelay()
}

// routeKeyMsg dispatches a key press to the handler for the current mode
// (search, command-bar, or one of the view modes).
func (m Model) routeKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.recordKey(msg)

	if newM, cmd, handled := m.routeModalKey(msg); handled {
		return newM, cmd
	}
	if notice, ok := m.movedNotice(msg); ok {
		return m, statusCmd(notice)
	}
	if newM, cmd, handled := m.handleChordKey(msg); handled {
		return newM, cmd
	}
	switch m.viewMode {
	case ViewModeFilter:
		return m.handleFilterKey(msg)
	case ViewModeSort:
		return m.handleSortKey(msg)
	case ViewModeRepoDetail:
		return m.handleDetailKey(msg)
	case ViewModeBranchDetail:
		return m.handleBranchDetailKey(msg)
	case ViewModeTaskRun:
		return m.handleRunKey(msg)
	case ViewModeTasks:
		return m.handleTasksKey(msg)
	case ViewModeTaskPreview:
		return m.handlePreviewKey(msg)
	case ViewModeTaskLog:
		return m.handleLogKey(msg)
	case ViewModeConfirm:
		return m.handleConfirmKey(msg)
	case ViewModePRMap:
		return m.handlePRMapKey(msg)
	default:
		return m.handleKey(msg)
	}
}

// movedNotice answers a key whose job moved, unless a menu or an operator is
// waiting for that key as its next press.
func (m Model) movedNotice(msg tea.KeyMsg) (string, bool) {
	if m.panelActions || m.pendingOperator != "" || m.publishPending || m.pendingTop {
		return "", false
	}

	return movedNotice(m.keyContext(), msg.String())
}

// routeModalKey sends a text prompt, help, and the find their keys before the
// chord keys see them, since a query must be able to hold a g or a colon.
func (m Model) routeModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case m.searching:
		next, cmd := m.handleSearchKey(msg)

		return next, cmd, true
	case m.commandMode:
		next, cmd := m.handleCommandKey(msg)

		return next, cmd, true
	}

	switch m.viewMode { //nolint:exhaustive // every other mode takes its keys after the chords
	case ViewModeHelp:
		next, cmd := m.handleHelpKey(msg)

		return next, cmd, true
	case ViewModePalette:
		next, cmd := m.handlePaletteKey(msg)

		return next, cmd, true
	}

	return m, nil, false
}

// handleReposDiscovered records the discovered repo paths and kicks off a
// summary load for each.
func (m Model) handleReposDiscovered(msg ReposDiscoveredMsg) (tea.Model, tea.Cmd) {
	if msg.Gen != m.scopeGen {
		return m, nil
	}

	m.fleetHidden = msg.Hidden
	m.repoPaths = msg.Paths
	m.loadingCount = len(msg.Paths)
	m.loadedCount = 0

	if len(msg.Paths) == 0 {
		m.loading = false
	}

	m.updateFilteredPaths()

	cmds := make([]tea.Cmd, 0, len(msg.Paths)+1)
	for _, path := range msg.Paths {
		m.seedSnapshot(path)
		cmds = append(cmds, loadRepoSummaryCmd(path, m.scopeGen))
	}

	// Scanning from inside a repo has nothing to list, so open it directly.
	// esc still falls back to the one-row list.
	if len(msg.Paths) == 1 && m.viewMode == ViewModeRepoList {
		m.selectedRepo = msg.Paths[0]
		m.viewMode = ViewModeRepoDetail
		m.focusedPanel = panelBranches
		m.detailCursor = 0
		cmds = append(cmds, loadDetailCmd(m.selectedRepo))
	}

	return m, tea.Batch(cmds...)
}

// handleRepoSummaryLoaded merges a loaded repo summary and, once every repo
// has reported in, ends the initial loading state.
func (m Model) handleRepoSummaryLoaded(msg RepoSummaryLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.Gen != m.scopeGen {
		return m, nil
	}

	m.loadedCount++

	// A seeded row keeps its remote-derived cells until each fetch lands its
	// own value: the summary read only covers the local half, so a plain
	// overwrite would blank the cells it just painted for a round trip.
	if seeded, ok := m.summaries[msg.Path]; ok {
		msg.Summary.PRInfo = seeded.PRInfo
		msg.Summary.OpenPRs = seeded.OpenPRs
		msg.Summary.CI = seeded.CI
		msg.Summary.TemplateInfo = seeded.TemplateInfo
	}
	m.summaries[msg.Path] = msg.Summary

	var cmds []tea.Cmd
	if msg.Error == nil {
		cmds = append(cmds, m.followUpCmds(msg.Summary)...)
		cmds = append(cmds, m.snapshotCmd(msg.Path))
	}

	if m.loadedCount >= m.loadingCount {
		m.loading = false
		m.updateFilteredPaths()
		cmds = append(cmds, m.visibleCICmds()...)
	}

	return m, tea.Batch(cmds...)
}

const staleReads = 2

// followUpCmds starts the per-repo fetches a loaded summary enables, recording
// each as in flight so the cell it fills reads as pending until it lands. A
// repo with no upstream has no pull request to ask about, and its commands are
// nil, so nothing is recorded for it.
func (m *Model) followUpCmds(summary models.RepoSummary) []tea.Cmd {
	started := []struct {
		kind fetchKind
		cmd  tea.Cmd
	}{
		{fetchPR, loadPRCmd(summary.Path, summary.RemoteID, summary.Branch, summary.Upstream)},
		{fetchOpenPRs, loadOpenPRsCmd(summary.Path, summary.RemoteID, summary.Upstream)},
		{fetchBranchCount, loadBranchCountCmd(summary.Path)},
		{fetchTemplate, loadCopierInfoCmd(summary.Path)},
	}

	cmds := make([]tea.Cmd, 0, len(started)+staleReads)
	for _, start := range started {
		if start.cmd == nil {
			continue
		}
		m.startFetch(summary.Path, start.kind)
		cmds = append(cmds, start.cmd)
	}

	return append(cmds,
		staleOpenPRsCmd(summary.Path, summary.RemoteID, summary.Upstream),
		staleDefaultBranchCICmd(summary.Path, summary.RemoteID))
}

// handleWorkflowLoaded draws a cached value only until a live read lands. A
// failed live read leaves a cached value standing.
func (m Model) handleWorkflowLoaded(msg WorkflowLoadedMsg) (tea.Model, tea.Cmd) {
	cell := fetchKey{msg.Path, fetchCI}

	if msg.Stale {
		if m.freshness[cell] != freshnessNone {
			return m, nil
		}

		if msg.Miss {
			m.freshness[cell] = freshnessMiss

			return m, nil
		}

		m.applyToSummary(msg.Path, func(s *models.RepoSummary) { s.CI = msg.CI })
		m.freshness[cell] = freshnessStale
		m.rememberCIBranch(msg.Path, msg.Branch)
		m.resortKeepingCursor()

		return m, nil
	}

	var cmds []tea.Cmd
	if msg.Error == nil {
		m.applyToSummary(msg.Path, func(s *models.RepoSummary) { s.CI = msg.CI })
		m.freshness[cell] = freshnessFresh
		m.rememberCIBranch(msg.Path, msg.Branch)
		cmds = append(cmds, m.snapshotCmd(msg.Path))
	}

	m.finishFetch(msg.Path, fetchCI)
	m.resortKeepingCursor()
	cmds = append(cmds, m.visibleCICmds()...)

	return m, tea.Batch(cmds...)
}

func (m *Model) rememberCIBranch(path, branch string) {
	if branch == "" {
		return
	}

	if m.ciBranch == nil {
		m.ciBranch = make(map[string]string)
	}

	m.ciBranch[path] = branch
}

func (m Model) handleOpenPRsLoaded(msg OpenPRsLoadedMsg) (tea.Model, tea.Cmd) {
	cell := fetchKey{msg.Path, fetchOpenPRs}

	if msg.Stale {
		if m.freshness[cell] != freshnessNone {
			return m, nil
		}

		if msg.Miss {
			m.freshness[cell] = freshnessMiss

			return m, nil
		}

		m.applyToSummary(msg.Path, func(s *models.RepoSummary) { s.OpenPRs = msg.PRs })
		m.freshness[cell] = freshnessStale
		m.resortKeepingCursor()

		return m, nil
	}

	if msg.Error == nil {
		m.applyToSummary(msg.Path, func(s *models.RepoSummary) { s.OpenPRs = msg.PRs })
		m.freshness[cell] = freshnessFresh
	}

	m.finishFetch(msg.Path, fetchOpenPRs)
	m.resortKeepingCursor()

	if msg.Error == nil {
		return m, m.snapshotCmd(msg.Path)
	}

	return m, nil
}

func (m Model) handleCopierInfoLoaded(msg CopierInfoLoadedMsg) (tea.Model, tea.Cmd) {
	m.settleSummary(msg.Path, fetchTemplate, func(s *models.RepoSummary) { s.TemplateInfo = msg.Info })
	m.resortKeepingCursor()

	if m.taskSel == nil {
		return m, m.snapshotCmd(msg.Path)
	}

	summary, ok := m.summaries[msg.Path]
	if !ok {
		return m, m.snapshotCmd(msg.Path)
	}

	return m, tea.Batch(m.snapshotCmd(msg.Path), loadDueTasksCmd(*m.taskSel, summary))
}

// resortKeepingCursor keeps the cursor on its repo as rows reorder. A cursor on the first row stays there.
func (m *Model) resortKeepingCursor() {
	if m.cursor == 0 || m.cursor >= len(m.filteredPaths) {
		m.updateFilteredPaths()

		return
	}

	selected := m.filteredPaths[m.cursor]
	m.updateFilteredPaths()

	if at := slices.Index(m.filteredPaths, selected); at >= 0 {
		m.cursor = at
	}
}

// handleSpinnerTick advances the loading spinner. The tick chain stops once
// nothing is loading, so an idle dashboard issues no further redraws.
func (m Model) handleSpinnerTick(msg spinner.TickMsg) (tea.Model, tea.Cmd) {
	if !m.anyLoading() {
		return m, nil
	}

	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)

	return m, cmd
}

// handleDetailLoaded stores the loaded repo detail (branches, stashes,
// worktrees, PRs, notes) and fills the detail pane for whatever the cursor
// already sits on.
func (m Model) handleDetailLoaded(msg DetailLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.Path != m.selectedRepo {
		return m, nil
	}

	m.detailLoading = false
	m.branches = msg.Branches
	m.deletableBranches = msg.DeletableBranches
	m.stashes = msg.Stashes
	m.worktrees = msg.Worktrees
	m.prs = msg.PRs
	m.notesFiles = msg.NotesFiles
	m.newestFile = msg.NewestFile
	m.newestFileTime = msg.NewestFileTime
	m = m.snapFocusToShownPanel()

	return m, m.panelDetailCmd()
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if newM, cmd, handled := m.handleGrammarKey(msg); handled {
		return newM, cmd
	}

	if newM, handled := m.handleCursorKey(msg); handled {
		return newM, tea.Batch(newM.visibleCICmds()...)
	}

	if newM, handled := m.handleModeKey(msg); handled {
		return newM, nil
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, m.keys.Enter):
		return m.handleEnterKey()

	case key.Matches(msg, m.keys.Find):
		return m.openPalette()

	case key.Matches(msg, m.keys.Back):
		return m.handleBackKey()

	case key.Matches(msg, m.keys.Refresh):
		return m.handleRefresh()

	case key.Matches(msg, m.keys.Search):
		return m.openSearch()

	case key.Matches(msg, m.keys.Detail):
		return m.toggleDetail()

	case msg.String() == shellKey:
		return m.handleShellKey()

	case key.Matches(msg, m.keys.Tab), msg.String() == tabKeyTasks:
		return m.openTasksOnDue()
	}

	return m, nil
}

// handleGrammarKey answers everything that composes: a menu already open, an
// operator mid-sentence, a leader, a mark. Order is the design. An operator
// waiting for its object owns the keyboard, because "ar" is a text object and
// "a" is the menu leader, and only the operator's own state tells them apart.
// Handled is false if msg belongs to none of them.
func (m Model) handleGrammarKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case m.panelActions:
		next, cmd := m.handlePanelActionKey(msg)

		return next, cmd, true

	case m.pendingOperator != "":
		next, cmd := m.handleOperatorPendingKey(msg)

		return next, cmd, true
	}

	if newM, handled := m.handleLeaderKey(msg); handled {
		return newM, nil, true
	}

	if key.Matches(msg, m.keys.Repeat) {
		next, cmd := m.repeatLastCommand()

		return next, cmd, true
	}

	if newM, handled := m.handleMarkKey(msg); handled {
		return newM, nil, true
	}

	return m, nil, false
}

// handleLeaderKey answers the verb leader. Handled is false if msg is
// anything else.
func (m Model) handleLeaderKey(msg tea.KeyMsg) (Model, bool) {
	if msg.String() == actionLeader {
		m.panelActions = true

		return m, true
	}

	return m, false
}

// handleModeKey handles the keys that only swap which full-screen mode is
// showing. Handled is false if msg didn't match any of them.
func (m Model) handleModeKey(msg tea.KeyMsg) (Model, bool) {
	switch {
	case key.Matches(msg, m.keys.Help):
		return m.openHelp(), true

	case key.Matches(msg, m.keys.Filter):
		m.viewMode = ViewModeFilter
		return m, true

	case key.Matches(msg, m.keys.Sort):
		m.viewMode = ViewModeSort
		m.sortCursor = 0

		return m, true
	}

	return m, false
}

// handlePRMapKey drives the fleet map: movement, opening the repo behind a
// row, and opening a pull request in the browser.
func (m Model) handlePRMapKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	entries := m.buildPRMap()

	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back):
		m.viewMode = ViewModeRepoList
		m.prMapCursor = 0

		return m, nil

	case key.Matches(msg, m.keys.Up):
		m.prMapCursor = max(m.prMapCursor-1, 0)
		return m, nil

	case key.Matches(msg, m.keys.Down):
		m.prMapCursor = min(m.prMapCursor+1, max(len(entries)-1, 0))
		return m, nil

	case key.Matches(msg, m.keys.Top):
		m.prMapCursor = 0
		return m, nil

	case key.Matches(msg, m.keys.Bottom):
		m.prMapCursor = max(len(entries)-1, 0)
		return m, nil

	case key.Matches(msg, m.keys.Enter):
		return m.openPRMapRepo(entries)

	case key.Matches(msg, m.keys.OpenURL):
		if m.prMapCursor < len(entries) && entries[m.prMapCursor].HasPR() {
			return m, openURLCmd(entries[m.prMapCursor].PR.URL)
		}

		return m, nil
	}

	return m, nil
}

func (m Model) openPRMapRepo(entries []prMapEntry) (tea.Model, tea.Cmd) {
	if m.prMapCursor >= len(entries) {
		return m, nil
	}

	repo := entries[m.prMapCursor].Repo
	for _, path := range m.filteredPaths {
		if filepath.Base(path) == repo {
			m.prMapCursor = 0

			return m.openRepo(path)
		}
	}

	return m, nil
}

// openPRMap loads every visible repo's pull requests and branch list, then
// shows the fleet map. The pull request call is the per-repo list the detail
// view already makes; the branch list is local git.
func (m Model) openPRMap() (Model, tea.Cmd) {
	m.viewMode = ViewModePRMap
	m.prMapCursor = 0

	cmds := make([]tea.Cmd, 0, len(m.filteredPaths)+1)
	for _, path := range m.filteredPaths {
		m.startFetch(path, fetchPRMap)
		cmds = append(cmds, loadPRMapCmd(path, m.summaries[path].RemoteID, m.summaries[path].Upstream))
	}
	cmds = append(cmds, m.spinner.Tick)

	return m, tea.Batch(cmds...)
}

// handleChordKey resolves the keys that either complete a pending two-key
// chord or start one: "gg" to jump to the top, "gp" for parallel checkouts, and
// ":" to open the command bar.
func (m Model) handleChordKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case m.pendingTop:
		m.pendingTop = false

		switch {
		case key.Matches(msg, m.keys.TopPrefix):
			return m.moveToTop(), nil, true
		case msg.String() == peersKey && m.viewMode == ViewModeRepoList:
			next, cmd := m.openCheckouts()

			return next, cmd, true
		}

		return m, nil, true

	case key.Matches(msg, m.keys.TopPrefix):
		m.pendingTop = true
		return m, nil, true

	case key.Matches(msg, m.keys.Command):
		m.commandMode = true
		m.commandInput.Reset()
		m.completionCandidates = nil
		m.commandInput.Focus()

		return m, nil, true
	}

	return m, nil, false
}

func (m Model) moveToTop() Model {
	switch m.viewMode {
	case ViewModeRepoDetail:
		m.detailCursor = 0
	case ViewModePRMap:
		m.prMapCursor = 0
	case ViewModeTasks:
		m.tasksCursor = 0
	case ViewModeTaskPreview:
		m.preview.cursor = 0
	case ViewModeTaskRun:
		m.run.cursor = 0
	case ViewModeTaskLog:
		m.runLog.at = 0
	default:
		m.cursor = 0
	}

	return m
}

// openSearch starts a fresh search. The buffer and the committed query are
// both cleared, so the prompt and the filtered list agree from the first
// keystroke instead of appending to whatever was searched last.
func (m Model) openSearch() (tea.Model, tea.Cmd) {
	m.searching = true
	m.searchInput.SetValue("")
	m.searchText = ""
	m.searchInput.Focus()
	m.updateFilteredPaths()
	m.cursor = 0

	return m, nil
}

// visibleCICmds requests CI for the repos currently on screen that have not
// been asked for yet. Nothing is fetched for rows the user has never seen,
// which keeps a 62-repo fleet from spending 62 calls to draw one screen.
func (m *Model) visibleCICmds() []tea.Cmd {
	rowHeight := 1
	if m.isCompact() {
		rowHeight = compactRowHeight
	}

	window := m.visibleRepoRange(rowHeight)

	var cmds []tea.Cmd
	for i := window.start; i < window.end; i++ {
		path := m.filteredPaths[i]
		if m.ciRequested[path] {
			continue
		}

		if m.ciRequested == nil {
			m.ciRequested = make(map[string]bool)
		}
		m.ciRequested[path] = true
		m.startFetch(path, fetchCI)
		cmds = append(cmds, loadDefaultBranchCICmd(path, m.summaries[path].RemoteID))
	}

	return cmds
}

func (m Model) handleNotesContentLoaded(msg NotesContentLoadedMsg) (tea.Model, tea.Cmd) {
	if m.notesPreview == nil {
		m.notesPreview = make(map[string][]models.NoteFileContent)
	}
	m.notesPreview[msg.Path] = msg.Files
	m.finishFetch(msg.Path, fetchNotes)

	return m, nil
}

// toggleDetail opens or closes the detail region below the table. A terminal
// too short to seat one would swallow the keypress with nothing on screen to
// explain it, so it says so instead.
func (m Model) toggleDetail() (tea.Model, tea.Cmd) {
	if !m.detailToggleable() {
		return m, nil
	}

	m.detailOpen = !m.detailOpen

	if m.detailOpen && m.detailPlacement() == split.None {
		m.detailOpen = false
		m.statusMessage = "Terminal too short for the detail region"

		return m, clearStatusAfterDelay()
	}

	return m, nil
}

// handleCursorKey handles the repo-list cursor movement keys (up/down/top/
// bottom). Handled is false if msg didn't match any of them.
func (m Model) handleCursorKey(msg tea.KeyMsg) (Model, bool) {
	switch {
	case key.Matches(msg, m.keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}

	case key.Matches(msg, m.keys.Down):
		if m.cursor < len(m.filteredPaths)-1 {
			m.cursor++
		}

	case key.Matches(msg, m.keys.Top):
		m.cursor = 0

	case key.Matches(msg, m.keys.Bottom):
		if len(m.filteredPaths) > 0 {
			m.cursor = len(m.filteredPaths) - 1
		}

	default:
		return m, false
	}

	return m, true
}

// handleEnterKey opens the detail view for the selected repo, from the repo list.
func (m Model) handleEnterKey() (tea.Model, tea.Cmd) {
	if m.viewMode != ViewModeRepoList || m.cursor >= len(m.filteredPaths) {
		return m, nil
	}

	return m.openRepo(m.filteredPaths[m.cursor])
}

// handleBackKey pops the current view back to its parent, if it has one.
func (m Model) handleBackKey() (tea.Model, tea.Cmd) {
	switch m.viewMode {
	case ViewModeRepoDetail:
		if last := len(m.repoStack) - 1; last >= 0 {
			previous := m.repoStack[last]
			m.repoStack = m.repoStack[:last]

			return m.openRepo(previous)
		}

		m.viewMode = ViewModeRepoList
	case ViewModeBranchDetail:
		m.viewMode = ViewModeRepoDetail
	case ViewModeFilter:
		m.viewMode = ViewModeRepoList
	case ViewModeSort:
		m.viewMode = ViewModeRepoList
	case ViewModeRepoList:
		return m.dismissListLayer()
	default:
		// no back transition from this view
	}

	return m, nil
}

// dismissListLayer closes one layer of the repo list, most recently opened
// first: the detail region, then the search text, then the filters. The list
// itself has no parent to pop to, so a back key with nothing open does
// nothing rather than leaving the fleet.
func (m Model) dismissListLayer() (tea.Model, tea.Cmd) {
	if cleared, did := m.clearMarks(); did {
		return cleared, statusCmd("Marks cleared")
	}

	switch {
	case m.detailPlacement() == split.Below:
		m.detailOpen = false

		return m, nil

	case m.searchText != "":
		m.searchText = ""
		m.searchInput.SetValue("")
		m.updateFilteredPaths()
		m.cursor = 0

		return m, statusCmd("Search cleared")

	case m.filtersActive():
		m.ResetFilters()
		m.updateFilteredPaths()
		m.cursor = 0

		return m, statusCmd("Filters cleared")
	}

	return m, statusCmd("q quits")
}

func (m Model) handleOperatorPendingKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	op, ok := lookupOperator(m.pendingOperator)
	if !ok {
		m.pendingOperator = ""
		m.pendingObject = ""

		return m, nil
	}

	keyStr := msg.String()
	switch {
	case keyStr == keyEsc:
		m.pendingOperator = ""
		m.pendingObject = ""

		return m, nil

	// The operator's own key repeated means "the whole filtered set". The menu
	// opens it on the lowercase letter and the operator is named by the
	// capital, so either spelling repeats it.
	case strings.EqualFold(keyStr, m.pendingOperator) && m.pendingObject == "":
		m.pendingOperator = ""
		return m.runNamed(op.Task, op.Task, m.filteredPaths)
	}

	m.pendingObject += keyStr
	if len(m.pendingObject) < textObjectKeyLen {
		if hasTextObjectPrefix(m.pendingObject) {
			return m, nil
		}
		m.pendingOperator = ""
		m.pendingObject = ""

		return m, statusCmd("Unknown text object: " + keyStr)
	}

	objKey := m.pendingObject
	m.pendingOperator = ""
	m.pendingObject = ""

	obj, found := lookupTextObject(objKey)
	if !found {
		return m, statusCmd("Unknown text object: " + objKey)
	}

	paths := m.resolveTextObject(obj)
	if len(paths) == 0 {
		return m, statusCmd("No repos match " + obj.Name)
	}

	return m.runNamed(op.Task, fmt.Sprintf("%s (%s)", op.Task, obj.Name), paths)
}

func hasTextObjectPrefix(prefix string) bool {
	for _, obj := range textObjects() {
		if strings.HasPrefix(obj.Key, prefix) {
			return true
		}
	}

	return false
}

// handleDetailVerbKey answers the keys that run a verb on the focused panel's
// selection: the menu, the publish chord, and yank. Handled is false for any other key.
func (m Model) handleDetailVerbKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case m.panelActions:
		next, cmd := m.handlePanelActionKey(msg)

		return next, cmd, true

	case m.publishPending:
		m.publishPending = false
		next, cmd := m.runRole(rolePublish, msg.String())

		return next, cmd, true
	}

	switch msg.String() {
	case actionLeader:
		m.panelActions = true

		return m, nil, true
	case publishKey:
		m.publishPending = true

		return m, statusCmd(publishPrompt), true
	case yankKey:
		next, cmd := m.runRole(roleYank, "")

		return next, cmd, true
	}

	return m, nil, false
}

func (m Model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if next, cmd, handled := m.handleDetailVerbKey(msg); handled {
		return next, cmd
	}

	panels := m.panelSet(m.gridWidth())
	if p, ok := panelForKey(panels, msg.String()); ok {
		return m.focusPanel(p.id)
	}

	if m.detailFocused {
		return m.handleDetailPaneKey(msg)
	}

	if newM, cmd, handled := m.handlePanelMoveKey(msg, panels); handled {
		return newM, cmd
	}

	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back):
		return m.handleBackKey()

	case key.Matches(msg, m.keys.Refresh):
		return m.handleRefresh()

	case key.Matches(msg, m.keys.Find):
		return m.openPalette()

	case msg.String() == shellKey:
		return m.handleShellKey()

	case key.Matches(msg, m.keys.Enter):
		m.detailFocused = true
		m.detailScroll = 0

		return m, nil

	case key.Matches(msg, m.keys.OpenDetail):
		return m.handleDetailOpenKey()

	case key.Matches(msg, m.keys.Help):
		return m.openHelp(), nil
	}

	return m, nil
}

// handlePanelMoveKey handles movement within the panel column: between panels
// and between the rows of the focused one. Handled is false if msg didn't
// match any of them.
func (m Model) handlePanelMoveKey(msg tea.KeyMsg, panels []panelContent) (tea.Model, tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.Tab), key.Matches(msg, m.keys.Right):
		model, cmd := m.cyclePanel(panels, 1)
		return model, cmd, true

	case key.Matches(msg, m.keys.Left):
		model, cmd := m.cyclePanel(panels, -1)
		return model, cmd, true

	case key.Matches(msg, m.keys.Up):
		model, cmd := m.moveDetailCursor(panels, -1)
		return model, cmd, true

	case key.Matches(msg, m.keys.Down):
		model, cmd := m.moveDetailCursor(panels, 1)
		return model, cmd, true

	case key.Matches(msg, m.keys.Top):
		m.detailCursor = 0
		return m, nil, true

	case key.Matches(msg, m.keys.Bottom):
		if maxIdx := m.detailListLen() - 1; maxIdx >= 0 {
			m.detailCursor = maxIdx
		}

		return m, nil, true
	}

	return m, nil, false
}

// handleDetailPaneKey drives the detail pane once enter has moved focus into
// it: movement scrolls the text rather than changing what is selected, and the
// write actions still apply to the item the pane is describing.
func (m Model) handleDetailPaneKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back), key.Matches(msg, m.keys.Left):
		m.detailFocused = false
		m.detailScroll = 0

		return m, nil

	case msg.String() == shellKey:
		return m.handleShellKey()

	case key.Matches(msg, m.keys.Up):
		return m.scrollDetailPane(-1), nil

	case key.Matches(msg, m.keys.Down):
		return m.scrollDetailPane(1), nil

	case key.Matches(msg, m.keys.Top):
		m.detailScroll = 0
		return m, nil

	case key.Matches(msg, m.keys.Bottom):
		m.detailScroll = m.maxDetailScroll()
		return m, nil

	case msg.String() == "]":
		return m.jumpDiffFile(1), nil

	case msg.String() == "[":
		return m.jumpDiffFile(-1), nil

	case key.Matches(msg, m.keys.Refresh):
		return m.handleRefresh()

	case key.Matches(msg, m.keys.Find):
		return m.openPalette()

	case key.Matches(msg, m.keys.Enter), key.Matches(msg, m.keys.OpenDetail):
		return m.handleDetailOpenKey()

	case key.Matches(msg, m.keys.Help):
		return m.openHelp(), nil
	}

	return m, nil
}

// diffFileHeader recognizes the line that opens each file's hunk, scanned to
// jump between files in an expanded diff pane (stash, Status, or Peers). Git's
// own patch format leads with "diff --git a/"; difftastic's inline format (the
// external viewer this app wires diff.external to) instead prints a bare
// "path --- language" header with no line-number gutter.
var diffFileHeader = regexp.MustCompile(`^\S.* --- \S+$`)

// isDiffFileHeader reports whether line opens a new file's diff, once any
// external viewer's own ANSI styling is stripped.
func isDiffFileHeader(line string) bool {
	clean := strings.TrimSpace(ansi.Strip(line))

	return strings.HasPrefix(clean, "diff --git a/") || diffFileHeader.MatchString(clean)
}

// jumpDiffFile scrolls the detail pane to the next (delta > 0) or previous
// (delta < 0) file boundary in a rendered diff. A diffstat has no such
// boundary, so it leaves the scroll position untouched.
func (m Model) jumpDiffFile(delta int) Model {
	pane := m.detailPaneSize()
	lines := m.panelDetailLines(pane.width)

	var boundaries []int
	for i, line := range lines {
		if isDiffFileHeader(line) {
			boundaries = append(boundaries, i)
		}
	}

	target := -1
	if delta > 0 {
		for _, b := range boundaries {
			if b > m.detailScroll {
				target = b
				break
			}
		}
	} else {
		for _, boundarie := range slices.Backward(boundaries) {
			if boundarie < m.detailScroll {
				target = boundarie
				break
			}
		}
	}

	if target < 0 {
		return m
	}

	m.detailScroll = min(target, m.maxDetailScroll())

	return m
}

// scrollDetailPane moves the detail pane by delta lines, clamped so the last
// line of text never scrolls past the top of the pane.
func (m Model) scrollDetailPane(delta int) Model {
	m.detailScroll = min(max(m.detailScroll+delta, 0), m.maxDetailScroll())

	return m
}

func (m Model) maxDetailScroll() int {
	pane := m.detailPaneSize()

	return max(len(m.panelDetailLines(pane.width))-pane.height, 0)
}

// handleActionKey routes the write-action keys shared by the repo-detail,
// branch-detail, and PR-detail views.
func (m Model) handleActionKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.CheckoutPR):
		return m.startCheckoutPR()

	case key.Matches(msg, m.keys.SwitchBranch):
		return m.startSwitchBranch()
	}

	return m, nil
}

// snapFocusToShownPanel moves focus off a panel the grid does not draw (a jj
// repo's Stashes) and clamps the row cursor to what the focused panel still lists, so
// the cursor is never parked on a box that is not drawn or a row that is gone.
// Call it wherever a message replaces the focused repo's lists.
func (m Model) snapFocusToShownPanel() Model {
	panels := m.panelSet(m.gridWidth())
	if len(panels) == 0 {
		return m
	}

	if m.focusedPanel == panelStatus {
		return m
	}

	for _, p := range panels {
		if p.id == m.focusedPanel {
			m.detailCursor = min(m.detailCursor, max(m.panelRowCount(p.id)-1, 0))

			return m
		}
	}

	m.focusedPanel = panels[0].id
	m.detailCursor = 0
	m.detailScroll = 0

	return m
}

// focusPanel moves the cursor to a panel's first row.
func (m Model) focusPanel(id panelID) (tea.Model, tea.Cmd) {
	return m.selectPanelRow(id, 0)
}

// selectPanelRow puts the cursor on one row of one panel and loads whatever the
// detail pane now needs. It also hands focus back to the panel column, because
// a key naming a panel is a request to be in that panel, not in the pane
// describing its old selection.
func (m Model) selectPanelRow(id panelID, cursor int) (tea.Model, tea.Cmd) {
	m.focusedPanel = id
	m.detailCursor = max(cursor, 0)
	m.detailFocused = false
	m.detailScroll = 0

	return m, m.panelDetailCmd()
}

// cyclePanel moves focus delta panels along the grid, wrapping around.
func (m Model) cyclePanel(panels []panelContent, delta int) (tea.Model, tea.Cmd) {
	if len(panels) == 0 {
		return m, nil
	}

	at := panelIndex(panels, m.focusedPanel)
	if at < 0 && delta < 0 {
		at = len(panels)
	}

	next := (at + delta + len(panels)) % len(panels)

	return m.focusPanel(panels[next].id)
}

// moveDetailCursor moves the row cursor by delta. The panel column reads as one
// vertical list, so a move off either end of a panel carries into its
// neighbor: a panel holding one row, or none at all, would otherwise swallow
// the key and leave the movement keys looking dead.
func (m Model) moveDetailCursor(panels []panelContent, delta int) (tea.Model, tea.Cmd) {
	next := m.detailCursor + delta
	if next >= 0 && next < m.detailListLen() {
		m.detailCursor = next
		m.detailScroll = 0

		return m, m.panelDetailCmd()
	}

	return m.crossPanel(panels, delta)
}

// crossPanel carries a row move off the end of one panel into the next, landing
// on the row nearest the boundary just crossed. It stops at the two ends of the
// column rather than wrapping, since tab is the key that cycles.
func (m Model) crossPanel(panels []panelContent, delta int) (tea.Model, tea.Cmd) {
	at := panelIndex(panels, m.focusedPanel)
	if at < 0 && delta < 0 {
		return m, nil
	}

	next := at + delta
	if next < 0 || next >= len(panels) {
		return m, nil
	}

	cursor := 0
	if delta < 0 {
		cursor = m.panelRowCount(panels[next].id) - 1
	}

	return m.selectPanelRow(panels[next].id, cursor)
}

// panelDetailCmd fetches whatever the detail pane needs for the newly
// selected item, and nothing when the pane can render from cached data.
func (m Model) panelDetailCmd() tea.Cmd {
	switch {
	case m.focusedPanel == panelPRs:
		pr, ok := m.selectedPanelPR()
		if !ok || m.prDetail.Number == pr.Number {
			return nil
		}

		return loadPRDetailCmd(m.selectedRepo, m.summaries[m.selectedRepo].RemoteID, pr.Number)

	case m.focusedPanel == panelBranches && m.detailCursor < len(m.branches):
		return m.branchDetailCmd(m.branches[m.detailCursor])

	case m.focusedPanel == panelStashes && m.detailCursor < len(m.stashes):
		return m.stashDetailCmd(m.stashes[m.detailCursor].Index)

	case m.focusedPanel == panelStatus:
		if m.summaries[m.selectedRepo].UncommittedCount() > 0 {
			return m.uncommittedDetailCmd(m.selectedRepo)
		}

	case m.focusedPanel == panelPeers:
		if checkout, ok := m.selectedPanelCheckout(); ok && checkout.Dirty {
			return m.uncommittedDetailCmd(checkout.Path)
		}
	}

	return nil
}

// branchDetailCmd loads a branch's commits, and the working tree's diff when the
// branch is the checked-out one with uncommitted work, since that diff is shown
// beside its commits.
func (m Model) branchDetailCmd(branch vcs.BranchInfo) tea.Cmd {
	var cmds []tea.Cmd

	if m.branchDetail.Branch.Name != branch.Name {
		cmds = append(cmds, loadBranchDetailCmd(m.selectedRepo, branch.Name))
	}

	if branch.IsCurrent && m.summaries[m.selectedRepo].UncommittedCount() > 0 {
		cmds = append(cmds, m.uncommittedDetailCmd(m.selectedRepo))
	}

	return tea.Batch(cmds...)
}

// openingPanel is the section the focused view opens with the cursor in: the
// one holding the repo's most urgent NEEDS item, or Branches for a quiet repo.
func (m Model) openingPanel(path string) panelID {
	summary, ok := m.summaries[path]
	if !ok {
		return panelBranches
	}

	n := m.needsOf(summary)

	switch {
	case n.ciFailing > 0:
		return panelCI
	case n.turn > 0:
		return panelPRs
	case n.changed+n.untracked+n.ahead > 0:
		return panelBranches
	case n.shared:
		return panelPeers
	case n.note:
		return panelNotes
	}

	return panelBranches
}

func withStashText(texts map[int]string, index int, text string) map[int]string {
	if texts == nil {
		texts = make(map[int]string)
	}
	texts[index] = text

	return texts
}

func withPathText(texts map[string]string, path, text string) map[string]string {
	if texts == nil {
		texts = make(map[string]string)
	}
	texts[path] = text

	return texts
}

// stashDetailCmd fetches whichever of the stash's diffstat or full patch the
// detail pane is showing, and nothing when that one is already cached.
func (m Model) stashDetailCmd(index int) tea.Cmd {
	if m.stashFullDiff {
		if _, loaded := m.stashDiff[index]; loaded {
			return nil
		}

		return loadStashDiffCmd(m.selectedRepo, index, m.detailPaneSize().width-diffBodyIndent)
	}

	if _, loaded := m.stashDiffstat[index]; loaded {
		return nil
	}

	return loadStashDiffstatCmd(m.selectedRepo, index)
}

// uncommittedDetailCmd fetches whichever of the working tree's diffstat or
// full patch the detail pane is showing for repoPath (the current repo for
// Status, a peer checkout for Peers), and nothing when that one is already
// cached.
func (m Model) uncommittedDetailCmd(repoPath string) tea.Cmd {
	if m.uncommittedFullDiff {
		if _, loaded := m.uncommittedDiff[repoPath]; loaded {
			return nil
		}

		return loadUncommittedDiffCmd(repoPath, m.detailPaneSize().width-diffBodyIndent)
	}

	if _, loaded := m.uncommittedDiffstat[repoPath]; loaded {
		return nil
	}

	return loadUncommittedDiffstatCmd(repoPath)
}

// handleDetailOpenKey opens the branch-detail or PR-detail view for the
// currently selected row.
func (m Model) handleDetailOpenKey() (tea.Model, tea.Cmd) {
	switch {
	case m.focusedPanel == panelBranches && m.detailCursor < len(m.branches):
		m.selectedBranch = m.branches[m.detailCursor]
		m.branchDetail = models.BranchDetail{} // Clear previous detail
		m.branchDetailLoading = true
		m.viewMode = ViewModeBranchDetail

		return m, tea.Batch(loadBranchDetailCmd(m.selectedRepo, m.selectedBranch.Name), m.spinner.Tick)

	case m.focusedPanel == panelPeers:
		return m.jumpToCheckout()

	default:
		return m, nil
	}
}

// openCheckouts drills into the repo under the cursor and lands on its
// parallel-checkout tab, so the peer set is one key away from the fleet list.
func (m Model) openCheckouts() (tea.Model, tea.Cmd) {
	if m.cursor >= len(m.filteredPaths) {
		return m, nil
	}

	next, cmd := m.openRepo(m.filteredPaths[m.cursor])

	opened, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	opened.focusedPanel = panelPeers

	return opened, cmd
}

// jumpToCheckout re-roots the focused view on the parallel checkout under the
// cursor, pushing the current repo so esc walks back out. Checkouts that
// discovery never scanned (a worktree outside the scan paths) have no summary
// to show, so they are left alone.
func (m Model) jumpToCheckout() (tea.Model, tea.Cmd) {
	checkouts := m.RepoCheckouts()
	if m.detailCursor >= len(checkouts) {
		return m, nil
	}

	target := checkouts[m.detailCursor].Path
	if _, known := m.summaries[target]; !known {
		m.statusMessage = "No scanned repo at " + target
		return m, nil
	}

	m.repoStack = append(m.repoStack, m.selectedRepo)

	return m.openRepo(target)
}

// openRepo points the focused view at a repo and clears the tab data the
// previous one left behind.
func (m Model) openRepo(path string) (tea.Model, tea.Cmd) {
	m.selectedRepo = path
	m.viewMode = ViewModeRepoDetail
	m.focusedPanel = m.openingPanel(path)
	m.detailCursor = 0
	m.detailFocused = false
	m.detailScroll = 0
	m.prDetail = forge.PRDetail{}
	m.branches = nil
	m.stashes = nil
	m.worktrees = nil
	m.prs = nil
	m.notesFiles = nil
	m.stashDiffstat = nil
	m.stashDiff = nil
	m.stashFullDiff = true
	m.uncommittedDiffstat = nil
	m.uncommittedDiff = nil
	m.uncommittedFullDiff = true
	m.branchDetail = models.BranchDetail{}
	m.detailLoading = true

	return m, tea.Batch(loadDetailCmd(path), m.spinner.Tick)
}

// publishPrompt names what the publish key waits for.
const publishPrompt = "publish: p push, n new PR, m squash-merge, esc cancels"

// publishLetter runs what the publish key's second press names on the branch
// view's branch. Any other key cancels.
func (m Model) publishLetter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "p":
		return m.startPushBranch()
	case "n":
		return m.startCreatePR()
	case "m":
		return m.startSquashMergePR()
	}

	return m, nil
}

func (m Model) handleBranchDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.publishPending {
		m.publishPending = false

		return m.publishLetter(msg)
	}

	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back):
		m.viewMode = ViewModeRepoDetail
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		return m.handleRefresh()

	case key.Matches(msg, m.keys.Yank):
		return m, copyToClipboardCmd(m.branchDetail.Branch.Name)

	case key.Matches(msg, m.keys.Publish):
		m.publishPending = true

		return m, statusCmd(publishPrompt)

	case key.Matches(msg, m.keys.OpenURL):
		if m.branchDetail.PRInfo != nil && m.branchDetail.PRInfo.URL != "" {
			return m, openURLCmd(m.branchDetail.PRInfo.URL)
		}

		return m, nil

	case key.Matches(msg, m.keys.Help):
		return m.openHelp(), nil
	}

	return m.handleActionKey(msg)
}

func (m Model) detailListLen() int {
	return m.panelRowCount(m.focusedPanel)
}

// panelRowCount is how many rows a panel offers the cursor. Status reports
// state rather than listing anything, so it offers none and the column treats
// it as a single stop.
func (m Model) panelRowCount(id panelID) int {
	switch id {
	case panelPRs:
		return len(m.sectionPRs())
	case panelCI:
		return len(m.ciWorkflows())
	case panelBranches:
		return len(m.branches)
	case panelStashes:
		return len(m.stashes)
	case panelPeers:
		return len(m.RepoCheckouts())
	case panelNotes:
		return len(m.notesFiles)
	case panelStatus:
		return 0
	}

	return 0
}

func (m Model) handleRefresh() (Model, tea.Cmd) {
	var cmds []tea.Cmd

	cmds = append(cmds, func() tea.Msg {
		cache.ClearAll()
		return RefreshCompleteMsg{ViewMode: m.viewMode}
	})

	switch m.viewMode {
	case ViewModeRepoList:
		m.resetListData()
		cmds = append(cmds, m.discoverCmd())

	case ViewModeRepoDetail:
		// Clear detail views when refreshing repo detail
		m.branches = nil
		m.stashes = nil
		m.worktrees = nil
		m.prs = nil
		m.notesFiles = nil
		m.branchDetail = models.BranchDetail{}
		m.detailLoading = true

		if m.selectedRepo != "" {
			cmds = append(cmds, loadDetailCmd(m.selectedRepo))
			if summary, ok := m.summaries[m.selectedRepo]; ok && summary.Upstream != "" {
				cmds = append(cmds, loadOpenPRsCmd(m.selectedRepo, summary.RemoteID, summary.Upstream))
			}
		}

	case ViewModeBranchDetail:
		// Clear branch detail when refreshing
		m.branchDetail = models.BranchDetail{}
		m.branchDetailLoading = true

		if m.selectedRepo != "" && m.selectedBranch.Name != "" {
			cmds = append(cmds, loadBranchDetailCmd(m.selectedRepo, m.selectedBranch.Name))
		}

	default:
		// no per-view refresh behavior for this view
	}

	if m.anyLoading() {
		cmds = append(cmds, m.spinner.Tick)
	}

	return m, tea.Batch(cmds...)
}

// resetListData drops everything loaded for the repos on the list, including
// the views downstream of them, ahead of a fresh discovery.
func (m *Model) resetListData() {
	m.loading = true
	m.summaries = make(map[string]models.RepoSummary)
	m.freshness = make(map[fetchKey]freshness)
	m.due = make(map[string][]string)
	m.changedPaths = make(map[string][]string)
	m.commitLog = make(map[string][]vcs.CommitInfo)
	m.branchCount = make(map[string]int)
	// Every fetch is reissued from discovery, so the old bookkeeping would
	// otherwise suppress the new CI requests and leave phantom pending cells.
	m.fetching = nil
	m.ciRequested = nil
	m.branches = nil
	m.stashes = nil
	m.worktrees = nil
	m.prs = nil
	m.branchDetail = models.BranchDetail{}
}

// switchScope toggles between the launch roots and the fleet, rescanning from
// the new roots through the same discovery as the first load.
func (m Model) switchScope() (tea.Model, tea.Cmd) {
	if reason := m.fleet.unavailable(); reason != "" {
		m.statusMessage = reason

		return m, clearStatusAfterDelay()
	}

	m.fleetScope = !m.fleetScope
	m.scopeGen++
	m.scanPaths = m.hereRoots

	if m.fleetScope {
		m.scanPaths = m.fleet.Roots
	}

	m.fleetHidden = 0
	m.repoPaths = nil
	m.cursor = 0
	m.resetListData()
	m.updateFilteredPaths()

	return m, tea.Batch(m.discoverCmd(), m.spinner.Tick)
}

func (m Model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back):
		m.viewMode = ViewModeRepoList

		return m, nil

	case msg.String() == "*":
		m.ResetFilters()

	case msg.String() == "x" && m.predicateText != "":
		m.SetPredicate("", nil)

	case msg.String() == scopeKey:
		return m.switchScope()

	default:
		i := slices.IndexFunc(models.SelectableFilterModes(), func(mode models.FilterMode) bool {
			return msg.String() == mode.ShortKey()
		})
		if i < 0 {
			return m, nil
		}

		m.CycleFilterState(models.SelectableFilterModes()[i])
	}

	m.updateFilteredPaths()
	m.cursor = 0

	return m, nil
}

func (m Model) handleSortKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == keyCtrlC:
		return m, tea.Quit

	case key.Matches(msg, m.keys.Back):
		m.viewMode = ViewModeRepoList

		return m, nil

	case msg.String() == "<":
		m.MoveSortUp()

	case msg.String() == ">":
		m.MoveSortDown()

	case msg.String() == "*":
		m.ResetSorts()

	default:
		i := slices.IndexFunc(m.activeSorts, func(s models.ActiveSort) bool { return msg.String() == s.ShortKey() })
		if i < 0 {
			return m, nil
		}

		m.sortCursor = i
		m.CycleSortState(m.activeSorts[i].Mode)
	}

	m.updateFilteredPaths()

	return m, nil
}

func (m Model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyEsc:
		m.searching = false
		m.searchInput.Blur()

		return m, nil

	case keyEnter:
		m.searching = false
		m.searchText = m.searchInput.Value()
		m.searchInput.Blur()
		m.updateFilteredPaths()
		m.cursor = 0

		return m, nil

	case keyCtrlC:
		return m, tea.Quit
	}

	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	m.searchText = m.searchInput.Value()
	m.updateFilteredPaths()
	m.cursor = 0

	return m, cmd
}

func (m Model) handleCommandKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyEsc:
		m.commandMode = false
		m.commandInput.Blur()

		return m, nil

	case keyEnter:
		line := m.commandInput.Value()
		m.commandMode = false
		m.commandInput.Blur()

		return m.ExecuteCommand(line)

	case keyCtrlC:
		return m, tea.Quit

	case keyTab:
		m.completeCommand()
		return m, nil
	}

	m.completionCandidates = nil
	var cmd tea.Cmd
	m.commandInput, cmd = m.commandInput.Update(msg)

	return m, cmd
}

// commandCompletionCandidates computes the completion candidates for the
// token under the cursor, each paired with its own one-line description:
// every registered command if completing the first word, or that command's
// own Complete/Describe funcs for its arguments. The bool is false if the
// first word doesn't resolve to a completable command.
func (m Model) commandCompletionCandidates() ([]CompletionCandidate, bool) {
	line := m.commandInput.Value()
	fields := strings.Fields(line)
	endsWithSpace := strings.HasSuffix(line, " ")

	if len(fields) == 0 || (len(fields) == 1 && !endsWithSpace) {
		prefix := ""
		if len(fields) == 1 {
			prefix = fields[0]
		}

		return m.registry.CandidatesWithDescriptions(prefix), true
	}

	cmd, found := m.registry.Lookup(fields[0])
	if !found || cmd.Complete == nil {
		return nil, false
	}

	args := fields[1:]
	if endsWithSpace {
		args = append(args, "")
	}

	names := cmd.Complete(m, args)
	candidates := make([]CompletionCandidate, len(names))
	for i, name := range names {
		desc := ""
		if cmd.Describe != nil {
			desc = cmd.Describe(m, name)
		}
		candidates[i] = CompletionCandidate{Name: name, Description: desc}
	}

	return candidates, true
}

// completeCommand cycles through completion candidates for the token
// under the cursor; the candidate set is pinned on first tab press.
func (m *Model) completeCommand() {
	if m.completionCandidates == nil {
		candidates, ok := m.commandCompletionCandidates()
		if !ok {
			return
		}
		m.completionCandidates = candidates
		m.completionIndex = 0
	} else {
		m.completionIndex = (m.completionIndex + 1) % len(m.completionCandidates)
	}

	if len(m.completionCandidates) == 0 {
		m.completionCandidates = nil
		return
	}

	line := m.commandInput.Value()
	fields := strings.Fields(line)
	candidate := m.completionCandidates[m.completionIndex].Name

	var newLine string
	switch {
	case len(fields) == 0:
		newLine = candidate
	case strings.HasSuffix(line, " "):
		newLine = strings.Join(fields, " ") + " " + candidate
	default:
		newLine = strings.Join(append(fields[:len(fields)-1], candidate), " ")
	}

	m.commandInput.SetValue(newLine)
	m.commandInput.CursorEnd()
}

// notesSearchPrefix scopes a search to note content. It's handled entirely in
// this package rather than internal/filters, since note bodies (m.notesPreview)
// are only ever loaded here.
const notesSearchPrefix = "n:"

func (m *Model) updateFilteredPaths() {
	m.refreshShared()

	ranks := make(map[string]int, len(m.repoPaths))
	for _, path := range m.repoPaths {
		ranks[path] = m.attentionRank(path)
	}

	rank := func(path string) int { return ranks[path] }

	if strings.HasPrefix(m.searchText, notesSearchPrefix) {
		filtered := filters.FilterReposMulti(m.listableRepos(), m.summaries, m.activeFilters)
		filtered = m.searchNotes(filtered, strings.TrimPrefix(m.searchText, notesSearchPrefix))
		m.filteredPaths = filters.SortPathsMulti(filtered, m.summaries, m.activeSorts, rank)
	} else {
		m.filteredPaths = filters.FilterAndSortMulti(
			m.listableRepos(),
			m.summaries,
			m.activeFilters,
			m.activeSorts,
			m.searchText,
			rank,
		)
	}

	if m.predicate != nil {
		var matched []string
		for _, path := range m.filteredPaths {
			if summary, ok := m.summaries[path]; ok && m.predicate(summary) {
				matched = append(matched, path)
			}
		}
		m.filteredPaths = matched
	}

	if m.cursor >= len(m.filteredPaths) {
		if len(m.filteredPaths) > 0 {
			m.cursor = len(m.filteredPaths) - 1
		} else {
			m.cursor = 0
		}
	}
}

// searchNotes filters paths to those whose loaded notes contain query,
// case-insensitively. A repo whose notes haven't loaded yet (m.notesPreview
// has no entry for it) simply doesn't match, the same pending-data behavior
// the rest of the app already has for other async fields.
func (m *Model) searchNotes(paths []string, query string) []string {
	queryLower := strings.ToLower(query)

	var results []string

	for _, path := range paths {
		for _, note := range m.notesPreview[path] {
			if filters.GlobMatch(queryLower, strings.ToLower(note.Content)) {
				results = append(results, path)

				break
			}
		}
	}

	return results
}

// repoNameList names the repos an action covers, abbreviating a long set so
// the confirmation stays one line.
func repoNameList(paths []string) string {
	const shown = 4

	names := make([]string, 0, shown)
	for _, path := range paths[:min(shown, len(paths))] {
		names = append(names, filepath.Base(path))
	}

	list := strings.Join(names, ", ")
	if len(paths) > shown {
		list += fmt.Sprintf(" +%d more", len(paths)-shown)
	}

	return list
}

// deletableBranches marks local, non-current branches whose tip matches a
// merged pull request's head OID as safe to delete. Best-effort: a missing gh
// yields an empty set rather than failing the detail load.
func deletableBranches(ctx context.Context, path, remoteID string, branches []vcs.BranchInfo) map[string]bool {
	heads, err := github.GetMergedPRHeads(ctx, path, remoteID)
	if err != nil || len(heads) == 0 {
		return nil
	}

	deletable := make(map[string]bool)
	for _, b := range branches {
		if b.IsCurrent || b.IsRemote || b.Head == "" {
			continue
		}
		if oid, ok := heads[b.Name]; ok && oid == b.Head {
			deletable[b.Name] = true
		}
	}

	return deletable
}

func findDefaultBranch(branches []vcs.BranchInfo) string {
	for _, branch := range branches {
		if vcs.IsDefaultBranchName(branch.Name) {
			return branch.Name
		}
	}

	return ""
}
