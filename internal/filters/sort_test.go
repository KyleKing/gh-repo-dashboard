package filters_test

import (
	"slices"
	"testing"
	"time"

	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/filters"
	"github.com/kyleking/gh-repo-dashboard/internal/models"
)

// TestSortPathsMultiEachMode applies one sort at a time in each direction.
func TestSortPathsMultiEachMode(t *testing.T) {
	t.Parallel()
	now := time.Now()
	summaries := map[string]models.RepoSummary{
		"/alice": {RepoSummary: vcs.RepoSummary{
			Path: "/alice", Branch: "main", LastModified: now.Add(-24 * time.Hour),
		}},
		"/bob": {RepoSummary: vcs.RepoSummary{
			Path: "/bob", Branch: "develop", Unstaged: 3, LastModified: now,
		}},
		"/charlie": {RepoSummary: vcs.RepoSummary{
			Path: "/charlie", Branch: "feature", Unstaged: 1, LastModified: now.Add(-12 * time.Hour),
		}},
	}
	paths := []string{"/charlie", "/alice", "/bob"}

	tests := []struct {
		name string
		sort models.ActiveSort
		want []string
	}{
		{
			"name",
			models.ActiveSort{Mode: models.SortModeName, Direction: models.SortDirectionAsc},
			[]string{"/alice", "/bob", "/charlie"},
		},
		{
			"name desc",
			models.ActiveSort{Mode: models.SortModeName, Direction: models.SortDirectionDesc},
			[]string{"/charlie", "/bob", "/alice"},
		},
		{
			"modified",
			models.ActiveSort{Mode: models.SortModeModified, Direction: models.SortDirectionAsc},
			[]string{"/bob", "/charlie", "/alice"},
		},
		{
			"status",
			models.ActiveSort{Mode: models.SortModeStatus, Direction: models.SortDirectionAsc},
			[]string{"/bob", "/charlie", "/alice"},
		},
		{
			"branch",
			models.ActiveSort{Mode: models.SortModeBranch, Direction: models.SortDirectionAsc},
			[]string{"/bob", "/charlie", "/alice"},
		},
		{"off", models.ActiveSort{Mode: models.SortModeName}, paths},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := filters.SortPathsMulti(paths, summaries, []models.ActiveSort{tt.sort}, nil)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
