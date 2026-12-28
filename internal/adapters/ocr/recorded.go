package ocr

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rikiisworking/miner/internal/ports"
)

// ErrNotRecorded means Recorded was given a page it has no recording for.
var ErrNotRecorded = errors.New("ocr: no recording for this image")

// Recorded replays one saved worker reply for one known image. It lets the demo
// show genuine engine output without the Python install, and refuses any other
// image instead of inventing a result.
type Recorded struct {
	image  [sha256.Size]byte
	result ports.OcrResult
}

// NewRecorded pairs an image with the worker's JSON reply for it.
func NewRecorded(image, reply []byte) (*Recorded, error) {
	var resp workerResp
	if err := json.Unmarshal(reply, &resp); err != nil {
		return nil, fmt.Errorf("ocr: decode recording: %w", err)
	}
	if !resp.OK || resp.Text == "" {
		return nil, errors.New("ocr: recording is not a successful reply")
	}
	return &Recorded{image: sha256.Sum256(image), result: resp.result()}, nil
}

// Recognize implements ports.OcrEngine.
func (r *Recorded) Recognize(ctx context.Context, image []byte) (ports.OcrResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.OcrResult{}, err
	}
	if sha256.Sum256(image) != r.image {
		return ports.OcrResult{}, ErrNotRecorded
	}
	return r.result, nil
}

var _ ports.OcrEngine = (*Recorded)(nil)
