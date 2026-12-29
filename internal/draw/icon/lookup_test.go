package icon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemePolicies(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("XDG_DATA_DIRS", dir)
	t.Setenv("PATH", dir)
	ResetTheme()
	t.Cleanup(ResetTheme)
	root := filepath.Join(dir, "icons", "hicolor")
	for _, sub := range []string{"16", "16@2x"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"foo.svg", "foo-symbolic.svg", "only.png", "only.xpm", "unsupported.xpm"} {
			if err := os.WriteFile(filepath.Join(root, sub, name), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, "index.theme"), []byte(`[Icon Theme]
Name=hicolor
Directories=16
ScaledDirectories=16@2x
[16]
Type=Fixed
Size=16
[16@2x]
Type=Fixed
Size=16
Scale=2
`), 0600); err != nil {
		t.Fatal(err)
	}
	req := Request{Size: 16, Scale: 1.5}
	if got := req.Exact("foo"); got != filepath.Join(root, "16@2x", "foo.svg") {
		t.Fatalf("tray chose %q", got)
	}
	paths := req.Menu("foo")
	if len(paths) != 2 || paths[0] != filepath.Join(root, "16@2x", "foo-symbolic.svg") || paths[1] != req.Exact("foo") {
		t.Fatalf("menu chose %v", paths)
	}
	if paths := req.Menu("only-symbolic"); len(paths) != 1 || IsSymbolic(paths[0]) {
		t.Fatalf("regular fallback: %v", paths)
	}
	if got := req.Exact("unsupported"); got != "" {
		t.Fatalf("unsupported file: %q", got)
	}
}

func TestLocalLookup(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "hicolor", "32x32", "apps")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "foo.svg")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	r := Request{Size: 16, Scale: 2}
	if paths := r.Local(dir, "foo"); len(paths) != 1 || paths[0] != file {
		t.Fatalf("local choice: %v", paths)
	}
	if paths := r.Local(dir, "../foo"); len(paths) != 0 {
		t.Fatalf("invalid name: %v", paths)
	}
}
