//go:build dev

package cmd

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/nekorg/pawbar/internal/bar"
	"github.com/nekorg/pawbar/internal/session"
)

type screenshotCmd struct {
	Out    string `help:"output PNG path (empty writes raw PNG to stdout)" placeholder:"PATH"`
	Output string `help:"monitor output name to match (e.g. eDP-1)" placeholder:"NAME"`
	Socket string `help:"kitty control socket path (default: the running bar's)" placeholder:"PATH"`
	Match  string `help:"explicit kitty --match expression"`
}

func (c *screenshotCmd) Run() error { return exit(c.run()) }

func (c *screenshotCmd) run() int {
	sock := c.Socket
	if sock == "" {
		sock = session.RuntimePath("kitty")
	}
	m := c.Match
	if m == "" {
		m = barMatch(c.Output)
	}
	png, err := kittyScreenshot(sock, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
		return 1
	}
	if c.Out == "" {
		if _, err := os.Stdout.Write(png); err != nil {
			fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
			return 1
		}
		return 0
	}
	abs, err := filepath.Abs(c.Out)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(abs), 0o755)
	}
	if err == nil {
		err = os.WriteFile(abs, png, 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
		return 1
	}
	fmt.Println(abs)
	return 0
}

// barMatch selects the bar on output by its katnip tag, or the first bar.
func barMatch(output string) string {
	if output == "" {
		return "var:katnip_tag=^bar:"
	}
	return "var:katnip_tag=^" + regexp.QuoteMeta(bar.Tag(output)) + "$"
}

var (
	rcPrefix = []byte("\x1bP@kitty-cmd")
	rcSuffix = []byte("\x1b\\")
)

// kittyScreenshot asks kitty directly, not through katnip: a host attached
// to the instance would need its lock, which the running pawbar holds.
func kittyScreenshot(sock, match string) ([]byte, error) {
	body, err := json.Marshal(map[string]any{
		"cmd":     "screenshot",
		"version": [3]int{0, 42, 2},
		"async":   fmt.Sprintf("pawbar-%d", os.Getpid()),
		"payload": map[string]any{"match": match},
	})
	if err != nil {
		return nil, err
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, fmt.Errorf("cannot reach kitty: %w", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(append(append(append([]byte{}, rcPrefix...), body...), rcSuffix...)); err != nil {
		return nil, err
	}
	r := bufio.NewReader(conn)
	head := make([]byte, len(rcPrefix))
	if _, err := io.ReadFull(r, head); err != nil || !bytes.Equal(head, rcPrefix) {
		return nil, errors.New("unexpected reply from kitty")
	}
	// json escapes ESC, so the first one starts the terminator
	raw, err := r.ReadBytes(0x1b)
	if err != nil {
		return nil, err
	}
	raw = raw[:len(raw)-1]
	var resp struct {
		OK    bool   `json:"ok"`
		Data  string `json:"data"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decoding kitty's reply: %w", err)
	}
	if !resp.OK {
		return nil, fmt.Errorf("kitty: %s", resp.Error)
	}
	return base64.StdEncoding.DecodeString(resp.Data)
}
