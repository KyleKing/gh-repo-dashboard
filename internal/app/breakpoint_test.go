//nolint:testpackage // Model internals are tested directly by design; see ROADMAP.md
package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/kyleking/aragonite/display"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/models"
)

func TestCompactLayoutFollowsWidthAlone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		width, height int
		want          bool
	}{
		{name: "80x24 stacks records", width: 80, height: 24, want: true},
		{name: "99 columns still stacks", width: 99, height: 40, want: true},
		{name: "100 columns carries the table", width: 100, height: 35, want: false},
		{name: "a short wide terminal carries the table", width: 220, height: 19, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := compactModel(tt.width, tt.height)
			if got := m.isCompact(); got != tt.want {
				t.Errorf("at %dx%d isCompact() = %v, want %v", tt.width, tt.height, got, tt.want)
			}
		})
	}
}

// compactModel returns a three-repo fleet with a signal on each record.
func compactModel(width, height int) Model {
	now := time.Now()

	m := New([]string{"/dev"}, 1)
	m.width, m.height = width, height
	m.loading = false
	m.summaries = map[string]models.RepoSummary{
		"/dev/alpha": {
			RepoSummary: vcs.RepoSummary{Path: "/dev/alpha", Branch: "main", StashCount: 2, LastModified: now},
		},
		"/dev/bravo": {
			RepoSummary: vcs.RepoSummary{
				Path:         "/dev/bravo",
				Branch:       "feature/login",
				Staged:       1,
				Untracked:    1,
				LastModified: now,
			},
			NotesFiles: []models.NoteFile{{Name: ".doing", FirstLine: "wip"}},
		},
		"/dev/charlie": {RepoSummary: vcs.RepoSummary{Path: "/dev/charlie", Branch: "trunk", LastModified: now}},
	}
	m.repoPaths = []string{"/dev/alpha", "/dev/bravo", "/dev/charlie"}
	sortByName(&m)
	m.updateFilteredPaths()

	return m
}

func TestCompactLayoutRendersTwoLineRecords(t *testing.T) {
	t.Parallel()

	m := compactModel(80, 24)
	lines := strings.Split(strings.TrimRight(m.renderTable(), "\n"), "\n")

	if len(lines) != len(m.filteredPaths)*compactRowHeight {
		t.Fatalf("got %d lines for %d repos, want %d",
			len(lines), len(m.filteredPaths), len(m.filteredPaths)*compactRowHeight)
	}

	if strings.Contains(plainText(lines[0]), "NAME") {
		t.Error("the compact layout has no column header; the record itself is the row")
	}

	if !strings.Contains(plainText(lines[1]), "≡2") {
		t.Errorf("signal line does not carry the stash count: %q", plainText(lines[1]))
	}

	if got := plainText(lines[3]); !strings.Contains(got, "~1 ?1") || !strings.Contains(got, "✎ note") {
		t.Errorf("signal line does not carry the work and notes tokens: %q", got)
	}
}

func TestCompactLayoutHoldsAtNarrowWidths(t *testing.T) {
	t.Parallel()

	for _, width := range []int{minTermWidth, 63, 80, 99} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()

			m := compactModel(width, 24)
			busy := m.summaries["/dev/bravo"]
			busy.Ahead, busy.Behind, busy.StashCount = 3, 2, 1
			busy.LastModified = time.Now().Add(-45 * 24 * time.Hour)
			m.summaries["/dev/bravo"] = busy
			m.cursor = 1

			for i, line := range strings.Split(m.renderScreen(), "\n") {
				if got := lipgloss.Width(line); got > width {
					t.Errorf("line %d is %d cells wide: %q", i, got, plainText(line))
				}
			}

			lines := strings.Split(strings.TrimRight(m.renderTable(), "\n"), "\n")
			for i := 1; i < len(lines); i += compactRowHeight {
				age := display.RepoRelativeModified(m.summaries[m.filteredPaths[i/compactRowHeight]].RepoSummary)
				if got := plainText(lines[i]); !strings.HasSuffix(got, age) {
					t.Errorf("record %d does not end in its age %q: %q", i/compactRowHeight, age, got)
				}
			}

			selected := lines[m.cursor*compactRowHeight : (m.cursor+1)*compactRowHeight]
			if first, second := lipgloss.Width(selected[0]), lipgloss.Width(selected[1]); first != second {
				t.Errorf("the selected record's lines are %d and %d cells wide", first, second)
			}
		})
	}
}

func TestTooNarrowGate(t *testing.T) {
	t.Parallel()

	narrow := compactModel(minTermWidth-1, 24)
	for i, line := range strings.Split(narrow.renderScreen(), "\n") {
		if got := lipgloss.Width(line); got > narrow.width {
			t.Errorf("gate line %d is %d cells wide: %q", i, got, line)
		}
	}

	if got := narrow.renderScreen(); !strings.Contains(got, "too narrow") {
		t.Errorf("below %d columns the screen shows %q, want the resize message", minTermWidth, got)
	}

	if got := compactModel(minTermWidth, 24).renderScreen(); strings.Contains(got, "too narrow") {
		t.Errorf("at %d columns the screen is gated: %q", minTermWidth, got)
	}
}

func TestStandardLayoutKeepsTheColumnHeader(t *testing.T) {
	t.Parallel()

	m := compactModel(120, 35)
	first, _, _ := strings.Cut(m.renderTable(), "\n")

	if !strings.Contains(plainText(first), "NAME") {
		t.Errorf("standard layout dropped its header: %q", plainText(first))
	}
}

func TestCompactGridStacksEveryPanel(t *testing.T) {
	t.Parallel()

	m := compactModel(80, 24)
	m.selectedRepo = "/dev/alpha"
	m.branches = []vcs.BranchInfo{{Name: mainBranchName, IsCurrent: true}}
	m.stashes = []vcs.StashDetail{{Index: 0, Message: "On main: spike"}}

	grid := plainText(m.renderPanelGrid())
	for _, want := range []string{"PULL REQUESTS", "BRANCHES · 1", "STASHES · 1", "NOTES"} {
		if !strings.Contains(grid, want) {
			t.Errorf("compact grid is missing %q:\n%s", want, grid)
		}
	}
}

func TestModalsDrawOverTheLiveList(t *testing.T) {
	t.Parallel()

	for _, width := range []int{minTermWidth, 80, 112} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()

			help := compactModel(width, 30).openHelp()
			confirm, _ := compactModel(width, 30).confirmAction("Push?", "feature/login", nil)

			if got := plainText(mustModel(t, confirm).renderScreen()); !strings.Contains(got, "alpha") {
				t.Errorf("the confirm hides the list behind it:\n%s", got)
			}

			for name, m := range map[string]Model{"help": help, "confirm": mustModel(t, confirm)} {
				for i, line := range strings.Split(m.renderScreen(), "\n") {
					if w := lipgloss.Width(line); w > width {
						t.Errorf("%s line %d is %d cells wide at %d columns", name, i, w, width)
					}
				}
			}
		})
	}

	m := compactModel(minTermWidth, 24)
	m.statusMessage = strings.Repeat("a very long status message ", 6)

	if footer := footerLine(m); !strings.Contains(footer, "[?]") || !strings.Contains(footer, "[q]") {
		t.Errorf("a long status pushed help or quit out of the footer: %q", footer)
	}
}
