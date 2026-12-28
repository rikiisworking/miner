package httpapi

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/session"
	"github.com/gofiber/storage/memory/v2"

	"github.com/rikiisworking/miner/internal/app"
)

const (
	sessionKeyAuth = "authenticated"
	cookieName     = "miner_session"
	// multipartOverhead is BodyLimit headroom above MaxUploadBytes for framing.
	multipartOverhead = 512 * 1024

	// unlockWindow / unlockMaxFails throttle PIN guessing on the LAN.
	unlockWindow   = time.Minute
	unlockMaxFails = 10

	// Session lives in memory until process restart; cookie max-age is long so a
	// long-running home server does not force re-PIN mid-session (CONTEXT).
	sessionExpiration = 365 * 24 * time.Hour

	shutdownGrace = 3 * time.Second

	// Everything the page needs is served by this process. blob: is the captured
	// photo, which never gets a URL on the server.
	contentSecurityPolicy = "default-src 'self'; img-src 'self' blob:; " +
		"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
)

// Server is the Fiber HTTP adapter over MiningApp.
type Server struct {
	mining    *app.MiningApp
	fiber     *fiber.App
	store     *session.Store
	templates *template.Template
	log       *slog.Logger
	demo      bool
	unlocks   *failLimiter
}

// Config wires the HTTP adapter.
type Config struct {
	MiningApp *app.MiningApp
	// WebFS root must contain templates/*.html and static/ (e.g. htmx.min.js).
	WebFS fs.FS
	// Logger receives failures the client only sees as a generic message.
	// Nil → slog.Default().
	Logger *slog.Logger
	// Demo offers only the bundled sample page, for engines that can read no other.
	Demo bool
}

// New builds a Fiber app with PIN gate and analyze routes.
func New(cfg Config) (*Server, error) {
	if cfg.MiningApp == nil {
		return nil, errors.New("MiningApp is required")
	}
	if cfg.WebFS == nil {
		return nil, errors.New("WebFS is required")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	tmpl, err := template.New("").Funcs(templateFuncs).ParseFS(cfg.WebFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}

	mem := memory.New()
	sess := session.New(session.Config{
		Storage: mem,
		// Cookie is session-scoped to process lifetime for practical home use;
		// in-memory store still drops all sessions on process restart.
		KeyLookup:      "cookie:" + cookieName,
		CookieHTTPOnly: true,
		CookieSameSite: "Lax",
		CookieSecure:   false,
		CookiePath:     "/",
		Expiration:     sessionExpiration,
	})

	s := &Server{
		mining:    cfg.MiningApp,
		store:     sess,
		templates: tmpl,
		log:       logger,
		demo:      cfg.Demo,
		unlocks:   newFailLimiter(unlockWindow, unlockMaxFails),
	}

	// BodyLimit must allow product MaxUploadBytes images plus multipart framing.
	// Semantic oversize still rejected in MiningApp.IngestPage (L1).
	f := fiber.New(fiber.Config{
		DisableStartupMessage: true,
		BodyLimit:             app.MaxUploadBytes + multipartOverhead,
		ErrorHandler:          s.errorHandler,
	})

	f.Use(recover.New(recover.Config{
		EnableStackTrace: false,
	}))
	f.Use(securityHeaders)

	staticFS, err := fs.Sub(cfg.WebFS, "static")
	if err != nil {
		return nil, fmt.Errorf("static subfs: %w", err)
	}
	f.Use("/static", filesystem.New(filesystem.Config{
		Root:   http.FS(staticFS),
		Browse: false,
	}))

	f.Get("/", s.handleIndex)
	f.Post("/unlock", s.handleUnlock)
	f.Get("/home", s.requireAuth, s.handleHome)
	f.Get("/capture", s.requireAuth, s.handleCapture)
	f.Post("/ingest", s.requireAuth, s.handleIngest)
	f.Post("/analyze", s.requireAuth, s.handleAnalyze)
	f.Post("/unknowns", s.requireAuth, s.handleAddUnknown)
	f.Get("/queue", s.requireAuth, s.handleQueue)
	f.Get("/export", s.requireAuth, s.handleExport)
	f.Post("/queue/clear", s.requireAuth, s.handleClearQueue)

	s.fiber = f
	return s, nil
}

// App exposes the underlying Fiber app (tests).
func (s *Server) App() *fiber.App { return s.fiber }

// Serve answers requests on ln until Shutdown.
func (s *Server) Serve(ln net.Listener) error {
	return s.fiber.Listener(ln)
}

// Shutdown stops accepting connections and gives requests in flight a moment to
// finish. Browsers hold spare connections open without ever using them, so
// running out of time is normal and not an error.
func (s *Server) Shutdown() error {
	err := s.fiber.ShutdownWithTimeout(shutdownGrace)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

func securityHeaders(c *fiber.Ctx) error {
	c.Set("Content-Security-Policy", contentSecurityPolicy)
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Referrer-Policy", "no-referrer")
	return c.Next()
}

// errorHandler answers errors no handler dealt with: framework errors such as an
// oversized body, and unexpected failures. Details go to the log, not the client.
func (s *Server) errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	var fe *fiber.Error
	if errors.As(err, &fe) {
		code = fe.Code
	}
	if code >= fiber.StatusInternalServerError {
		s.log.Error("request failed", "method", c.Method(), "path", c.Path(), "err", err)
	}
	if code == fiber.StatusRequestEntityTooLarge {
		return s.jsonError(c, code, msgImageTooLarge) // only /ingest takes large bodies
	}
	if c.Get("HX-Request") == "true" {
		return s.renderHTMXError(c, code, msgGenericError)
	}
	if wantsJSON(c) {
		return s.jsonError(c, code, msgGenericError)
	}
	return c.Status(code).SendString(msgGenericError)
}
