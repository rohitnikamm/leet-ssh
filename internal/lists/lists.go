// Package lists holds the curated study lists (NeetCode 150, Blind 75) as
// groups of LeetCode problem slugs.
package lists

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

//go:embed data/*.json
var files embed.FS

// Group is one pattern or category of a list.
type Group struct {
	Name  string   `json:"name"`
	Slugs []string `json:"slugs"`
}

// List is a curated study list.
type List struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Groups []Group `json:"groups"`
}

// Slugs returns every slug once, in list order.
func (l List) Slugs() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range l.Groups {
		for _, s := range g.Slugs {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

func load(name string) List {
	b, err := files.ReadFile("data/" + name)
	if err != nil {
		panic(err)
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		panic(fmt.Sprintf("lists/%s: %v", name, err))
	}
	return l
}

// NeetCode150 is the NeetCode 150, by pattern.
func NeetCode150() List { return current("neetcode150.json") }

// Blind75 is the Blind 75, by category.
func Blind75() List { return current("blind75.json") }

// All returns every curated list.
func All() []List { return []List{NeetCode150(), Blind75()} }

// Change is a problem joining or leaving a list, as NeetCode's repository
// changed it after leet's copy was made.
type Change struct {
	List    string `json:"list"` // "neetcode150", "blind75"
	Slug    string `json:"slug"`
	Pattern string `json:"pattern,omitempty"` // NeetCode's pattern, for one that joins
	Join    bool   `json:"join"`
}

var (
	mu      sync.RWMutex
	changes []Change
)

// Apply sets the changes made on top of the lists built into leet (all of
// them, in order; nil for none).
func Apply(cs []Change) {
	mu.Lock()
	changes = slices.Clone(cs)
	mu.Unlock()
}

func current(name string) List {
	l := load(name)
	mu.RLock()
	cs := changes
	mu.RUnlock()
	for _, c := range cs {
		if c.List == l.Key {
			l = l.apply(c)
		}
	}
	return l
}

// apply is l with one change made: one that leaves is taken out of every
// group (an emptied group goes), one that joins goes at the end of its group.
func (l List) apply(c Change) List {
	in := slices.Contains(l.Slugs(), c.Slug)
	var groups []Group
	switch {
	case c.Join && !in:
		name := groupFor(l.Key, c.Pattern)
		groups = slices.Clone(l.Groups)
		i := slices.IndexFunc(groups, func(g Group) bool { return g.Name == name })
		if i < 0 {
			groups = append(groups, Group{Name: name})
			i = len(groups) - 1
		}
		groups[i].Slugs = append(slices.Clone(groups[i].Slugs), c.Slug)
	case !c.Join && in:
		for _, g := range l.Groups {
			g.Slugs = slices.DeleteFunc(slices.Clone(g.Slugs), func(s string) bool { return s == c.Slug })
			if len(g.Slugs) > 0 {
				groups = append(groups, g)
			}
		}
	default:
		return l
	}
	l.Groups = groups
	return l
}

// groupFor is the group a NeetCode pattern's problem joins.
func groupFor(list, pattern string) string {
	if pattern == "" {
		pattern = "More"
	}
	if g, ok := groupNames[list][pattern]; ok {
		return g
	}
	return pattern
}

var groupNames = map[string]map[string]string{
	"neetcode150": {"1-D Dynamic Programming": "1-D DP", "2-D Dynamic Programming": "2-D DP"},
	"blind75": {"Arrays & Hashing": "Array", "Two Pointers": "Array", "Binary Search": "Array", "Sliding Window": "String",
		"Linked List": "Linked List", "Trees": "Tree", "Tries": "Tree", "Heap / Priority Queue": "Heap",
		"Graphs": "Graph", "Advanced Graphs": "Graph", "1-D Dynamic Programming": "Dynamic Programming",
		"2-D Dynamic Programming": "Dynamic Programming", "Intervals": "Interval", "Bit Manipulation": "Binary"},
}
