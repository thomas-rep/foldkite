// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"os"

	"foldkite/internal/store"
)

// Received photos are spread over folders by month. Copying and dragging hands any
// selection of them to another program in one go. It works for all other files, too.

// chosenFiles finds the files listed in the body: received ones by their keys or,
// with "sent", files for phones by their names. Files that are gone are left out.
func (s *Server) chosenFiles(w http.ResponseWriter, r *http.Request) ([]string, error) {
	var ids []string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSON)).Decode(&ids); err != nil {
		return nil, errMalformed
	}
	find := s.Store.Path
	if r.URL.Query().Get("sent") != "" {
		find = func(name string) (string, bool) {
			path, err := s.Outbox.Path(name)
			return path, err == nil
		}
	}
	paths := []string{}
	for _, id := range ids {
		path, ok := find(id)
		if !ok {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return nil, store.ErrUnknown
	}
	return paths, nil
}

// copyFiles puts files on the clipboard, as Explorer does.
func (s *Server) copyFiles(w http.ResponseWriter, r *http.Request) {
	paths, err := s.chosenFiles(w, r)
	if err == nil {
		err = s.Shell.Copy(paths)
	}
	if err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(paths)})
}

// filePaths tells the window which files the user drags out of it.
func (s *Server) filePaths(w http.ResponseWriter, r *http.Request) {
	paths, err := s.chosenFiles(w, r)
	if err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paths": paths})
}
