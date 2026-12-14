package main

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractFFmpeg(t *testing.T) {
	data := buildZip(t, map[string]string{
		"ffmpeg-build/bin/ffmpeg.exe":  "fake-ffmpeg",
		"ffmpeg-build/bin/FFPROBE.EXE": "fake-ffprobe",
		"ffmpeg-build/bin/ffplay.exe":  "ignored",
		"ffmpeg-build/README.txt":      "ignored",
	})

	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	var lastPct = -1
	if err := extractFFmpeg(context.Background(), data, binDir,
		func(pct int, text string) { lastPct = pct }); err != nil {
		t.Fatal(err)
	}
	if lastPct != 94 {
		t.Fatalf("last progress = %d, want 94", lastPct)
	}

	for name, want := range map[string]string{
		"ffmpeg.exe":  "fake-ffmpeg",
		"ffprobe.exe": "fake-ffprobe",
	} {
		got, err := os.ReadFile(filepath.Join(binDir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(binDir, "ffplay.exe")); !os.IsNotExist(err) {
		t.Fatalf("ffplay.exe should not be extracted")
	}
	if _, err := os.Stat(filepath.Join(binDir, "ffmpeg.exe.tmp")); !os.IsNotExist(err) {
		t.Fatalf("temporary file should be removed")
	}
}

func TestExtractFFmpegRejectsIncompleteZip(t *testing.T) {
	data := buildZip(t, map[string]string{
		"pkg/bin/ffmpeg.exe": "only-ffmpeg",
	})
	dir := t.TempDir()
	if err := extractFFmpeg(context.Background(), data, filepath.Join(dir, "bin"), nil); err == nil {
		t.Fatal("expected error for zip without ffprobe.exe")
	}
}

func TestExtractFFmpegCancelled(t *testing.T) {
	data := buildZip(t, map[string]string{
		"pkg/bin/ffmpeg.exe":  "ffmpeg",
		"pkg/bin/ffprobe.exe": "ffprobe",
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	if err := extractFFmpeg(ctx, data, filepath.Join(dir, "bin"), nil); err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "ffmpeg.exe")); !os.IsNotExist(err) {
		t.Fatal("no file should be written after cancel")
	}
}
