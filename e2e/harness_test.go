// Package e2e_test drives the real pages in a headless browser: real taps, the
// real capture script, and a simulated camera.
package e2e_test

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/devices"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/rikiisworking/miner/internal/adapters/analyzer"
	"github.com/rikiisworking/miner/internal/adapters/ocr"
	"github.com/rikiisworking/miner/internal/adapters/pinauth"
	"github.com/rikiisworking/miner/internal/adapters/queuestore"
	"github.com/rikiisworking/miner/internal/app"
	"github.com/rikiisworking/miner/internal/httpapi"
	"github.com/rikiisworking/miner/internal/ports"
	"github.com/rikiisworking/miner/web"
)

const (
	testPIN    = "test-pin-ok"
	samplePage = "../web/static/sample/kokoro.jpg"
	// stepTimeout bounds one test's browser work, so a missing element fails
	// with its selector instead of hanging the suite.
	stepTimeout = 15 * time.Second
)

// browser is shared: starting Chromium dominates the cost of a test. Tests stay
// independent because each opens its own incognito context and its own server.
var browser *rod.Browser

func TestMain(m *testing.M) { os.Exit(runWithBrowser(m)) }

func runWithBrowser(m *testing.M) int {
	l := launcher.New().
		Headless(true).
		Set("no-sandbox").
		Set("disable-dev-shm-usage").
		Set("use-fake-device-for-media-stream").
		Set("use-fake-ui-for-media-stream")
	defer l.Cleanup()
	u, err := l.Launch()
	if err != nil {
		fmt.Fprintln(os.Stderr, "launch browser:", err)
		return 1
	}
	browser = rod.New().ControlURL(u)
	if err := browser.Connect(); err != nil {
		fmt.Fprintln(os.Stderr, "connect browser:", err)
		return 1
	}
	defer browser.MustClose()
	return m.Run()
}

// kagome is the production analyzer; loading its dictionary takes a moment.
var kagome = sync.OnceValues(analyzer.NewKagome)

func recordedSample(t *testing.T) ports.OcrEngine {
	t.Helper()
	image, err := fs.ReadFile(web.FS(), "static/sample/kokoro.jpg")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := fs.ReadFile(web.FS(), "static/sample/kokoro.ocr.json")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := ocr.NewRecorded(image, reply)
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

// anyPage answers every image with what the sample page says.
type anyPage struct{ result ports.OcrResult }

func (a anyPage) Recognize(context.Context, []byte) (ports.OcrResult, error) { return a.result, nil }

func anyPageReadsAsSample(t *testing.T) ports.OcrEngine {
	t.Helper()
	image, err := os.ReadFile(samplePage)
	if err != nil {
		t.Fatal(err)
	}
	res, err := recordedSample(t).Recognize(t.Context(), image)
	if err != nil {
		t.Fatal(err)
	}
	return anyPage{res}
}

// serve starts miner on a free port and returns its URL.
func serve(t *testing.T, engine ports.OcrEngine, configure ...func(*httpapi.Config)) string {
	t.Helper()
	ja, err := kagome()
	if err != nil {
		t.Fatal(err)
	}
	store := queuestore.NewFile(filepath.Join(t.TempDir(), "queue.json"))
	cfg := httpapi.Config{
		MiningApp: app.NewMiningApp(pinauth.Static{Secret: testPIN}, ja, store, engine),
		WebFS:     web.FS(),
	}
	for _, f := range configure {
		f(&cfg)
	}
	srv, err := httpapi.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.App().Listener(ln) }()
	t.Cleanup(func() { _ = srv.App().ShutdownWithTimeout(time.Second) })
	return "http://" + ln.Addr().String()
}

// open returns a fresh phone-sized page at url. Any uncaught script error or
// blocked resource during the test fails it.
func open(t *testing.T, url string) *rod.Page {
	t.Helper()
	fail := func(v any) { t.Helper(); t.Fatal(v) }
	inc := browser.MustIncognito()
	page := inc.MustPage().WithPanic(fail).MustEmulate(devices.IPhoneX)

	var mu sync.Mutex
	var problems []string
	note := func(s string) { mu.Lock(); problems = append(problems, s); mu.Unlock() }
	go page.EachEvent(
		func(e *proto.RuntimeExceptionThrown) { note(e.ExceptionDetails.Text + " " + e.ExceptionDetails.URL) },
		func(e *proto.LogEntryAdded) {
			if e.Entry.Source == proto.LogLogEntrySourceSecurity {
				note(e.Entry.Text)
			}
		},
	)()
	t.Cleanup(func() {
		_ = page.Close()
		_ = inc.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, p := range problems {
			t.Errorf("browser reported: %s", p)
		}
	})
	return page.Timeout(stepTimeout).MustNavigate(url).MustWaitLoad()
}

func byID(id string) string { return `[data-testid="` + id + `"]` }

// unlock opens miner and gets past the PIN.
func unlock(t *testing.T, url string) *rod.Page {
	t.Helper()
	page := open(t, url)
	page.MustElement(byID("pin-input")).MustInput(testPIN)
	page.MustElement(byID("pin-submit")).MustClick()
	page.MustElement(byID("app-home"))
	return page
}

// tapSentence taps the n-th sentence on the photo and waits for its sheet.
func tapSentence(page *rod.Page, n int) {
	page.MustElement(`[data-mode="frozen"]`)
	page.MustElements(byID("sentence-region"))[n].MustElement(byID("sentence-box")).MustClick()
	page.MustElement(`[data-mode="detail"]`)
	page.MustElement(byID("analyze-success"))
}

func word(surface string) string { return byID("mark-unknown") + `[data-surface="` + surface + `"]` }
func feedback(status string) string {
	return byID("unknown-feedback") + `[data-status="` + status + `"]`
}
