package effects

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Discover loads every flat *.slang file in dir. A missing dir is not an
// error; unreadable dirs or files come back as Problems.
func Discover(dir string) ([]Effect, []Problem) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []Problem{{Effect: dir, File: dir, Err: err}}
	}
	var out []Effect
	var probs []Problem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".slang") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".slang")
		full := filepath.Join(dir, e.Name())
		src, err := os.ReadFile(full)
		if err != nil {
			probs = append(probs, Problem{Effect: name, File: full, Err: err})
			continue
		}
		out = append(out, Effect{Name: name, File: full, Source: src})
	}
	slices.SortFunc(out, func(a, b Effect) int { return strings.Compare(a.Name, b.Name) })
	return out, probs
}

// Merge layers user effects over builtins: a user effect with the same name
// replaces the builtin, new ones follow in sorted order.
func Merge(builtins, user []Effect) []Effect {
	byName := make(map[string]Effect, len(user))
	for _, e := range user {
		byName[e.Name] = e
	}
	out := make([]Effect, 0, len(builtins)+len(user))
	used := make(map[string]bool, len(builtins))
	for _, b := range builtins {
		if u, ok := byName[b.Name]; ok {
			out = append(out, u)
			used[b.Name] = true
		} else {
			out = append(out, b)
		}
	}
	var extra []Effect
	for _, u := range user {
		if !used[u.Name] {
			extra = append(extra, u)
		}
	}
	slices.SortFunc(extra, func(a, b Effect) int { return strings.Compare(a.Name, b.Name) })
	return append(out, extra...)
}
