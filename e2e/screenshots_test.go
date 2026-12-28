package e2e_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// TestScreenshots regenerates the README images from the real app (make screenshots).
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("MINER_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MINER_SCREENSHOTS to a directory")
	}
	for _, scheme := range []string{"light", "dark"} {
		t.Run(scheme, func(t *testing.T) {
			t.Parallel()
			url := serve(t, recordedSample(t))
			page := unlock(t, url)
			page.MustSetViewport(390, 780, 2, true)
			if err := (proto.EmulationSetEmulatedMedia{Features: []*proto.EmulationMediaFeature{
				{Name: "prefers-color-scheme", Value: scheme},
			}}).Call(page); err != nil {
				t.Fatal(err)
			}
			var shots []string
			shoot := func(p *rod.Page) {
				time.Sleep(400 * time.Millisecond) // let the sheet and fonts settle
				shots = append(shots, base64.StdEncoding.EncodeToString(p.MustScreenshot()))
			}

			page.MustNavigate(url + "/home").MustElement(byID("app-home"))
			shoot(page)
			page.MustElement(byID("open-sample")).MustClick()
			page.MustElement(`[data-mode="frozen"]`)
			shoot(page)

			tapSentence(page, 1)
			for _, w := range []string{"本名", "打ち明け"} {
				page.MustElement(word(w)).MustClick()
				page.MustElement(word(w) + ".is-saved")
			}
			shoot(page)
			page.MustElement(byID("detail-back")).MustClick()
			tapSentence(page, 2)
			for _, w := range []string{"世間", "遠慮"} {
				page.MustElement(`[data-testid="mark-unknown"][data-surface^="` + w + `"]`).MustClick()
				page.MustElement(`[data-surface^="` + w + `"].is-saved`)
			}
			page.MustElement(byID("detail-back")).MustClick()
			page.MustNavigate(url + "/queue").MustElement(byID("queue-entry"))
			shoot(page)

			var figures strings.Builder
			for _, s := range shots {
				fmt.Fprintf(&figures, `<img src="data:image/png;base64,%s">`, s)
			}
			sheet := browser.MustPage()
			sheet.MustSetViewport(1640, 800, 1, false)
			sheet.MustSetDocumentContent(`<style>
			html { background: transparent }
			body { margin: 0; display: flex; gap: 24px; padding: 10px; width: max-content }
			img { width: 384px; border-radius: 34px; box-shadow: 0 0 0 2px #8a958f66 }
			</style>` + figures.String())
			sheet.MustWaitLoad()
			if err := (proto.EmulationSetDefaultBackgroundColorOverride{Color: &proto.DOMRGBA{A: new(float64)}}).Call(sheet); err != nil {
				t.Fatal(err)
			}
			png := sheet.MustElement("body").MustScreenshot()
			if err := os.WriteFile(filepath.Join(dir, "flow-"+scheme+".png"), png, 0o644); err != nil {
				t.Fatal(err)
			}
			sheet.MustClose()
		})
	}
}
