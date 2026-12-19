package compose

import (
	"context"

	"postern/hub/internal/mail/mailapi"
)

// OpenUpload returns an upload's metadata and bytes (owner-scoped), e.g. to
// put it in the user's cloud storage instead (POST /cloud-links).
func (s *Service) OpenUpload(ctx context.Context, userID, id string) (mailapi.Upload, []byte, error) {
	up, _, err := s.uploadMeta(ctx, s.d.Store.R, userID, id)
	if err != nil {
		return mailapi.Upload{}, nil, err
	}
	data, err := s.readUpload(ctx, userID, id)
	if err != nil {
		return mailapi.Upload{}, nil, err
	}
	return *up, data, nil
}
