package httpapi

import (
	"context"
	"log"
	"time"

	"rts-api/internal/mediamtx"
)

// authSyncInterval re-pushes the auth users periodically. This also repopulates
// MediaMTX after *it* restarts (a restart drops the runtime-synced users back to
// the static base in mediamtx.yml), so reporters get their credentials back.
const authSyncInterval = 20 * time.Second

// baseAuthUsers are the users MediaMTX must always have, independent of the IAM:
//   - anonymous read/playback (régie multiview, web/HLS, SDI playout, the
//     anti-dead-air fallback all read without a key);
//   - control API / metrics from any IP (port 9997 is internal-only / not
//     published to the host, so the rts-api container can drive MediaMTX);
//   - localhost publish for the internally-generated slates (the "test" demo
//     path and the "standby" anti-dead-air mire, produced by runOnDemand ffmpeg
//     inside the MediaMTX container).
//
// Crucially, anonymous users get NO publish permission on real paths — only the
// per-reporter users (synced from the DB) can publish, each restricted to their
// own path.
func baseAuthUsers() []mediamtx.AuthUser {
	return []mediamtx.AuthUser{
		{
			User: "any", IPs: []string{},
			Permissions: []mediamtx.AuthPerm{{Action: "read"}, {Action: "playback"}},
		},
		{
			User: "any", IPs: []string{},
			Permissions: []mediamtx.AuthPerm{{Action: "api"}, {Action: "metrics"}, {Action: "pprof"}},
		},
		{
			User: "any", IPs: []string{"127.0.0.1", "::1"},
			Permissions: []mediamtx.AuthPerm{
				{Action: "publish", Path: "test"},
				{Action: "publish", Path: "standby"},
			},
		},
	}
}

// buildAuthUsers returns the complete internal-auth user list: the static base
// plus one publish-only user per active reporter (user = stream id, pass =
// stream key, scoped to their own path).
func (s *Server) buildAuthUsers(ctx context.Context) ([]mediamtx.AuthUser, error) {
	users, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	list := baseAuthUsers()
	for _, u := range users {
		if !u.Active || u.StreamID == "" || u.StreamKey == "" {
			continue
		}
		list = append(list, mediamtx.AuthUser{
			User: u.StreamID,
			Pass: u.StreamKey,
			IPs:  []string{},
			Permissions: []mediamtx.AuthPerm{
				{Action: "publish", Path: u.StreamID},
			},
		})
	}
	return list, nil
}

// syncMediaMTXAuth pushes the current reporter credentials into MediaMTX's
// internal auth. After this, MediaMTX authenticates publishes without calling
// the API — so a reporter can (re)connect even while the API is down (fail-open).
func (s *Server) syncMediaMTXAuth(ctx context.Context) error {
	list, err := s.buildAuthUsers(ctx)
	if err != nil {
		return err
	}
	return s.mtx.SyncAuthUsers(ctx, list)
}

// syncAuthAsync fires a best-effort sync in the background (used after an IAM
// change so the new/updated/removed reporter is reflected immediately).
func (s *Server) syncAuthAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.syncMediaMTXAuth(ctx); err != nil {
			log.Printf("synchro auth MediaMTX: %v", err)
		}
	}()
}

// StartAuthSync seeds MediaMTX's internal auth at boot and keeps re-pushing it
// on a ticker (so a MediaMTX restart doesn't strand reporters). Runs until ctx
// is cancelled.
func (s *Server) StartAuthSync(ctx context.Context) {
	syncOnce := func() {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := s.syncMediaMTXAuth(c); err != nil {
			log.Printf("synchro auth MediaMTX: %v", err)
		} else {
			log.Printf("auth MediaMTX synchronisée (fail-open actif)")
		}
	}
	syncOnce()
	go func() {
		t := time.NewTicker(authSyncInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				syncOnce()
			}
		}
	}()
}
