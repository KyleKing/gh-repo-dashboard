//nolint:testpackage // the table under test is unexported
package app

import (
	"slices"
	"testing"

	"github.com/kyleking/aragonite/tui/keys"
)

// TestKeymap_AgreesWithShared keeps one key meaning one thing across the family: no key the app
// binds may be one aragonite's shared table gives another action, and none of the reserved keys
// may be put to another use.
func TestKeymap_AgreesWithShared(t *testing.T) {
	t.Parallel()

	shared := slices.Concat(keys.Global(), keys.Ticks(), keys.Verbs())

	if got := keys.Disagreements(shared, toolBindings()); len(got) != 0 {
		t.Errorf("the app disagrees with the shared keymap: %q", got)
	}

	km, err := keys.Merge(nil, toolBindings(), nil)
	if err != nil {
		t.Fatalf("the app's own bindings collide: %v", err)
	}

	keys.RequireReserved(t, km)
}
