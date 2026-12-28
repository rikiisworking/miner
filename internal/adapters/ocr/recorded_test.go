package ocr_test

import (
	"errors"
	"testing"

	"github.com/rikiisworking/miner/internal/adapters/ocr"
	"github.com/rikiisworking/miner/internal/ports"
)

func TestRecorded_ReplaysOnlyItsOwnImage(t *testing.T) {
	eng, err := ocr.NewRecorded([]byte("page"), []byte(`{"ok":true,"text":"本。","lines":[{"text":"本。","x":1,"y":2,"w":3,"h":4}],"img_width":10,"img_height":20}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := eng.Recognize(t.Context(), []byte("page"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "本。" || got.Width != 10 || len(got.Lines) != 1 || got.Lines[0] != (ports.OcrLine{Text: "本。", X: 1, Y: 2, W: 3, H: 4}) {
		t.Fatalf("got %+v", got)
	}
	if _, err := eng.Recognize(t.Context(), []byte("other")); !errors.Is(err, ocr.ErrNotRecorded) {
		t.Fatalf("got %v want ErrNotRecorded", err)
	}
}

func TestNewRecorded_RejectsFailedReply(t *testing.T) {
	for _, reply := range []string{`{"ok":false,"error":"boom"}`, `not json`} {
		if _, err := ocr.NewRecorded(nil, []byte(reply)); err == nil {
			t.Errorf("reply %q accepted", reply)
		}
	}
}
