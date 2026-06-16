package httpapi

import (
	"errors"
	"log"
	"net/http"
	"time"

	"rts-api/internal/mediamtx"
)

type streamInfo struct {
	Path         string     `json:"path"`
	Reporter     string     `json:"reporter"`
	SourceType   string     `json:"sourceType"`
	Online       bool       `json:"online"`
	OnlineTime   *time.Time `json:"onlineTime"`
	Viewers      int        `json:"viewers"`
	InboundBytes uint64     `json:"inboundBytes"`
	Tracks       []string   `json:"tracks"`
}

// listStreams returns the live incoming streams, enriched with the reporter
// that owns each path (Stream ID).
func (s *Server) listStreams(w http.ResponseWriter, r *http.Request) {
	paths, err := s.mtx.Paths(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "MediaMTX injoignable: "+err.Error())
		return
	}

	out := make([]streamInfo, 0)
	for _, p := range paths {
		if p.Source == nil {
			continue // configured but no active publisher
		}
		reporter := ""
		if u, err := s.store.GetByStreamID(r.Context(), p.Name); err == nil {
			reporter = u.Email
		}
		out = append(out, streamInfo{
			Path:         p.Name,
			Reporter:     reporter,
			SourceType:   p.Source.Type,
			Online:       p.Online,
			OnlineTime:   p.OnlineTime,
			Viewers:      len(p.Readers),
			InboundBytes: p.InboundBytes,
			Tracks:       p.Tracks,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// kickStream force-disconnects the publisher of a path (régie override).
func (s *Server) kickStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	paths, err := s.mtx.Paths(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "MediaMTX injoignable: "+err.Error())
		return
	}

	for _, p := range paths {
		if p.Name != name || p.Source == nil {
			continue
		}
		if err := s.mtx.Kick(r.Context(), p.Source.Type, p.Source.ID); err != nil {
			if errors.Is(err, mediamtx.ErrNotKickable) {
				writeError(w, http.StatusBadRequest, "ce flux ne peut pas être déconnecté")
				return
			}
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		log.Printf("dashboard: flux '%s' déconnecté de force (type=%s)", name, p.Source.Type)
		writeJSON(w, http.StatusOK, map[string]string{"status": "déconnecté", "path": name})
		return
	}
	writeError(w, http.StatusNotFound, "flux introuvable ou inactif")
}

// listRecording returns the paths currently being recorded (on demand).
func (s *Server) listRecording(w http.ResponseWriter, r *http.Request) {
	m, err := s.mtx.RecordingPaths(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "MediaMTX injoignable: "+err.Error())
		return
	}
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	writeJSON(w, http.StatusOK, out)
}

// startRecording begins recording a path on demand (régie). The live stream is
// not interrupted.
func (s *Server) startRecording(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mtx.SetRecord(r.Context(), name, true); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	log.Printf("régie: enregistrement DÉMARRÉ pour '%s'", name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "enregistrement", "path": name})
}

// stopRecording stops the on-demand recording of a path.
func (s *Server) stopRecording(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mtx.SetRecord(r.Context(), name, false); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	log.Printf("régie: enregistrement ARRÊTÉ pour '%s'", name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "arrêté", "path": name})
}

