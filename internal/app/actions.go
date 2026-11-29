package app

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/kyleking/aragonite/forge"
	"github.com/kyleking/aragonite/forge/github"
	"github.com/kyleking/aragonite/vcs"

	"github.com/kyleking/gh-repo-dashboard/internal/models"
	"github.com/kyleking/gh-repo-dashboard/internal/tasks"
)

// pendingAction is a write action awaiting confirmation, along with the view
// to return to once it's confirmed or canceled. An empty scope means the
// action runs against the selected repo.
type pendingAction struct {
	prompt     string
	detail     string
	scope      string
	run        func(Model) (Model, tea.Cmd)
	returnMode ViewMode
}

// switchBranchCmd moves the repo's working copy onto branch.
func switchBranchCmd(repoPath, branch string) tea.Cmd {
	return func() tea.Msg {
		ops := vcs.GetOperations(repoPath)
		ok, msg, err := ops.SwitchBranch(context.Background(), repoPath, branch)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: msg, Success: ok}
	}
}

// pushBranchCmd pushes branch and its reachable tags, recording tracking for a
// branch that has no upstream yet.
func pushBranchCmd(repoPath, branch string, setUpstream bool) tea.Cmd {
	return func() tea.Msg {
		ops := vcs.GetOperations(repoPath)
		ok, msg, err := ops.PushBranch(context.Background(), repoPath, branch, setUpstream)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: msg, Success: ok}
	}
}

// checkoutPRCmd checks a pull request out locally, fetching its head ref.
func checkoutPRCmd(repoPath string, prNumber int) tea.Cmd {
	return func() tea.Msg {
		branch, err := github.CheckoutPR(context.Background(), repoPath, prNumber)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: "Failed to check out PR: " + err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: "Checked out " + branch, Success: true}
	}
}

// createPRCmd opens a pull request for branch against base.
func createPRCmd(repoPath, branch, base string) tea.Cmd {
	return func() tea.Msg {
		url, err := github.CreatePR(context.Background(), repoPath, branch, base)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: "Failed to create PR: " + err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: "Created " + url, Success: true}
	}
}

// squashMergePRCmd squash-merges a pull request and deletes its head branch.
func squashMergePRCmd(repoPath string, prNumber int) tea.Cmd {
	return func() tea.Msg {
		if err := github.SquashMergePR(context.Background(), repoPath, prNumber); err != nil {
			return ActionResultMsg{Path: repoPath, Message: "Failed to merge PR: " + err.Error()}
		}

		return ActionResultMsg{
			Path:    repoPath,
			Message: fmt.Sprintf("Squash-merged PR #%d", prNumber),
			Success: true,
		}
	}
}

// confirmAction parks cmd behind a confirmation prompt instead of running it.
func (m Model) confirmAction(prompt, detail string, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	return m.confirmRun(prompt, detail, "", func(m Model) (Model, tea.Cmd) {
		return m, cmd
	})
}

// confirmRun parks a whole model transition behind a confirmation prompt, for
// actions that change view state as well as firing a command.
func (m Model) confirmRun(
	prompt, detail, scope string, run func(Model) (Model, tea.Cmd),
) (Model, tea.Cmd) {
	m.pendingAction = &pendingAction{
		prompt:     prompt,
		detail:     detail,
		scope:      scope,
		run:        run,
		returnMode: m.viewMode,
	}
	m.viewMode = ViewModeConfirm

	return m, nil
}

// handleConfirmKey answers the confirmation prompt: y/enter runs the parked
// action, anything else cancels it.
func (m Model) handleConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	action := m.pendingAction
	if action == nil {
		m.viewMode = ViewModeRepoList
		return m, nil
	}

	m.viewMode = action.returnMode
	m.pendingAction = nil

	switch msg.String() {
	case "y", "Y", keyEnter:
		return action.run(m)
	default:
		m.statusMessage = "Canceled"
		return m, clearStatusAfterDelay()
	}
}

// handleActionResult reports a write action's outcome and reloads the repo's
// detail so the branch list reflects it.
func (m Model) handleActionResult(msg ActionResultMsg) (tea.Model, tea.Cmd) {
	m.statusMessage = msg.Message
	if !msg.Success {
		return m, clearStatusAfterDelay()
	}

	return m, tea.Batch(loadRepoSummaryCmd(msg.Path, m.scopeGen), loadDetailCmd(msg.Path), clearStatusAfterDelay())
}

// actionBranch returns the branch the current view's actions apply to.
func (m Model) actionBranch() (vcs.BranchInfo, bool) {
	if m.viewMode == ViewModeBranchDetail {
		if m.branchDetail.Branch.Name != "" {
			return m.branchDetail.Branch, true
		}

		return m.selectedBranch, m.selectedBranch.Name != ""
	}

	if branch, ok := m.selectedPanelBranch(); ok {
		return branch, true
	}

	return vcs.BranchInfo{}, false
}

// actionPR returns the pull request the current view's actions apply to: the
// branch's own PR, or the repo's PR.
func (m Model) actionPR() (forge.PullRequest, bool) {
	if pr, ok := m.selectedPanelPR(); ok {
		return pr, true
	}

	branch, ok := m.actionBranch()
	if !ok {
		return forge.PullRequest{}, false
	}
	if pr, found := prsByHeadRef(m.prs)[branch.Name]; found {
		return *pr, true
	}
	if m.viewMode == ViewModeBranchDetail && m.branchDetail.PRInfo != nil {
		return *m.branchDetail.PRInfo, true
	}

	return forge.PullRequest{}, false
}

// startSwitchBranch checks out the branch under the cursor. Switching to the
// branch already checked out here, or to one held by a parallel checkout,
// would fail in git, so both are refused up front.
func (m Model) startSwitchBranch() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	if !ok {
		return m, nil
	}
	if branch.IsCurrent {
		return m, statusCmd(branch.Name + " is already checked out here")
	}
	if peer, held := models.CheckoutForBranch(m.RepoCheckouts(), branch.Name); held {
		return m, statusCmd(branch.Name + " is checked out in " + peer.Folder())
	}

	return m, switchBranchCmd(m.selectedRepo, branch.Name)
}

// startCheckoutPR checks the pull request under the cursor out locally after
// confirmation.
func (m Model) startCheckoutPR() (tea.Model, tea.Cmd) {
	pr, ok := m.actionPR()
	if !ok {
		return m, statusCmd("No pull request under the cursor")
	}
	if refusal, held := m.checkoutRefusal(pr.HeadRef); held {
		return m, statusCmd(refusal)
	}

	detail := fmt.Sprintf("#%d %s → %s", pr.Number, pr.Title, pr.HeadRef)

	return m.confirmAction("Check the PR branch out here?", detail,
		checkoutPRCmd(m.selectedRepo, pr.Number))
}

// checkoutRefusal reports why a head ref cannot be checked out here, which is
// that some checkout already holds it: git will not check one branch out
// twice. An empty ref is unknown rather than free, and is not refused.
func (m Model) checkoutRefusal(headRef string) (string, bool) {
	if headRef == "" {
		return "", false
	}

	if peer, held := models.CheckoutForBranch(m.RepoCheckouts(), headRef); held {
		return headRef + " is checked out in " + peer.Folder(), true
	}

	for _, branch := range m.branches {
		if branch.Name == headRef && branch.IsCurrent {
			return headRef + " is already checked out here", true
		}
	}

	return "", false
}

// startPushBranch pushes the branch under the cursor after confirmation.
func (m Model) startPushBranch() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	if !ok {
		return m, nil
	}

	setUpstream := branch.Upstream == ""
	target := "origin/" + branch.Name
	if !setUpstream {
		target = branch.Upstream
	}

	detail := fmt.Sprintf("%s → %s, with reachable tags", branch.Name, target)
	if setUpstream {
		detail += " (sets upstream)"
	}

	return m.confirmAction("Push branch?", detail, pushBranchCmd(m.selectedRepo, branch.Name, setUpstream))
}

// startCreatePR opens a pull request for the branch under the cursor after
// confirmation, basing it on the repo's default branch.
func (m Model) startCreatePR() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	if !ok {
		return m, nil
	}
	if _, exists := prsByHeadRef(m.prs)[branch.Name]; exists {
		return m, statusCmd(branch.Name + " already has an open PR")
	}

	base := findDefaultBranch(m.branches)
	detail := branch.Name
	if base != "" {
		detail += " → " + base
	}

	return m.confirmAction("Create pull request?", detail, createPRCmd(m.selectedRepo, branch.Name, base))
}

// startSquashMergePR squash-merges the current view's pull request after
// confirmation, deleting its head branch.
func (m Model) startSquashMergePR() (tea.Model, tea.Cmd) {
	pr, ok := m.actionPR()
	if !ok {
		return m, statusCmd("No pull request for this branch")
	}

	detail := fmt.Sprintf("#%d %s (deletes %s)", pr.Number, pr.Title, pr.HeadRef)

	return m.confirmAction("Squash-merge pull request?", detail, squashMergePRCmd(m.selectedRepo, pr.Number))
}

// actionLeader opens the verb menu over whatever is targeted. A batch verb in
// it waits for a text object, which is how "fdr" fetches the dirty repos.
const actionLeader = ","

// yankKey copies the focused item's reference, and publishKey starts the
// chord that sends a branch's work off the machine (push, new PR, merge).
const (
	yankKey    = "Y"
	publishKey = "P"
)

// The roles a verb can play outside the menu. A yank verb is run by yankKey and a
// publish verb by publishKey and its own letter, and neither is drawn in the menu.
const (
	roleYank    = "yank"
	rolePublish = "publish"
)

// panelAction is one verb the leader key offers. Keys are scoped to a panel,
// so the same letter can mean different things in different panels and each
// stays mnemonic.
type panelAction struct {
	key  string
	name string
	role string
	run  func(Model) (tea.Model, tea.Cmd)
}

// plainActions are the verbs a menu draws: those with no role of their own.
func plainActions(actions []panelAction) []panelAction {
	return slices.DeleteFunc(slices.Clone(actions), func(a panelAction) bool { return a.role != "" })
}

// actionWithRole finds the verb of role on key ("" matches any key) in the panel's verbs.
func actionWithRole(id panelID, role, key string) (panelAction, bool) {
	i := slices.IndexFunc(panelActionsFor(id), func(a panelAction) bool {
		return a.role == role && (key == "" || a.key == key)
	})
	if i < 0 {
		return panelAction{}, false
	}

	return panelActionsFor(id)[i], true
}

// focusedPanelID is the panel whose selection the verbs act on.
func (m Model) focusedPanelID() panelID {
	panels := m.panelSet(m.sectionWidth())
	if i := panelIndex(panels, m.focusedPanel); i >= 0 {
		return panels[i].id
	}

	return panelStatus
}

// runRole runs the focused panel's verb of role on key, as yankKey and the publish chord do.
func (m Model) runRole(role, key string) (tea.Model, tea.Cmd) {
	action, ok := actionWithRole(m.focusedPanelID(), role, key)
	if !ok {
		return m, nil
	}

	return action.run(m)
}

// actionMenu is what the open verb menu is acting on and what it offers, which
// depends on the view: a panel's selection in the grid, and the filtered fleet
// in the repo list.
func (m Model) actionMenu() actionMenu {
	if m.viewMode == ViewModeRepoList {
		target := strconv.Itoa(len(m.filteredPaths)) + " repos match the current filters"
		if summary := m.markSummary(); summary != "" {
			target = summary
		}

		listTarget, ok := m.listTarget()
		actions := listActions(m.markSummary() != "")
		if m.markSummary() == "" {
			actions = m.withHandoffs(actions, listTarget, ok)
		}

		return actionMenu{title: "Fleet", target: target, actions: actions}
	}

	focus, focusOK := m.focusTarget()

	panels := m.panelSet(m.sectionWidth())
	if i := panelIndex(panels, m.focusedPanel); i >= 0 {
		return actionMenu{
			title:   panels[i].title,
			target:  m.panelDetailTitle(panels[i]),
			actions: m.withHandoffs(plainActions(panelActionsFor(panels[i].id)), focus, focusOK),
		}
	}

	return actionMenu{
		title:   tabNameStatus,
		target:  m.summaries[m.selectedRepo].Name(),
		actions: m.withHandoffs(plainActions(panelActionsFor(panelStatus)), focus, focusOK),
	}
}

// actionMenu is one open verb menu: what it acts on, and what it offers.
type actionMenu struct {
	title   string
	target  string
	actions []panelAction
}

// listActions are the batch operators, which each still want a text object
// after the verb (", f dr" fetches the dirty repos, ", f f" the filtered set).
// They sit behind the leader rather than on capital letters of their own,
// which is what frees those letters for the tab bar.
func listActions(marked bool) []panelAction {
	suffix := " + object"
	if marked {
		suffix = " marked"
	}

	return []panelAction{
		{key: "c", name: "cleanup merged" + suffix, run: startOperator("C")},
		{key: "f", name: nameFetch + suffix, run: startOperator("F")},
		{key: "p", name: "prune remote" + suffix, run: startOperator("P")},
		{key: "r", name: "refresh PRs" + suffix, run: startOperator("R")},
	}
}

// startOperator runs the operator over the marks when there are any, and parks
// it waiting for a text object when there are not. One rule covers both, which
// is what keeps marks from being a second mode to remember.
func startOperator(key string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		op, ok := lookupOperator(key)
		if !ok {
			return m, nil
		}

		if marked := m.markedPaths(); len(marked) > 0 {
			summary := m.markSummary()
			cleared, _ := m.clearMarks()

			return cleared.runNamed(op.Task, op.Task+" ("+summary+")", marked)
		}

		m.pendingOperator = key
		m.pendingObject = ""

		return m, nil
	}
}

const nameOpenRemote = "open on remote"

// panelActionsFor returns the verbs the focused panel's selection supports.
func panelActionsFor(id panelID) []panelAction {
	switch id {
	case panelPRs:
		return []panelAction{
			{key: "c", name: "check out", run: Model.startCheckoutPR},
			{key: "m", name: nameSquashMerge, role: rolePublish, run: Model.startSquashMergePR},
			{key: "o", name: nameOpenRemote, run: Model.openPRURL},
			{key: "y", name: "copy number", role: roleYank, run: Model.copyPRNumber},
		}
	case panelCI:
		return []panelAction{
			{key: "o", name: "open the run", run: Model.openRunURL},
			{key: "y", name: "copy run URL", role: roleYank, run: Model.copyRunURL},
		}
	case panelStatus:
		return []panelAction{
			{key: "c", name: "cleanup merged", run: Model.startRepoCleanupMerged},
			{key: "d", name: nameToggleDiff, run: Model.toggleUncommittedDiff},
			{key: "f", name: nameFetch, run: Model.startRepoFetch},
			{key: "o", name: nameOpenRemote, run: Model.openRepoURL},
			{key: "p", name: "prune remote", run: Model.startRepoPruneRemote},
			{key: "y", name: nameCopyPath, role: roleYank, run: Model.copyRepoPath},
		}
	case panelBranches:
		return []panelAction{
			{key: "d", name: "delete", run: Model.startDeleteBranch},
			{key: "n", name: nameNewPR, role: rolePublish, run: Model.startCreatePR},
			{key: "o", name: nameOpenRemote, run: Model.openBranchURL},
			{key: "p", name: namePush, role: rolePublish, run: Model.startPushBranch},
			{key: "s", name: "switch to it", run: Model.startSwitchBranch},
			{key: "y", name: "copy name", role: roleYank, run: Model.copyBranchName},
		}
	case panelPeers:
		return []panelAction{
			{key: "d", name: nameToggleDiff, run: Model.toggleUncommittedDiff},
			{key: "y", name: nameCopyPath, role: roleYank, run: Model.copyPeerPath},
		}
	case panelNotes:
		return []panelAction{
			{key: "e", name: "edit in $EDITOR", run: Model.editSelectedNote},
			{key: "y", name: nameCopyPath, role: roleYank, run: Model.copyNotePath},
		}
	case panelStashes:
		return []panelAction{
			{key: "a", name: "apply here", run: Model.startApplyStash},
			{key: "d", name: "drop", run: Model.startDropStash},
			{key: "o", name: nameToggleDiff, run: Model.toggleStashDiff},
		}
	}

	return nil
}

// startDeleteBranch deletes the branch under the cursor after confirmation.
// Deletion is refused for the branch checked out here or held by a peer, since
// git will not delete either. A branch the squash-merge detection has already
// vouched for is forced, because git alone cannot see that it was merged.
func (m Model) startDeleteBranch() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	if !ok {
		return m, nil
	}
	if branch.IsCurrent {
		return m, statusCmd(branch.Name + " is checked out here")
	}
	if peer, held := models.CheckoutForBranch(m.RepoCheckouts(), branch.Name); held {
		return m, statusCmd(branch.Name + " is checked out in " + peer.Folder())
	}

	force := m.deletableBranches[branch.Name]
	detail := branch.Name
	if force {
		detail += " (squash-merged, forces the delete)"
	}

	return m.confirmAction("Delete branch?", detail,
		deleteBranchCmd(m.selectedRepo, branch.Name, force))
}

// startApplyStash restores the selected stash into the working copy. It applies
// rather than pops, so the stash survives a mistake and needs no confirmation.
func (m Model) startApplyStash() (tea.Model, tea.Cmd) {
	stash, ok := m.selectedPanelStash()
	if !ok {
		return m, nil
	}

	return m, applyStashCmd(m.selectedRepo, stash.Index)
}

// toggleStashDiff swaps the detail pane between the stash's diffstat and its
// full patch, reading the patch the first time it is asked for. The toggle
// holds while the cursor walks the panel, so every stash reads the same way.
func (m Model) toggleStashDiff() (tea.Model, tea.Cmd) {
	stash, ok := m.selectedPanelStash()
	if !ok {
		return m, nil
	}

	m.stashFullDiff = !m.stashFullDiff
	m.detailScroll = 0

	return m, m.stashDetailCmd(stash.Index)
}

// toggleUncommittedDiff swaps the Status or Peers detail pane between the
// working tree's diffstat and its full patch, for whichever repo path the
// focused panel is describing: the current repo for Status, the selected
// checkout for Peers.
func (m Model) toggleUncommittedDiff() (tea.Model, tea.Cmd) {
	path := m.selectedRepo
	if m.focusedPanel == panelPeers {
		checkout, ok := m.selectedPanelCheckout()
		if !ok {
			return m, nil
		}

		path = checkout.Path
	}

	m.uncommittedFullDiff = !m.uncommittedFullDiff
	m.detailScroll = 0

	return m, m.uncommittedDetailCmd(path)
}

// startDropStash discards the selected stash after confirmation. Nothing
// recovers a dropped stash.
func (m Model) startDropStash() (tea.Model, tea.Cmd) {
	stash, ok := m.selectedPanelStash()
	if !ok {
		return m, nil
	}

	return m.confirmAction("Drop stash?", stash.Message+" (cannot be undone)",
		dropStashCmd(m.selectedRepo, stash.Index))
}

func deleteBranchCmd(repoPath, branch string, force bool) tea.Cmd {
	return func() tea.Msg {
		ops := vcs.GetOperations(repoPath)
		ok, msg, err := ops.DeleteBranch(context.Background(), repoPath, branch, force)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: msg, Success: ok}
	}
}

func applyStashCmd(repoPath string, index int) tea.Cmd {
	return func() tea.Msg {
		ops := vcs.GetOperations(repoPath)
		ok, msg, err := ops.ApplyStash(context.Background(), repoPath, index)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: msg, Success: ok}
	}
}

func dropStashCmd(repoPath string, index int) tea.Cmd {
	return func() tea.Msg {
		ops := vcs.GetOperations(repoPath)
		ok, msg, err := ops.DropStash(context.Background(), repoPath, index)
		if err != nil {
			return ActionResultMsg{Path: repoPath, Message: err.Error()}
		}

		return ActionResultMsg{Path: repoPath, Message: msg, Success: ok}
	}
}

// repoURL is the selected repo's page on its forge, empty when no remote was
// detected. The remote is recorded as "owner/repo", so the host is assumed to
// be GitHub, which is the only forge the PR integration speaks to anyway.
func (m Model) repoURL() string {
	if repo := m.summaries[m.selectedRepo].RemoteRepo; repo != "" {
		return "https://github.com/" + repo
	}

	return ""
}

func (m Model) openRepoURL() (tea.Model, tea.Cmd) {
	url := m.repoURL()
	if url == "" {
		return m, statusCmd("No remote to open")
	}

	return m, openURLCmd(url)
}

func (m Model) copyRepoPath() (tea.Model, tea.Cmd) {
	return m, copyToClipboardCmd(m.selectedRepo)
}

func (m Model) startRepoFetch() (tea.Model, tea.Cmd) {
	return m.runNamed(tasks.NameFetch, tasks.NameFetch, []string{m.selectedRepo})
}

func (m Model) startRepoPruneRemote() (tea.Model, tea.Cmd) {
	return m.runNamed(tasks.NamePrune, tasks.NamePrune, []string{m.selectedRepo})
}

func (m Model) startRepoCleanupMerged() (tea.Model, tea.Cmd) {
	return m.runNamed(tasks.NameCleanup, tasks.NameCleanup, []string{m.selectedRepo})
}

func (m Model) openBranchURL() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	url := m.repoURL()
	if !ok || url == "" {
		return m, statusCmd("No remote branch to open")
	}

	return m, openURLCmd(url + "/tree/" + branch.Name)
}

func (m Model) openPRURL() (tea.Model, tea.Cmd) {
	pr, ok := m.selectedPanelPR()
	if !ok || pr.URL == "" {
		return m, statusCmd("No pull request URL to open")
	}

	return m, openURLCmd(pr.URL)
}

func (m Model) copyPRNumber() (tea.Model, tea.Cmd) {
	pr, ok := m.selectedPanelPR()
	if !ok {
		return m, nil
	}

	return m, copyToClipboardCmd(strconv.Itoa(pr.Number))
}

func (m Model) openRunURL() (tea.Model, tea.Cmd) {
	run, ok := m.selectedPanelRun()
	if !ok || run.URL == "" {
		return m, statusCmd("No run URL to open")
	}

	return m, openURLCmd(run.URL)
}

func (m Model) copyRunURL() (tea.Model, tea.Cmd) {
	run, ok := m.selectedPanelRun()
	if !ok || run.URL == "" {
		return m, nil
	}

	return m, copyToClipboardCmd(run.URL)
}

func (m Model) copyBranchName() (tea.Model, tea.Cmd) {
	branch, ok := m.actionBranch()
	if !ok {
		return m, nil
	}

	return m, copyToClipboardCmd(branch.Name)
}

func (m Model) copyPeerPath() (tea.Model, tea.Cmd) {
	checkout, ok := m.selectedPanelCheckout()
	if !ok {
		return m, nil
	}

	return m, copyToClipboardCmd(checkout.Path)
}

func (m Model) copyNotePath() (tea.Model, tea.Cmd) {
	note, ok := m.selectedPanelNote()
	if !ok {
		return m, nil
	}

	return m, copyToClipboardCmd(filepath.Join(m.selectedRepo, note.Name))
}

// editSelectedNote hands the terminal to $EDITOR for the note under the cursor
// and reloads the repo's detail once it exits, so an edit made there is on
// screen without a refresh.
func (m Model) editSelectedNote() (tea.Model, tea.Cmd) {
	note, ok := m.selectedPanelNote()
	if !ok {
		return m, nil
	}

	// The editor is split on spaces rather than run through a shell, so a
	// $EDITOR carrying flags ("code -w") works without the string ever reaching
	// an interpreter.
	editor := strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR")))
	if len(editor) == 0 {
		return m, statusCmd("Set $EDITOR or $VISUAL to edit notes here")
	}

	path := filepath.Join(m.selectedRepo, note.Name)
	repo, name := m.selectedRepo, note.Name

	args := append(slices.Clone(editor[1:]), path)
	// #nosec G204,G702 -- no shell is involved: the binary comes from the
	// operator's own environment and the path is a note file this scan read.
	editorCmd := exec.CommandContext(context.Background(), editor[0], args...)

	return m, tea.ExecProcess(editorCmd, func(err error) tea.Msg {
		if err != nil {
			return StatusMsg{Message: "Editor exited with " + err.Error()}
		}

		return ActionResultMsg{Path: repo, Message: "Reloaded after editing " + name, Success: true}
	})
}

// handlePanelActionKey answers the open verb menu: a verb key runs it against
// the current selection, anything else backs out.
func (m Model) handlePanelActionKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	menu := m.actionMenu()
	m.panelActions = false

	for _, action := range menu.actions {
		if action.key == msg.String() {
			return action.run(m)
		}
	}

	if msg.String() == "y" && m.viewMode != ViewModeRepoList {
		return m, statusCmd("y moved to " + yankKey + " (yank)")
	}

	return m, nil
}
