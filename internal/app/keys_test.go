//nolint:testpackage // Model internals are tested directly by design; see ROADMAP.md
package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/models"
)

// Repo paths used as fixtures across this package's tests.
const (
	testRepo1Path = "/repo1"
	testRepoPath  = "/test/repo"
)

func keyPress(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func newListModel(paths ...string) Model {
	m := New(nil, 1)
	m.loading = false
	m.repoPaths = paths
	for _, p := range paths {
		m.summaries[p] = models.RepoSummary{RepoSummary: vcs.RepoSummary{Path: p}}
	}
	m.updateFilteredPaths()

	return m
}

func TestHelpToggle(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)

	updatedModel, _ := m.Update(keyPress('?'))
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeHelp {
		t.Errorf("expected ViewModeHelp, got %v", m.viewMode)
	}

	updatedModel, _ = m.Update(keyPress('?'))
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeRepoList {
		t.Errorf("expected ViewModeRepoList after toggle, got %v", m.viewMode)
	}
}

func TestQuitKey(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)

	_, cmd := m.Update(keyPress('q'))
	if cmd == nil {
		t.Error("quit key should return a command")
	}
}

func TestFilterModalOpenClose(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)

	updatedModel, _ := m.Update(keyPress('f'))
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeFilter {
		t.Errorf("expected ViewModeFilter, got %v", m.viewMode)
	}

	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeRepoList {
		t.Errorf("expected ViewModeRepoList after esc, got %v", m.viewMode)
	}
}

func TestSortModalOpenClose(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.sortCursor = 3

	updatedModel, _ := m.Update(keyPress('s'))
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeSort {
		t.Errorf("expected ViewModeSort, got %v", m.viewMode)
	}
	if m.sortCursor != 0 {
		t.Errorf("opening sort modal should reset sortCursor, got %d", m.sortCursor)
	}

	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = mustModel(t, updatedModel)
	if m.viewMode != ViewModeRepoList {
		t.Errorf("expected ViewModeRepoList after esc, got %v", m.viewMode)
	}
}

func TestEnterOpensRepoDetail(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha", "/beta")
	m.cursor = 1
	m.focusedPanel = panelPeers
	m.detailCursor = 3

	updatedModel, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mustModel(t, updatedModel)

	if m.viewMode != ViewModeRepoDetail {
		t.Errorf("expected ViewModeRepoDetail, got %v", m.viewMode)
	}
	if m.selectedRepo != "/beta" {
		t.Errorf("expected selectedRepo /beta, got %q", m.selectedRepo)
	}
	if m.focusedPanel != panelBranches || m.detailCursor != 0 {
		t.Error("entering detail should reset tab and cursor")
	}
	if cmd == nil {
		t.Error("entering detail should return a load command")
	}
}

func TestEnterOnEmptyListIsNoop(t *testing.T) {
	t.Parallel()
	m := newListModel()

	updatedModel, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mustModel(t, updatedModel)

	if m.viewMode != ViewModeRepoList {
		t.Errorf("empty list enter should not change view mode, got %v", m.viewMode)
	}
	if m.selectedRepo != "" {
		t.Errorf("empty list enter should not select a repo, got %q", m.selectedRepo)
	}
	if cmd != nil {
		t.Error("empty list enter should not return a command")
	}
}

func TestCursorMovement(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		paths      []string
		cursor     int
		keys       []tea.KeyPressMsg
		wantCursor int
	}{
		{"down moves", []string{"/a", "/b", "/c"}, 0, []tea.KeyPressMsg{keyPress('j')}, 1},
		{"down clamps at bottom", []string{"/a", "/b"}, 1, []tea.KeyPressMsg{keyPress('j')}, 1},
		{"up moves", []string{"/a", "/b"}, 1, []tea.KeyPressMsg{keyPress('k')}, 0},
		{"up clamps at top", []string{"/a", "/b"}, 0, []tea.KeyPressMsg{keyPress('k')}, 0},
		{"gg goes to top", []string{"/a", "/b", "/c"}, 2, []tea.KeyPressMsg{keyPress('g'), keyPress('g')}, 0},
		{"a lone g waits for its pair", []string{"/a", "/b", "/c"}, 2, []tea.KeyPressMsg{keyPress('g')}, 2},
		{"G goes to bottom", []string{"/a", "/b", "/c"}, 0, []tea.KeyPressMsg{keyPress('G')}, 2},
		{"G on empty list stays 0", nil, 0, []tea.KeyPressMsg{keyPress('G')}, 0},
		{"down on empty list stays 0", nil, 0, []tea.KeyPressMsg{keyPress('j')}, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newListModel(tt.paths...)
			m.cursor = tt.cursor

			for _, key := range tt.keys {
				updatedModel, _ := m.Update(key)
				m = mustModel(t, updatedModel)
			}

			if m.cursor != tt.wantCursor {
				t.Errorf("expected cursor %d, got %d", tt.wantCursor, m.cursor)
			}
		})
	}
}

func TestBackNavigationChain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from ViewMode
		want ViewMode
	}{
		{"repo detail to list", ViewModeRepoDetail, ViewModeRepoList},
		{"branch detail to repo detail", ViewModeBranchDetail, ViewModeRepoDetail},
		{"help to list", ViewModeHelp, ViewModeRepoList},
		{"filter to list", ViewModeFilter, ViewModeRepoList},
		{"sort to list", ViewModeSort, ViewModeRepoList},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := New(nil, 1)
			m.viewMode = tt.from

			updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			m = mustModel(t, updatedModel)

			if m.viewMode != tt.want {
				t.Errorf("expected %v, got %v", tt.want, m.viewMode)
			}
		})
	}
}

func TestPanelCycling(t *testing.T) {
	t.Parallel()
	m := focusedModel(160, 45)
	m.focusedPanel = panelStatus

	expected := []panelID{panelPRs, panelCI, panelBranches, panelPeers, panelStashes, panelNotes}
	for i, want := range expected {
		updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = mustModel(t, updatedModel)
		if m.focusedPanel != want {
			t.Errorf("tab press %d: expected %v, got %v", i+1, want, m.focusedPanel)
		}
	}
}

func TestPanelLeftWrapsBackward(t *testing.T) {
	t.Parallel()
	m := focusedModel(160, 45)
	m.focusedPanel = panelStatus
	m.detailCursor = 2

	updatedModel, _ := m.Update(keyPress('h'))
	m = mustModel(t, updatedModel)

	if m.focusedPanel != panelNotes {
		t.Errorf("left from the first panel should wrap to the last, got %v", m.focusedPanel)
	}
	if m.detailCursor != 0 {
		t.Errorf("moving focus should reset the row cursor, got %d", m.detailCursor)
	}
}

func TestDetailCursorMovement(t *testing.T) {
	t.Parallel()
	m := focusedModel(160, 45)
	m.focusedPanel = panelBranches
	m.branches = []vcs.BranchInfo{{Name: "a"}, {Name: "b"}, {Name: "c"}}

	updatedModel, _ := m.Update(keyPress('j'))
	m = mustModel(t, updatedModel)
	if m.detailCursor != 1 {
		t.Errorf("expected detailCursor 1, got %d", m.detailCursor)
	}

	updatedModel, _ = m.Update(keyPress('G'))
	m = mustModel(t, updatedModel)
	if m.detailCursor != 2 {
		t.Errorf("G should move to last item, got %d", m.detailCursor)
	}

	updatedModel, _ = m.Update(keyPress('j'))
	m = mustModel(t, updatedModel)
	if m.focusedPanel != panelPeers || m.detailCursor != 0 {
		t.Errorf("down at the bottom row should enter the next panel, got %v/%d",
			m.focusedPanel, m.detailCursor)
	}

	updatedModel, _ = m.Update(keyPress('k'))
	m = mustModel(t, updatedModel)
	if m.focusedPanel != panelBranches || m.detailCursor != 2 {
		t.Errorf("up from the next panel should land on the last row back, got %v/%d",
			m.focusedPanel, m.detailCursor)
	}

	for range 2 {
		updatedModel, _ = m.Update(keyPress('g'))
		m = mustModel(t, updatedModel)
	}
	if m.detailCursor != 0 {
		t.Errorf("gg should move to top, got %d", m.detailCursor)
	}
}

// A panel with a single row, or none at all, used to swallow j and k and leave
// the movement keys looking dead; the column now carries the move into the
// neighboring panel instead.
func TestDetailCursorCrossesPanelsWithNothingToMoveThrough(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		key   rune
		start panelID
		want  panelID
	}{
		{name: "down off a single-row panel", key: 'j', start: panelBranches, want: panelPeers},
		{name: "up off a single-row panel", key: 'k', start: panelBranches, want: panelCI},
		{name: "down off the repo itself", key: 'j', start: panelStatus, want: panelPRs},
		{name: "up at the top of the column stays put", key: 'k', start: panelStatus, want: panelStatus},
		{name: "down at the bottom of the column stays put", key: 'j', start: panelNotes, want: panelNotes},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := focusedModel(160, 45)
			m.focusedPanel = tt.start
			m.branches = []vcs.BranchInfo{{Name: "only"}}

			updated, _ := m.Update(keyPress(tt.key))
			m = mustModel(t, updated)

			if m.focusedPanel != tt.want {
				t.Errorf("want panel %v, got %v", tt.want, m.focusedPanel)
			}
		})
	}
}

func TestDetailBottomOnEmptyTab(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.viewMode = ViewModeRepoDetail
	m.focusedPanel = panelStashes

	updatedModel, _ := m.Update(keyPress('G'))
	m = mustModel(t, updatedModel)

	if m.detailCursor != 0 {
		t.Errorf("G on empty tab should keep cursor 0, got %d", m.detailCursor)
	}
}

func TestDetailEnterOpensBranchDetail(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.viewMode = ViewModeRepoDetail
	m.selectedRepo = testRepo1Path
	m.focusedPanel = panelBranches
	m.detailCursor = 1
	m.branches = []vcs.BranchInfo{{Name: mainBranchName}, {Name: featureBranchName}}
	m.branchDetail = models.BranchDetail{Branch: vcs.BranchInfo{Name: "stale"}}

	updatedModel, cmd := m.Update(openDetailKey())
	m = mustModel(t, updatedModel)

	if m.viewMode != ViewModeBranchDetail {
		t.Errorf("expected ViewModeBranchDetail, got %v", m.viewMode)
	}
	if m.selectedBranch.Name != featureBranchName {
		t.Errorf("expected selected branch 'feature', got %q", m.selectedBranch.Name)
	}
	if m.branchDetail.Branch.Name != "" {
		t.Error("previous branch detail should be cleared")
	}
	if cmd == nil {
		t.Error("branch detail entry should return a load command")
	}
}

func TestFilterPanelKeyCyclesState(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha")
	m.viewMode = ViewModeFilter
	m.cursor = 1

	find := func(m Model) models.ActiveFilter {
		for _, f := range m.activeFilters {
			if f.Mode == models.FilterModeDirty {
				return f
			}
		}
		t.Fatalf("filter mode %v not found", models.FilterModeDirty)

		return models.ActiveFilter{}
	}

	for _, want := range []struct{ enabled, inverted bool }{{true, false}, {true, true}, {false, false}} {
		updatedModel, _ := m.Update(keyPress('d'))
		m = mustModel(t, updatedModel)

		if f := find(m); f.Enabled != want.enabled || f.Inverted != want.inverted {
			t.Errorf("after 'd': enabled=%v inverted=%v, want %v", f.Enabled, f.Inverted, want)
		}

		if m.viewMode != ViewModeFilter {
			t.Errorf("a mode key should keep the panel open, got %v", m.viewMode)
		}

		if m.cursor != 0 {
			t.Errorf("filter change should reset cursor, got %d", m.cursor)
		}
	}
}

func TestFilterModalReset(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha")
	m.viewMode = ViewModeFilter
	m.CycleFilterState(models.FilterModeAhead)
	m.CycleFilterState(models.FilterModeDirty)

	updatedModel, _ := m.Update(keyPress('*'))
	m = mustModel(t, updatedModel)

	if len(m.ActiveFilterModes()) != 0 {
		t.Error("'*' should reset all filters")
	}
}

func TestSortModalPriorityMoves(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha")
	m.viewMode = ViewModeSort
	m.CycleSortState(models.SortModeModified)

	var nameIdx, modIdx int
	for i, s := range m.activeSorts {
		switch s.Mode {
		case models.SortModeAttention:
			nameIdx = i
		case models.SortModeModified:
			modIdx = i
		default:
			// only name/modified indices are needed below
		}
	}

	if m.activeSorts[nameIdx].Priority != 0 || m.activeSorts[modIdx].Priority != 1 {
		t.Fatalf("expected contiguous priorities after enable: Name=%d Modified=%d",
			m.activeSorts[nameIdx].Priority, m.activeSorts[modIdx].Priority)
	}
	m.sortCursor = modIdx
	updatedModel, _ := m.Update(keyPress('<'))
	m = mustModel(t, updatedModel)

	if m.activeSorts[modIdx].Priority != 0 {
		t.Errorf("'<' should move Modified to priority 0, got %d", m.activeSorts[modIdx].Priority)
	}
	if m.activeSorts[nameIdx].Priority != 1 {
		t.Errorf("'<' should demote Attention to priority 1, got %d", m.activeSorts[nameIdx].Priority)
	}

	updatedModel, _ = m.Update(keyPress('>'))
	m = mustModel(t, updatedModel)

	if m.activeSorts[modIdx].Priority != 1 {
		t.Errorf("']' should move Modified back to priority 1, got %d", m.activeSorts[modIdx].Priority)
	}
	if m.activeSorts[nameIdx].Priority != 0 {
		t.Errorf("']' should restore Attention to priority 0, got %d", m.activeSorts[nameIdx].Priority)
	}
}

func TestSortModalReset(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha")
	m.viewMode = ViewModeSort
	m.CycleSortState(models.SortModeModified)
	m.CycleSortState(models.SortModeStatus)

	updatedModel, _ := m.Update(keyPress('*'))
	m = mustModel(t, updatedModel)

	for _, s := range m.activeSorts {
		if s.Mode == models.SortModeAttention {
			if s.Direction != models.SortDirectionAsc {
				t.Error("Attention should be Asc after reset")
			}
		} else if s.Direction != models.SortDirectionOff {
			t.Errorf("%v should be Off after reset", s.Mode)
		}
	}
}

func TestSortModalShortKey(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha")
	m.viewMode = ViewModeSort

	for _, want := range []models.SortDirection{models.SortDirectionAsc, models.SortDirectionDesc} {
		updatedModel, _ := m.Update(keyPress('m'))
		m = mustModel(t, updatedModel)

		if got := m.activeSorts[m.sortCursor]; got.Mode != models.SortModeModified || got.Direction != want {
			t.Errorf("'m' should cycle Modified to %v and point [ ] at it, got %v %v", want, got.Mode, got.Direction)
		}
	}
}

func TestSearchModeEntry(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)

	updatedModel, _ := m.Update(keyPress('/'))
	m = mustModel(t, updatedModel)

	if !m.searching {
		t.Error("'/' should enter search mode")
	}
	if !m.searchInput.Focused() {
		t.Error("search input should be focused")
	}
}

func TestSearchEscExits(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.searching = true
	m.searchInput.Focus()

	updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = mustModel(t, updatedModel)

	if m.searching {
		t.Error("esc should exit search mode")
	}
	if m.searchInput.Focused() {
		t.Error("esc should blur search input")
	}
}

func TestSearchEnterCommits(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha", "/beta")
	m.searching = true
	m.searchInput.Focus()
	m.searchInput.SetValue("alpha")

	updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mustModel(t, updatedModel)

	if m.searching {
		t.Error("enter should exit search mode")
	}
	if m.searchText != "alpha" {
		t.Errorf("expected searchText 'alpha', got %q", m.searchText)
	}
	if len(m.filteredPaths) != 1 || m.filteredPaths[0] != "/alpha" {
		t.Errorf("expected filtered to /alpha, got %v", m.filteredPaths)
	}
	if m.cursor != 0 {
		t.Errorf("search should reset cursor, got %d", m.cursor)
	}
}

func TestSearchTypingUpdatesLive(t *testing.T) {
	t.Parallel()
	m := newListModel("/alpha", "/beta")
	m.searching = true
	m.searchInput.Focus()

	updatedModel, _ := m.Update(keyPress('b'))
	m = mustModel(t, updatedModel)

	if !m.searching {
		t.Error("typing should stay in search mode")
	}
	if m.searchText != "b" {
		t.Errorf("expected live searchText 'b', got %q", m.searchText)
	}
	if len(m.filteredPaths) != 1 || m.filteredPaths[0] != "/beta" {
		t.Errorf("expected filtered to /beta, got %v", m.filteredPaths)
	}
}

func TestRunKeysBlockedWhileRunning(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.viewMode = ViewModeTaskRun
	m.run.running = true

	_, cmd := m.Update(keyPress('q'))
	if cmd != nil {
		t.Error("quit should be blocked while a task is running")
	}

	updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m2 := mustModel(t, updatedModel)
	if m2.viewMode != ViewModeTaskRun {
		t.Error("back should be blocked while a task is running")
	}
}

func TestRunKeysAfterCompletion(t *testing.T) {
	t.Parallel()
	m := New(nil, 1)
	m.viewMode = ViewModeTaskRun
	m.run.running = false

	updatedModel, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m2 := mustModel(t, updatedModel)
	if m2.viewMode != ViewModeRepoList {
		t.Errorf("back after completion should return to repo list, got %v", m2.viewMode)
	}

	back, cmd := m.Update(keyPress('q'))
	if cmd != nil || mustModel(t, back).viewMode != ViewModeRepoList {
		t.Error("q after completion should go back, not quit")
	}

	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil {
		t.Error("ctrl-c after completion should quit")
	}
}

func TestQQuitsOnlyFromATopLevelView(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode ViewMode
		want ViewMode
	}{
		{"filter panel closes", ViewModeFilter, ViewModeRepoList},
		{"sort panel closes", ViewModeSort, ViewModeRepoList},
		{"focused repo goes back", ViewModeRepoDetail, ViewModeRepoList},
		{"branch goes back", ViewModeBranchDetail, ViewModeRepoDetail},
		{"PR map goes back", ViewModePRMap, ViewModeRepoList},
		{"help closes", ViewModeHelp, ViewModeRepoList},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newListModel(testRepo1Path)
			m.viewMode, m.helpFrom, m.selectedRepo = tt.mode, ViewModeRepoList, testRepo1Path

			next, cmd := m.Update(keyPress('q'))
			if got := mustModel(t, next).viewMode; got != tt.want || cmd != nil {
				t.Errorf("q left %v for %v with cmd %v, want %v and no quit", tt.mode, got, cmd != nil, tt.want)
			}
		})
	}

	if _, cmd := newListModel(testRepo1Path).Update(keyPress('q')); cmd == nil {
		t.Error("q on the repo list should quit")
	}
}

func modelInContext(t *testing.T, ctx string) Model {
	t.Helper()

	switch ctx {
	case ctxRepoDetail:
		return focusedModel(120, 30)
	case ctxBranchDetail:
		m := focusedModel(120, 30)
		m.viewMode = ViewModeBranchDetail

		return m
	case ctxSort:
		m := newListModel(testRepo1Path)
		m.viewMode = ViewModeSort

		return m
	}

	return newListModel(testRepo1Path)
}

func TestMovedKeysSayWhereTheyWent(t *testing.T) {
	t.Parallel()

	for _, mv := range movedKeys() {
		t.Run(mv.ctx+" "+mv.key, func(t *testing.T) {
			t.Parallel()

			m := modelInContext(t, mv.ctx)
			code, _ := utf8.DecodeRuneInString(mv.key)
			press := tea.KeyPressMsg{Code: code, Text: mv.key}
			switch mv.key {
			case "space":
				press = keyPress(' ')
			case "ctrl+r":
				press = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
			}

			next, cmd := m.Update(press)
			if got := mustModel(t, next); got.viewMode != m.viewMode || len(got.markedPaths()) != 0 {
				t.Fatalf("%s changed the view or marked a row", mv.key)
			}

			if cmd == nil {
				t.Fatalf("%s in %s answered nothing", mv.key, mv.ctx)
			}

			status, ok := cmd().(StatusMsg)
			if !ok || !strings.Contains(status.Message, mv.key+" moved to "+mv.to) {
				t.Errorf("%s answered %#v, want a notice naming %s", mv.key, status, mv.to)
			}
		})
	}
}
