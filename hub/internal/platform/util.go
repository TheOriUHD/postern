package platform

import (
	"encoding/base64"
	"errors"
	"log/slog"

	"postern/hub/internal/httpx"
)

func asHTTPError(err error) *httpx.Error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	return nil
}

func decodeB64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
func encodeB64(b []byte) string          { return base64.StdEncoding.EncodeToString(b) }

// newCLILogger logs warnings and errors only, so command output stays clean.
func newCLILogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(cliErr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}
