// Command miner serves the novel-mining web app to phones on the home network.
//
//	miner         read real pages with the local OCR engine (needs MINER_PIN)
//	miner -demo   try it with a bundled page; nothing to install or configure
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/rikiisworking/miner/internal/adapters/analyzer"
	"github.com/rikiisworking/miner/internal/adapters/ocr"
	"github.com/rikiisworking/miner/internal/adapters/pinauth"
	"github.com/rikiisworking/miner/internal/adapters/queuestore"
	"github.com/rikiisworking/miner/internal/app"
	"github.com/rikiisworking/miner/internal/httpapi"
	"github.com/rikiisworking/miner/internal/ports"
	"github.com/rikiisworking/miner/web"
)

func main() {
	demo := flag.Bool("demo", false, "try the app with a bundled sample page, without OCR or a PIN to set up")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Only the first signal asks politely; after it, Ctrl+C kills as usual.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, *demo); err != nil {
		stop()
		log.Fatal(err)
	}
}

// run wires the adapters and serves until ctx ends.
func run(ctx context.Context, demo bool) error {
	configure := demoConfig
	if !demo {
		configure = productionConfig
		// Optional repo-root .env (gitignored). Existing process env always wins.
		// The demo skips it: it may be started in a directory that is not ours.
		if err := loadDotEnv(".env"); err != nil {
			return fmt.Errorf("load .env: %w", err)
		}
	}

	webFS, err := resolveWebFS(os.Getenv("MINER_WEB_ROOT"))
	if err != nil {
		return fmt.Errorf("web assets: %w", err)
	}
	cfg, err := configure(ctx, webFS)
	if ctx.Err() != nil {
		if err == nil {
			cfg.close()
		}
		return nil // stopped while the models were loading
	}
	if err != nil {
		return err
	}
	defer cfg.close()

	ja, err := analyzer.NewKagome()
	if err != nil {
		return fmt.Errorf("japanese analyzer: %w", err)
	}
	queuePath := filepath.Join(cfg.dataDir, "queue.json")
	srv, err := httpapi.New(httpapi.Config{
		MiningApp: app.NewMiningApp(pinauth.Static{Secret: cfg.pin}, ja, queuestore.NewFile(queuePath), cfg.ocr),
		WebFS:     webFS,
		Demo:      demo,
	})
	if err != nil {
		return fmt.Errorf("http server: %w", err)
	}

	// IPv4 only: a home network's IPv6 addresses can be reachable from outside.
	ln, err := net.Listen("tcp4", cfg.addr)
	if err != nil {
		return fmt.Errorf("%w\n\nSet MINER_ADDR to listen somewhere else, for example MINER_ADDR=127.0.0.1:8081", err)
	}
	if demo {
		log.Printf("Demo: open http://%s and enter PIN %s", cfg.addr, cfg.pin)
	} else {
		logLANHints(cfg.addr)
		log.Printf("miner listening on %s (queue=%s)", cfg.addr, queuePath)
	}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		log.Print("shutting down")
		cfg.interrupt() // a page being read would otherwise hold Shutdown open
		return srv.Shutdown()
	}
}

// config is everything that differs between production and the demo.
type config struct {
	pin     string
	addr    string
	dataDir string
	ocr     ports.OcrEngine
	// interrupt aborts OCR in flight; close releases what configuring acquired.
	interrupt func()
	close     func()
}

// examplePIN is the placeholder in .env.example. It is public, so it is no PIN.
const examplePIN = "change-me"

func productionConfig(ctx context.Context, _ fs.FS) (config, error) {
	cfg := config{
		pin:     os.Getenv("MINER_PIN"),
		addr:    envOr("MINER_ADDR", ":8080"),
		dataDir: envOr("MINER_DATA_DIR", "data"),
	}
	switch cfg.pin {
	case "":
		return config{}, errors.New("MINER_PIN is required (set it in .env or the environment; see .env.example)")
	case examplePIN:
		return config{}, fmt.Errorf("MINER_PIN is still the example value %q; choose your own in .env", examplePIN)
	}
	if err := os.MkdirAll(cfg.dataDir, 0o700); err != nil {
		return config{}, fmt.Errorf("data dir: %w", err)
	}

	engine, err := ocr.NewNDLFromEnv(ctx)
	if err != nil {
		return config{}, fmt.Errorf("OCR engine: %w\n\nInstall it with `make ocr-install` and start with `make run`, or try `miner -demo` without it", err)
	}
	stop := func() { _ = engine.Close() }
	cfg.ocr, cfg.interrupt, cfg.close = engine, stop, stop
	return cfg, nil
}

// demoConfig replays recorded OCR for the bundled page and keeps its queue in a
// temporary directory, so trying the demo never touches real data.
func demoConfig(_ context.Context, webFS fs.FS) (config, error) {
	page, err := fs.ReadFile(webFS, "static/sample/kokoro.jpg")
	if err != nil {
		return config{}, fmt.Errorf("sample page: %w", err)
	}
	reply, err := fs.ReadFile(webFS, "static/sample/kokoro.ocr.json")
	if err != nil {
		return config{}, fmt.Errorf("sample page: %w", err)
	}
	engine, err := ocr.NewRecorded(page, reply)
	if err != nil {
		return config{}, err
	}
	dir, err := os.MkdirTemp("", "miner-demo-*")
	if err != nil {
		return config{}, err
	}
	return config{
		pin:       "demo",
		addr:      envOr("MINER_ADDR", "127.0.0.1:8080"),
		dataDir:   dir,
		ocr:       engine,
		interrupt: func() {},
		close:     func() { _ = os.RemoveAll(dir) },
	}, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// resolveWebFS prefers embedded assets; non-empty root forces on-disk templates/static for dev.
func resolveWebFS(root string) (fs.FS, error) {
	if root == "" {
		return web.FS(), nil
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("MINER_WEB_ROOT=%q: %w", root, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("MINER_WEB_ROOT=%q is not a directory", root)
	}
	return os.DirFS(root), nil
}
