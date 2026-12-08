package http

import (
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// requestLogger logs one structured line per request without request bodies,
// query strings, tokens, or signatures.
func requestLogger(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		duration := time.Since(start)

		status := c.Response().StatusCode()
		if err != nil {
			var fiberErr *fiber.Error
			if errors.As(err, &fiberErr) {
				status = fiberErr.Code
			} else {
				status = fiber.StatusInternalServerError
			}
		}

		attrs := []any{
			"request_id", requestid.FromContext(c),
			"method", c.Method(),
			"path", c.Path(),
			"status", status,
			"duration_ms", float64(duration.Microseconds()) / 1000,
			"ip", c.IP(),
		}

		if err != nil && status >= fiber.StatusInternalServerError {
			logger.Error("request completed with error",
				append(attrs, "error", err)...,
			)
			return err
		}
		logger.Info("request", attrs...)
		return err
	}
}
