package httpapi

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

var recNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// safeName guards against path traversal: only a plain file/dir name is allowed.
func safeName(s string) string {
	if s == "" || s == "." || s == ".." || !recNameRe.MatchString(s) {
		return ""
	}
	return s
}

type recFile struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

type recGroup struct {
	Path     string    `json:"path"`
	Reporter string    `json:"reporter"`
	Files    []recFile `json:"files"`
	Total    int64     `json:"total"`
}

// listRecordings lists the recorded files per path, read directly from disk.
func (s *Server) listRecordings(w http.ResponseWriter, r *http.Request) {
	email := map[string]string{}
	if users, err := s.store.List(r.Context()); err == nil {
		for _, u := range users {
			email[u.StreamID] = u.Email
		}
	}

	dirs, err := os.ReadDir(s.cfg.RecordingsDir)
	if err != nil {
		writeJSON(w, http.StatusOK, []recGroup{}) // no recordings yet
		return
	}

	out := make([]recGroup, 0)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		path := d.Name()
		entries, err := os.ReadDir(filepath.Join(s.cfg.RecordingsDir, path))
		if err != nil {
			continue
		}
		files := make([]recFile, 0)
		var total int64
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			files = append(files, recFile{Name: e.Name(), Size: info.Size(), Modified: info.ModTime()})
			total += info.Size()
		}
		if len(files) == 0 {
			continue
		}
		sort.Slice(files, func(i, j int) bool { return files[i].Modified.After(files[j].Modified) })
		out = append(out, recGroup{Path: path, Reporter: email[path], Files: files, Total: total})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	writeJSON(w, http.StatusOK, out)
}

// downloadRecording serves a recording file with range support, so it both
// downloads and plays in the browser. Auth via header or ?token= (works as a link).
func (s *Server) downloadRecording(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeError(w, http.StatusUnauthorized, "jeton d'administration manquant ou invalide")
		return
	}
	path := safeName(r.URL.Query().Get("path"))
	file := safeName(r.URL.Query().Get("file"))
	if path == "" || file == "" {
		writeError(w, http.StatusBadRequest, "paramètres 'path' et 'file' requis")
		return
	}
	f, err := os.Open(filepath.Join(s.cfg.RecordingsDir, path, file))
	if err != nil {
		writeError(w, http.StatusNotFound, "enregistrement introuvable")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "enregistrement introuvable")
		return
	}
	disposition := "inline" // plays in the browser
	if r.URL.Query().Get("dl") == "1" {
		disposition = "attachment" // forces download
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", disposition+`; filename="`+path+"_"+file+`"`)
	http.ServeContent(w, r, file, info.ModTime(), f)
}

// deleteRecordingFile deletes one recording file.
func (s *Server) deleteRecordingFile(w http.ResponseWriter, r *http.Request) {
	path := safeName(r.PathValue("path"))
	file := safeName(r.PathValue("file"))
	if path == "" || file == "" {
		writeError(w, http.StatusBadRequest, "chemin ou fichier invalide")
		return
	}
	if err := os.Remove(filepath.Join(s.cfg.RecordingsDir, path, file)); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "enregistrement introuvable")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Printf("régie: enregistrement supprimé %s/%s", path, file)
	writeJSON(w, http.StatusOK, map[string]string{"status": "supprimé"})
}

// deleteRecordingPath deletes ALL recordings for a path.
func (s *Server) deleteRecordingPath(w http.ResponseWriter, r *http.Request) {
	path := safeName(r.PathValue("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "chemin invalide")
		return
	}
	if err := os.RemoveAll(filepath.Join(s.cfg.RecordingsDir, path)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Printf("régie: tous les enregistrements supprimés pour %s", path)
	writeJSON(w, http.StatusOK, map[string]string{"status": "supprimé"})
}
