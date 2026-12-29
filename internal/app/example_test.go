package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteExample(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new", "pawbar", "pawbar.yaml")
	if wrote, err := writeExample(path, nil); wrote || err != nil {
		t.Fatalf("without an example: %v, %v", wrote, err)
	}
	if wrote, err := writeExample(path, []byte("one")); !wrote || err != nil {
		t.Fatalf("first start: %v, %v", wrote, err)
	}
	if wrote, err := writeExample(path, []byte("two")); wrote || err != nil {
		t.Fatalf("second start: %v, %v", wrote, err)
	}
	if got, _ := os.ReadFile(path); string(got) != "one" {
		t.Fatalf("config is %q, want one", got)
	}

	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(filepath.Join(dir, "gone.yaml"), link); err != nil {
		t.Fatal(err)
	}
	if wrote, err := writeExample(link, []byte("x")); wrote || err != nil {
		t.Fatalf("dangling symlink: %v, %v", wrote, err)
	}

	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeExample(filepath.Join(file, "pawbar.yaml"), []byte("x")); err == nil {
		t.Fatal("no error when the folder can't be made")
	}
}
