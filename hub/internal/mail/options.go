package mail

import "postern/hub/internal/mail/mailapi"

// Direct mode wiring (docs/dev/DIRECT-MODE.md §9): NewWithOptions lives in
// mail.go, the client-mode adapter construction and mailapi.Mirror in
// mirror.go.

var _ mailapi.Mirror = (*Service)(nil)
