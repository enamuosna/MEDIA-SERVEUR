package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"rts-api/internal/store"
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		StreamID string `json:"streamId"`
		Role     string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "corps JSON invalide")
		return
	}
	if in.Email == "" || in.Password == "" {
		writeError(w, http.StatusBadRequest, "email et mot de passe requis")
		return
	}

	u, err := s.store.Create(r.Context(), store.CreateParams{
		Email:    in.Email,
		Password: in.Password,
		StreamID: in.StreamID,
		Role:     in.Role,
	})
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.syncAuthAsync() // push the new reporter's credentials into MediaMTX
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    *string `json:"email"`
		Password *string `json:"password"`
		Role     *string `json:"role"`
		Active   *bool   `json:"active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "corps JSON invalide")
		return
	}

	u, err := s.store.Update(r.Context(), r.PathValue("id"), store.UpdateParams{
		Email:    in.Email,
		Password: in.Password,
		Role:     in.Role,
		Active:   in.Active,
	})
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.syncAuthAsync() // reflect activation/deactivation/key change in MediaMTX
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Delete(r.Context(), r.PathValue("id")); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.syncAuthAsync() // remove the reporter's credentials from MediaMTX
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "utilisateur introuvable")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "email ou stream id déjà utilisé")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
