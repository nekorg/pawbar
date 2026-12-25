// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package player

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/draw"
)

const (
	maxArtBytes  = 32 << 20
	maxWebBytes  = 8 << 20
	maxArtPixels = 40 << 20
	webTimeout   = 10 * time.Second
)

var errArt = errors.New("not a cover we can show")

// covers are too far apart to keep a connection open for
var web = &http.Client{Timeout: webTimeout, Transport: &http.Transport{
	Proxy:             http.ProxyFromEnvironment,
	DisableKeepAlives: true,
}}

func isWeb(raw string) bool {
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

func isData(raw string) bool { return len(raw) > 5 && strings.EqualFold(raw[:5], "data:") }

// inline decodes a data: uri. The media type is a claim, so it's not read.
func inline(raw string) ([]byte, error) {
	meta, body, ok := strings.Cut(raw[5:], ",")
	if !ok || len(body) > maxArtBytes {
		return nil, errArt
	}
	body, err := url.PathUnescape(body)
	if err != nil {
		return nil, errArt // theirs quotes the thing
	}
	if len(meta) < 7 || !strings.EqualFold(meta[len(meta)-7:], ";base64") {
		return []byte(body), nil
	}
	// some wrap it, some leave the padding off
	body = strings.TrimRight(strings.Join(strings.Fields(body), ""), "=")
	return base64.RawStdEncoding.DecodeString(body)
}

// loadArt reads a cover and cuts the middle square out of it, side px wide.
func loadArt(ctx context.Context, raw string, side int) (image.Image, error) {
	if side <= 0 {
		return nil, errArt
	}
	if isWeb(raw) {
		body, err := fetch(ctx, raw)
		if err != nil {
			return nil, err
		}
		return square(bytes.NewReader(body), side)
	}
	if isData(raw) {
		body, err := inline(raw)
		if err != nil {
			return nil, err
		}
		return square(bytes.NewReader(body), side)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "file" {
		return nil, errArt
	}
	// any app can name any path here, a fifo would block forever
	f, err := os.OpenFile(u.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxArtBytes {
		return nil, errArt
	}
	return square(f, side)
}

func fetch(ctx context.Context, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/jpeg, image/png")
	res, err := web.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server said %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxWebBytes+1))
	if err == nil && len(body) > maxWebBytes {
		err = errArt
	}
	return body, err
}

func square(r io.ReadSeeker, side int) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxArtPixels/cfg.Height {
		return nil, errArt
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(r)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	n := min(b.Dx(), b.Dy())
	x, y := b.Min.X+(b.Dx()-n)/2, b.Min.Y+(b.Dy()-n)/2
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rect(x, y, x+n, y+n), draw.Src, nil)
	return dst, nil
}
