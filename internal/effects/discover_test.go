package effects

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverAndMerge(t *testing.T) {
	// missing dir is silent
	if got, probs := Discover(filepath.Join(t.TempDir(), "nope")); len(got) != 0 || len(probs) != 0 {
		t.Fatalf("missing dir: %v %v", got, probs)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "glow.slang"), []byte("// custom glow"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spark.slang"), []byte("// spark"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub.slang"), 0o755); err != nil {
		t.Fatal(err)
	}

	user, probs := Discover(dir)
	if len(probs) != 0 || len(user) != 2 {
		t.Fatalf("user=%v probs=%v", user, probs)
	}
	if user[0].Name != "glow" || user[1].Name != "spark" {
		t.Fatalf("order: %v, %v", user[0].Name, user[1].Name)
	}

	builtins := []Effect{
		{Name: "fade", File: "builtin/fade.slang", Source: []byte("b-fade")},
		{Name: "glow", File: "builtin/glow.slang", Source: []byte("b-glow")},
	}
	merged := Merge(builtins, user)
	if len(merged) != 3 {
		t.Fatalf("merged len=%d, want 3", len(merged))
	}
	if merged[0].Name != "fade" || string(merged[0].Source) != "b-fade" {
		t.Fatalf("merged[0] = %+v", merged[0])
	}
	if merged[1].Name != "glow" || string(merged[1].Source) != "// custom glow" {
		t.Fatalf("merged[1] did not override builtin: %+v", merged[1])
	}
	if merged[2].Name != "spark" || string(merged[2].Source) != "// spark" {
		t.Fatalf("merged[2] = %+v", merged[2])
	}
}
