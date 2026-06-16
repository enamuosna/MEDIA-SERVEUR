package httpapi

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

// retentionInterval is how often the janitor runs once enabled.
const retentionInterval = 1 * time.Hour

// StartRetention launches the recordings janitor if RECORDINGS_RETENTION_DAYS > 0.
// It deletes recordings older than the retention window (disk auto-cleanup), so
// the volume never silently fills up. Disabled by default (0) to avoid surprise
// deletions. Stops when ctx is cancelled.
func (s *Server) StartRetention(ctx context.Context) {
	days := s.cfg.RetentionDays
	if days <= 0 {
		log.Printf("rétention enregistrements: désactivée (RECORDINGS_RETENTION_DAYS=0)")
		return
	}
	log.Printf("rétention enregistrements: active, suppression au-delà de %d jour(s)", days)
	go func() {
		s.purgeOldRecordings(days)
		t := time.NewTicker(retentionInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.purgeOldRecordings(days)
			}
		}
	}()
}

// purgeOldRecordings deletes recording files older than the retention window and
// prunes the directories left empty.
func (s *Server) purgeOldRecordings(days int) {
	root := s.cfg.RecordingsDir
	cutoff := time.Now().AddDate(0, 0, -days)
	var removed int
	var freed int64

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil || info.ModTime().After(cutoff) {
			return nil
		}
		size := info.Size()
		if e := os.Remove(p); e == nil {
			removed++
			freed += size
		}
		return nil
	})

	// Remove now-empty per-path directories (but never the root itself).
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || p == root {
			return nil
		}
		if entries, e := os.ReadDir(p); e == nil && len(entries) == 0 {
			_ = os.Remove(p)
		}
		return nil
	})

	if removed > 0 {
		log.Printf("rétention: %d fichier(s) supprimé(s), %d Mo libérés (> %d j)", removed, freed/(1024*1024), days)
	}
}
