package app

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"github.com/kyleking/aragonite/tui/keys"
)

// Words and keys several tables and footers share.
const (
	nameCheck         = "check"
	nameReload        = "reload"
	namePush          = "push"
	nameNewPR         = "new PR"
	nameSquashMerge   = "squash-merge"
	keyCtrlL          = "ctrl+l"
	keyCtrlR          = "ctrl+r"
	legendRefreshKeys = "r/ctrl+l"
)

// peersKey follows the g prefix to open a repo's parallel checkouts.
const peersKey = "p"

// Key name strings shared across key bindings, key handling, footers, and fixture tests.
const (
	keyEnter        = "enter"
	keyEsc          = "esc"
	keyTab          = "tab"
	keySortMovePair = "</>"
	keyCtrlC        = "ctrl+c"
	keyDown         = "down"
)

// Actions the app adds to aragonite's shared vocabulary. Shared ones keep
// aragonite's names, so a rebind means the same thing in every tool.
const (
	actionEnter        = "enter"
	actionFind         = "find"
	actionFilterPanel  = "filter-panel"
	actionSortPanel    = "sort-panel"
	actionVerbMenu     = "menu"
	actionTasksTab     = "tasks-tab"
	actionReposTab     = "repos-tab"
	actionSortEarlier  = "sort-earlier"
	actionSortLater    = "sort-later"
	actionPeers        = "peers"
	actionOpenDetail   = "open-detail"
	actionOpenURL      = "open-url"
	actionSwitchBranch = "switch-branch"
	actionCheckoutPR   = "checkout-pr"
	actionLeft         = "left"
	actionRight        = "right"
)

// toolBindings is every key the app dispatches on, as aragonite's binding
// table, so TestKeymap_AgreesWithShared can hold it against the family's.
// KeyMap derives its bubbles bindings from it, one action at a time.
func toolBindings() []keys.Binding {
	b := func(action, what string, seqs ...string) keys.Binding {
		return keys.Binding{Action: action, Keys: seqs, What: what}
	}

	return []keys.Binding{
		b(keys.ActionQuit, nameQuit, "q"),
		b(keys.ActionCancel, "cancel, else quit", keyCtrlC),
		b(keys.ActionHelp, nameHelp, "?"),
		b(keys.ActionLineUp, "up", "k", "up"),
		b(keys.ActionLineDown, "down", "j", "down"),
		b(actionLeft, "left", "h", "left"),
		b(actionRight, "right", "l", "right"),
		b(keys.ActionTop, "top", "g g", "home"),
		b(keys.ActionBottom, "bottom", "G", "end"),
		b(actionEnter, nameSelect, keyEnter),
		b(actionFind, "find", ";"),
		b(keys.ActionBack, "back", keyEsc, "backspace"),
		b(keys.ActionSwitchPane, "next tab", keyTab),
		b(keys.ActionPalette, "command", ":"),
		keys.Tick(keys.TickCheck),
		b(keys.ActionVisual, "range of rows", "V"),
		b(keys.ActionReload, nameRefresh, "r", "ctrl+l"),
		b(actionFilterPanel, nameFilter, "f"),
		b(actionSortPanel, nameSort, "s"),
		b(keys.ActionSearch, "search", "/"),
		b(keys.ActionInspect, "show or hide the detail of the repo under the cursor", "K"),
		b(actionPeers, "parallel checkouts", "g p"),
		b(actionSortLater, "move the last sort later", ">"),
		b(actionSortEarlier, "move the last sort earlier", "<"),
		b(actionOpenDetail, "open the selected item full screen", "O"),
		b(actionCheckoutPR, "check the PR branch out here", "C"),
		b(actionSwitchBranch, "switch branch", "c"),
		b(keys.ActionPublish, "publish: p push (--follow-tags), n new PR, m squash-merge", publishKey),
		b(keys.ActionYank, "yank the branch name, path, or number", yankKey),
		b(keys.ActionShell, "shell in the repo", shellKey),
		b(actionVerbMenu, "verbs for what is checked or selected", actionLeader),
		b(actionTasksTab, "the Tasks tab", tabKeyTasks),
		b(actionReposTab, "the Repos tab", tabKeyRepos),
		b(actionOpenURL, "open URL", "o"),
		b(keys.ActionRepeat, "repeat the last :command", "."),
	}
}

// bind derives the bubbles binding for actions from the table: the
// single-key sequences press it, and the first action's first key labels it.
func bind(actions ...string) key.Binding {
	pressed := make([]string, 0, len(actions))

	var label, what string

	for _, action := range actions {
		i := slices.IndexFunc(toolBindings(), func(b keys.Binding) bool { return b.Action == action })
		if i < 0 {
			panic("keymap: no binding for " + action)
		}

		b := toolBindings()[i]
		if label == "" {
			label, what = b.Label(), b.What
		}

		pressed = append(pressed, slices.DeleteFunc(slices.Clone(b.Keys), func(seq string) bool {
			return strings.Contains(seq, " ")
		})...)
	}

	return key.NewBinding(key.WithKeys(pressed...), key.WithHelp(label, what))
}

// KeyMap holds the key bindings used across the TUI.
type KeyMap struct {
	Quit   key.Binding
	Help   key.Binding
	Up     key.Binding
	Down   key.Binding
	Left   key.Binding
	Right  key.Binding
	Top    key.Binding
	Bottom key.Binding
	Enter  key.Binding
	Find   key.Binding
	Back   key.Binding
	Tab    key.Binding

	Command   key.Binding
	Refresh   key.Binding
	Filter    key.Binding
	Sort      key.Binding
	Search    key.Binding
	TopPrefix key.Binding
	Detail    key.Binding
	Peers     key.Binding

	OpenDetail   key.Binding
	CheckoutPR   key.Binding
	SwitchBranch key.Binding

	Publish key.Binding
	Yank    key.Binding
	OpenURL key.Binding

	Repeat key.Binding
}

// DefaultKeyMap returns the built-in key bindings.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Quit:         bind(keys.ActionQuit, keys.ActionCancel),
		Help:         bind(keys.ActionHelp),
		Up:           bind(keys.ActionLineUp),
		Down:         bind(keys.ActionLineDown),
		Left:         bind(actionLeft),
		Right:        bind(actionRight),
		Top:          key.NewBinding(key.WithKeys("home"), key.WithHelp("gg", "top")),
		TopPrefix:    key.NewBinding(key.WithKeys("g"), key.WithHelp("gg", "top")),
		Bottom:       bind(keys.ActionBottom),
		Enter:        bind(actionEnter),
		Find:         bind(actionFind),
		Back:         withKeys(bind(keys.ActionBack), "q"),
		Tab:          bind(keys.ActionSwitchPane),
		Command:      bind(keys.ActionPalette),
		Refresh:      bind(keys.ActionReload),
		Filter:       bind(actionFilterPanel),
		Sort:         bind(actionSortPanel),
		Search:       bind(keys.ActionSearch),
		Detail:       bind(keys.ActionInspect),
		Peers:        bind(actionPeers),
		OpenDetail:   bind(actionOpenDetail),
		CheckoutPR:   bind(actionCheckoutPR),
		SwitchBranch: bind(actionSwitchBranch),
		Publish:      bind(keys.ActionPublish),
		Yank:         bind(keys.ActionYank),
		OpenURL:      bind(actionOpenURL),
		Repeat:       bind(keys.ActionRepeat),
	}
}

// withKeys adds presses to a binding without relabeling it. Back takes q because
// q closes whatever is open and quits only at the root.
func withKeys(b key.Binding, extra ...string) key.Binding {
	return key.NewBinding(key.WithKeys(append(b.Keys(), extra...)...), key.WithHelp(keyEsc+"/q", b.Help().Desc))
}

// ShortHelp implements help.KeyMap.
func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Enter, k.Filter, k.Sort, k.Search, k.Command, k.Refresh, k.Quit}
}

// FullHelp implements help.KeyMap.
func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom},
		{k.Enter, k.Back, k.OpenDetail},
		{k.Filter, k.Sort, k.Search, k.Command, k.Repeat, k.Detail},
		{k.SwitchBranch, k.Publish, k.Yank},
		{k.Refresh},
		{k.Help, k.Quit},
	}
}

// movedKey is a key whose job moved. For one release a press says where it
// went and does nothing else.
type movedKey struct {
	ctx, key, to, what string
}

// movedKeys lists them. Delete an entry and the key is unbound, and where it
// is reserved it stays so.
func movedKeys() []movedKey {
	return []movedKey{
		{ctxRepoList, "m", markToggleKey, nameCheck},
		{ctxRepoList, "x", markToggleKey, nameCheck},
		{ctxRepoList, "v", "K", "detail"},
		{ctxRepoList, "]", "g p", "parallel checkouts"},
		{ctxRepoList, "@", ".", "repeat"},
		{ctxRepoList, keyCtrlR, keyCtrlL, nameReload},
		{ctxRepoDetail, keyCtrlR, keyCtrlL, nameReload},
		{ctxRepoDetail, "p", "1", "pull requests"},
		{ctxRepoDetail, "c", "2", "CI"},
		{ctxRepoDetail, "b", "3", "branches"},
		{ctxRepoDetail, "e", "4", "peers"},
		{ctxRepoDetail, "t", "5", "stashes"},
		{ctxRepoDetail, "n", "6", "notes"},
		{ctxRepoDetail, "s", "0", "status"},
		{ctxBranchDetail, keyCtrlR, keyCtrlL, nameReload},
		{ctxSort, "[", "<", "move the sort earlier"},
		{ctxSort, "]", ">", "move the sort later"},
		{ctxRepoDetail, markToggleKey, ";", "find"},
		{ctxRepoList, "a", actionLeader, "actions"},
		{ctxRepoDetail, "a", actionLeader, "actions"},
		{ctxRepoList, "S", shellKey, "shell"},
		{ctxRepoDetail, "S", shellKey, "shell"},
		{ctxBranchDetail, "p", publishKey + " p", namePush},
		{ctxBranchDetail, "N", publishKey + " n", nameNewPR},
		{ctxBranchDetail, "M", publishKey + " m", nameSquashMerge},
		{ctxBranchDetail, "g", "C", "check out"},
		{ctxBranchDetail, "y", yankKey, "yank"},
	}
}

// movedNotice is the sentence a press of pressed shows in ctx, if its job moved.
func movedNotice(ctx, pressed string) (string, bool) {
	for _, mv := range movedKeys() {
		if mv.ctx == ctx && mv.key == pressed {
			return mv.key + " moved to " + mv.to + " (" + mv.what + ")", true
		}
	}

	return "", false
}
