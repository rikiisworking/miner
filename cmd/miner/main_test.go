package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rikiisworking/miner/web"
)

func TestResolveWebFS_Embed(t *testing.T) {
	fsys, err := resolveWebFS("")
	if err != nil {
		t.Fatal(err)
	}
	// Embedded assets must expose templates used by httpapi.
	for _, path := range []string{
		"templates/home.html",
		"templates/capture.html",
		"static/camera.js",
	} {
		f, err := fsys.Open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		_ = f.Close()
	}
}

func TestResolveWebFS_DiskOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "templates", "x.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsys, err := resolveWebFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Open("templates/x.html")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func TestResolveWebFS_MissingPath(t *testing.T) {
	_, err := resolveWebFS(filepath.Join(t.TempDir(), "no-such-dir"))
	if err == nil {
		t.Fatal("want error for missing MINER_WEB_ROOT")
	}
}

// recordedPage is the image kokoro.ocr.json was recorded from.
const recordedPage = "3001dbd710984b98d5934ebcf338372ac5c49e44753257a7b2c8b386b26e81e4"

// The bundled recording must belong to the bundled image, or the demo is broken.
func TestDemoConfig_ReadsTheBundledPage(t *testing.T) {
	cfg, err := demoConfig(t.Context(), web.FS())
	if err != nil {
		t.Fatal(err)
	}
	page, err := fs.ReadFile(web.FS(), "static/sample/kokoro.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if sum := fmt.Sprintf("%x", sha256.Sum256(page)); sum != recordedPage {
		t.Errorf("kokoro.jpg changed (sha256 %s): record it again as docs/development.md says, then update recordedPage", sum)
	}
	got, err := cfg.ocr.Recognize(t.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Text, "先生") {
		t.Fatalf("text=%q", got.Text)
	}
	cfg.close()
	if _, err := os.Stat(cfg.dataDir); !os.IsNotExist(err) {
		t.Fatalf("demo data left behind: %v", err)
	}
}

func TestProductionConfig_RefusesMissingOrExamplePIN(t *testing.T) {
	for _, pin := range []string{"", examplePIN} {
		t.Setenv("MINER_PIN", pin)
		t.Setenv("MINER_DATA_DIR", t.TempDir())
		if _, err := productionConfig(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "MINER_PIN") {
			t.Errorf("pin %q: err=%v", pin, err)
		}
	}
}

// People start the demo wherever they happen to be; a .env there is not ours.
func TestRun_DemoIgnoresDotEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINER_ADDR", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)
	if err := run(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), false); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("production accepted a broken .env: %v", err)
	}
}

// Stopping while the OCR models load must be quick and is not a failure.
func TestRun_StopWhileLoading(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := errors.Join(
		os.MkdirAll("src", 0o755),
		os.WriteFile("src/ocr.py", nil, 0o600),
		os.WriteFile("worker.py", []byte("import time; time.sleep(60)"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINER_PIN", "x")
	t.Setenv("MINER_NDL_ROOT", dir)
	t.Setenv("MINER_NDL_WORKER", "worker.py")
	t.Setenv("MINER_NDL_PYTHON", python)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	if err := run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
}
