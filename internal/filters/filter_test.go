package filters_test

import (
	"slices"
	"testing"

	"github.com/kyleking/aragonite/forge"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/filters"
	"github.com/kyleking/gh-repo-dashboard/internal/models"
)

const testRepo1Path = "/repo1"

// TestFilterReposMultiEachMode enables one filter at a time over a fleet where
// each mode matches a known subset.
func TestFilterReposMultiEachMode(t *testing.T) {
	t.Parallel()
	paths := []string{"/ahead", "/behind", "/dirty", "/pr", "/stash", "/notes", "/jj"}
	summaries := map[string]models.RepoSummary{
		"/ahead":  {RepoSummary: vcs.RepoSummary{Path: "/ahead", Ahead: 1, VCSType: vcs.TypeGit}},
		"/behind": {RepoSummary: vcs.RepoSummary{Path: "/behind", Behind: 2, VCSType: vcs.TypeGit}},
		"/dirty":  {RepoSummary: vcs.RepoSummary{Path: "/dirty", Staged: 2, Unstaged: 1, VCSType: vcs.TypeGit}},
		"/pr": {
			RepoSummary: vcs.RepoSummary{Path: "/pr", VCSType: vcs.TypeGit},
			OpenPRs:     []forge.PullRequest{{Number: 123}},
		},
		"/stash": {RepoSummary: vcs.RepoSummary{Path: "/stash", StashCount: 3, VCSType: vcs.TypeGit}},
		"/notes": {
			RepoSummary: vcs.RepoSummary{Path: "/notes", VCSType: vcs.TypeGit},
			NotesFiles:  []models.NoteFile{{Name: "doing.md"}},
		},
		"/jj": {RepoSummary: vcs.RepoSummary{Path: "/jj", VCSType: vcs.TypeJJ}},
	}

	tests := []struct {
		mode models.FilterMode
		want []string
	}{
		{models.FilterModeAll, paths},
		{models.FilterModeAhead, []string{"/ahead"}},
		{models.FilterModeBehind, []string{"/behind"}},
		{models.FilterModeDirty, []string{"/ahead", "/dirty"}},
		{models.FilterModeHasPR, []string{"/pr"}},
		{models.FilterModeHasStash, []string{"/stash"}},
		{models.FilterModeHasNotes, []string{"/notes"}},
		{models.FilterModeGit, []string{"/ahead", "/behind", "/dirty", "/pr", "/stash", "/notes"}},
	}

	for _, tt := range tests {
		t.Run(tt.mode.String(), func(t *testing.T) {
			t.Parallel()

			got := filters.FilterReposMulti(paths, summaries, []models.ActiveFilter{{Mode: tt.mode, Enabled: true}})
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFilterReposMultiNoFilters(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Ahead: 1}},
		"/repo2":      {RepoSummary: vcs.RepoSummary{Path: "/repo2", Behind: 2}},
		"/repo3":      {RepoSummary: vcs.RepoSummary{Path: "/repo3"}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: true, Inverted: false},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 3 {
		t.Errorf("expected 3 repos, got %d", len(result))
	}
}

func TestFilterReposMultiSingleFilter(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Ahead: 1}},
		"/repo2":      {RepoSummary: vcs.RepoSummary{Path: "/repo2", Behind: 2}},
		"/repo3":      {RepoSummary: vcs.RepoSummary{Path: "/repo3"}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: false, Inverted: false},
		{Mode: models.FilterModeAhead, Enabled: true, Inverted: false},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 1 {
		t.Errorf("expected 1 repo, got %d", len(result))
	}
	if result[0] != testRepo1Path {
		t.Errorf("expected /repo1, got %s", result[0])
	}
}

func TestFilterReposMultipleFilters(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3", "/repo4"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Ahead: 1, Staged: 2}},
		"/repo2":      {RepoSummary: vcs.RepoSummary{Path: "/repo2", Ahead: 1}},
		"/repo3":      {RepoSummary: vcs.RepoSummary{Path: "/repo3", Staged: 1}},
		"/repo4":      {RepoSummary: vcs.RepoSummary{Path: "/repo4"}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: false, Inverted: false},
		{Mode: models.FilterModeAhead, Enabled: true, Inverted: false},
		{Mode: models.FilterModeDirty, Enabled: true, Inverted: false},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 2 {
		t.Errorf("expected 2 repos (both ahead AND dirty; note IsDirty includes Ahead), got %d", len(result))
	}
}

func TestFilterReposMultiWithPRAndDirty(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {
			RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Staged: 2},
			PRInfo:      &forge.PullRequest{Number: 123}, OpenPRs: []forge.PullRequest{{Number: 123}},
		},
		"/repo2": {
			RepoSummary: vcs.RepoSummary{Path: "/repo2"},
			PRInfo:      &forge.PullRequest{Number: 456}, OpenPRs: []forge.PullRequest{{Number: 456}},
		},
		"/repo3": {RepoSummary: vcs.RepoSummary{Path: "/repo3", Staged: 1}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: false, Inverted: false},
		{Mode: models.FilterModeDirty, Enabled: true, Inverted: false},
		{Mode: models.FilterModeHasPR, Enabled: true, Inverted: false},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 1 {
		t.Errorf("expected 1 repo (both dirty AND has PR), got %d", len(result))
	}
	if len(result) > 0 && result[0] != testRepo1Path {
		t.Errorf("expected /repo1, got %s", result[0])
	}
}

func TestFilterReposMultiWithInverted(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3", "/repo4"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Staged: 2}},
		"/repo2":      {RepoSummary: vcs.RepoSummary{Path: "/repo2", Unstaged: 1}},
		"/repo3":      {RepoSummary: vcs.RepoSummary{Path: "/repo3"}},
		"/repo4":      {RepoSummary: vcs.RepoSummary{Path: "/repo4"}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: false, Inverted: false},
		{Mode: models.FilterModeDirty, Enabled: true, Inverted: true},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 2 {
		t.Errorf("expected 2 repos (NOT dirty), got %d", len(result))
	}
}

func TestFilterReposMultiMixedInverted(t *testing.T) {
	t.Parallel()
	paths := []string{testRepo1Path, "/repo2", "/repo3", "/repo4"}
	summaries := map[string]models.RepoSummary{
		testRepo1Path: {
			RepoSummary: vcs.RepoSummary{Path: testRepo1Path, Ahead: 1},
			PRInfo:      &forge.PullRequest{Number: 123}, OpenPRs: []forge.PullRequest{{Number: 123}},
		},
		"/repo2": {RepoSummary: vcs.RepoSummary{Path: "/repo2", Ahead: 1}},
		"/repo3": {
			RepoSummary: vcs.RepoSummary{Path: "/repo3"},
			PRInfo:      &forge.PullRequest{Number: 456}, OpenPRs: []forge.PullRequest{{Number: 456}},
		},
		"/repo4": {RepoSummary: vcs.RepoSummary{Path: "/repo4"}},
	}

	activeFilters := []models.ActiveFilter{
		{Mode: models.FilterModeAll, Enabled: false, Inverted: false},
		{Mode: models.FilterModeAhead, Enabled: true, Inverted: false},
		{Mode: models.FilterModeHasPR, Enabled: true, Inverted: true},
	}

	result := filters.FilterReposMulti(paths, summaries, activeFilters)
	if len(result) != 1 {
		t.Errorf("expected 1 repo (ahead AND NOT has PR), got %d", len(result))
	}
	if len(result) > 0 && result[0] != "/repo2" {
		t.Errorf("expected /repo2, got %s", result[0])
	}
}
