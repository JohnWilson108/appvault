package core

import "testing"

// The grid is a decision list, not an alphabetical index: what can actually be
// backed up on this machine comes first, the catalogue of everything else last.
func TestSortAppsByAttention(t *testing.T) {
	list := []AppStatus{
		{ID: "zeta", Name: "Zeta"},                                  // catalogue
		{ID: "alpha", Name: "Alpha"},                                // catalogue
		{ID: "beta", Name: "beta", Detected: true},                  // installed, no config
		{ID: "gamma", Name: "Gamma", Detected: true},                // installed, collectable
		{ID: "delta", Name: "Delta", Detected: true, Missing: true}, // installed, empty
		{ID: "eps", Name: "Epsilon", Detected: true, Disabled: true},
	}

	sortApps(list)

	// beta and gamma both rank as collectable, so they come first in name order.
	want := []string{"beta", "gamma", "delta", "alpha", "zeta", "eps"}
	got := make([]string, len(list))
	for i, a := range list {
		got[i] = a.ID
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

// Two scans in a row must not reshuffle the grid.
func TestSortAppsIsStable(t *testing.T) {
	once := []AppStatus{
		{ID: "a", Name: "Same", Detected: true},
		{ID: "b", Name: "Same", Detected: true},
		{ID: "c", Name: "Same"},
	}
	twice := append([]AppStatus(nil), once...)

	sortApps(once)
	sortApps(once)
	sortApps(twice)

	for i := range once {
		if once[i].ID != twice[i].ID {
			t.Fatalf("unstable at %d: %v vs %v", i, once, twice)
		}
	}
}
