package ocr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rikiisworking/miner/internal/ports"
)

// Sentinel errors for the NDLOCR-Lite adapter.
var (
	ErrNDLNotFound    = errors.New("ocr: NDLOCR-Lite worker or python not found")
	ErrWorkerNotReady = errors.New("ocr: NDLOCR-Lite worker not ready")

	errWorkerExited = errors.New("worker exited")
)

const (
	defaultReadyTimeout = 120 * time.Second
	defaultWorkerName   = "ndl_ocr_worker.py"
)

// NDLConfig is the production constructor input.
type NDLConfig struct {
	// Python is the interpreter with the OCR dependencies. Empty → "python3".
	Python string
	// Worker is the path to scripts/ndl_ocr_worker.py. Empty → searched for.
	Worker string
	// Root is the ndlocr-lite clone. Required.
	Root string
	// Device is "cpu" (default) or "cuda".
	Device string
	// EnableTCY turns on the 縦中横 helper.
	EnableTCY bool
	// ReadyTimeout bounds model loading. 0 → two minutes.
	ReadyTimeout time.Duration
}

// NDL is a local OcrEngine backed by a long-lived NDLOCR-Lite Python worker.
// Loading the models takes seconds, so the process is kept warm between pages
// and replaced only after a crash, a timeout, or a cancelled request.
type NDL struct {
	cfg NDLConfig

	// slot is a one-token lock over w and seq. A channel rather than a mutex so
	// that waiting for it can be cancelled.
	slot chan struct{}
	w    *worker
	seq  uint64

	// life ends when Close is called, interrupting any request in flight.
	life context.Context
	end  context.CancelFunc
}

// NewNDL starts the worker and waits for its models to load. ctx covers only that
// wait; the engine lives until Close.
func NewNDL(ctx context.Context, cfg NDLConfig) (*NDL, error) {
	cfg.Python = strings.TrimSpace(cfg.Python)
	cfg.Worker = strings.TrimSpace(cfg.Worker)
	cfg.Root = strings.TrimSpace(cfg.Root)
	cfg.Device = strings.TrimSpace(cfg.Device)
	if cfg.Python == "" {
		cfg.Python = "python3"
	}
	if cfg.Device == "" {
		cfg.Device = "cpu"
	}
	if cfg.ReadyTimeout <= 0 {
		cfg.ReadyTimeout = defaultReadyTimeout
	}
	if err := cfg.resolvePaths(); err != nil {
		return nil, err
	}

	n := &NDL{cfg: cfg, slot: make(chan struct{}, 1)}
	n.life, n.end = context.WithCancel(context.Background())
	if err := n.ensureWorker(ctx); err != nil {
		n.end()
		return nil, err
	}
	return n, nil
}

// NewNDLFromEnv reads MINER_NDL_* and starts the worker.
func NewNDLFromEnv(ctx context.Context) (*NDL, error) {
	return NewNDL(ctx, NDLConfig{
		Python:    os.Getenv("MINER_NDL_PYTHON"),
		Worker:    os.Getenv("MINER_NDL_WORKER"),
		Root:      os.Getenv("MINER_NDL_ROOT"),
		Device:    os.Getenv("MINER_NDL_DEVICE"),
		EnableTCY: envTruthy("MINER_NDL_ENABLE_TCY"),
	})
}

// Recognize implements ports.OcrEngine.
//
// It returns as soon as ctx ends. The models cannot be interrupted mid-page, so
// that means killing the worker; the next call starts a fresh one. Text comes
// back as the engine produced it — page-text rules live in MiningApp.
func (n *NDL) Recognize(ctx context.Context, image []byte) (ports.OcrResult, error) {
	if len(image) == 0 {
		return ports.OcrResult{}, ErrEmptyImage
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(n.life, cancel)()
	if err := ctx.Err(); err != nil {
		return ports.OcrResult{}, err
	}

	path, err := writeTemp(image)
	if err != nil {
		return ports.OcrResult{}, err
	}
	defer os.Remove(path)

	select {
	case n.slot <- struct{}{}:
		defer func() { <-n.slot }()
	case <-ctx.Done():
		return ports.OcrResult{}, ctx.Err()
	}

	// A worker that died since the last page only shows up on use, so one crash
	// earns one retry on a fresh process.
	out, err := n.recognize(ctx, path)
	if errors.Is(err, errWorkerExited) {
		out, err = n.recognize(ctx, path)
	}
	return out, err
}

// recognize runs one request. The caller holds slot.
func (n *NDL) recognize(ctx context.Context, path string) (ports.OcrResult, error) {
	if err := n.ensureWorker(ctx); err != nil {
		return ports.OcrResult{}, err
	}
	n.seq++
	id := strconv.FormatUint(n.seq, 10)
	if err := n.w.send(workerReq{ID: id, ImagePath: path}); err != nil {
		return ports.OcrResult{}, n.workerExited()
	}
	for {
		select {
		case <-ctx.Done():
			n.w.stop()
			return ports.OcrResult{}, ctx.Err()
		case resp, ok := <-n.w.replies:
			switch {
			case !ok:
				return ports.OcrResult{}, n.workerExited()
			case resp.Ready || (resp.ID != "" && resp.ID != id):
				continue
			case !resp.OK:
				msg := resp.Error
				if msg == "" {
					msg = "unknown worker error"
				}
				return ports.OcrResult{}, fmt.Errorf("%w: %s", ErrRecognizeFailed, msg)
			}
			return resp.result(), nil
		}
	}
}

// workerExited reaps the dead worker and reports what it last said.
func (n *NDL) workerExited() error {
	n.w.stop()
	return fmt.Errorf("%w: %w (stderr=%s)", ErrRecognizeFailed, errWorkerExited, truncate(n.w.stderr.String(), 400))
}

// ensureWorker makes n.w a live worker with models loaded.
func (n *NDL) ensureWorker(ctx context.Context) error {
	if n.w != nil && n.w.alive() {
		return nil
	}
	w, err := startWorker(n.cfg.Python, n.cfg.Worker, n.cfg.env())
	if err != nil {
		return err
	}
	timeout := time.NewTimer(n.cfg.ReadyTimeout)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			w.stop()
			return ctx.Err()
		case <-timeout.C:
			w.stop()
			return fmt.Errorf("%w: timeout waiting for ready (stderr=%s)", ErrWorkerNotReady, truncate(w.stderr.String(), 400))
		case resp, ok := <-w.replies:
			if !ok {
				w.stop()
				return fmt.Errorf("%w: worker exited before ready (stderr=%s)", ErrWorkerNotReady, truncate(w.stderr.String(), 400))
			}
			if resp.Ready {
				n.w = w
				return nil
			}
		}
	}
}

// Close interrupts any request in flight and stops the worker. The engine cannot
// be used afterwards.
func (n *NDL) Close() error {
	n.end()
	n.slot <- struct{}{}
	defer func() { <-n.slot }()
	if n.w != nil {
		n.w.stop()
	}
	return nil
}

func (r workerResp) result() ports.OcrResult {
	lines := make([]ports.OcrLine, len(r.Lines))
	for i, ln := range r.Lines {
		lines[i] = ports.OcrLine(ln)
	}
	return ports.OcrResult{Text: strings.TrimSpace(r.Text), Lines: lines, Width: r.ImgW, Height: r.ImgH}
}

// writeTemp hands the image to the worker as a file; the caller removes it.
func writeTemp(image []byte) (string, error) {
	f, err := os.CreateTemp("", "miner-ocr-*"+imageExt(image))
	if err != nil {
		return "", fmt.Errorf("ocr: temp file: %w", err)
	}
	_, err = f.Write(image)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("ocr: write temp: %w", err)
	}
	return f.Name(), nil
}

func (n *NDLConfig) env() []string {
	tcy := "0"
	if n.EnableTCY {
		tcy = "1"
	}
	return append(os.Environ(),
		"MINER_NDL_ROOT="+n.Root,
		"MINER_NDL_DEVICE="+n.Device,
		"MINER_NDL_ENABLE_TCY="+tcy,
		"OMP_NUM_THREADS=1",
	)
}

func (n *NDLConfig) resolvePaths() error {
	if n.Root == "" {
		return fmt.Errorf("%w: set MINER_NDL_ROOT to ndlocr-lite clone", ErrNDLNotFound)
	}
	root, err := filepath.Abs(n.Root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNDLNotFound, err)
	}
	n.Root = root
	if st, err := os.Stat(filepath.Join(n.Root, "src", "ocr.py")); err != nil || st.IsDir() {
		return fmt.Errorf("%w: MINER_NDL_ROOT=%s missing src/ocr.py", ErrNDLNotFound, n.Root)
	}

	if n.Worker == "" {
		n.Worker = findDefaultWorker()
	}
	if n.Worker == "" {
		return fmt.Errorf("%w: set MINER_NDL_WORKER to scripts/ndl_ocr_worker.py", ErrNDLNotFound)
	}
	w, err := filepath.Abs(n.Worker)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNDLNotFound, err)
	}
	n.Worker = w
	if st, err := os.Stat(n.Worker); err != nil || st.IsDir() {
		return fmt.Errorf("%w: worker %s", ErrNDLNotFound, n.Worker)
	}

	// Resolve python.
	if filepath.IsAbs(n.Python) || strings.Contains(n.Python, string(os.PathSeparator)) {
		if st, err := os.Stat(n.Python); err != nil || st.IsDir() {
			return fmt.Errorf("%w: python %s", ErrNDLNotFound, n.Python)
		}
	} else {
		p, err := exec.LookPath(n.Python)
		if err != nil {
			return fmt.Errorf("%w: %s not on PATH", ErrNDLNotFound, n.Python)
		}
		n.Python = p
	}
	return nil
}

func findDefaultWorker() string {
	candidates := []string{
		filepath.Join("scripts", defaultWorkerName),
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "scripts", defaultWorkerName),
			filepath.Join(dir, "..", "scripts", defaultWorkerName),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "scripts", defaultWorkerName))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func envTruthy(k string) bool {
	v := strings.TrimSpace(os.Getenv(k))
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

var _ ports.OcrEngine = (*NDL)(nil)
