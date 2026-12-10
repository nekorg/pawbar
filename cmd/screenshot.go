package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/session"
)

func runScreenshotCmd(args []string) int {
	fs := flag.NewFlagSet("screenshot", flag.ContinueOnError)
	out := fs.String("out", "", "output PNG path (empty writes raw PNG to stdout)")
	outputName := fs.String("output", "", "monitor output name to match (e.g. eDP-1)")
	sock := fs.String("socket", session.RuntimePath("kitty"), "kitty control socket path")
	match := fs.String("match", "", "explicit kitty --match expression")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	k := katnip.NewKitty(*sock)
	defer k.Close()

	m := *match
	if m == "" {
		resolved, err := resolveBarMatch(k, *outputName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
			return 1
		}
		m = resolved
	}

	opts := katnip.ScreenshotOptions{Match: m}
	if *out != "" {
		abs, err := filepath.Abs(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
			return 1
		}
		opts.OutputPath = abs
	}

	pngBytes, err := k.Screenshot(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
		return 1
	}
	if *out == "" {
		if _, err := os.Stdout.Write(pngBytes); err != nil {
			fmt.Fprintf(os.Stderr, "screenshot: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Println(opts.OutputPath)
	return 0
}

type kittyOSWin struct {
	Tabs []struct {
		Windows []struct {
			ID  int               `json:"id"`
			Env map[string]string `json:"env"`
		} `json:"windows"`
	} `json:"tabs"`
}

// finds the kitty window id for a bar panel, filtered by PAWBAR_OUTPUT when set.
func resolveBarMatch(k *katnip.Kitty, outputName string) (string, error) {
	resp, err := k.Command("ls", nil)
	if err != nil {
		return "", fmt.Errorf("cannot query kitty host: %w", err)
	}
	raw, ok := resp["data"].(string)
	if !ok {
		return "", fmt.Errorf("unexpected kitty ls response")
	}
	var wins []kittyOSWin
	if err := json.Unmarshal([]byte(raw), &wins); err != nil {
		return "", fmt.Errorf("parse kitty ls: %w", err)
	}
	firstBar := 0
	for _, osw := range wins {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.Env["KATNIP_INSTANCE"] != "pawbar" {
					continue
				}
				if firstBar == 0 {
					firstBar = w.ID
				}
				if outputName != "" && w.Env["PAWBAR_OUTPUT"] == outputName {
					return fmt.Sprintf("id:%d", w.ID), nil
				}
			}
		}
	}
	if outputName != "" {
		return "", fmt.Errorf("no bar window found for output %q", outputName)
	}
	if firstBar != 0 {
		return fmt.Sprintf("id:%d", firstBar), nil
	}
	return "", nil
}
