// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseSource(t *testing.T) {
	for in, want := range map[string]Source{
		"a/b":                          {URL: "https://github.com/a/b.git", GitHub: "a/b", short: true},
		"a/b.git":                      {URL: "https://github.com/a/b.git", GitHub: "a/b", short: true},
		"a/b@v1.2":                     {URL: "https://github.com/a/b.git", GitHub: "a/b", Want: "v1.2", short: true},
		"a/b@x/v1":                     {URL: "https://github.com/a/b.git", GitHub: "a/b", Want: "x/v1", short: true},
		"https://github.com/a/b":       {URL: "https://github.com/a/b", GitHub: "a/b"},
		"https://github.com/a/b.git@1": {URL: "https://github.com/a/b.git", GitHub: "a/b", Want: "1"},
		"git@github.com:a/b.git":       {URL: "git@github.com:a/b.git", GitHub: "a/b"},
		"git@host.org:b.git":           {URL: "git@host.org:b.git"},
		"git@host.org:b.git@v2":        {URL: "git@host.org:b.git", Want: "v2"},
		"https://me@host.org/x/b.git":  {URL: "https://me@host.org/x/b.git"},
		"/srv/b":                       {URL: "/srv/b"},
	} {
		if got, err := ParseSource(in); err != nil || got != want {
			t.Errorf("%s: %+v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "b", "-x", "--upload-pack=x/y", "a/b@", "a/b@-f", "a/b@v1:x", "/srv/b@a b"} {
		if got, err := ParseSource(in); err == nil {
			t.Errorf("%q: accepted as %+v", in, got)
		}
	}
}

func TestParseSourceMakesPathsAbsolute(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("repo", 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := ParseSource("./repo@v1"); err != nil || !filepath.IsAbs(got.URL) || got.Want != "v1" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestNewest(t *testing.T) {
	if got := newest([]string{"v1.9", "v1.10.0", "v1.10", "v2.0-rc1", "nightly", "1.2"}); got != "v1.10.0" {
		t.Errorf("newest = %q", got)
	}
	if got := newest([]string{"nightly"}); got != "" {
		t.Errorf("newest = %q", got)
	}
}

// hub is a stand-in for github.com with one repo, me/demo.
type hub struct {
	t       *testing.T
	in      *Installer
	src     string
	latest  string
	assets  map[string][]byte // tag/name
	fetched []string
}

func newHub(t *testing.T) *hub {
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	h := &hub{t: t, src: filepath.Join(root, "me", "demo.git"), assets: map[string][]byte{}}
	conf := filepath.Join(root, "gitconfig")
	// a hook that would run on every checkout, were they not off
	hooks := filepath.Join(root, "hooks")
	h.write(filepath.Join(hooks, "post-checkout"), "#!/bin/sh\ntouch "+root+"/hooked\n")
	h.write(conf, "[user]\nname = t\nemail = t@t\n[core]\nhooksPath = "+hooks+"\n[url \"file://"+root+"/\"]\ninsteadOf = https://github.com/\n")
	t.Setenv("GIT_CONFIG_GLOBAL", conf)
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(root, "hooked")); err == nil {
			t.Error("a git hook ran")
		}
	})
	if err := os.MkdirAll(h.src, 0o755); err != nil {
		t.Fatal(err)
	}
	h.git("init", "-q")
	h.git("config", "uploadpack.allowAnySHA1InWant", "true")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/me/demo/releases/latest" && h.latest != "" {
			http.Redirect(w, r, "/me/demo/releases/tag/"+h.latest, http.StatusFound)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/me/demo/releases/tag/") {
			return
		}
		name, _ := strings.CutPrefix(r.URL.Path, "/me/demo/releases/download/")
		data, ok := h.assets[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h.fetched = append(h.fetched, name)
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	h.in = &Installer{Dir: filepath.Join(root, "plugins"), Say: func(string, ...any) {}, github: srv.URL, client: srv.Client()}
	return h
}

func (h *hub) git(args ...string) string {
	h.t.Helper()
	out, err := git(h.t.Context(), h.src, nil, args...)
	if err != nil {
		h.t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func (h *hub) write(file, data string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

const small = "name: demo\ncommand: ./run.sh\nprotocol: 1\n"

// release commits files (an empty one is deleted) and tags them.
func (h *hub) release(tag string, files map[string]string) {
	h.t.Helper()
	for f, data := range files {
		if data == "" {
			if err := os.Remove(filepath.Join(h.src, f)); err != nil {
				h.t.Fatal(err)
			}
			continue
		}
		h.write(filepath.Join(h.src, f), data)
	}
	h.git("add", "-A")
	h.git("commit", "-q", "--allow-empty", "-m", "x"+tag)
	if tag != "" {
		h.git("tag", "-a", "-m", tag, tag)
	}
}

func (h *hub) add(spec string) (*Change, error) {
	h.t.Helper()
	src, err := ParseSource(spec)
	if err != nil {
		h.t.Fatal(err)
	}
	return h.in.Add(h.t.Context(), src)
}

func (h *hub) must(ch *Change, err error) *Change {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
	return ch
}

func (h *hub) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(h.in.Dir, "demo", name))
	return string(data)
}

// tidy fails if anything but the plugins named is left in the folder.
func (h *hub) tidy(want ...string) {
	h.t.Helper()
	entries, _ := os.ReadDir(h.in.Dir)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("plugins folder has %q, want %q", got, want)
	}
}

func fails(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestInstallUpdateRemove(t *testing.T) {
	h := newHub(t)
	h.release("v1.0", map[string]string{ManifestName: small, "run.sh": "#!/usr/bin/env -S sh\none"})
	h.latest = "v1.0"
	h.release("", map[string]string{"run.sh": "#!/bin/sh\nunreleased"})

	ch := h.must(h.add("me/demo"))
	if ch.Record.Version != "v1.0" || ch.Record.Fixed || !strings.HasSuffix(h.read("run.sh"), "one") {
		t.Errorf("installed %+v", ch.Record)
	}
	if k := ch.Manifest.Kind(ch.Record); k != "a script, run by sh" {
		t.Errorf("kind = %q", k)
	}
	if err := ch.Manifest.Runnable(); err != nil {
		t.Error(err)
	}
	rev := ch.Manifest.Rev
	if ch = h.must(h.in.Update(t.Context(), "demo")); !ch.Same() {
		t.Error("updated with nothing new")
	}

	// what the plugin saved survives, and a new program is a new revision
	h.write(filepath.Join(h.in.Dir, "demo", "saved.json"), "{}")
	h.release("v1.1", map[string]string{"run.sh": "#!/bin/sh\ntwo"})
	h.latest = "v1.1"
	ch = h.must(h.in.Update(t.Context(), "demo"))
	if ch.Same() || ch.Old.Version != "v1.0" || ch.Record.Version != "v1.1" || !strings.HasSuffix(h.read("run.sh"), "two") || h.read("saved.json") != "{}" {
		t.Errorf("update: %+v", ch.Record)
	}
	if ch.Manifest.Rev == rev {
		t.Error("a bar would not notice the update")
	}
	if files, err := h.in.Local(t.Context(), "demo"); err != nil || !slices.Equal(files, []string{"saved.json"}) {
		t.Errorf("local files = %q, %v", files, err)
	}

	// edits are not thrown away
	h.write(filepath.Join(h.in.Dir, "demo", "run.sh"), "mine")
	h.release("v1.2", map[string]string{"run.sh": "#!/bin/sh\nthree"})
	h.latest = "v1.2"
	_, err := h.in.Update(t.Context(), "demo")
	fails(t, err, "you changed run.sh")
	if h.read("run.sh") != "mine" {
		t.Error("the edit is gone")
	}

	h.tidy("demo")
	if err := h.in.Remove("demo"); err != nil {
		t.Fatal(err)
	}
	h.tidy()
	fails(t, h.in.Remove("demo"), "no plugin called demo")
}

func TestInstallFixedVersion(t *testing.T) {
	h := newHub(t)
	h.release("v1.0", map[string]string{ManifestName: small, "run.sh": "one"})
	first := h.git("rev-parse", "HEAD")
	h.release("v2.0", map[string]string{"run.sh": "two"})
	h.latest = "v2.0"

	_, err := h.add("me/demo@v3")
	fails(t, err, "no version v3, the newest is v2.0")
	h.must(h.add("me/demo@v1.0"))
	if ch := h.must(h.in.Update(t.Context(), "demo")); !ch.Same() || !ch.Record.Fixed || h.read("run.sh") != "one" {
		t.Error("a fixed plugin moved")
	}
	// adding it again is how to move it
	if ch := h.must(h.add("me/demo")); ch.Record.Version != "v2.0" || ch.Record.Fixed || h.read("run.sh") != "two" {
		t.Errorf("moved to %+v", ch.Record)
	}
	if ch := h.must(h.add("me/demo@" + first)); ch.Record.Version != first[:7] || h.read("run.sh") != "one" {
		t.Errorf("moved to %+v", ch.Record)
	}
	h.tidy("demo")
}

func TestInstallPrebuilt(t *testing.T) {
	h := newHub(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	asset := "/tool-" + runtime.GOOS + "-" + runtime.GOARCH
	bin := strings.Replace(small, "./run.sh", "./bin/tool", 1)
	h.release("v1", map[string]string{ManifestName: bin})

	_, err = h.add("me/demo")
	fails(t, err, "no release to download it from")
	h.latest = "v1"
	_, err = h.add("me/demo")
	fails(t, err, "release v1 has no tool-"+runtime.GOOS+"-")
	h.assets["v1"+asset] = []byte("<html>")
	_, err = h.add("me/demo")
	fails(t, err, "not a "+runtime.GOOS+" program")
	h.tidy()

	h.assets["v1"+asset] = self
	ch := h.must(h.add("me/demo"))
	if ch.Record.Binary != "bin/tool" || ch.Manifest.Runnable() != nil || !strings.Contains(ch.Manifest.Kind(ch.Record), "downloaded") {
		t.Errorf("installed %+v", ch.Record)
	}
	if files, err := h.in.Local(t.Context(), "demo"); err != nil || len(files) > 0 {
		t.Errorf("local files = %q, %v", files, err)
	}

	// a release that fails to install leaves the old one working
	h.release("v2", nil)
	h.latest = "v2"
	_, err = h.in.Update(t.Context(), "demo")
	fails(t, err, "release v2 has no")
	if r := readRecord(filepath.Join(h.in.Dir, "demo")); r.Version != "v1" || h.read("bin/tool") != string(self) {
		t.Errorf("after a failed update: %+v", r)
	}
	h.assets["v2"+asset] = append(slices.Clone(self), 0)
	h.must(h.in.Update(t.Context(), "demo"))
	if len(h.read("bin/tool")) != len(self)+1 {
		t.Error("still the old program")
	}

	// the repo has the file itself from now on
	h.release("v3", map[string]string{"bin/tool": "#!/bin/sh"})
	h.latest = "v3"
	if ch = h.must(h.in.Update(t.Context(), "demo")); ch.Record.Binary != "" || h.read("bin/tool") != "#!/bin/sh" {
		t.Errorf("updated to %+v", ch.Record)
	}
	h.tidy("demo")
}

func TestInstallRefuses(t *testing.T) {
	h := newHub(t)
	h.release("", map[string]string{"README": "x"})
	_, err := h.add("me/demo")
	fails(t, err, "has no plugin.yaml")
	h.release("", map[string]string{ManifestName: "name: demo\nprotocol: 1\n"})
	_, err = h.add("me/demo")
	fails(t, err, "command is missing")
	h.release("", map[string]string{ManifestName: strings.Replace(small, "./run.sh", "../../run.sh", 1)})
	_, err = h.add("me/demo")
	fails(t, err, "outside its own folder")
	_, err = h.add("me/nothing")
	fails(t, err, "git: ")
	h.tidy()

	// plugins put there by hand are left alone
	h.release("", map[string]string{ManifestName: small, "run.sh": "x"})
	mine := filepath.Join(h.in.Dir, "mine", ManifestName)
	h.write(mine, small)
	_, err = h.add("me/demo")
	fails(t, err, "plugin add did not put there")
	fails(t, h.in.Remove("demo"), "yours to look after")
	if err := os.RemoveAll(filepath.Dir(mine)); err != nil {
		t.Fatal(err)
	}
	h.must(h.add("me/demo"))
	_, err = h.add(h.src)
	fails(t, err, "already installed from me/demo")
	h.tidy("demo")
}

func TestInstallFromAnotherHost(t *testing.T) {
	h := newHub(t)
	h.release("v0.9", map[string]string{ManifestName: small, "run.sh": "one"})
	h.release("v0.10", map[string]string{"run.sh": "two"})
	h.release("", map[string]string{"run.sh": "unreleased"})
	if ch := h.must(h.add(h.src)); ch.Record.Version != "v0.10" || h.read("run.sh") != "two" {
		t.Errorf("installed %+v", ch.Record)
	}
	// a symlink in the repo can't aim a download at a file of the user's
	h.release("v1", map[string]string{ManifestName: strings.Replace(small, "./run.sh", "./out/tool", 1)})
	if err := os.Symlink(t.TempDir(), filepath.Join(h.src, "out")); err != nil {
		t.Fatal(err)
	}
	h.release("v1.1", nil)
	h.latest = "v1.1"
	_, err := h.add("me/demo@v1.1")
	fails(t, err, "escapes")
}
