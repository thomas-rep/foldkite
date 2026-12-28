// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foldkite/internal/outbox"
	"foldkite/internal/phones"
	"foldkite/internal/store"
)

// folderPatience is how long a change of folder waits for short requests to end.
const folderPatience = 3 * time.Second

var (
	errBusy   = errors.New("a transfer is running")
	errFolder = errors.New("folder cannot be used")
)

// OpenOutbox opens the files for phones that are kept with received files.
func OpenOutbox(received *store.Store, registry *phones.Registry) (*outbox.Outbox, error) {
	return outbox.Open(filepath.Join(received.Root(), store.OutboxFolder), received.WorkFolder(), registry)
}

// Folder returns the folder for received files. The user may change it.
func (s *Server) Folder() string {
	s.folder.RLock()
	defer s.folder.RUnlock()
	return s.Store.Root()
}

// Received returns how many photos and other files have arrived.
func (s *Server) Received() int {
	s.folder.RLock()
	defer s.folder.RUnlock()
	photos, files := s.Store.Counts()
	return photos + files
}

// Close releases the folder.
func (s *Server) Close() error {
	s.folder.RLock()
	defer s.folder.RUnlock()
	return s.Store.Close()
}

// inFolder keeps the folder from being changed while a request is answered.
func (s *Server) inFolder(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.folder.RLock()
		defer s.folder.RUnlock()
		next.ServeHTTP(w, r)
	})
}

// setFolder makes everything that arrives from now on go to another folder.
func (s *Server) setFolder(r *http.Request) error {
	root, err := folderIn(r.FormValue("path"))
	if err != nil {
		return err
	}
	// Waiting for the lock itself would hold up all other requests.
	for deadline := time.Now().Add(folderPatience); !s.folder.TryLock(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			return errBusy
		}
	}
	defer s.folder.Unlock()
	if s.isTransferring() {
		return errBusy
	}
	if isSameFolder(root, s.Store.Root()) {
		return nil
	}
	received, err := s.Store.Continue(root)
	if err != nil {
		log.Printf("folder %s: %v", root, err)
		return fmt.Errorf("%w: %w", errFolder, err)
	}
	sending, err := OpenOutbox(received, s.Phones)
	if err != nil {
		return errors.Join(err, received.Close())
	}
	waiting, err := sending.TakeWaiting(s.Outbox)
	if err != nil {
		log.Printf("folder %s: %v", root, err)
		return errors.Join(err, received.Close())
	}
	if err := s.KeepFolder(root); err != nil {
		return errors.Join(err, waiting.Undo(), received.Close())
	}
	old := s.Store
	s.Store, s.Outbox = received, sending
	log.Printf("folder changed from %s to %s", old.Root(), root)
	// The change is complete. What is left over in the old folder does no harm.
	if err := errors.Join(waiting.Finish(), received.TakeUnfinished(old), old.Close()); err != nil {
		log.Printf("old folder: %v", err)
	}
	return nil
}

// formerFolders lists the folders used earlier, so that the user knows which can go.
func (s *Server) formerFolders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"folders": s.Store.Former()})
}

// removeFormer moves a folder used earlier to the Recycle Bin. What the page says
// about it may be out of date, so it is looked at once more.
func (s *Server) removeFormer(r *http.Request) error {
	path := r.FormValue("path")
	for _, former := range s.Store.Former() {
		if former.Path == path && former.State == store.FormerEmpty {
			return s.Shell.Recycle(path)
		}
	}
	return fmt.Errorf("%w: %q is still needed", errFolder, path)
}

// isTransferring is called with s.folder locked.
func (s *Server) isTransferring() bool {
	uploads, _ := s.activity.current()
	return len(uploads) > 0 || s.Outbox.Active()
}

// folderIn returns the folder to use when the user has chosen dir. Unless it is
// one of ours, a new folder is created in it, so that our folders do not end up
// among the user's own.
func folderIn(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%w: %q is not a full path", errFolder, dir)
	}
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%w: %q is not a folder", errFolder, dir)
	}
	if store.Exists(dir) || strings.EqualFold(filepath.Base(dir), store.HomeFolder) {
		return dir, nil
	}
	return filepath.Join(dir, store.HomeFolder), nil
}

func isSameFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
