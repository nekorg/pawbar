// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menu

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/modules/mpris/player"
)

func TestLoadArt(t *testing.T) {
	dir := t.TempDir()
	// red edges, blue middle square
	img := image.NewNRGBA(image.Rect(0, 0, 160, 90))
	for y := range 90 {
		for x := range 160 {
			c := color.NRGBA{R: 255, A: 255}
			if x >= 35 && x < 125 {
				c = color.NRGBA{B: 255, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	good := filepath.Join(dir, "a cover.png")
	f, err := os.Create(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(dir, "junk")
	if err := os.WriteFile(junk, []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := func(p string) string { return (&url.URL{Scheme: "file", Path: p}).String() }

	got, err := loadArt(t.Context(), file(good), 40)
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 40 || b.Dy() != 40 {
		t.Errorf("size %v, want 40x40", b)
	}
	for _, x := range []int{2, 20, 37} {
		if r, _, b, _ := got.At(x, 20).RGBA(); r != 0 || b == 0 {
			t.Errorf("column %d isn't from the middle square", x)
		}
	}
	for _, bad := range []string{
		"", "ftp://localhost/a.png", file(fifo), file(dir), file(junk), file(good + "nope"), "::",
	} {
		done := make(chan error, 1)
		go func() { _, err := loadArt(t.Context(), bad, 40); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%q loaded", bad)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q hangs", bad)
		}
	}
}

func TestButtons(t *testing.T) {
	u := &ui{}
	find := func(p player.Player, id string) *button {
		for _, b := range u.buttons(p) {
			if b.id == id {
				return &b
			}
		}
		return nil
	}
	phone := player.Player{ID: ":1.1", Status: player.Paused}
	for _, id := range []string{"prev", "play", "next"} {
		if b := find(phone, id); b == nil || b.act != nil {
			t.Errorf("%s should be there and dead", id)
		}
	}
	for _, id := range []string{"shuffle", "loop", "volume"} {
		if find(phone, id) != nil {
			t.Errorf("%s shown for a player without it", id)
		}
	}
	if b := find(phone, "pin"); b == nil || b.act == nil || b.on {
		t.Error("every player can be pinned")
	}
}

func TestStamp(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0:00", 64900 * time.Millisecond: "1:04", 3661 * time.Second: "1:01:01",
	} {
		if got := stamp(d); got != want {
			t.Errorf("stamp(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestWebArt(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 60, 60))
	var pic bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/a.png", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pic.Bytes()) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/a.png", http.StatusFound) })
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "file:///etc/passwd")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/huge", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pic.Bytes())
		_, _ = w.Write(make([]byte, maxWebBytes))
	})
	mux.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/a.png", "/moved"} {
		if _, err := loadArt(t.Context(), srv.URL+path, 40); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, path := range []string{"/nope", "/file", "/huge"} {
		if _, err := loadArt(t.Context(), srv.URL+path, 40); err == nil {
			t.Errorf("%s loaded", path)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := loadArt(ctx, srv.URL+"/slow", 40); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("closing the menu doesn't stop a download: %v after %v", err, time.Since(start))
	}
}

func TestInlineArt(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 60, 60))); err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(pic.Bytes())
	for name, uri := range map[string]string{
		"plain":      "data:image/png;base64," + b64,
		"no type":    "data:;base64," + b64,
		"shouting":   "DATA:image/png;BASE64," + b64,
		"charset":    "data:image/png;charset=utf-8;base64," + b64,
		"unpadded":   "data:image/png;base64," + strings.TrimRight(b64, "="),
		"wrapped":    "data:image/png;base64," + b64[:20] + "\r\n " + b64[20:],
		"escaped":    "data:image/png;base64," + url.QueryEscape(b64),
		"not base64": "data:image/png," + url.PathEscape(pic.String()),
	} {
		if _, err := loadArt(t.Context(), uri, 40); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []string{"data:", "data:,", "data:image/png;base64", "data:image/png;base64,!!!", "data:text/plain,hi", "data:,%zz"} {
		if _, err := loadArt(t.Context(), bad, 40); err == nil {
			t.Errorf("%q loaded", bad)
		}
	}
}
