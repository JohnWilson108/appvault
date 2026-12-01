package discover

import (
	"sort"
	"strings"

	"github.com/JohnWilson108/appvault/internal/sources"
)

// Attach joins the source scan onto the directory scan. Every suggestion gains
// the managers that report it, and every installed program without a config
// directory gets an entry of its own — the list has to answer "what is on this
// machine", not only "what can I back up", or the scan looks emptier than the
// Programs list the user already knows.
func Attach(res *Result, snap *sources.Snapshot) {
	if res == nil || snap == nil {
		return
	}
	res.Sources = snap.Managers

	byKey := map[string][]int{}
	for i, a := range snap.Apps {
		if k := sources.Key(a.Name); k != "" {
			byKey[k] = append(byKey[k], i)
		}
	}
	taken := make([]bool, len(snap.Apps))

	for i := range res.Suggestions {
		s := &res.Suggestions[i]
		matched := map[int]bool{}

		// 1. Same normalized name, from the suggestion itself or from any of the
		//    config directories it grouped (npm's "@angular/cli" vs "Angular").
		names := []string{s.Name, s.ID}
		for _, c := range s.Configs {
			names = append(names, c.Name)
		}
		for _, n := range names {
			for _, idx := range byKey[sources.Key(n)] {
				matched[idx] = true
			}
		}

		// 2. Install directory, which is exact when both sides have one.
		for idx, a := range snap.Apps {
			if a.Location == "" {
				continue
			}
			for _, dir := range s.InstallDirs {
				if sameDir(a.Location, dir) {
					matched[idx] = true
					break
				}
			}
		}

		// 3. Fuzzy fallback: "Visual Studio Code" in the Start Menu vs
		//    "Microsoft Visual Studio Code" in the registry.
		if len(matched) == 0 {
			if idx := sources.Match(snap.Apps, s.Name); idx >= 0 {
				matched[idx] = true
			}
		}

		allSystem := len(matched) > 0
		for idx := range matched {
			a := snap.Apps[idx]
			taken[idx] = true
			if !a.System {
				allSystem = false
			}
			s.Sources = addSource(s.Sources, a.Manager)
			if s.Version == "" && a.Version != "" {
				s.Version = a.Version
			}
			if s.PackageID == "" && a.ID != "" {
				s.PackageID = a.ID
			}
			if s.Publisher == "" && a.Publisher != "" {
				s.Publisher = a.Publisher
			}
		}
		sortSources(s.Sources, snap.Managers)
		s.Installed = len(s.Sources) > 0
		s.System = allSystem
	}

	// Installed programs with no configuration directory: still worth listing,
	// with the managers that own them, so the user can see the scan covered the
	// whole machine.
	groups := map[string]*Suggestion{}
	var order []string
	for idx, a := range snap.Apps {
		if taken[idx] {
			continue
		}
		k := sources.Key(a.Name)
		if k == "" {
			continue
		}
		g, ok := groups[k]
		if !ok {
			g = &Suggestion{
				Key:       "pkg:" + k,
				Name:      a.Name,
				ID:        slug(a.Name),
				Installed: true,
				System:    a.System,
				Notes:     []string{"没有找到配置目录，可能不需要备份，或者配置在别处"},
			}
			groups[k] = g
			order = append(order, k)
		}
		g.Sources = addSource(g.Sources, a.Manager)
		if !a.System {
			g.System = false
		}
		if g.Version == "" && a.Version != "" {
			g.Version = a.Version
		}
		if g.PackageID == "" && a.ID != "" {
			g.PackageID = a.ID
		}
		if g.Publisher == "" && a.Publisher != "" {
			g.Publisher = a.Publisher
		}
		if len(g.InstallDirs) == 0 && a.Location != "" {
			g.InstallDirs = []string{a.Location}
		}
	}

	for _, k := range order {
		g := groups[k]
		if g.ID == "" {
			g.ID = "pkg"
		}
		sortSources(g.Sources, snap.Managers)
		res.Suggestions = append(res.Suggestions, *g)
	}

	res.Backups = 0
	for _, s := range res.Suggestions {
		if len(s.Configs) > 0 && s.CoveredBy == "" {
			res.Backups++
		}
	}
}

func addSource(list []string, id string) []string {
	for _, x := range list {
		if x == id {
			return list
		}
	}
	return append(list, id)
}

// sortSources orders managers the way the filter bar shows them: system first,
// then package managers in a stable order.
func sortSources(list []string, managers []sources.Manager) {
	if len(list) < 2 {
		return
	}
	rank := map[string]int{}
	for i, m := range managers {
		rank[m.ID] = i
	}
	sort.SliceStable(list, func(i, j int) bool { return rank[list[i]] < rank[list[j]] })
}

// sameDir compares two paths without caring about case, separators or a
// trailing slash.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	na := strings.ToLower(strings.TrimRight(strings.ReplaceAll(a, "/", `\`), `\`))
	nb := strings.ToLower(strings.TrimRight(strings.ReplaceAll(b, "/", `\`), `\`))
	return na == nb || strings.HasPrefix(na, nb+`\`) || strings.HasPrefix(nb, na+`\`)
}
