// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"rsc.io/qr"

	"foldkite/internal/files"
	"foldkite/internal/i18n"
	"foldkite/internal/identity"
	"foldkite/internal/outbox"
	"foldkite/internal/phones"
	"foldkite/internal/store"
	"foldkite/internal/texts"
	"foldkite/internal/updates"
	"foldkite/internal/web"
)

// CookieName holds the key of the window. See Identity.WindowKey.
const CookieName = "foldkite"

// A second copy of the program asks for the window with ShowPath. It sends
// Identity.ShowKey in ShowHeader.
const (
	ShowPath   = "/show"
	ShowHeader = "X-Foldkite-Show"
)

const qrScale = 6 // pixels per module

// Settings pages of Windows the window offers to open.
const (
	wifiSettings    = "ms-settings:network-wifi"
	hotspotSettings = "ms-settings:network-mobilehotspot"
)

// WindowHandler serves the page shown on the PC itself, on 127.0.0.1 only.
func (s *Server) WindowHandler(host string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /state", s.state)
	m.HandleFunc("GET /messages.json", s.messages)
	m.HandleFunc("GET /qr.png", s.qrCode)
	m.HandleFunc("GET /photos", s.olderPhotos)
	m.HandleFunc("GET /folders", s.formerFolders)
	m.HandleFunc("POST /folder/remove", action(s.removeFormer))
	m.HandleFunc("GET /thumb/{key}", s.thumbnail)
	m.HandleFunc("POST /view/{key}", s.view)
	m.HandleFunc("POST /delete/{key}", action(s.deleteReceived))
	m.HandleFunc("POST /copy", s.copyFiles)
	m.HandleFunc("POST /paths", s.filePaths)
	m.HandleFunc("POST /forward/{key}", action(s.forward))
	m.HandleFunc("POST /device/rename", action(s.renamePhone))
	m.HandleFunc("POST /device/remove", action(s.revokePhone))
	m.HandleFunc("POST /autostart", action(s.setAutostart))
	m.HandleFunc("POST /notices", action(s.setNotices))
	m.HandleFunc("POST /updates", action(s.setUpdates))
	m.HandleFunc("POST /language", action(s.setLanguage))
	m.HandleFunc("POST /theme", action(func(r *http.Request) error { return s.Theme.Choose(r.FormValue("choice")) }))
	m.HandleFunc("POST "+ShowPath, action(func(*http.Request) error { return s.Shell.ShowWindow() }))
	m.HandleFunc("POST /open", action(func(*http.Request) error { return s.Shell.Open(s.Store.Root()) }))
	m.HandleFunc("POST /network", action(s.openNetworkSettings))
	m.HandleFunc("POST /send", action(s.send))
	m.HandleFunc("POST /resend", action(s.resend))
	m.HandleFunc("POST /unsend", action(s.unsend))
	m.HandleFunc("GET /texts", s.listTexts)
	m.HandleFunc("POST /text", action(s.sendText))
	m.HandleFunc("POST /text/remove/{id}", action(s.removeText))
	all := http.NewServeMux()
	all.HandleFunc("POST /folder", action(s.setFolder)) // waits for the others to end
	all.Handle("/", s.inFolder(m))
	return s.protect(host, all)
}

// protect keeps everybody but the window out. The page reveals the pairing
// secret, so other websites must not be able to reach it: the Host check stops
// DNS rebinding, the Origin check stops posts from other sites. The key keeps out
// other users of this PC, who can reach 127.0.0.1 as well.
//
// The page without its data is open. It holds no secret, and it tells a second
// copy of the program that this one is running.
func (s *Server) protect(host string, next http.Handler) http.Handler {
	assets := web.Handler(s.Theme.Choice)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.Method != http.MethodGet && r.Header.Get("Origin") != "http://"+host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", web.ContentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet && web.IsAsset(r.URL.Path) {
			if phones.SameSecret(r.URL.Query().Get("k"), s.Identity.WindowKey()) {
				http.SetCookie(w, &http.Cookie{Name: CookieName, Value: s.Identity.WindowKey(), Path: "/",
					HttpOnly: true, SameSite: http.SameSiteStrictMode})
			}
			assets.ServeHTTP(w, r)
			return
		}
		if !s.hasKey(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hasKey(r *http.Request) bool {
	if c, err := r.Cookie(CookieName); err == nil && phones.SameSecret(c.Value, s.Identity.WindowKey()) {
		return true
	}
	return r.URL.Path == ShowPath && phones.SameSecret(r.Header.Get(ShowHeader), s.Identity.ShowKey())
}

// action answers a request that only succeeds or fails.
func action(run func(*http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := run(r); err != nil {
			fail(w, err, 0)
		}
	}
}

// receivedFile is a received file as the window shows it.
type receivedFile struct {
	store.Record
	Kind  files.Kind `json:"kind"`
	Taken int64      `json:"taken"` // Unix milliseconds
}

// existing leaves out files the user has since moved or deleted.
func (s *Server) existing(records []store.Record) []receivedFile {
	out := []receivedFile{}
	for _, r := range records {
		if file, err := os.Stat(s.Store.PathOf(r)); err == nil {
			taken := r.Taken(file)
			r.Sum = "" // the window has no use for it
			out = append(out, receivedFile{r, files.KindOf(r.Path), taken})
		}
	}
	return out
}

// windowState is everything the window shows. It asks for it every second or two.
type windowState struct {
	Folder     string          `json:"folder"`
	Missing    bool            `json:"folderMissing"` // for example on a drive that is not connected
	Free       int64           `json:"free"`
	Photos     []receivedFile  `json:"photos"` // the latest
	Older      int             `json:"older"`  // where the ones before them start, see olderPhotos
	Files      []receivedFile  `json:"files"`
	PhotoCount int             `json:"photoCount"`
	FileCount  int             `json:"fileCount"`
	Active     []upload        `json:"active"`
	Speed      int64           `json:"speed"`
	Outbox     []outbox.Sent   `json:"outbox"`
	Texts      texts.Summary   `json:"texts"`
	Phones     []phones.Status `json:"phones"`
	Paired     bool            `json:"paired"`
	Pairings   int             `json:"pairings"`
	Code       string          `json:"code"`
	Addresses  []string        `json:"addresses"`
	Autostart  bool            `json:"autostart"`
	Notices    bool            `json:"notices"`    // whether to tell about files that arrive
	Show       string          `json:"show"`       // a page to turn to, once
	Updates    bool            `json:"updates"`    // whether to look for new versions
	Update     string          `json:"update"`     // a newer version, if there is one
	UpdatePage string          `json:"updatePage"` // where to download it
	UpdateNote updates.Status  `json:"updateStatus"`
	Version    string          `json:"version"`        // in use
	Language   string          `json:"language"`       // in use
	Choice     string          `json:"languageChoice"` // "auto" follows Windows
	Theme      string          `json:"theme"`          // "auto", "light" or "dark"
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("pairing") == "1" { // the QR code is on the screen
		s.pairing.allow()
	}
	photos, older := s.Store.RecentPhotos()
	st := windowState{
		Folder: s.Store.Root(),
		Photos: s.existing(photos), Older: older, Files: s.existing(s.Store.RecentFiles()),
		Texts:  s.Texts.Summary(),
		Phones: s.Phones.List(), Code: s.Identity.PairingCode(), Addresses: identity.LocalIPs(),
		Autostart: s.Shell.Autostart(),
		Notices:   s.Notices.Enabled(), Show: s.pageToShow(),
		Updates: s.Updates.Enabled(), Update: s.Updates.Available(), UpdatePage: updates.Page,
		UpdateNote: s.Updates.Status(), Version: s.Updates.Version(), Theme: s.Theme.Choice(),
	}
	if _, err := os.Stat(st.Folder); err != nil {
		st.Missing = true
	}
	st.Free, _ = files.FreeSpace(s.Store.Root())
	st.PhotoCount, st.FileCount = s.Store.Counts()
	st.Active, st.Speed = s.activity.current()
	st.Paired, st.Pairings = s.pairing.state()
	st.Choice, st.Language = s.Translator.Language()
	var err error
	if st.Outbox, err = s.Outbox.List(); err != nil && !st.Missing {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// olderPhotos lists the photos that arrived, or were taken, before those the
// window already has.
func (s *Server) olderPhotos(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("by") == "taken" {
		photos, next, err := s.Store.PhotosTakenBefore(r.FormValue("before"))
		if err != nil {
			fail(w, err, 0)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"photos": s.existing(photos), "next": next})
		return
	}
	position, err := strconv.Atoi(r.FormValue("before"))
	if err != nil {
		fail(w, errMalformed, 0)
		return
	}
	photos, older := s.Store.PhotosBefore(position)
	writeJSON(w, http.StatusOK, map[string]any{"photos": s.existing(photos), "older": older})
}

func (s *Server) messages(w http.ResponseWriter, _ *http.Request) {
	_, language := s.Translator.Language()
	texts, err := i18n.Raw(language)
	if err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"language": language, "messages": json.RawMessage(texts)})
}

func (s *Server) setLanguage(r *http.Request) error {
	return s.Translator.Choose(r.FormValue("choice"))
}

func (s *Server) qrCode(w http.ResponseWriter, _ *http.Request) {
	code, err := qr.Encode(s.Identity.PairingCode(), qr.M)
	if err != nil {
		fail(w, err, 0)
		return
	}
	code.Scale = qrScale
	s.pairing.allow()
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(code.PNG())
}

func (s *Server) thumbnail(w http.ResponseWriter, r *http.Request) {
	path, err := s.receivedPath(r)
	if err != nil {
		fail(w, err, 0)
		return
	}
	b, err := s.Shell.Thumbnail(path)
	if err != nil { // Windows has no decoder for it: the page shows the file type instead
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	_, _ = w.Write(b)
}

// receivedPath finds the file a request is about, as long as it still exists.
func (s *Server) receivedPath(r *http.Request) (string, error) {
	path, ok := s.Store.Path(r.PathValue("key"))
	if !ok {
		return "", store.ErrUnknown
	}
	if _, err := os.Stat(path); err != nil {
		return "", store.ErrUnknown
	}
	return path, nil
}

// view opens a received file, or shows it in its folder if it could do harm.
// With "resolve" it only answers what to do: the window then does it itself, so
// that what it opens comes to the front.
func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	path, err := s.receivedPath(r)
	if err != nil {
		fail(w, err, 0)
		return
	}
	opens := files.OpensDirectly(path) && r.FormValue("reveal") == ""
	if r.FormValue("resolve") != "" {
		name := "reveal"
		if opens {
			name = "open"
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": name, "path": path})
		return
	}
	show := s.Shell.Reveal
	if opens {
		show = s.Shell.Open
	}
	if err := show(path); err != nil {
		fail(w, err, 0)
	}
}

func (s *Server) deleteReceived(r *http.Request) error {
	path, err := s.receivedPath(r)
	if err != nil {
		return err
	}
	if err := s.Shell.Recycle(path); err != nil {
		return err
	}
	s.Store.TidyUp(path)
	return nil
}

// forward sends a received file to phones.
func (s *Server) forward(r *http.Request) error {
	path, err := s.receivedPath(r)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil {
		if err := s.Outbox.CheckSpace(fi.Size()); err != nil {
			return err
		}
	}
	return s.Outbox.Add(filepath.Base(path), f, chosenPhones(r))
}

func (s *Server) renamePhone(r *http.Request) error {
	return s.Phones.Rename(r.FormValue("id"), r.FormValue("name"))
}

// revokePhone also changes the QR code: the phone may still know it and could
// otherwise introduce itself again.
func (s *Server) revokePhone(r *http.Request) error {
	if err := s.Identity.RenewToken(); err != nil {
		return err
	}
	return s.removePhone(r.FormValue("id"))
}

func (s *Server) setAutostart(r *http.Request) error {
	return s.Shell.SetAutostart(r.FormValue("on") == "1")
}

func (s *Server) setUpdates(r *http.Request) error {
	return s.Updates.SetEnabled(r.FormValue("on") == "1")
}

func (s *Server) openNetworkSettings(r *http.Request) error {
	if r.FormValue("page") == "pc" {
		return s.Shell.Open(hotspotSettings)
	}
	return s.Shell.Open(wifiSettings)
}

// chosenPhones reads the comma-separated IDs in "to". The body may be a file, so
// only the address is read.
func chosenPhones(r *http.Request) []string { return strings.Split(r.URL.Query().Get("to"), ",") }

func (s *Server) send(r *http.Request) error {
	if err := s.Outbox.CheckSpace(r.ContentLength); err != nil {
		return err
	}
	return s.Outbox.Add(r.URL.Query().Get("name"), r.Body, chosenPhones(r))
}

func (s *Server) resend(r *http.Request) error {
	return s.Outbox.Send(r.URL.Query().Get("name"), chosenPhones(r))
}

func (s *Server) unsend(r *http.Request) error {
	path, err := s.Outbox.Path(r.URL.Query().Get("name"))
	if err != nil {
		return err
	}
	return s.Shell.Recycle(path)
}
