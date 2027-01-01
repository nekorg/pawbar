// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bufio"
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	osexec "os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

const (
	// in .git, so it can't clash with a file of the plugin's
	recordName = ".git/pawbar.json"
	maxBinary  = 256 << 20
)

// Record is what `plugin add` notes down about a plugin it installed.
type Record struct {
	URL     string `json:"url"`
	GitHub  string `json:"github,omitempty"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Fixed plugins were added with a version and stay on it
	Fixed bool `json:"fixed,omitempty"`
	// Binary is the program that was downloaded, relative to the folder
	Binary string `json:"binary,omitempty"`
}

func (r *Record) Source() Source { return Source{URL: r.URL, GitHub: r.GitHub} }

// readRecord is nil for a plugin that wasn't installed by us.
func readRecord(dir string) *Record {
	data, err := os.ReadFile(filepath.Join(dir, recordName))
	if err != nil {
		return nil
	}
	r := &Record{}
	if json.Unmarshal(data, r) != nil || r.URL == "" {
		return nil
	}
	return r
}

func (r *Record) write(dir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, recordName), append(data, '\n'), 0o644)
}

// Installer puts plugins in a folder and takes them out again. It never
// runs one.
type Installer struct {
	Dir string
	// Say reports what takes a while
	Say func(format string, args ...any)

	github string // for tests
	client *http.Client
}

func NewInstaller(say func(format string, args ...any)) *Installer {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return &Installer{Dir: InstallDir(), Say: say, github: "https://github.com", client: &http.Client{Transport: tr}}
}

// Change is what an add or update did.
type Change struct {
	Manifest *Manifest
	Record   *Record
	// Old is the version before, nil for a new plugin
	Old *Record
}

// Same reports that there was nothing to do.
func (c *Change) Same() bool {
	return c.Old != nil && c.Old.Commit == c.Record.Commit && c.Old.Version == c.Record.Version
}

// Add installs a plugin, or moves an installed one to the version asked for.
func (in *Installer) Add(ctx context.Context, src Source) (*Change, error) {
	ref, version, err := in.resolve(ctx, src)
	if err != nil {
		return nil, err
	}
	in.Say("fetching %s %s", src, version)
	stage, m, rec, err := in.stage(ctx, src, ref, version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	old := in.find(m.Name)
	if old == "" {
		dir := filepath.Join(in.Dir, m.Name)
		if _, err := os.Lstat(dir); err == nil {
			return nil, fmt.Errorf("%s is already there and is not a plugin, move it away first", dir)
		}
		if err := os.Rename(stage, dir); err != nil {
			return nil, err
		}
		m, err := Load(dir)
		return &Change{Manifest: m, Record: rec}, err
	}
	was := readRecord(old)
	switch {
	case was == nil:
		return nil, fmt.Errorf("there is already a %s in %s, which plugin add did not put there. move it away first", m.Name, old)
	case !was.Source().same(src):
		return nil, fmt.Errorf("%s is already installed from %s, remove that one first", m.Name, was.Source())
	}
	return in.replace(ctx, old, was, stage, rec)
}

// Update moves an installed plugin to its newest version. A fixed one
// stays.
func (in *Installer) Update(ctx context.Context, name string) (*Change, error) {
	dir, was, err := in.installed(name)
	if err != nil {
		return nil, err
	}
	if was.Fixed {
		return &Change{Old: was, Record: was}, nil
	}
	src := was.Source()
	ref, version, err := in.resolve(ctx, src)
	if err != nil {
		return nil, err
	}
	if commit, err := in.remote(ctx, src, ref); err != nil {
		return nil, err
	} else if commit == was.Commit && (version == was.Version || version == "") {
		return &Change{Old: was, Record: was}, nil
	}
	in.Say("fetching %s %s", src, version)
	stage, m, rec, err := in.stage(ctx, src, ref, version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if m.Name != name {
		return nil, fmt.Errorf("it now calls itself %s, remove %s and add it again", m.Name, name)
	}
	return in.replace(ctx, dir, was, stage, rec)
}

// Remove deletes an installed plugin.
func (in *Installer) Remove(name string) error {
	dir, _, err := in.installed(name)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// Local lists the files in an installed plugin that didn't come with it, or
// were edited since.
func (in *Installer) Local(ctx context.Context, name string) ([]string, error) {
	dir, was, err := in.installed(name)
	if err != nil {
		return nil, err
	}
	files, err := changed(ctx, dir, was, "--untracked-files=normal")
	return slices.DeleteFunc(files, func(f string) bool { return strings.HasSuffix(f, "__pycache__/") }), err
}

// Installed are the names of the plugins Add put there.
func (in *Installer) Installed() []string {
	var names []string
	for _, f := range look([]string{in.Dir}) {
		if f.Record != nil {
			names = append(names, f.Name)
		}
	}
	return names
}

func (in *Installer) find(name string) string {
	for _, f := range look([]string{in.Dir}) {
		if f.Name == name {
			return f.Dir
		}
	}
	return ""
}

func (in *Installer) installed(name string) (string, *Record, error) {
	dir := in.find(name)
	if dir == "" {
		return "", nil, fmt.Errorf("no plugin called %s in %s", name, in.Dir)
	}
	rec := readRecord(dir)
	if rec == nil {
		return "", nil, fmt.Errorf("%s was not installed with plugin add, it is yours to look after", dir)
	}
	return dir, rec, nil
}

// resolve picks what to fetch: a git ref, and the version it is known by,
// empty for the default branch.
func (in *Installer) resolve(ctx context.Context, src Source) (ref, version string, err error) {
	if commitRe.MatchString(src.Want) {
		return src.Want, src.Want[:7], nil
	}
	if src.Want == "" && src.GitHub != "" {
		if version, err = in.latest(ctx, src); err != nil {
			return "", "", err
		}
	} else {
		tags, err := in.tags(ctx, src)
		if err != nil {
			return "", "", err
		}
		if version = src.Want; version == "" {
			version = newest(tags)
		} else if !slices.Contains(tags, version) {
			has := "it has no tags"
			if n := newest(tags); n != "" {
				has = "the newest is " + n
			}
			return "", "", fmt.Errorf("%s has no version %s, %s", src, version, has)
		}
	}
	if version == "" {
		return "HEAD", "", nil
	}
	return "refs/tags/" + version, version, nil
}

// latest asks github.com for the newest release by where its page for that
// redirects, which needs no key and has no hourly limit.
func (in *Installer) latest(ctx context.Context, src Source) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, in.github+"/"+src.GitHub+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	res, err := in.client.Do(req)
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	if _, tag, ok := strings.Cut(res.Request.URL.Path, "/releases/tag/"); ok {
		return tag, nil
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusNotFound:
		// no release, or a private repo git may still get at
		return "", nil
	}
	return "", fmt.Errorf("looking for a release of %s: github says %s", src, res.Status)
}

func (in *Installer) tags(ctx context.Context, src Source) ([]string, error) {
	out, err := remoteGit(ctx, src, "", "ls-remote", "--tags", "--refs", "--", src.URL)
	if err != nil {
		return nil, err
	}
	var tags []string
	for l := range strings.Lines(out) {
		if _, t, ok := strings.Cut(strings.TrimSpace(l), "refs/tags/"); ok {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

// remote is the commit a ref is at now.
func (in *Installer) remote(ctx context.Context, src Source, ref string) (string, error) {
	out, err := remoteGit(ctx, src, "", "ls-remote", "--", src.URL, ref, ref+"^{}")
	if err != nil {
		return "", err
	}
	commit := ""
	for l := range strings.Lines(out) {
		// an annotated tag comes twice, the commit it is on last
		if c, r, ok := strings.Cut(strings.TrimSpace(l), "\t"); ok && (r == ref || r == ref+"^{}") {
			commit = c
		}
	}
	return commit, nil
}

// stage fetches a version into a folder of its own and checks it there.
func (in *Installer) stage(ctx context.Context, src Source, ref, version string) (dir string, m *Manifest, rec *Record, err error) {
	if err = os.MkdirAll(in.Dir, 0o755); err != nil {
		return
	}
	if dir, err = os.MkdirTemp(in.Dir, ".new-"); err != nil {
		return
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	if err = os.Chmod(dir, 0o755); err != nil {
		return
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "--", "origin", src.URL},
	} {
		if _, err = git(ctx, dir, nil, args...); err != nil {
			return
		}
	}
	if _, err = remoteGit(ctx, src, dir, "fetch", "-q", "--depth", "1", "origin", ref); err != nil {
		return
	}
	if err = checkout(ctx, src, dir); err != nil {
		return
	}
	commit, err := git(ctx, dir, nil, "rev-parse", "HEAD")
	if err != nil {
		return
	}
	rec = &Record{URL: src.URL, GitHub: src.GitHub, Version: version, Commit: strings.TrimSpace(commit), Fixed: src.Want != ""}
	if version == "" {
		rec.Version = rec.Commit[:7]
	}

	if m, err = Load(dir); err != nil {
		if _, serr := os.Stat(filepath.Join(dir, ManifestName)); errors.Is(serr, fs.ErrNotExist) {
			err = fmt.Errorf("%s has no %s, so it is not a pawbar plugin", src, ManifestName)
		}
		return
	}
	if d, ok := module.Lookup(m.Name); ok && d.Plugin == nil {
		err = fmt.Errorf("it is called %s, which is a built-in module", m.Name)
		return
	}
	if rec.Binary, err = in.program(ctx, src, version, dir, m); err == nil {
		err = rec.write(dir)
	}
	return
}

func checkout(ctx context.Context, src Source, dir string) error {
	if _, err := git(ctx, dir, nil, "checkout", "-q", "--detach", "FETCH_HEAD"); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err != nil {
		return nil
	}
	_, err := remoteGit(ctx, src, dir, "submodule", "update", "-q", "--init", "--recursive", "--depth", "1")
	return err
}

// program makes sure the plugin's command is there, downloading it when the
// repo doesn't have it. It returns the path of what it downloaded.
func (in *Installer) program(ctx context.Context, src Source, version, dir string, m *Manifest) (string, error) {
	cmd := m.Command.Program()
	if !strings.Contains(cmd, "/") {
		return "", nil // from PATH, or up to the shell
	}
	if !filepath.IsLocal(cmd) {
		return "", fmt.Errorf("its command %s is outside its own folder", cmd)
	}
	cmd = filepath.Clean(cmd)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Stat(cmd); err == nil {
		return "", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	asset := filepath.Base(cmd) + "-" + runtime.GOOS + "-" + runtime.GOARCH
	switch {
	case src.GitHub == "":
		return "", fmt.Errorf("its command %s is not in the repo, and only GitHub releases can have it prebuilt. clone it to %s and build it there", cmd, filepath.Join(in.Dir, m.Name))
	case version == "" || commitRe.MatchString(src.Want):
		return "", fmt.Errorf("its command %s is not in the repo, and there is no release to download it from", cmd)
	}
	in.Say("downloading %s", asset)
	u := in.github + (&url.URL{Path: path.Join("/", src.GitHub, "releases/download", version, asset)}).EscapedPath()
	if err := in.download(ctx, u, root, cmd); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("its command %s is not in the repo, and release %s has no %s", cmd, version, asset)
		}
		return "", err
	}
	if err := rightArch(filepath.Join(dir, cmd)); err != nil {
		return "", fmt.Errorf("%s: %w", asset, err)
	}
	// so git doesn't take it for a stray file
	f, err := os.OpenFile(filepath.Join(dir, ".git", "info", "exclude"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	_, err = fmt.Fprintf(f, "/%s\n", cmd)
	return cmd, errors.Join(err, f.Close())
}

func (in *Installer) download(ctx context.Context, u string, root *os.Root, to string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := in.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return fs.ErrNotExist
	default:
		return fmt.Errorf("downloading %s: github says %s", path.Base(u), res.Status)
	}
	if err := root.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, maxBinary+1))
	if err == nil && n > maxBinary {
		err = fmt.Errorf("%s is over %d MiB", path.Base(u), maxBinary>>20)
	}
	return errors.Join(err, f.Close())
}

func rightArch(file string) error {
	f, err := elf.Open(file)
	if err != nil {
		return errors.New("not a " + runtime.GOOS + " program")
	}
	defer func() { _ = f.Close() }()
	want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
	if want != 0 && f.Machine != want {
		return fmt.Errorf("built for %s, not %s", f.Machine, runtime.GOARCH)
	}
	return nil
}

// replace moves an installed plugin to what is in stage. It keeps the
// folder, and with it whatever the plugin saved there.
func (in *Installer) replace(ctx context.Context, dir string, was *Record, stage string, rec *Record) (*Change, error) {
	edits, err := changed(ctx, dir, was, "--untracked-files=no")
	if err != nil {
		return nil, err
	}
	if len(edits) > 0 {
		return nil, fmt.Errorf("you changed %s in %s, which this would undo", strings.Join(edits, ", "), dir)
	}
	if _, err := git(ctx, dir, nil, "fetch", "-q", "--depth", "1", "--", stage, "HEAD"); err != nil {
		return nil, err
	}
	// the new version may have the file itself, git won't write over ours
	aside := filepath.Join(dir, ".git", "pawbar-old")
	if was.Binary != "" {
		if err := os.Rename(filepath.Join(dir, was.Binary), aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	back := func(err error) (*Change, error) {
		if _, gerr := git(context.WithoutCancel(ctx), dir, nil, "checkout", "-q", "--detach", was.Commit); gerr != nil {
			err = fmt.Errorf("%w. going back failed too (%w), remove it and add it again", err, gerr)
		}
		if was.Binary != "" {
			_ = os.Rename(aside, filepath.Join(dir, was.Binary))
		}
		return nil, err
	}
	if err := checkout(ctx, rec.Source(), dir); err != nil {
		return back(err)
	}
	if rec.Binary != "" {
		to := filepath.Join(dir, rec.Binary)
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.Rename(filepath.Join(stage, rec.Binary), to)); err != nil {
			return back(err)
		}
		if rec.Binary != was.Binary {
			data, err := os.ReadFile(filepath.Join(stage, ".git", "info", "exclude"))
			if err == nil {
				err = os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), data, 0o644)
			}
			if err != nil {
				return back(err)
			}
		}
	}
	if err := rec.write(dir); err != nil {
		return back(err)
	}
	_ = os.Remove(aside)
	if rec.URL != was.URL {
		_, _ = git(ctx, dir, nil, "remote", "set-url", "--", "origin", rec.URL)
	}
	m, err := Load(dir)
	return &Change{Manifest: m, Record: rec, Old: was}, err
}

// changed lists the files that differ from what was installed.
func changed(ctx context.Context, dir string, was *Record, untracked string) ([]string, error) {
	head, err := git(ctx, dir, nil, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if h := strings.TrimSpace(head); h != was.Commit {
		return nil, fmt.Errorf("%s was moved to commit %.7s by hand, it is yours to look after", dir, h)
	}
	out, err := git(ctx, dir, nil, "status", "--porcelain", "-z", "--no-renames", untracked)
	if err != nil {
		return nil, err
	}
	var files []string
	for f := range strings.SplitSeq(out, "\x00") {
		if len(f) > 3 {
			files = append(files, f[3:])
		}
	}
	return files, nil
}

// remoteGit runs a git that talks to the plugin's host.
func remoteGit(ctx context.Context, src Source, dir string, args ...string) (string, error) {
	var env []string
	if src.short {
		// github asks for a password when there is no such repo
		env = []string{"GIT_TERMINAL_PROMPT=0"}
	}
	out, err := git(ctx, dir, env, args...)
	if err != nil && src.short && (strings.Contains(err.Error(), "could not read Username") || strings.Contains(err.Error(), "not found")) {
		err = fmt.Errorf("no %s on GitHub, or it is private", src)
	}
	return out, err
}

func git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	// a hook of the user's could run what was just fetched
	args = append([]string{"-c", "core.hooksPath=/dev/null", "-c", "advice.detachedHead=false"}, args...)
	c := osexec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	c.Env = append(slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"}, k)
	}), append(env, "LC_ALL=C")...)
	c.Cancel = func() error { return c.Process.Signal(os.Interrupt) }
	c.WaitDelay = 3 * time.Second
	var out, stderr bytes.Buffer
	c.Stdout, c.Stderr = &out, &stderr
	err := c.Run()
	switch {
	case err == nil:
		return out.String(), nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, osexec.ErrNotFound):
		return "", errors.New("git is not installed, and installing plugins needs it")
	}
	for l := range strings.Lines(stderr.String()) {
		for _, p := range []string{"fatal: ", "error: "} {
			if s, ok := strings.CutPrefix(strings.TrimSpace(l), p); ok {
				return "", fmt.Errorf("git: %s", s)
			}
		}
	}
	return "", fmt.Errorf("git %s: %w", args[4], err)
}

// Kind says what the plugin's program is, in words.
func (m *Manifest) Kind(rec *Record) string {
	if rec != nil && rec.Binary != "" {
		return "a program, downloaded prebuilt from the release"
	}
	p := m.program()
	switch {
	case p == "":
		return "a shell command"
	case !strings.Contains(p, "/"):
		return "runs " + p
	}
	f, err := os.Open(p)
	if err != nil {
		return "a program"
	}
	defer func() { _ = f.Close() }()
	line, _ := bufio.NewReader(io.LimitReader(f, 256)).ReadString('\n')
	by, ok := strings.CutPrefix(line, "#!")
	if !ok {
		return "a program, from the repo"
	}
	for _, w := range strings.Fields(by) {
		if w = path.Base(w); w != "env" && !strings.HasPrefix(w, "-") {
			return "a script, run by " + w
		}
	}
	return "a script"
}
