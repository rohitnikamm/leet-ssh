// Package lists holds the curated study lists (NeetCode 150, Blind 75) as
// groups of LeetCode problem slugs.
package lists

import (
	"embed"
	"encoding/json"
	"fmt"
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
func NeetCode150() List { return load("neetcode150.json") }

// Blind75 is the Blind 75, by category.
func Blind75() List { return load("blind75.json") }

// All returns every curated list.
func All() []List { return []List{NeetCode150(), Blind75()} }
