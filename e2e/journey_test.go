package e2e_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"

	"github.com/rikiisworking/miner/internal/adapters/ocr"
	"github.com/rikiisworking/miner/internal/httpapi"
	"github.com/rikiisworking/miner/internal/ports"
)

// The whole product in one sitting: unlock, read a page, mark words, export, clear.
func TestJourney_PageToExport(t *testing.T) {
	t.Parallel()
	page := unlock(t, serve(t, recordedSample(t)))

	page.MustElement(byID("open-sample")).MustClick()
	tapSentence(page, 1)

	// This sentence runs down one column and into the next: …ここでもた⏎だ先生と…
	if got := page.MustElement(byID("furigana-sentence")).MustEval(`() => {
		const copy = this.cloneNode(true);
		copy.querySelectorAll("rt").forEach((rt) => rt.remove());
		return copy.textContent;
	}`).Str(); got != "だからここでもただ先生と書くだけで本名は打ち明けない。" {
		t.Fatalf("sentence=%q", got)
	}

	page.MustElement(word("本名")).MustClick()
	page.MustElement(feedback("saved"))
	page.MustElement(word("打ち明け")).MustClick()
	page.MustElement(word("打ち明け") + ".is-saved")
	page.MustElement(`[data-token="打ち明け"].is-marked`)
	page.MustElement(word("本名")).MustClick()
	page.MustElement(feedback("duplicate"))

	page.MustElement(byID("detail-back")).MustClick()
	page.MustElement(byID("sentence-region") + ".is-mined")
	tapSentence(page, 1) // reopening must not offer saved words again
	page.MustElement(word("打ち明け") + ".is-saved")
	page.MustElement(byID("detail-back")).MustClick()
	page.MustElement(`[data-mode="frozen"]`)
	page.MustElement(byID("capture-back")).MustClick()
	page.MustElement(`[data-mode="live"]`)
	page.MustElement(byID("capture-back")).MustClick()
	if got := page.MustElement(byID("home-tally")).MustText(); got != "2 words saved from 1 sentence" {
		t.Fatalf("tally=%q", got)
	}

	page.MustElement(byID("nav-queue")).MustClick()
	page.MustElement(byID("queue-sentence")).MustElementR("mark", "打ち明け")
	export := page.MustEval(`async (url) => (await fetch(url)).text()`,
		*page.MustElement(byID("export-markdown")).MustAttribute("href")).Str()
	want := "- だからここでもただ先生と書くだけで本名は打ち明けない。\n  - 本名\n  - 打ち明け\n"
	if export != want {
		t.Fatalf("export=%q want %q", export, want)
	}

	wait, handle := page.MustHandleDialog()
	go page.MustElement(byID("clear-all")).MustClick()
	if msg := wait().Message; !strings.Contains(msg, "1 sentence") {
		t.Errorf("confirm=%q", msg)
	}
	handle(false, "")
	page.MustReload().MustElement(byID("queue-entry")) // declined: nothing lost

	wait, handle = page.MustHandleDialog()
	go page.MustElement(byID("clear-all")).MustClick()
	wait()
	handle(true, "")
	page.MustElement(byID("queue-empty"))
}

func TestPIN_WrongThenRight(t *testing.T) {
	t.Parallel()
	page := open(t, serve(t, ocr.Static{}))
	page.MustElement(byID("pin-input")).MustInput("nope").MustType(input.Enter)
	page.MustElement(byID("pin-error"))
	page.MustElement(byID("pin-input")).MustInput(testPIN).MustType(input.Enter)
	page.MustElement(byID("app-home"))
	if path := page.MustEval(`() => location.pathname`).Str(); path != "/home" {
		t.Fatalf("path=%q; a refresh here would resubmit the PIN", path)
	}
}

func TestCapture_Shutter(t *testing.T) {
	t.Parallel()
	url := serve(t, anyPageReadsAsSample(t))
	page := unlock(t, url)
	page.MustElement(byID("take-photo")).MustClick()
	page.MustWait(`() => document.querySelector("video")?.videoWidth > 0`)
	page.MustElement(byID("camera-shutter")).MustClick()
	tapSentence(page, 0)
}

// Over plain http:// on the LAN browsers hide the camera API entirely.
func TestCapture_ChoosePhoto_WithoutCameraAPI(t *testing.T) {
	t.Parallel()
	url := serve(t, anyPageReadsAsSample(t))
	page := unlock(t, url)
	page.MustEvalOnNewDocument(`Object.defineProperty(navigator, "mediaDevices", { value: undefined })`)
	page.MustNavigate(url + "/capture")
	page.MustElement(byID("capture-controls") + ".no-camera")
	if page.MustElement(byID("camera-shutter")).MustVisible() {
		t.Error("shutter shown without a camera")
	}
	page.MustElement(byID("photo-input")).MustSetFiles(samplePage)
	tapSentence(page, 0)
}

func TestCapture_ChooseFileThatIsNotAPhoto(t *testing.T) {
	t.Parallel()
	url := serve(t, ocr.Static{})
	page := unlock(t, url).MustNavigate(url + "/capture")
	page.MustElement(byID("photo-input")).MustSetFiles("journey_test.go")
	page.MustElementR(byID("camera-error"), "could not be opened")
}

func TestCapture_OCRFailure_ExplainsAndRecovers(t *testing.T) {
	t.Parallel()
	url := serve(t, ocr.Static{Err: errors.New("ocr boom")})
	page := unlock(t, url).MustNavigate(url + "/capture")
	page.MustElement(byID("photo-input")).MustSetFiles(samplePage)
	page.MustElementR(byID("camera-error"), "Could not read text")
	page.MustElement(`[data-mode="live"]`)
	if !page.MustElement(byID("photo-input")).MustParent().MustVisible() {
		t.Error("no way to try another photo")
	}
}

func TestCapture_NoGeometry_OffersSentencesAsList(t *testing.T) {
	t.Parallel()
	url := serve(t, ocr.Static{Text: "病院に行った。私は本を読む。"})
	page := unlock(t, url).MustNavigate(url + "/capture")
	page.MustElement(byID("photo-input")).MustSetFiles(samplePage)
	page.MustElementR(byID("sentence-chip"), "本を読む").MustClick()
	page.MustElement(word("本"))
}

// Boxes are only useful on top of the text. Whatever the screen's shape, the
// photo must keep its own and the first box must sit where OCR found the line.
func TestCapture_BoxesStayOnTheText(t *testing.T) {
	t.Parallel()
	url := serve(t, recordedSample(t))
	page := unlock(t, url)
	for _, size := range [][2]int{{390, 844}, {844, 390}, {1280, 800}} {
		page.MustSetViewport(size[0], size[1], 1, false)
		page.MustNavigate(url + "/capture?sample").MustElement(`[data-mode="frozen"]`)
		r := page.MustEval(`() => {
			const img = document.querySelector('[data-testid="freeze-image"]').getBoundingClientRect();
			const box = document.querySelector('[data-testid="sentence-box"]').getBoundingClientRect();
			return { ratio: img.width / img.height, x: (box.x - img.x) / img.width, y: (box.y - img.y) / img.height,
				fits: img.right <= innerWidth + 1 && img.bottom <= innerHeight + 1 };
		}`)
		near := func(name string, got, want float64) {
			if math.Abs(got-want) > 0.01 {
				t.Errorf("%v: %s=%.3f want %.3f", size, name, got, want)
			}
		}
		near("photo ratio", r.Get("ratio").Num(), 1080.0/1520)
		near("box x", r.Get("x").Num(), 908.0/1080)
		near("box y", r.Get("y").Num(), 215.0/1520)
		if !r.Get("fits").Bool() {
			t.Errorf("%v: photo does not fit the screen", size)
		}
	}
}

func TestSheet_BackGestureKeepsThePage(t *testing.T) {
	t.Parallel()
	url := serve(t, recordedSample(t))
	page := unlock(t, url).MustNavigate(url + "/capture?sample")
	tapSentence(page, 0)
	page.MustEval(`() => history.back()`)
	page.MustElement(`[data-mode="frozen"]`)
	tapSentence(page, 2)
	page.Keyboard.MustType(input.Escape)
	page.MustElement(`[data-mode="frozen"]`)
}

func TestDemo_OffersOnlyTheSample(t *testing.T) {
	t.Parallel()
	page := unlock(t, serve(t, recordedSample(t), func(c *httpapi.Config) { c.Demo = true }))
	page.MustElement(byID("demo-note"))
	if page.MustHas(byID("take-photo")) {
		t.Error("demo cannot read other photos, so it must not offer the camera")
	}
	page.MustElement(byID("open-sample")).MustClick()
	tapSentence(page, 0)
}

func TestQueue_Empty(t *testing.T) {
	t.Parallel()
	page := unlock(t, serve(t, ocr.Static{}))
	page.MustElement(byID("nav-queue")).MustClick()
	page.MustElement(byID("queue-empty"))
	if page.MustHas(byID("export-markdown")) {
		t.Error("nothing to export")
	}
}

// slowPage takes a while, like the real engine, and counts the pages it is given.
type slowPage struct {
	ports.OcrEngine
	delay time.Duration
	pages atomic.Int32
}

func (s *slowPage) Recognize(ctx context.Context, image []byte) (ports.OcrResult, error) {
	s.pages.Add(1)
	time.Sleep(s.delay)
	return s.OcrEngine.Recognize(ctx, image)
}

func openCamera(t *testing.T, url string) *rod.Page {
	t.Helper()
	page := unlock(t, url).MustNavigate(url + "/capture")
	page.MustWait(`() => document.querySelector("video")?.videoWidth > 0`)
	return page
}

func TestCapture_DoubleTapReadsOnce(t *testing.T) {
	t.Parallel()
	engine := &slowPage{OcrEngine: anyPageReadsAsSample(t), delay: 300 * time.Millisecond}
	page := openCamera(t, serve(t, engine))
	page.MustElement(byID("camera-shutter")).MustEval(`() => { this.click(); this.click(); }`)
	page.MustElement(`[data-mode="frozen"]`)
	time.Sleep(engine.delay) // a second read would show up by now
	if n := engine.pages.Load(); n != 1 {
		t.Errorf("page read %d times", n)
	}
	if page.MustElement(byID("camera-error")).MustVisible() {
		t.Error("error shown over a page that was read")
	}
}

func TestCapture_BackWhileReading_ThenAnotherPhoto(t *testing.T) {
	t.Parallel()
	engine := &slowPage{OcrEngine: anyPageReadsAsSample(t), delay: 700 * time.Millisecond}
	page := openCamera(t, serve(t, engine))
	page.MustElement(byID("camera-shutter")).MustClick()
	page.MustWait(`() => !document.querySelector('[data-testid="page-frame"]').hidden`)
	for engine.pages.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	page.MustElement(byID("capture-back")).MustClick()
	page.MustElement(`[data-mode="live"]`)
	// The server is still busy with the abandoned page.
	page.MustWait(`() => document.querySelector("video").videoWidth > 0`)
	page.MustElement(byID("camera-shutter")).MustClick()
	tapSentence(page, 0)
}

func TestCapture_BackWhileAnalyzing_StaysBack(t *testing.T) {
	t.Parallel()
	page := openCamera(t, serve(t, anyPageReadsAsSample(t)))
	page.MustEval(`() => {
		const real = window.fetch;
		window.fetch = async (url, options) => {
			if (url !== "/analyze") return real(url, options);
			const res = await real(url, { ...options, signal: undefined });
			await new Promise((resolve) => setTimeout(resolve, 300));
			window.analyzed = true;
			return res;
		};
	}`)
	page.MustElement(byID("camera-shutter")).MustClick()
	page.MustElement(`[data-mode="frozen"]`)
	page.MustElement(byID("sentence-box")).MustClick()
	page.MustElement(byID("capture-back")).MustClick()
	page.MustWait(`() => window.analyzed`)
	time.Sleep(100 * time.Millisecond)
	if mode := *page.MustElement(byID("capture-page")).MustAttribute("data-mode"); mode != "live" {
		t.Errorf("mode=%s: the late answer reopened the page", mode)
	}
}

func TestCapture_BrowserBackRestartsTheCamera(t *testing.T) {
	t.Parallel()
	page := openCamera(t, serve(t, ocr.Static{}))
	page.MustEval(`() => addEventListener("pageshow", (event) => { window.restored = event.persisted; })`)
	page.MustElement(byID("capture-back")).MustClick()
	page.MustElement(byID("app-home"))
	page.MustEval(`() => { history.back(); }`)
	page.MustElement(byID("capture-page"))
	page.MustWait(`() => document.querySelector("video")?.videoWidth > 0`)
	if !page.MustEval(`() => window.restored === true`).Bool() {
		t.Skip("the browser reloaded the page instead of restoring it")
	}
}
