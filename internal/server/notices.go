// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"foldkite/internal/i18n"
	"foldkite/internal/notices"
)

// workWindow bridges the time a phone needs to get the next file ready, for
// example a long video that is only in iCloud.
const workWindow = 3 * time.Minute

// Working reports whether files are being transferred in either direction. The PC
// must not fall asleep then.
func (s *Server) Working() bool { return s.activity.movedWithin(workWindow) }

// Notice returns, once, what to tell the user about what has arrived.
func (s *Server) Notice() (title, text string, ok bool) {
	b, ok := s.Notices.Take(s.activity.receiving())
	if !ok {
		return "", "", false
	}
	switch {
	case b.Texts > 0:
		s.page.Store("texts")
	case b.Photos+b.Videos > 0:
		s.page.Store("photos")
	default:
		s.page.Store("files")
	}
	title, text = describe(s.Translator, b, s.phoneNames(b.From))
	return title, text, true
}

func (s *Server) phoneNames(ids []string) (names []string) {
	for _, p := range s.Phones.List() {
		if slices.Contains(ids, p.ID) {
			names = append(names, p.Name)
		}
	}
	return names
}

func describe(t *i18n.Translator, b notices.Batch, from []string) (title, text string) {
	var parts []string
	switch {
	case b.Texts > 0: // these come alone
		parts = append(parts, t.Text("notice.texts", i18n.Args{"n": b.Texts}))
	case b.Photos > 0 && b.Videos > 0:
		parts = append(parts, t.Text("notice.media", i18n.Args{"n": b.Photos + b.Videos}))
	case b.Photos > 0:
		parts = append(parts, t.Text("notice.photos", i18n.Args{"n": b.Photos}))
	case b.Videos > 0:
		parts = append(parts, t.Text("notice.videos", i18n.Args{"n": b.Videos}))
	}
	if n := len(b.Files); n > 0 {
		parts = append(parts, t.Text("notice.files", i18n.Args{"n": n}))
	}
	separator := t.Text("join", nil)
	title = t.Text("notice.title", i18n.Args{"what": strings.Join(parts, separator)})
	if len(b.Files) == 1 && len(parts) == 1 {
		text = b.Files[0] + "\n"
	}
	if len(from) > 0 {
		text += t.Text("notice.from", i18n.Args{"names": strings.Join(from, separator)}) + "\n"
	}
	return title, text + t.Text("notice.open", nil)
}

// ShowArrived opens the window where what the last notice was about is.
func (s *Server) ShowArrived() error {
	page, _ := s.page.Load().(string)
	s.show.Store(page)
	return s.Shell.ShowWindow()
}

// pageToShow returns, once, the page the window should turn to.
func (s *Server) pageToShow() string {
	page, _ := s.show.Swap("").(string)
	return page
}

func (s *Server) setNotices(r *http.Request) error {
	return s.Notices.SetEnabled(r.FormValue("on") == "1")
}
