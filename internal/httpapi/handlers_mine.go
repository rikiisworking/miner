package httpapi

import (
	"errors"
	"io"

	"github.com/gofiber/fiber/v2"

	"github.com/rikiisworking/miner/internal/app"
)

// handleHome shows the two things to do next and how much has been mined.
func (s *Server) handleHome(c *fiber.Ctx) error {
	entries, err := s.mining.ListQueue()
	if err != nil {
		return err
	}
	words := 0
	for _, e := range entries {
		words += len(e.Unknowns)
	}
	return s.render(c, "home", map[string]any{
		"Demo":      s.demo,
		"Sentences": len(entries),
		"Words":     words,
	})
}

func (s *Server) handleCapture(c *fiber.Ctx) error {
	return s.render(c, "capture", map[string]any{"Demo": s.demo})
}

// handleIngest runs photo OCR via MiningApp.IngestPage.
// Multipart field "image". Image bytes are not saved; discarded after return.
// Always answers in JSON for the capture script (candidates + regions).
func (s *Server) handleIngest(c *fiber.Ctx) error {
	if s.mining.IngestBusy() {
		return s.renderIngestError(c, app.ErrIngestBusy)
	}

	fh, err := c.FormFile("image")
	if err != nil || fh == nil {
		return s.jsonError(c, fiber.StatusBadRequest, msgCaptureNeeded)
	}
	if fh.Size > app.MaxUploadBytes {
		return s.jsonError(c, fiber.StatusRequestEntityTooLarge, msgImageTooLarge)
	}

	f, err := fh.Open()
	if err != nil {
		return s.jsonError(c, fiber.StatusBadRequest, msgImageUnreadable)
	}
	defer f.Close()

	image, err := io.ReadAll(io.LimitReader(f, int64(app.MaxUploadBytes)+1))
	if err != nil {
		return s.jsonError(c, fiber.StatusBadRequest, msgImageUnreadable)
	}

	ingested, err := s.mining.IngestPage(c.UserContext(), image)
	if err != nil {
		return s.renderIngestError(c, err)
	}
	return s.respondIngestOK(c, ingested)
}

func (s *Server) handleAnalyze(c *fiber.Ctx) error {
	sentence := c.FormValue("sentence")
	result, err := s.mining.AnalyzeSentence(sentence)
	if err != nil {
		status := fiber.StatusUnprocessableEntity
		msg := "Could not analyze this sentence. Go back and pick another."
		if errors.Is(err, app.ErrEmptySentence) {
			msg = "Pick a sentence to analyze."
			status = fiber.StatusBadRequest
		} else if !errors.Is(err, app.ErrAnalyze) {
			return err
		}
		c.Status(status)
		return s.render(c, "analyze_result", map[string]any{
			"Error": msg,
		})
	}

	return s.render(c, "analyze_result", map[string]any{
		"Error":        "",
		"Sentence":     result.Sentence,
		"Tokens":       result.Tokens,
		"ContentWords": result.ContentWords,
		"PassID":       result.PassID,
		"EntryID":      "", // filled after first unknown
	})
}

func (s *Server) handleAddUnknown(c *fiber.Ctx) error {
	sentence := c.FormValue("sentence")
	surface := c.FormValue("surface")
	entryID := c.FormValue("entry_id")
	passID := c.FormValue("pass_id")

	res, err := s.mining.AddUnknown(sentence, surface, entryID, passID)
	if err != nil {
		var (
			status = fiber.StatusBadRequest
			msg    string
		)
		switch {
		case errors.Is(err, app.ErrEmptySurface):
			msg = "Missing word surface."
		case errors.Is(err, app.ErrEmptySentence):
			msg = "Missing sentence."
		case errors.Is(err, app.ErrEntryNotFound):
			msg = "Queue entry not found. Analyze again."
			status = fiber.StatusNotFound
		default:
			return err
		}
		c.Status(status)
		return s.render(c, "unknown_feedback", map[string]any{
			"Error": msg,
		})
	}

	return s.render(c, "unknown_feedback", map[string]any{
		"Error":     "",
		"EntryID":   res.EntryID,
		"Surface":   res.Surface,
		"Duplicate": res.Duplicate,
	})
}
