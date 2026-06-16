package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// componentHealth is the up/down status of one platform dependency.
type componentHealth struct {
	Name   string `json:"name"`
	Up     bool   `json:"up"`
	Detail string `json:"detail"`
}

// streamMetric is the per-path live snapshot shown in the NOC view.
type streamMetric struct {
	Path         string `json:"path"`
	Online       bool   `json:"online"`
	Readers      int    `json:"readers"`
	InboundBytes uint64 `json:"inboundBytes"`
	Source       string `json:"source"`
}

// supervisionSnapshot is the whole-platform health board (régie NOC view).
type supervisionSnapshot struct {
	Time         time.Time         `json:"time"`
	Components   []componentHealth `json:"components"`
	Streams      int               `json:"streams"` // online real streams (slates excluded)
	Readers      int               `json:"readers"`
	InboundBytes uint64            `json:"inboundBytes"`
	Disk         storageInfo       `json:"disk"`
	Paths        []streamMetric    `json:"paths"`
	AgentOnline  bool              `json:"agentOnline"`
	Program      string            `json:"program"`
}

// isSlate reports whether a path is one of the internally-generated slates
// (the demo "test" path and the anti-dead-air "standby" mire), which are not
// real reporter streams and are excluded from the KPIs.
func isSlate(name string) bool { return name == "standby" || name == "test" }

func comp(name string, up bool, detail string) componentHealth {
	return componentHealth{Name: name, Up: up, Detail: detail}
}

// buildSupervision gathers the real-time health of every platform component.
func (s *Server) buildSupervision(ctx context.Context) supervisionSnapshot {
	snap := supervisionSnapshot{Time: time.Now()}

	// PostgreSQL.
	dbUp := s.store.Ping(ctx) == nil
	dbDetail := "connecté"
	if !dbUp {
		dbDetail = "injoignable"
	}
	snap.Components = append(snap.Components, comp("PostgreSQL", dbUp, dbDetail))

	// MediaMTX control API + per-path metrics.
	paths, err := s.mtx.Paths(ctx)
	mtxUp := err == nil
	mtxDetail := "API de contrôle OK"
	if !mtxUp {
		mtxDetail = "injoignable"
	}
	snap.Components = append(snap.Components, comp("MediaMTX", mtxUp, mtxDetail))

	for _, p := range paths {
		if isSlate(p.Name) {
			continue
		}
		sm := streamMetric{
			Path:         p.Name,
			Online:       p.Online,
			Readers:      len(p.Readers),
			InboundBytes: p.InboundBytes,
		}
		if p.Source != nil {
			sm.Source = p.Source.Type
		}
		snap.Paths = append(snap.Paths, sm)
		if p.Online {
			snap.Streams++
			snap.Readers += len(p.Readers)
			snap.InboundBytes += p.InboundBytes
		}
	}
	sort.Slice(snap.Paths, func(i, j int) bool { return snap.Paths[i].Path < snap.Paths[j].Path })

	// Recordings disk.
	if disk, e := s.diskStats(); e == nil {
		snap.Disk = disk
		snap.Components = append(snap.Components, comp("Stockage", disk.Percent < 90, fmt.Sprintf("%d%% utilisé", disk.Percent)))
	} else {
		snap.Components = append(snap.Components, comp("Stockage", false, "indisponible"))
	}

	// Host-side SDI playout agent.
	prog, agent := s.output.snapshot()
	snap.AgentOnline = agent.Online
	if prog.Active {
		snap.Program = prog.Path
	}
	agentDetail := "hors ligne"
	if agent.Online {
		agentDetail = fmt.Sprintf("%d carte(s)", len(agent.Devices))
	}
	snap.Components = append(snap.Components, comp("Agent SDI", agent.Online, agentDetail))

	return snap
}

// getSupervision returns the NOC health board (admin).
func (s *Server) getSupervision(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildSupervision(r.Context()))
}

// metricLabel turns a display name into a Prometheus-safe label value.
func metricLabel(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// prometheusMetrics exposes the platform state in the Prometheus text format so
// a real Prometheus/Grafana can scrape rts-api. Protected by the admin token
// (header or ?token=, configurable in Prometheus via authorization/bearer_token).
func (s *Server) prometheusMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeError(w, http.StatusUnauthorized, "jeton d'administration requis")
		return
	}
	snap := s.buildSupervision(r.Context())

	var b strings.Builder
	b.WriteString("# HELP rts_service_up Platform dependency reachable (1) or not (0).\n")
	b.WriteString("# TYPE rts_service_up gauge\n")
	for _, c := range snap.Components {
		up := 0
		if c.Up {
			up = 1
		}
		fmt.Fprintf(&b, "rts_service_up{service=%q} %d\n", metricLabel(c.Name), up)
	}

	b.WriteString("# HELP rts_streams_active Online reporter streams (slates excluded).\n")
	b.WriteString("# TYPE rts_streams_active gauge\n")
	fmt.Fprintf(&b, "rts_streams_active %d\n", snap.Streams)

	b.WriteString("# HELP rts_readers_total Total active readers across streams.\n")
	b.WriteString("# TYPE rts_readers_total gauge\n")
	fmt.Fprintf(&b, "rts_readers_total %d\n", snap.Readers)

	b.WriteString("# HELP rts_disk_used_percent Recordings volume usage percent.\n")
	b.WriteString("# TYPE rts_disk_used_percent gauge\n")
	fmt.Fprintf(&b, "rts_disk_used_percent %d\n", snap.Disk.Percent)

	b.WriteString("# HELP rts_disk_free_bytes Free bytes on the recordings volume.\n")
	b.WriteString("# TYPE rts_disk_free_bytes gauge\n")
	fmt.Fprintf(&b, "rts_disk_free_bytes %d\n", snap.Disk.Free)

	b.WriteString("# HELP rts_recordings_bytes Bytes used by recordings.\n")
	b.WriteString("# TYPE rts_recordings_bytes gauge\n")
	fmt.Fprintf(&b, "rts_recordings_bytes %d\n", snap.Disk.Recordings)

	b.WriteString("# HELP rts_stream_online Per-path online state (1/0).\n")
	b.WriteString("# TYPE rts_stream_online gauge\n")
	for _, p := range snap.Paths {
		on := 0
		if p.Online {
			on = 1
		}
		fmt.Fprintf(&b, "rts_stream_online{path=%q} %d\n", p.Path, on)
	}

	b.WriteString("# HELP rts_stream_readers Per-path active readers.\n")
	b.WriteString("# TYPE rts_stream_readers gauge\n")
	for _, p := range snap.Paths {
		fmt.Fprintf(&b, "rts_stream_readers{path=%q} %d\n", p.Path, p.Readers)
	}

	b.WriteString("# HELP rts_stream_inbound_bytes_total Per-path cumulative inbound bytes.\n")
	b.WriteString("# TYPE rts_stream_inbound_bytes_total counter\n")
	for _, p := range snap.Paths {
		fmt.Fprintf(&b, "rts_stream_inbound_bytes_total{path=%q} %d\n", p.Path, p.InboundBytes)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}
