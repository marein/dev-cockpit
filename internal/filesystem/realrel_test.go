package filesystem

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestRealRelFollowsTheFoldersAndNotTheEntry(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "top.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"here": ".", "sub/up": "..", "alias": "top.md"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	for rel, want := range map[string]string{
		"": "", "top.md": "top.md", " /top.md": "top.md", "here/top.md": "top.md", "sub/up/top.md": "top.md",
		"here/sub/new/deep.md": "sub/new/deep.md", "new/deep.md": "new/deep.md", "alias": "alias", "here/alias": "alias",
	} {
		if got, err := RealRel(root, rel); err != nil || got != want {
			t.Errorf("RealRel(%q) = %q, %v, want %q", rel, got, err, want)
		}
	}
	if got, err := RealRelIn(root, " here ", "top.md"); err != nil || got != "top.md" {
		t.Errorf("RealRelIn() = %q, %v", got, err)
	}
	if _, err := RealRel(root, "../top.md"); err == nil {
		t.Error("a path out of the root is answered")
	}
}

// A write after the delete of its root does not bring the root back.
func TestNoWriteMakesAMissingRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gone")
	for name, write := range map[string]func() error{
		"create": func() error { _, err := CreateFile(root, "a/b.txt"); return err },
		"mkdir":  func() error { _, err := CreateDir(root, "a/b"); return err },
		"upload": func() error { _, err := SaveUpload(root, "a", "b.txt", nil, false, true); return err },
		"save":   func() error { _, err := WriteFileText(root, "b.txt", nil); return err },
		"folder": func() error { return mkdirUnder(root, filepath.Join(root, "a", "b")) },
	} {
		if err := write(); err == nil {
			t.Errorf("%s went through", name)
		}
		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Fatalf("%s brought the root back", name)
		}
	}
}

func TestExtractingStillMakesTheFoldersOfAnArchive(t *testing.T) {
	root := t.TempDir()
	f, err := os.Create(filepath.Join(root, "pack.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("a/b/c.txt")
	_, _ = w.Write([]byte("c"))
	_, _ = z.Create("empty/")
	_ = z.Close()
	_ = f.Close()
	if _, err := ExtractArchive(root, "pack.zip"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "pack/a/b/c.txt")); err != nil || string(data) != "c" {
		t.Fatalf("c.txt holds %q, %v", data, err)
	}
	if info, err := os.Stat(filepath.Join(root, "pack/empty")); err != nil || !info.IsDir() {
		t.Fatalf("the empty folder is missing: %v", err)
	}
	if _, err := CopyEntry(root, "pack", "pack-2", false); err == nil {
		t.Fatal("a copy into a missing folder went through")
	}
	if entry, err := CopyEntry(root, "pack", "", false); err != nil || !HoldsFile(filepath.Join(root, entry.RelPath)) {
		t.Fatalf("the copy of the folder is %+v, %v", entry, err)
	}
	if HoldsFile(filepath.Join(root, "pack/empty")) {
		t.Fatal("an empty folder holds a file")
	}
}
