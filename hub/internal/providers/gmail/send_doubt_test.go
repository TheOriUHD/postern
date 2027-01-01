package gmail

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"postern/hub/internal/provider"
)

// Gmail takes the message, then the connection drops: never an ordinary error
// that is simply tried again.
func TestSend_LostAnswerIsMaybeSent(t *testing.T) {
	f := newFakeGmail(t)
	var got atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/messages/send") {
			_, _ = io.ReadAll(r.Body)
			got.Add(1)
			c, _, _ := w.(http.Hijacker).Hijack()
			_ = c.Close()
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	_, err := f.adapter(srv).Send(context.Background(), provider.OutgoingMessage{Raw: []byte("To: b@x.test\r\nSubject: s\r\n\r\nx\r\n"), Recipients: []string{"b@x.test"}})
	if got.Load() != 1 || !errors.Is(err, provider.ErrMaybeSent) {
		t.Fatalf("got=%d err=%v", got.Load(), err)
	}
}
