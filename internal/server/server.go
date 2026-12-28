// SPDX-License-Identifier: GPL-3.0-only

// Package server connects the phones, the window and the files.
//
// It has two sides. PhoneHandler is reachable from the local network and trusts
// nobody without a secret; see docs/protocol.md. WindowHandler is for the window
// on this PC only.
package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"foldkite/internal/i18n"
	"foldkite/internal/identity"
	"foldkite/internal/notices"
	"foldkite/internal/outbox"
	"foldkite/internal/phones"
	"foldkite/internal/store"
	"foldkite/internal/texts"
	"foldkite/internal/theme"
	"foldkite/internal/updates"
)

const (
	maxJSON     = 4 << 20
	jsonTimeout = 30 * time.Second
)

// Shell is what the server asks Windows to do.
type Shell interface {
	Open(target string) error              // a folder, a file or a settings page
	Reveal(path string) error              // show a file selected in its folder
	Recycle(path string) error             // move a file or folder to the Recycle Bin
	Copy(paths []string) error             // put files on the clipboard
	Thumbnail(path string) ([]byte, error) // as a JPEG
	Autostart() bool
	SetAutostart(on bool) error
	ShowWindow() error
}

// Options are the parts a Server is made of. All are required.
type Options struct {
	Identity   *identity.Identity
	Store      *store.Store
	Phones     *phones.Registry
	Outbox     *outbox.Outbox
	Translator *i18n.Translator
	Shell      Shell
	PairedMark string                  // path of a file that exists once a phone has connected
	KeepFolder func(path string) error // remembers the folder the user chose
	Updates    *updates.Checker
	Notices    *notices.Notices
	Theme      *theme.Theme
	Texts      *texts.Texts
}

// Server is safe for use by several goroutines.
type Server struct {
	Options
	folder   sync.RWMutex // held for writing while Store and Outbox are replaced
	pairing  pairing
	activity activity
	page     atomic.Value // string: where the files of the last notice are
	show     atomic.Value // string: the page the window should turn to
}

// New returns a server for the given parts.
func New(o Options) *Server {
	photos, files := o.Store.Counts()
	return &Server{Options: o, pairing: openPairing(o.PairedMark, photos+files > 0)}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the other side is gone if this fails
}

// readJSON does not wait forever for a phone that has gone away.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(time.Now().Add(jsonTimeout))
	defer control.SetReadDeadline(time.Time{})
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSON)).Decode(v); err != nil {
		return errMalformed
	}
	return nil
}

var (
	errMalformed = errors.New("malformed request")
	errChunk     = errors.New("chunk incomplete or damaged")
)

// problems maps errors to codes that phones and the window can act on.
var problems = []struct {
	err  error
	code int
	name string
}{
	{store.ErrOffset, http.StatusConflict, "offset"},
	{store.ErrChecksum, http.StatusUnprocessableEntity, "checksum"},
	{errChunk, http.StatusUnprocessableEntity, "chunk"},
	{store.ErrUnknown, http.StatusNotFound, "unknown"},
	{outbox.ErrUnknown, http.StatusNotFound, "unknown"},
	{texts.ErrUnknown, http.StatusNotFound, "unknown"},
	{store.ErrSpace, http.StatusInsufficientStorage, "space"},
	{outbox.ErrSpace, http.StatusInsufficientStorage, "space"},
	{errBusy, http.StatusConflict, "busy"},
	{errFolder, http.StatusUnprocessableEntity, "folder"},
	{outbox.ErrNoTarget, http.StatusConflict, "target"},
	{errMalformed, http.StatusBadRequest, "bad"},
	{store.ErrInvalid, http.StatusBadRequest, "bad"},
	{phones.ErrInvalid, http.StatusBadRequest, "bad"},
	{outbox.ErrInvalid, http.StatusBadRequest, "bad"},
	{texts.ErrInvalid, http.StatusBadRequest, "bad"},
	{i18n.ErrUnknownLanguage, http.StatusBadRequest, "bad"},
}

// fail answers with an error. offset is where an upload should continue.
func fail(w http.ResponseWriter, err error, offset int64) {
	code, name := http.StatusInternalServerError, "io"
	for _, p := range problems {
		if errors.Is(err, p.err) {
			code, name = p.code, p.name
			break
		}
	}
	if code == http.StatusInternalServerError {
		log.Printf("error: %v", err)
	}
	writeJSON(w, code, map[string]any{"error": name, "offset": offset, "detail": err.Error()})
}
