package core

import (
	"videoconv/config"
	"os"
	"path/filepath"
	"testing"
)

func TestOutputPathDefaultsToOutputSubdir(t *testing.T) {
	in := filepath.FromSlash("D:/videos/第01集.mkv")
	got := OutputPathForTarget(in, "", config.DefaultTarget())
	want := filepath.FromSlash("D:/videos/output/第01集_hevc1080p.mp4")
	if got != want {
		t.Fatalf("outputPath = %q, want %q", got, want)
	}
}

func TestOutputPathCustomDir(t *testing.T) {
	in := filepath.FromSlash("D:/videos/sub/第02集.mp4")
	got := OutputPathForTarget(in, filepath.FromSlash("E:/out"), config.DefaultTarget())
	want := filepath.FromSlash("E:/out/第02集_hevc1080p.mp4")
	if got != want {
		t.Fatalf("outputPath = %q, want %q", got, want)
	}
}

func TestOutputPathStripsExistingSuffix(t *testing.T) {
	in := filepath.FromSlash("D:/videos/第03集_hevc1080p.mp4")
	got := OutputPathForTarget(in, "", config.DefaultTarget())
	want := filepath.FromSlash("D:/videos/output/第03集_hevc1080p.mp4")
	if got != want {
		t.Fatalf("outputPath = %q, want %q", got, want)
	}
}

func TestCollectPathsRecursiveSkipsOutputDir(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "a.mp4"))
	mustWrite(t, filepath.Join(root, "b.tmp.mp4"))
	mustWrite(t, filepath.Join(root, "sub", "c.mkv"))
	mustWrite(t, filepath.Join(root, "output", "a_hevc1080p.mp4"))
	mustWrite(t, filepath.Join(root, "sub", "output", "c_hevc1080p.mp4"))

	paths, err := CollectPaths(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("got %d paths %v, want 2", len(paths), paths)
	}
	for _, p := range paths {
		rel, _ := filepath.Rel(root, p)
		if rel != "a.mp4" && rel != filepath.Join("sub", "c.mkv") {
			t.Fatalf("unexpected path %q", rel)
		}
	}
}

func TestCollectPathsNonRecursive(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "a.mp4"))
	mustWrite(t, filepath.Join(root, "sub", "c.mkv"))

	paths, err := CollectPaths(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || filepath.Base(paths[0]) != "a.mp4" {
		t.Fatalf("got %v, want only a.mp4", paths)
	}
}

func TestIsConvertedName(t *testing.T) {
	cases := map[string]bool{
		"第01集_hevc1080p.mp4":    true,
		"第01集_HEVC1080P.mkv":    true,
		"第01集.mp4":              false,
		"hevc1080p.mp4":         false,
		"_hevc1080p_backup.mp4": false,
	}
	for name, want := range cases {
		if got := IsConvertedName(name); got != want {
			t.Errorf("IsConvertedName(%q) = %v, want %v", name, got, want)
		}
	}
}

func mustWrite(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
}
