// Package main implements gh-repo-dashboard: K9s-inspired Bubble Tea TUI for managing multiple git and jj repositories
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/kyleking/aragonite/cache"
	"github.com/kyleking/aragonite/keyusage"
	"github.com/kyleking/aragonite/tui/resume"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/app"
	"github.com/kyleking/gh-repo-dashboard/internal/cli"
	"github.com/kyleking/gh-repo-dashboard/internal/config"
	"github.com/kyleking/gh-repo-dashboard/internal/discovery"
	"github.com/kyleking/gh-repo-dashboard/internal/models"
	"github.com/kyleking/gh-repo-dashboard/internal/tasks"
)

var (
	errEmptyRoster  = errors.New("names no repos that exist on disk")
	errNotDirectory = errors.New("not a directory")
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func findGitRoot(startPath string) (string, bool) {
	current := startPath
	for {
		gitDir := filepath.Join(current, ".git")
		jjDir := filepath.Join(current, ".jj")

		if _, err := os.Stat(gitDir); err == nil {
			return current, true
		}
		if _, err := os.Stat(jjDir); err == nil {
			return current, true
		}

		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}

	return startPath, false
}

// runScript executes :command lines from path ("-" for stdin) headlessly.
func runScript(path string, scanPaths []string, depth int) error {
	var script io.Reader = os.Stdin
	if path != "-" {
		data, err := os.ReadFile(path) //nolint:gosec // user-supplied script path is the point
		if err != nil {
			return fmt.Errorf("reading script: %w", err)
		}
		script = bytes.NewReader(data)
	}

	if err := app.RunScript(context.Background(), os.Stdout, scanPaths, depth, script); err != nil {
		return fmt.Errorf("running script: %w", err)
	}

	return nil
}

// applyConfig applies config-file values below flag precedence: an explicitly
// set flag wins, otherwise a non-zero config value replaces the default. It
// returns the disk store snapshots persist through, nil when persistence is
// off or unavailable.
func applyConfig(cfg config.Config, depth *int) *cache.DiskCache {
	depthFlagSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "depth" {
			depthFlagSet = true
		}
	})

	if !depthFlagSet && cfg.Depth > 0 {
		*depth = cfg.Depth
	}

	models.SetNotesFilenames(cfg.NotesFilenames)
	vcs.SetExternalDiffCommand(cfg.Diff.External)

	cache.SetAllTTLs(cfg.TTL())

	return openCache(cfg)
}

// openCache installs and returns the disk store, nil when the config opts out
// or the directory cannot be resolved.
func openCache(cfg config.Config) *cache.DiskCache {
	if !cfg.PersistCache() {
		return nil
	}

	store, err := cache.UserDiskCache("gh-repo-dashboard")
	if err != nil {
		return nil
	}

	cache.SetDiskCache(store)

	return store
}

// warnConfig prints the keys config read but no longer applies.
func warnConfig(cfg config.Config) {
	for _, warning := range cfg.Warnings() {
		fmt.Fprintf(os.Stderr, "Warning: %s\n", warning)
	}
}

func printUsage() {
	configPath, err := config.Path()
	if err != nil {
		configPath = "$XDG_CONFIG_HOME/gh-repo-dashboard/config.toml"
	}

	fmt.Fprintf(os.Stderr, `Usage: %s [flags] [paths...]

Positional paths are the directories to scan for repos. Without them the TUI
scans the enclosing repo (walking up from the current directory) or the current
directory itself, while -cli, -script, and run scan the config file's scan_paths.
In the TUI, the filter panel (f) switches to scan_paths, limited to repos you
committed to recently.

Optional config file (scan_paths, depth, cache_ttl, notes_filenames,
cache_to_disk, fleet_active, fleet_authors, diff.external, tasks):
  %s

Run "%s --script -" with a "help" line to list the :commands.
Run "%s run <task>" to run a [[tasks]] entry headlessly; "%s run -h" lists its flags.
Run "%s keys" to read the key usage log back against the keymap.

Flags:
`, os.Args[0], configPath, os.Args[0], os.Args[0], os.Args[0], os.Args[0])
	flag.PrintDefaults()
}

// resolveRoster picks the repo roster: a mani.yaml when one is named, and the
// usual scan-path resolution otherwise. Roster entries are repo directories,
// which discovery returns as-is at any depth.
func resolveRoster(maniPath string, args, fleet []string) ([]string, error) {
	if maniPath == "" {
		return resolveScanPaths(args, fleet)
	}

	roster, err := discovery.ManiPaths(maniPath)
	if err != nil {
		return nil, fmt.Errorf("reading the roster: %w", err)
	}
	if len(roster) == 0 {
		return nil, fmt.Errorf("%s: %w", maniPath, errEmptyRoster)
	}

	return roster, nil
}

// checkScanPaths rejects a scan root that is not an existing directory. Only
// the explicitly named roots are checked; the cwd and enclosing-repo fallbacks
// exist by construction.
func checkScanPaths(source string, paths []string) error {
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("%s %s: %w", source, p, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s %s: %w", source, p, errNotDirectory)
		}
	}

	return nil
}

// resolveScanPaths picks the scan roots: positional args, then fleet, then the
// enclosing repo, then the current directory. Only headless modes pass the
// config's scan_paths as fleet, so the TUI always opens on where it was launched.
func resolveScanPaths(args, fleet []string) ([]string, error) {
	if len(args) > 0 {
		if err := checkScanPaths("scan path", args); err != nil {
			return nil, err
		}

		return args, nil
	}
	if len(fleet) > 0 {
		if err := checkScanPaths("config scan_paths entry", fleet); err != nil {
			return nil, err
		}

		return fleet, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("getting current directory: %w", err)
	}

	if repoRoot, found := findGitRoot(cwd); found {
		return []string{repoRoot}, nil
	}

	return []string{cwd}, nil
}

// fleetFor is the config's scan_paths for a headless run and nothing for the TUI.
func fleetFor(headless bool, cfg config.Config) []string {
	if headless {
		return cfg.ScanPaths
	}

	return nil
}

func absolutePaths(paths []string) ([]string, error) {
	absPathList := make([]string, 0, len(paths))
	for _, p := range paths {
		absPath, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("resolving path %s: %w", p, err)
		}
		absPathList = append(absPathList, absPath)
	}

	return absPathList, nil
}

// loadConfig reads the config file and appends the built-in tasks to its own.
func loadConfig() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}

	if cfg.Tasks, err = tasks.Registry(cfg.Tasks); err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	warnConfig(cfg)

	return cfg, nil
}

func runMain(args []string) {
	if err := preflight(os.Stderr); err != nil {
		exitWith(err)
	}
	cfg, err := loadConfig()
	if err != nil {
		exitWith(err)
	}
	applyConfig(cfg, new(int))
	if err := runCommand(args, cfg, os.Stdout, os.Stderr); err != nil {
		exitWith(err)
	}
}

// fleetOf is the scope the TUI's filter panel can switch to: scan_paths, kept to
// repos with a recent commit by fleet_authors, or by git's global user.email.
func fleetOf(cfg config.Config) app.Fleet {
	authors := cfg.FleetAuthors
	if len(authors) == 0 {
		if email := globalGitEmail(); email != "" {
			authors = []string{email}
		}
	}

	return app.Fleet{Roots: cfg.ScanPaths, Active: cfg.FleetWindow(), Authors: authors}
}

func globalGitEmail() string {
	out, err := exec.CommandContext(context.Background(), "git", "config", "--global", "user.email").Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

func withTasks(model app.Model, cfg config.Config) app.Model {
	store, err := tasks.DefaultStore()
	if err != nil {
		return model
	}

	return model.WithTasks(tasks.Selector{Store: store, Tasks: cfg.Tasks})
}

// runSubcommand runs the subcommand named by the first argument, reporting whether there was one.
func runSubcommand() bool {
	if len(os.Args) == 1 {
		return false
	}

	switch os.Args[1] {
	case "run":
		runMain(os.Args[2:])
	case "keys":
		if err := keysCommand(os.Stdout); err != nil {
			exitWith(err)
		}
	default:
		return false
	}

	return true
}

// runTUI runs the interactive program and exits non-zero when it fails.
func runTUI(model app.Model, cfg config.Config, rec *keyusage.Recorder) {
	seen := seenUsage(rec)
	p := tea.NewProgram(withTasks(model.WithUsage(rec, seen), cfg))
	stopWatch := resume.Watch(p)

	_, err := p.Run()
	stopWatch()
	if closeErr := rec.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: closing the usage log: %v\n", closeErr)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}

// mainFlags are the flags of the bare command, defined on flag.CommandLine.
type mainFlags struct {
	showVersion *bool
	depth       *int
	cliMode     *bool
	fresh       *bool
	fetch       *bool
	filterExpr  *string
	maniPath    *string
	scriptPath  *string
}

func defineMainFlags() mainFlags {
	showVersion := flag.Bool("version", false, "Show version information")
	depth := flag.Int("depth", 1, "Maximum directory depth to scan")
	cliMode := flag.Bool("cli", false, "Print repo summaries as JSON instead of the TUI (cached GitHub data only)")
	fresh := flag.Bool("fresh", false,
		"With -cli, fetch fresh GitHub PR and CI data instead of relying on the cache")
	fetch := flag.Bool("fetch", false,
		"With -cli, git fetch each repo first so ahead/behind compares against the remote")
	filterExpr := flag.String("filter", "",
		"With -cli, narrow output by a predicate expression (e.g. 'dirty and has_notes')")
	maniPath := flag.String("mani", "",
		"Read the repo roster from a mani.yaml instead of scanning directories")
	scriptPath := flag.String("script", "",
		"Run :command lines from the given file (or - for stdin) instead of the TUI")

	return mainFlags{
		showVersion: showVersion, depth: depth, cliMode: cliMode, fresh: fresh, fetch: fetch,
		filterExpr: filterExpr, maniPath: maniPath, scriptPath: scriptPath,
	}
}

func main() {
	flag.Usage = printUsage

	f := defineMainFlags()
	rec := keyusage.Open(app.UsageApp)
	defer closeUsage(rec)
	rec.Invoke(commandTree(), os.Args[1:])

	if runSubcommand() {
		return
	}

	runBare(f, rec)
}

func runBare(f mainFlags, rec *keyusage.Recorder) {
	flag.Parse()

	if *f.showVersion {
		fmt.Printf("gh-repo-dashboard %s (commit: %s, built: %s)\n", version, commit, date)
		os.Exit(0)
	}

	if err := preflight(os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	store := applyConfig(cfg, f.depth)

	scanPaths, err := resolveRoster(*f.maniPath, flag.Args(), fleetFor(*f.cliMode || *f.scriptPath != "", cfg))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	absPathList, err := absolutePaths(scanPaths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if *f.cliMode {
		opts := cli.Options{
			MaxDepth: *f.depth, Fresh: *f.fresh, Fetch: *f.fetch, Predicate: *f.filterExpr, Tasks: cfg.Tasks,
		}
		if store, err := tasks.DefaultStore(); err == nil {
			opts.Store = store
		}
		if err := cli.Run(context.Background(), os.Stdout, absPathList, opts); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		return
	}

	if *f.scriptPath != "" {
		if err := runScript(*f.scriptPath, absPathList, *f.depth); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		return
	}

	runTUI(app.New(absPathList, *f.depth).WithFleet(fleetOf(cfg)).WithSnapshots(store), cfg, rec)
}
