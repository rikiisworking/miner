package app

import (
	"context"
	"errors"
	"fmt"
)

// PageIngest is the result of IngestPage: product-normalized OCR text plus candidates.
// Ephemeral only — never written to the durable queue.
// On success both Text and Candidates are non-empty.
// Regions may be empty when the engine provides no line geometry.
type PageIngest struct {
	// Text is OCR output after NormalizePageText.
	Text string
	// Candidates are sentence proposals for pick → analyze.
	Candidates []string
	// Regions locate sentences on the page image. Best-effort; may be empty.
	Regions []SentenceRegion
	// ImgW/ImgH are source image pixels from the engine (0 if unknown).
	ImgW, ImgH int
}

// IngestPage runs local OCR on image bytes and proposes sentence candidates.
//
// Rules:
//   - len(image) == 0 → ErrEmptyImage
//   - len(image) > MaxUploadBytes → ErrPayloadTooLarge (OCR not run)
//   - only one ingest at a time (ErrIngestBusy if concurrent)
//   - ctx cancel/deadline during OCR → ErrIngestCanceled; busy slot released
//   - OCR error → ErrOcrFailed (wrapped); queue untouched
//   - empty / whitespace after NormalizePageText → ErrEmptyPage; queue untouched
//   - success → NormalizePageText then SplitSentences (+ optional regions); no queue write
//
// ctx nil is treated as context.Background(). Product MaxIngestDuration bounds wait.
// Callers must discard image bytes after return (success or failure).
func (m *MiningApp) IngestPage(ctx context.Context, image []byte) (PageIngest, error) {
	if len(image) == 0 {
		return PageIngest{}, ErrEmptyImage
	}
	if len(image) > MaxUploadBytes {
		return PageIngest{}, ErrPayloadTooLarge
	}
	if ctx == nil {
		ctx = context.Background()
	}

	m.ingestMu.Lock()
	if m.ingesting {
		m.ingestMu.Unlock()
		return PageIngest{}, ErrIngestBusy
	}
	m.ingesting = true
	m.ingestMu.Unlock()

	defer func() {
		m.ingestMu.Lock()
		m.ingesting = false
		m.ingestMu.Unlock()
	}()

	runCtx, cancel := context.WithTimeout(ctx, MaxIngestDuration)
	defer cancel()

	raw, err := m.ocr.Recognize(runCtx, image)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return PageIngest{}, fmt.Errorf("%w: %w", ErrIngestCanceled, err)
		}
		return PageIngest{}, fmt.Errorf("%w: %w", ErrOcrFailed, err)
	}
	text, cands, err := candidatesFromPageText(raw.Text)
	if err != nil {
		return PageIngest{}, err
	}
	regions := MapLinesToSentenceRegions(raw.Lines, cands, raw.Width, raw.Height)
	return PageIngest{
		Text:       text,
		Candidates: cands,
		Regions:    regions,
		ImgW:       raw.Width,
		ImgH:       raw.Height,
	}, nil
}

// candidatesFromPageText normalizes engine text and splits it into sentences.
func candidatesFromPageText(raw string) (text string, cands []string, err error) {
	text = NormalizePageText(raw)
	if text == "" {
		return "", nil, ErrEmptyPage
	}
	cands = SplitSentences(text)
	if len(cands) == 0 {
		return "", nil, ErrEmptyPage
	}
	return text, cands, nil
}
