// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	shortRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	githubRe = regexp.MustCompile(`^(?:https?://(?:[^/@]*@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([^/]+/[^/]+?)(?:\.git)?/?$`)
	commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	numberRe = regexp.MustCompile(`^v?(\d+(?:\.\d+)*)$`)
)

// Source is where a plugin is installed from.
type Source struct {
	// URL is what git clones
	URL string
	// GitHub is author/project, empty for any other host
	GitHub string
	// Want is the tag or commit asked for, empty for the newest
	Want string
	// typed as author/project
	short bool
}

// ParseSource reads author/project or a git URL, either with @version.
func ParseSource(s string) (Source, error) {
	usage := fmt.Errorf("%q is neither author/project nor something git can clone", s)
	if s == "" || strings.HasPrefix(s, "-") {
		return Source{}, usage
	}
	repo, want, pinned := strings.Cut(s, "@")
	if shortRe.MatchString(repo) {
		if pinned && !goodVersion(want) {
			return Source{}, fmt.Errorf("%q: %q is not a version", s, want)
		}
		repo = strings.TrimSuffix(repo, ".git")
		return Source{URL: "https://github.com/" + repo + ".git", GitHub: repo, Want: want, short: true}, nil
	}
	// git@host:x has one too, so only an @ in the last part is a version
	repo, want = s, ""
	if i := strings.LastIndex(s, "@"); i > strings.LastIndexAny(s, "/:") && strings.ContainsAny(s, "/:") {
		if repo, want = s[:i], s[i+1:]; !goodVersion(want) {
			return Source{}, fmt.Errorf("%q: %q is not a version", s, want)
		}
	}
	if !strings.ContainsAny(repo, "/:") {
		return Source{}, usage
	}
	if _, err := os.Stat(repo); err == nil {
		// updates may run from anywhere
		if repo, err = filepath.Abs(repo); err != nil {
			return Source{}, err
		}
	}
	src := Source{URL: repo, Want: want}
	if m := githubRe.FindStringSubmatch(repo); m != nil {
		src.GitHub = m[1]
	}
	return src, nil
}

func goodVersion(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, " \t\n:^~?*[\\")
}

// String is the source the way it is shown and typed.
func (s Source) String() string {
	if s.GitHub != "" {
		return s.GitHub
	}
	return s.URL
}

func (s Source) same(o Source) bool {
	return strings.EqualFold(s.GitHub, o.GitHub) && (s.GitHub != "" || s.URL == o.URL)
}

// newest picks the highest numbered tag. names that aren't plain numbers,
// prereleases among them, are passed over.
func newest(tags []string) string {
	best, at := "", []int(nil)
	for _, t := range tags {
		m := numberRe.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		var v []int
		for p := range strings.SplitSeq(m[1], ".") {
			n, _ := strconv.Atoi(p)
			v = append(v, n)
		}
		if best == "" || later(v, at) {
			best, at = t, v
		}
	}
	return best
}

func later(a, b []int) bool {
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}
