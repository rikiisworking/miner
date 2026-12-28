package httpapi

import (
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/rikiisworking/miner/internal/app"
)

func (s *Server) handleIndex(c *fiber.Ctx) error {
	ok, err := s.isAuthenticated(c)
	if err != nil {
		return err
	}
	if ok {
		return s.handleHome(c)
	}
	return s.renderPIN(c, "")
}

func (s *Server) renderPIN(c *fiber.Ctx, problem string) error {
	return s.render(c, "pin", map[string]any{"Error": problem, "Demo": s.demo})
}

func (s *Server) handleUnlock(c *fiber.Ctx) error {
	ip := c.IP()
	if !s.unlocks.allowed(ip) {
		c.Status(fiber.StatusTooManyRequests)
		return s.renderPIN(c, "Too many PIN attempts. Wait a minute and try again.")
	}

	pin := c.FormValue("pin")
	if err := s.mining.Unlock(pin); err != nil {
		if errors.Is(err, app.ErrInvalidPIN) {
			s.unlocks.fail(ip)
			c.Status(fiber.StatusUnauthorized)
			return s.renderPIN(c, "Incorrect PIN. Try again.")
		}
		return err
	}
	s.unlocks.reset(ip)

	sess, err := s.store.Get(c)
	if err != nil {
		return err
	}
	// A fresh id on privilege change, so an id planted beforehand is worthless.
	if err := sess.Regenerate(); err != nil {
		return err
	}
	sess.Set(sessionKeyAuth, true)
	if err := sess.Save(); err != nil {
		return err
	}
	// Redirect so that refreshing the next page does not resubmit the PIN.
	return c.Redirect("/home", fiber.StatusSeeOther)
}

func (s *Server) requireAuth(c *fiber.Ctx) error {
	ok, err := s.isAuthenticated(c)
	if err != nil {
		return err
	}
	if !ok {
		// HTMX: generic error fragment only — never a feature partial (analyze/queue/…).
		if c.Get("HX-Request") == "true" {
			c.Status(fiber.StatusUnauthorized)
			return s.renderHTMXError(c, fiber.StatusUnauthorized, msgSessionRequired)
		}
		if wantsJSON(c) {
			return s.jsonError(c, fiber.StatusUnauthorized, msgSessionRequired)
		}
		accept := c.Get("Accept")
		if accept == "" || strings.Contains(accept, "text/html") {
			c.Status(fiber.StatusUnauthorized)
			return s.renderPIN(c, msgSessionRequired)
		}
		return c.SendStatus(fiber.StatusUnauthorized)
	}
	return c.Next()
}

func (s *Server) isAuthenticated(c *fiber.Ctx) (bool, error) {
	sess, err := s.store.Get(c)
	if err != nil {
		return false, err
	}
	v := sess.Get(sessionKeyAuth)
	b, _ := v.(bool)
	return b, nil
}
