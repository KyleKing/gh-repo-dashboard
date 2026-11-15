package app

import "charm.land/bubbles/v2/key"

// Key name strings shared across key bindings, key handling, footers, and fixture tests.
const (
	keyEnter       = "enter"
	keyEsc         = "esc"
	keyTab         = "tab"
	keyBracketPair = "[/]"
	keyCtrlC       = "ctrl+c"
	keyDown        = "down"
)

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
	Reverse   key.Binding
	TopPrefix key.Binding
	Detail    key.Binding
	Peers     key.Binding

	FetchAll      key.Binding
	PruneRemote   key.Binding
	CleanupMerged key.Binding
	RefreshPRs    key.Binding

	OpenDetail   key.Binding
	CheckoutPR   key.Binding
	SwitchBranch key.Binding
	PushBranch   key.Binding
	CreatePR     key.Binding
	MergePR      key.Binding

	CopyBranch   key.Binding
	CopyURL      key.Binding
	CopyPRNumber key.Binding
	OpenURL      key.Binding

	Repeat key.Binding
}

// DefaultKeyMap returns the built-in key bindings.
func DefaultKeyMap() KeyMap {
	km := navigationKeyMap()
	km.FetchAll = key.NewBinding(
		key.WithKeys("F"),
		key.WithHelp("F+obj", "fetch"),
	)
	km.PruneRemote = key.NewBinding(
		key.WithKeys("P"),
		key.WithHelp("P+obj", "prune"),
	)
	km.CleanupMerged = key.NewBinding(
		key.WithKeys("C"),
		key.WithHelp("C+obj", "cleanup"),
	)
	km.OpenDetail = key.NewBinding(
		key.WithKeys("O"),
		key.WithHelp("O", "open the selected item full screen"),
	)
	km.CheckoutPR = key.NewBinding(
		key.WithKeys("g"),
		key.WithHelp("g", "check the PR branch out here"),
	)
	km.RefreshPRs = key.NewBinding(
		key.WithKeys("R"),
		key.WithHelp("R", "refresh PR data"),
	)
	km.SwitchBranch = key.NewBinding(
		key.WithKeys("c"),
		key.WithHelp("c", "switch branch"),
	)
	km.PushBranch = key.NewBinding(
		key.WithKeys("p"),
		key.WithHelp("p", "push (--follow-tags)"),
	)
	km.CreatePR = key.NewBinding(
		key.WithKeys("N"),
		key.WithHelp("N", "new PR"),
	)
	km.MergePR = key.NewBinding(
		key.WithKeys("M"),
		key.WithHelp("M", "squash-merge PR"),
	)
	km.CopyBranch = key.NewBinding(
		key.WithKeys("y"),
		key.WithHelp("y", "copy branch name"),
	)
	km.CopyURL = key.NewBinding(
		key.WithKeys("u"),
		key.WithHelp("u", "copy URL"),
	)
	km.CopyPRNumber = key.NewBinding(
		key.WithKeys("n"),
		key.WithHelp("n", "copy PR number"),
	)
	km.OpenURL = key.NewBinding(
		key.WithKeys("o"),
		key.WithHelp("o", "open URL"),
	)
	km.Repeat = key.NewBinding(
		key.WithKeys("@"),
		key.WithHelp("@:", "repeat :command"),
	)
	km.Peers = key.NewBinding(
		key.WithKeys("]"),
		key.WithHelp("]", "parallel checkouts"),
	)

	return km
}

// navigationKeyMap builds the movement, mode-switching, and command-line bindings;
// DefaultKeyMap layers the batch-operation and clipboard/PR bindings on top.
func navigationKeyMap() KeyMap {
	return KeyMap{
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", nameQuit),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", nameHelp),
		),
		Up: key.NewBinding(
			key.WithKeys("k", "up"),
			key.WithHelp("k/↑", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("j", "down"),
			key.WithHelp("j/↓", "down"),
		),
		Left: key.NewBinding(
			key.WithKeys("h", "left"),
			key.WithHelp("h/←", "left"),
		),
		Right: key.NewBinding(
			key.WithKeys("l", "right"),
			key.WithHelp("l/→", "right"),
		),
		Top: key.NewBinding(
			key.WithKeys("home"),
			key.WithHelp("gg", "top"),
		),
		TopPrefix: key.NewBinding(
			key.WithKeys("g"),
			key.WithHelp("gg", "top"),
		),
		Bottom: key.NewBinding(
			key.WithKeys("G", "end"),
			key.WithHelp("G", "bottom"),
		),
		Enter: key.NewBinding(
			key.WithKeys(keyEnter, "space"),
			key.WithHelp(keyEnter, nameSelect),
		),
		// The fleet list already spends space on selection, so ";" opens the
		// palette there and space opens it in the focused view.
		Find: key.NewBinding(
			key.WithKeys(";", "space"),
			key.WithHelp(";", "find"),
		),
		Back: key.NewBinding(
			key.WithKeys(keyEsc, "backspace", "q"),
			key.WithHelp(keyEsc+"/q", "back"),
		),
		Tab: key.NewBinding(
			key.WithKeys(keyTab),
			key.WithHelp(keyTab, "next tab"),
		),
		Command: key.NewBinding(
			key.WithKeys(":"),
			key.WithHelp(":", "command"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("r", "ctrl+r"),
			key.WithHelp("r/ctrl+r", nameRefresh),
		),
		Filter: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", nameFilter),
		),
		Sort: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", nameSort),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "search"),
		),
		Reverse: key.NewBinding(
			key.WithKeys("R"),
			key.WithHelp("R", "reverse"),
		),
		Detail: key.NewBinding(
			key.WithKeys("v"),
			key.WithHelp("v", "show or hide the detail of the repo under the cursor"),
		),
	}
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
		{k.SwitchBranch, k.PushBranch, k.CreatePR, k.MergePR},
		{k.Refresh, k.FetchAll, k.PruneRemote, k.CleanupMerged},
		{k.Help, k.Quit},
	}
}
