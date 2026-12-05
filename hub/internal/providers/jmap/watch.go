package jmap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// pingInterval is requested from the server (seconds); a stream silent for
// longer than watchIdleFactor pings is considered dead.
const (
	pingInterval    = 60
	watchIdleFactor = 3
)

// watchIdleTimeout can be shortened by tests.
var watchIdleTimeout = watchIdleFactor*pingInterval*time.Second + 30*time.Second

// Watch implements provider.Adapter with JMAP EventSource push (RFC 8620
// §7.3). It uses its own streaming request.
func (a *Adapter) Watch(ctx context.Context, wake func()) error {
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return err
	}
	if sess.EventSourceURL == "" {
		return provider.ErrNotSupported
	}
	u := expandTemplate(sess.EventSourceURL, map[string]string{
		"types":      "*",
		"closeafter": "no",
		"ping":       strconv.Itoa(pingInterval),
	})

	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	if err := a.authorize(req); err != nil {
		return err
	}
	client := *a.http // shares the transport, but no overall timeout
	client.Timeout = 0
	resp, err := client.Do(req)
	if err != nil {
		if parent.Err() != nil {
			return parent.Err()
		}
		return fmt.Errorf("jmap: eventsource: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return a.httpError(resp)
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "text/event-stream" {
		return fmt.Errorf("jmap: eventsource: unexpected content type %q", mt)
	}

	// Watchdog: cancel the stream when nothing (not even a ping) arrives.
	watchdog := time.AfterFunc(watchIdleTimeout, cancel)
	defer watchdog.Stop()

	// Changes may have happened while we were not connected.
	wake()

	accountID := sess.MailAccount
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var (
		event string
		data  strings.Builder
	)
	for sc.Scan() {
		watchdog.Reset(watchIdleTimeout)
		line := sc.Text()
		if line == "" {
			if isStateEvent(event, data.String(), accountID) {
				wake()
			}
			event = ""
			data.Reset()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // comment / keep-alive
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "data":
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(value)
		}
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if ctx.Err() != nil {
		return fmt.Errorf("jmap: eventsource silent for %s, reconnecting", watchIdleTimeout)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("jmap: eventsource: %w", err)
	}
	return errors.New("jmap: eventsource stream closed by server")
}

// isStateEvent reports whether an SSE event signals a change for account.
func isStateEvent(event, data, account string) bool {
	switch event {
	case "state":
	case "", "message":
		if !strings.Contains(data, "StateChange") {
			return false
		}
	default: // "ping" and unknown events
		return false
	}
	var sc struct {
		Type    string                       `json:"@type"`
		Changed map[string]map[string]string `json:"changed"`
	}
	if err := json.Unmarshal([]byte(data), &sc); err != nil || sc.Changed == nil {
		return true // unparseable state event: wake to be safe
	}
	_, ok := sc.Changed[account]
	return ok
}
