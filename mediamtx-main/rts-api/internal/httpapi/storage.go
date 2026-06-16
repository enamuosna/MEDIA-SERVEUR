package httpapi

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"syscall"
)

type storageInfo struct {
	Total      uint64 `json:"total"`      // total bytes of the recordings filesystem
	Used       uint64 `json:"used"`       // used bytes
	Free       uint64 `json:"free"`       // bytes available
	Recordings uint64 `json:"recordings"` // bytes used by recordings
	Percent    int    `json:"percent"`    // used / total, 0..100
}

// diskStats computes real-time disk usage of the recordings volume. Shared by
// the DVR storage bar and the supervision/metrics endpoints.
func (s *Server) diskStats() (storageInfo, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(s.cfg.RecordingsDir, &st); err != nil {
		return storageInfo{}, err
	}

	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	used := (st.Blocks - st.Bfree) * bsize

	var recordings uint64
	_ = filepath.WalkDir(s.cfg.RecordingsDir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, e := d.Info(); e == nil {
				recordings += uint64(info.Size())
			}
		}
		return nil
	})

	percent := 0
	if total > 0 {
		percent = int(used * 100 / total)
	}

	return storageInfo{
		Total:      total,
		Used:       used,
		Free:       free,
		Recordings: recordings,
		Percent:    percent,
	}, nil
}

// getStorage reports real-time disk usage of the recordings volume.
func (s *Server) getStorage(w http.ResponseWriter, _ *http.Request) {
	info, err := s.diskStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stockage indisponible: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}
