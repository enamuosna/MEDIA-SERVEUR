package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"rts-api/internal/store"
	"rts-api/internal/token"
)

// login authenticates a reporter and returns a session token, the unique
// Stream ID and the Stream Key used to publish over SRT.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "corps JSON invalide")
		return
	}

	user, err := s.store.GetByEmail(r.Context(), strings.TrimSpace(in.Email))
	if err != nil || !user.Active || !store.CheckPassword(user.PasswordHash, in.Password) {
		writeError(w, http.StatusUnauthorized, "email ou mot de passe invalide")
		return
	}

	tok := token.Sign([]byte(s.cfg.JWTSecret), user.ID, user.Role, 12*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     tok,
		"streamId":  user.StreamID,
		"streamKey": user.StreamKey,
		"role":      user.Role,
	})
}

// mediamtxAuth is the webhook MediaMTX calls for every action. Only "publish"
// is gated: the path must match an active reporter and the SRT password must
// equal that reporter's Stream Key. Everything else (reads, playback) is allowed.
func (s *Server) mediamtxAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IP       string `json:"ip"`
		User     string `json:"user"`
		Password string `json:"password"`
		Token    string `json:"token"`
		Action   string `json:"action"`
		Path     string `json:"path"`
		Protocol string `json:"protocol"`
		Query    string `json:"query"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "corps JSON invalide")
		return
	}

	if in.Action != "publish" {
		w.WriteHeader(http.StatusOK)
		return
	}

	user, err := s.store.GetByStreamID(r.Context(), in.Path)
	if err != nil || !user.Active {
		log.Printf("webhook: publish REFUSÉ path=%q ip=%s (stream id inconnu ou désactivé)", in.Path, in.IP)
		writeError(w, http.StatusUnauthorized, "stream id inconnu ou désactivé")
		return
	}

	key := in.Password
	if key == "" {
		key = in.Token
	}
	if subtle.ConstantTimeCompare([]byte(key), []byte(user.StreamKey)) != 1 {
		log.Printf("webhook: publish REFUSÉ path=%q ip=%s (clé de flux invalide)", in.Path, in.IP)
		writeError(w, http.StatusUnauthorized, "clé de flux invalide")
		return
	}

	log.Printf("webhook: publish AUTORISÉ path=%q ip=%s protocol=%s user=%s", in.Path, in.IP, in.Protocol, user.Email)
	w.WriteHeader(http.StatusOK)
}
