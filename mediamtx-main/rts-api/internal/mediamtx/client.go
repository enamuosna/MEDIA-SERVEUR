// Package mediamtx is a thin client for the MediaMTX Control API (list/kick
// active streams) and the Playback server (list recordings).
package mediamtx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrNotKickable = errors.New("source non déconnectable")

type Client struct {
	apiURL      string
	playbackURL string
	http        *http.Client
	stream      *http.Client // no timeout: used for streaming recording downloads
}

func New(apiURL, playbackURL string) *Client {
	return &Client{
		apiURL:      strings.TrimRight(apiURL, "/"),
		playbackURL: strings.TrimRight(playbackURL, "/"),
		http:        &http.Client{Timeout: 8 * time.Second},
		stream:      &http.Client{},
	}
}

// Download opens the recorded segment on the Playback server. The caller must
// close the returned response body. Bounded by the request context, not a timeout.
func (c *Client) Download(ctx context.Context, path, start, duration string) (*http.Response, error) {
	u := c.playbackURL + "/get?path=" + url.QueryEscape(path) + "&start=" + url.QueryEscape(start)
	if duration != "" {
		u += "&duration=" + url.QueryEscape(duration)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.stream.Do(req)
}

type Source struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Reader struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Path struct {
	Name         string     `json:"name"`
	Source       *Source    `json:"source"`
	Online       bool       `json:"online"`
	OnlineTime   *time.Time `json:"onlineTime"`
	Readers      []Reader   `json:"readers"`
	InboundBytes uint64     `json:"inboundBytes"`
	Tracks       []string   `json:"tracks"`
}

type pathList struct {
	Items []Path `json:"items"`
}

// Paths returns every active path known to MediaMTX.
func (c *Client) Paths(ctx context.Context) ([]Path, error) {
	var pl pathList
	if err := c.getJSON(ctx, c.apiURL+"/v3/paths/list", &pl); err != nil {
		return nil, err
	}
	return pl.Items, nil
}

// Kick force-disconnects a publisher given its source type and id.
func (c *Client) Kick(ctx context.Context, sourceType, id string) error {
	var endpoint string
	switch sourceType {
	case "srtConn":
		endpoint = "/v3/srtconns/kick/"
	case "rtspSession", "rtspsSession":
		endpoint = "/v3/rtspsessions/kick/"
	case "rtmpConn":
		endpoint = "/v3/rtmpconns/kick/"
	case "webRTCSession":
		endpoint = "/v3/webrtcsessions/kick/"
	default:
		return ErrNotKickable
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL+endpoint+id, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("MediaMTX a répondu %d", res.StatusCode)
	}
	return nil
}

type Recording struct {
	Start    time.Time `json:"start"`
	Duration float64   `json:"duration"`
	URL      string    `json:"url"`
}

// Recordings lists recorded segments for a path (via the Playback server).
func (c *Client) Recordings(ctx context.Context, path string) ([]Recording, error) {
	var recs []Recording
	u := c.playbackURL + "/list?path=" + url.QueryEscape(path)
	if err := c.getJSON(ctx, u, &recs); err != nil {
		return nil, err
	}
	return recs, nil
}

// RecordingPaths returns the set of path names currently being recorded
// (from the MediaMTX path config, where record == true).
func (c *Client) RecordingPaths(ctx context.Context) (map[string]bool, error) {
	var out struct {
		Items []struct {
			Name   string `json:"name"`
			Record bool   `json:"record"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, c.apiURL+"/v3/config/paths/list", &out); err != nil {
		return nil, err
	}
	m := make(map[string]bool)
	for _, it := range out.Items {
		if it.Record {
			m[it.Name] = true
		}
	}
	return m, nil
}

// SetRecord starts/stops recording for a path on demand. Toggling only the
// "record" field is applied by MediaMTX without recreating the path, so the
// live stream is never interrupted.
func (c *Client) SetRecord(ctx context.Context, name string, on bool) error {
	body := []byte(fmt.Sprintf(`{"record": %t}`, on))

	// Patch the existing per-path config entry.
	st, err := c.doConfig(ctx, http.MethodPatch, "/v3/config/paths/patch/"+name, body)
	if err != nil {
		return err
	}
	if st >= 200 && st <= 299 {
		return nil
	}
	if on {
		// No explicit entry yet (path matched a wildcard) — create one.
		st2, err := c.doConfig(ctx, http.MethodPost, "/v3/config/paths/add/"+name, body)
		if err != nil {
			return err
		}
		if st2 < 200 || st2 > 299 {
			return fmt.Errorf("MediaMTX a répondu %d", st2)
		}
		return nil
	}
	// Disabling a path with no explicit entry = already not recording.
	return nil
}

// AuthUser mirrors MediaMTX's internal-auth user entry (conf.AuthInternalUser).
type AuthUser struct {
	User        string     `json:"user"`
	Pass        string     `json:"pass"`
	IPs         []string   `json:"ips"`
	Permissions []AuthPerm `json:"permissions"`
}

// AuthPerm is one permission (publish/read/playback/api/metrics/pprof) optionally
// scoped to a path.
type AuthPerm struct {
	Action string `json:"action"`
	Path   string `json:"path,omitempty"`
}

// SyncAuthUsers pushes the full internal-auth user list into MediaMTX at runtime
// (PATCH /v3/config/global/patch). Once set, MediaMTX authenticates publishes on
// its own — so reporters keep going to air even while the control API is down
// (fail-open). The list replaces the previous one, so it must always be complete.
func (c *Client) SyncAuthUsers(ctx context.Context, users []AuthUser) error {
	body, err := json.Marshal(map[string]any{"authInternalUsers": users})
	if err != nil {
		return err
	}
	st, err := c.doConfig(ctx, http.MethodPatch, "/v3/config/global/patch", body)
	if err != nil {
		return err
	}
	if st < 200 || st > 299 {
		return fmt.Errorf("MediaMTX a répondu %d", st)
	}
	return nil
}

func (c *Client) doConfig(ctx context.Context, method, path string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.apiURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

func (c *Client) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("MediaMTX a répondu %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
