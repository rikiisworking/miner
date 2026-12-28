package httpapi

import (
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/rikiisworking/miner/internal/app"
)

// User-facing copy.
const (
	msgImageTooLarge   = "Image too large (max 10 MB). Use a smaller photo."
	msgCaptureNeeded   = "Take or choose a photo of a novel page."
	msgImageUnreadable = "Could not read the image."
	msgIngestBusy      = "Already processing a photo. Wait, then try again."
	msgIngestCanceled  = "Photo processing was canceled. Try again."
	msgEmptyPage       = "No text found in the image. Retake a clearer page photo."
	msgOcrFailed       = "Could not read text from the image. Retake (fill the frame, reduce tilt)."
	msgSessionRequired = "Session required. Enter PIN."
	msgGenericError    = "Something went wrong. Try again."
)

func wantsJSON(c *fiber.Ctx) bool {
	accept := strings.ToLower(c.Get("Accept"))
	return strings.Contains(accept, "application/json")
}

func (s *Server) render(c *fiber.Ctx, name string, data map[string]any) error {
	c.Type("html", "utf-8")
	var b strings.Builder
	if err := s.templates.ExecuteTemplate(&b, name, data); err != nil {
		return err
	}
	return c.SendString(b.String())
}

func (s *Server) jsonError(c *fiber.Ctx, status int, msg string) error {
	return c.Status(status).JSON(fiber.Map{"error": msg})
}

type boxJSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type regionJSON struct {
	Text  string    `json:"text"`
	Boxes []boxJSON `json:"boxes"`
}

type ingestJSON struct {
	Candidates []string     `json:"candidates"`
	Regions    []regionJSON `json:"regions"`
	ImgW       int          `json:"img_w"`
	ImgH       int          `json:"img_h"`
}

// respondIngestOK returns capture JSON for successful OCR.
func (s *Server) respondIngestOK(c *fiber.Ctx, page app.PageIngest) error {
	out := ingestJSON{
		Candidates: page.Candidates,
		Regions:    make([]regionJSON, len(page.Regions)),
		ImgW:       page.ImgW,
		ImgH:       page.ImgH,
	}
	for i, r := range page.Regions {
		boxes := make([]boxJSON, len(r.Boxes))
		for j, b := range r.Boxes {
			boxes[j] = boxJSON(b)
		}
		out.Regions[i] = regionJSON{Text: r.Text, Boxes: boxes}
	}
	return c.JSON(out)
}

func (s *Server) renderIngestError(c *fiber.Ctx, err error) error {
	msg := msgOcrFailed
	status := fiber.StatusUnprocessableEntity
	switch {
	case errors.Is(err, app.ErrPayloadTooLarge):
		msg = msgImageTooLarge
		status = fiber.StatusRequestEntityTooLarge
	case errors.Is(err, app.ErrIngestBusy):
		msg = msgIngestBusy
		status = fiber.StatusConflict
	case errors.Is(err, app.ErrIngestCanceled):
		msg = msgIngestCanceled
		status = fiber.StatusRequestTimeout
	case errors.Is(err, app.ErrEmptyImage):
		msg = msgCaptureNeeded
		status = fiber.StatusBadRequest
	case errors.Is(err, app.ErrEmptyPage):
		msg = msgEmptyPage
		status = fiber.StatusBadRequest
	default:
		s.log.Warn("ingest failed", "err", err)
	}
	return s.jsonError(c, status, msg)
}

func (s *Server) renderHTMXError(c *fiber.Ctx, status int, msg string) error {
	c.Status(status)
	return s.render(c, "htmx_error", map[string]any{
		"Error": msg,
	})
}
