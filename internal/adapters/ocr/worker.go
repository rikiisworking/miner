package ocr

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// maxReplyBytes bounds one JSON reply line; a dense page is a few hundred KB.
const maxReplyBytes = 8 << 20

type workerReq struct {
	ID        string `json:"id"`
	ImagePath string `json:"image_path"`
}

type workerLine struct {
	Text string `json:"text"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

type workerResp struct {
	ID    string       `json:"id"`
	OK    bool         `json:"ok"`
	Text  string       `json:"text,omitempty"`
	Lines []workerLine `json:"lines,omitempty"`
	ImgW  int          `json:"img_width,omitempty"`
	ImgH  int          `json:"img_height,omitempty"`
	Error string       `json:"error,omitempty"`
	Ready bool         `json:"ready,omitempty"`
}

// worker is one running OCR process speaking line-delimited JSON.
//
// A goroutine owns stdout and forwards replies over a channel. That is what makes
// waiting interruptible: a blocked pipe read cannot be cancelled, a select can.
type worker struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  tailBuffer
	tmp     string          // the process's TMPDIR; it cannot tidy up when killed
	replies chan workerResp // closed when stdout ends
	quit    chan struct{}   // closed by stop
	exited  chan struct{}   // closed once the process is reaped
	once    sync.Once
}

func startWorker(python, script string, env []string) (*worker, error) {
	tmp, err := os.MkdirTemp("", "miner-worker-*")
	if err != nil {
		return nil, fmt.Errorf("ocr: worker temp dir: %w", err)
	}
	cmd := exec.Command(python, script)
	cmd.Env = append(env, "TMPDIR="+tmp)
	w := &worker{
		cmd:     cmd,
		tmp:     tmp,
		replies: make(chan workerResp),
		quit:    make(chan struct{}),
		exited:  make(chan struct{}),
	}
	cmd.Stderr = &w.stderr
	cmd.WaitDelay = time.Second

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("%w: start worker: %v", ErrNDLNotFound, err)
	}
	w.stdin = stdin
	go w.read(stdout)
	return w, nil
}

// read forwards replies until stdout ends, then reaps the process.
func (w *worker) read(stdout io.Reader) {
	defer close(w.exited)
	defer func() {
		_ = w.cmd.Wait()
		_ = os.RemoveAll(w.tmp)
	}()
	defer close(w.replies)

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), maxReplyBytes)
	for sc.Scan() {
		var resp workerResp
		if json.Unmarshal(sc.Bytes(), &resp) != nil {
			continue // libraries sometimes print to stdout; only JSON is ours
		}
		select {
		case w.replies <- resp:
		case <-w.quit:
			return
		}
	}
	// A read error (e.g. an oversized line) leaves the process running.
	_ = w.cmd.Process.Kill()
}

func (w *worker) send(req workerReq) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = w.stdin.Write(append(b, '\n'))
	return err
}

func (w *worker) alive() bool {
	select {
	case <-w.exited:
		return false
	default:
		return true
	}
}

// stop kills the process and waits until it is gone. Safe to call repeatedly.
func (w *worker) stop() {
	w.once.Do(func() {
		close(w.quit)
		_ = w.stdin.Close()
		_ = w.cmd.Process.Kill()
	})
	<-w.exited
}

// tailBuffer keeps the most recent stderr output for error messages. The worker
// lives as long as the server, so an unbounded buffer would be a slow leak.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailBytes = 4 << 10

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - tailBytes; over > 0 {
		b.buf = append(b.buf[:0], b.buf[over:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(strings.ToValidUTF8(string(b.buf), ""))
}
