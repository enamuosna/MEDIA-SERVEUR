package httpapi

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"rts-api/internal/store"
)

// programSettingKey is where the on-air SDI program is persisted so it survives
// an API restart (the antenna keeps its program through a redeploy/crash).
const programSettingKey = "sdi_program"

// outputProgram is the stream currently routed to the SDI output (the "program").
type outputProgram struct {
	Path   string `json:"path"`
	Device string `json:"device"`
	Active bool   `json:"active"`
}

// outputAgent is the state reported by the host-side playout agent (which owns
// the physical Blackmagic DeckLink card).
type outputAgent struct {
	Online   bool      `json:"online"`
	Devices  []string  `json:"devices"`
	Playing  string    `json:"playing"`
	Error    string    `json:"error"`
	LastSeen time.Time `json:"lastSeen"`
}

type outputState struct {
	mu      sync.Mutex
	program outputProgram
	agent   outputAgent
	store   *store.Store
}

// newOutputState restores the persisted SDI program (if any) so the régie's
// on-air selection survives an API restart.
func newOutputState(st *store.Store) *outputState {
	o := &outputState{store: st}
	if st != nil {
		if raw, err := st.GetSetting(context.Background(), programSettingKey); err == nil {
			_ = json.Unmarshal(raw, &o.program)
		}
	}
	return o
}

func (o *outputState) snapshot() (outputProgram, outputAgent) {
	o.mu.Lock()
	defer o.mu.Unlock()
	a := o.agent
	a.Online = !a.LastSeen.IsZero() && time.Since(a.LastSeen) < 12*time.Second
	return o.program, a
}

func (o *outputState) setProgram(path, device string, active bool) {
	o.mu.Lock()
	o.program = outputProgram{Path: path, Device: device, Active: active}
	prog := o.program
	o.mu.Unlock()
	if o.store != nil {
		if b, err := json.Marshal(prog); err == nil {
			if err := o.store.SetSetting(context.Background(), programSettingKey, b); err != nil {
				log.Printf("persistance programme SDI: %v", err)
			}
		}
	}
}

func (o *outputState) heartbeat(devices []string, playing, errMsg string) outputProgram {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.agent.Devices = devices
	o.agent.Playing = playing
	o.agent.Error = errMsg
	o.agent.LastSeen = time.Now()
	return o.program
}

// GET /v1/output — régie view of the program + agent status.
func (s *Server) getOutput(w http.ResponseWriter, _ *http.Request) {
	prog, agent := s.output.snapshot()
	writeJSON(w, http.StatusOK, map[string]any{"program": prog, "agent": agent})
}

// POST /v1/output {path, device} — route a stream to the SDI output.
func (s *Server) setOutput(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path   string `json:"path"`
		Device string `json:"device"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "corps JSON invalide")
		return
	}
	if in.Path == "" {
		writeError(w, http.StatusBadRequest, "'path' requis")
		return
	}
	s.output.setProgram(in.Path, in.Device, true)
	log.Printf("régie: sortie SDI -> '%s' (carte %q)", in.Path, in.Device)
	writeJSON(w, http.StatusOK, map[string]string{"status": "routé", "path": in.Path})
}

// DELETE /v1/output — stop the SDI output.
func (s *Server) clearOutput(w http.ResponseWriter, _ *http.Request) {
	prog, _ := s.output.snapshot()
	s.output.setProgram(prog.Path, prog.Device, false)
	log.Printf("régie: sortie SDI coupée")
	writeJSON(w, http.StatusOK, map[string]string{"status": "coupé"})
}

// POST /v1/output/heartbeat — called by the host playout agent: it reports its
// detected cards / current playback and receives the desired program in return.
func (s *Server) outputHeartbeat(w http.ResponseWriter, r *http.Request) {
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) || strings.TrimPrefix(auth, prefix) != s.cfg.OutputAgentToken {
		writeError(w, http.StatusUnauthorized, "jeton agent invalide")
		return
	}
	var in struct {
		Devices []string `json:"devices"`
		Playing string   `json:"playing"`
		Error   string   `json:"error"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	prog := s.output.heartbeat(in.Devices, in.Playing, in.Error)
	writeJSON(w, http.StatusOK, prog)
}
