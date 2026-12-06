package updates

import (
	"context"
	"net/http"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/httpx"
)

// Routes registers the admin endpoints (protocol: HubUpdateStatus).
//
//	GET   /api/v1/admin/updates          → HubUpdateStatus
//	PATCH /api/v1/admin/updates          {auto?, channel?} → HubUpdateStatus
//	POST  /api/v1/admin/updates/check    → HubUpdateStatus (checks the feed now)
//	POST  /api/v1/admin/updates/install  → 202 HubUpdateStatus ("Update now")
func (s *Service) Routes(srv *api.Server) {
	srv.Handle("GET /api/v1/admin/updates", api.Admin, s.handleStatus)
	srv.Handle("PATCH /api/v1/admin/updates", api.Admin, s.handlePatch)
	srv.Handle("POST /api/v1/admin/updates/check", api.Admin, s.handleCheck)
	srv.Handle("POST /api/v1/admin/updates/install", api.Admin, s.handleInstall)
}

// problemer is implemented by installers that can tell, before trying, why
// they can't update this Hub (the Docker updater: a pinned image tag).
type problemer interface {
	Problem(ctx context.Context) string
}

// Problem asks the updater whether it can update this Hub.
func (di *DockerInstaller) Problem(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	st, err := di.Status(ctx)
	if err != nil {
		return err.Error()
	}
	return st.Problem
}

func (s *Service) fullStatus(ctx context.Context) Status {
	st := s.Status(ctx)
	if p, ok := s.o.Installer.(problemer); ok && st.CanInstall {
		if msg := p.Problem(ctx); msg != "" {
			st.CanInstall = false
			st.Problem = msg
			st.HowTo = HowTo(s.o.Method)
		}
	}
	return st
}

func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) error {
	return httpx.OK(w, s.fullStatus(r.Context()))
}

func (s *Service) handlePatch(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Auto    *bool   `json:"auto"`
		Channel *string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Channel != nil && !ValidChannel(*req.Channel) {
		return httpx.BadRequest("channel must be stable or beta")
	}
	if err := s.SetSettings(r.Context(), req.Auto, req.Channel); err != nil {
		return httpx.Internal(err)
	}
	if req.Channel != nil {
		_, _ = s.Check(r.Context()) // show the new channel's version at once
	}
	return httpx.OK(w, s.fullStatus(r.Context()))
}

func (s *Service) handleCheck(w http.ResponseWriter, r *http.Request) error {
	// The error is part of the status (checkError).
	_, _ = s.Check(r.Context())
	return httpx.OK(w, s.fullStatus(r.Context()))
}

func (s *Service) handleInstall(w http.ResponseWriter, r *http.Request) error {
	st := s.fullStatus(r.Context())
	if !st.CanInstall {
		msg := "This Hub can't update itself. " + st.HowTo
		if st.Problem != "" {
			msg = st.Problem
		}
		return httpx.E(http.StatusConflict, httpx.CodeConflict, msg)
	}
	if !st.Available {
		return httpx.E(http.StatusConflict, httpx.CodeConflict, "There is no newer version to install.")
	}
	if err := s.InstallNow(r.Context()); err != nil {
		return httpx.E(http.StatusConflict, httpx.CodeConflict, err.Error())
	}
	httpx.WriteJSON(w, http.StatusAccepted, s.Status(r.Context()))
	return nil
}
