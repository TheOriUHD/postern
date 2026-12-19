package clientmode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"
)

// imageViaHub is the image proxy's Upstream on a device engine: with
// "Load images through my Hub" (DeviceSettings.imagesThroughHub) on and the
// Hub reachable, remote images come from the Hub's address
// (GET /api/v1/proxy/remote), not the device's. Otherwise (setting off, Hub
// away, a Hub without that route) the engine fetches them itself.
func (e *Engine) imageViaHub(ctx context.Context, remote string) ([]byte, string, bool) {
	p := e.principal.Load()
	if p == nil || e.hub == nil || !e.hubOnline.Load() {
		return nil, "", false
	}
	var dev struct {
		ImagesThroughHub bool `json:"imagesThroughHub"`
	}
	raw, ok := e.mirrorGet(ctx, entDeviceSettings, p.DeviceID)
	if !ok || json.Unmarshal(raw, &dev) != nil || !dev.ImagesThroughHub {
		return nil, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := e.hub.newRequest(ctx, http.MethodGet, "/api/v1/proxy/remote?url="+url.QueryEscape(remote), nil)
	if err != nil {
		return nil, "", false
	}
	req.Header.Set("Accept", "image/*")
	resp, err := e.hub.http.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			e.setHubOnline(false)
		}
		return nil, "", false
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		// A Hub from before this route.
		return nil, "", false
	case resp.StatusCode >= 300:
		return nil, "", true // the Hub could not get it: not from here either
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20+1))
	if err != nil || len(body) > 10<<20 {
		return nil, "", true
	}
	return body, resp.Header.Get("Content-Type"), true
}
