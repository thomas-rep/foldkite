// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"foldkite/internal/files"
	"foldkite/internal/identity"
	"foldkite/internal/notices"
	"foldkite/internal/phones"
	"foldkite/internal/store"
)

const (
	maxChunk     = 16 << 20
	chunkTimeout = 60 * time.Second

	// parallelChunks is how many chunks of a file a phone may send at once. A
	// chunk that is early waits this long for the one before it.
	parallelChunks = 2
	turnTimeout    = 10 * time.Second
)

const (
	pathPair = "/v1/pair"
	pathPing = "/v1/ping"
)

type phoneKey struct{}

// phoneOf returns the phone a request comes from. Its ID is empty while a phone
// is only introducing itself.
func phoneOf(r *http.Request) phones.Phone {
	p, _ := r.Context().Value(phoneKey{}).(phones.Phone)
	return p
}

// PhoneHandler is served over TLS to the local network. See docs/protocol.md.
func (s *Server) PhoneHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST "+pathPair, s.pair)
	m.HandleFunc("GET "+pathPing, s.ping)
	m.HandleFunc("POST /v1/unpair", s.unpair)
	m.HandleFunc("POST /v1/known", s.known)
	m.HandleFunc("POST /v1/stored", s.stored)
	m.HandleFunc("POST /v1/begin", s.begin)
	m.HandleFunc("PUT /v1/data/{key}", s.data)
	m.HandleFunc("POST /v1/finish/{key}", s.finish)
	m.HandleFunc("GET /v1/outbox", s.offered)
	m.HandleFunc("GET /v1/outbox/{name}", s.download)
	m.HandleFunc("POST /v1/received", s.received)
	m.HandleFunc("POST /v1/text", s.receiveText)
	m.HandleFunc("GET /v1/texts", s.offeredTexts)
	m.HandleFunc("POST /v1/texts/received", s.receivedTexts)
	return s.inFolder(s.authenticate(m))
}

// authenticate lets paired phones in. A phone that only knows the QR code may
// introduce itself while the code is on the screen, and nothing else.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, paired := s.Phones.Authenticate(token)
		if !paired {
			introducing := r.URL.Path == pathPair || r.URL.Path == pathPing
			if !introducing || !s.pairing.allowed() || !phones.SameSecret(token, s.Identity.Token()) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "auth"})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		s.pairing.connected()
		defer s.Phones.Touch(p.ID) // a slow request is no absence
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), phoneKey{}, p)))
	})
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Name string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	// Or a phone could let in others, which would stay when it is removed.
	if known := phoneOf(r).ID; known != "" && known != in.ID {
		fail(w, phones.ErrInvalid, 0)
		return
	}
	token, err := s.Phones.Pair(in.ID, in.Name)
	if err != nil {
		fail(w, err, 0)
		return
	}
	s.pairing.scanned()
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

func (s *Server) unpair(w http.ResponseWriter, r *http.Request) {
	if err := s.removePhone(phoneOf(r).ID); err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) removePhone(id string) error {
	if err := s.Phones.Remove(id); err != nil {
		return err
	}
	return errors.Join(s.Outbox.Forget(id), s.Texts.Forget(id))
}

// ping is sent every few seconds by the open app. The answer keeps the phone's
// list of addresses and of files waiting for it current, and tells it when to ask
// again which files have arrived.
func (s *Server) ping(w http.ResponseWriter, r *http.Request) {
	free, _ := files.FreeSpace(s.Store.Root())
	waiting, _ := s.Outbox.Waiting(phoneOf(r).ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"id": s.Identity.ID(), "name": s.Identity.Name, "hosts": identity.Hosts(), "free": free, "waiting": waiting,
		"records": s.Store.Session(), "textsWaiting": s.Texts.Count(phoneOf(r).ID),
	})
}

func (s *Server) known(w http.ResponseWriter, r *http.Request) {
	var in struct{ Keys []string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"known": s.Store.Known(in.Keys)})
}

func (s *Server) stored(w http.ResponseWriter, r *http.Request) {
	var in struct{ Keys []string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stored": s.Store.Stored(in.Keys)})
}

func (s *Server) begin(w http.ResponseWriter, r *http.Request) {
	var it store.Item
	if err := readJSON(w, r, &it); err != nil {
		fail(w, err, 0)
		return
	}
	it.From = phoneOf(r).ID
	done, offset, err := s.Store.Begin(it)
	if err != nil {
		fail(w, err, offset)
		return
	}
	if !done {
		s.activity.begin(it, offset)
	} else if renewed, err := s.Store.Renew(it); err != nil {
		fail(w, err, 0)
		return
	} else if renewed {
		s.Notices.Add(notices.Arrival{Name: files.SafeName(it.Name), Folder: it.Folder, File: it.Kind == store.KindFile, From: it.From})
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": done, "offset": offset, "parallel": parallelChunks})
}

func (s *Server) data(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || r.ContentLength > maxChunk {
		fail(w, errMalformed, 0)
		return
	}
	// Receive everything before touching the file: a phone that walked out of
	// range must not block its own next attempt, nor leave half a chunk behind.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(time.Now().Add(chunkTimeout))
	chunk, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChunk))
	if err != nil {
		fail(w, errChunk, offset)
		return
	}
	if sum := sha256.Sum256(chunk); hex.EncodeToString(sum[:]) != r.Header.Get("X-Sha256") {
		fail(w, errChunk, offset)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), turnTimeout)
	defer cancel()
	length, err := s.Store.AppendInTurn(ctx, key, offset, chunk)
	if err != nil {
		fail(w, err, length)
		return
	}
	s.activity.progress(key, length, int64(len(chunk)))
	_ = control.SetReadDeadline(time.Time{})
	writeJSON(w, http.StatusOK, map[string]any{"offset": length})
}

func (s *Server) finish(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in struct{ SHA256 string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	arriving, isNew := s.activity.find(key) // not if the phone only repeats the request
	s.activity.touch()                      // reading back a long video takes a while
	record, err := s.Store.Finish(key, in.SHA256)
	if err != nil {
		fail(w, err, 0)
		return
	}
	s.activity.finish(key)
	if isNew && !arriving.Auto {
		s.Notices.Add(notices.Arrival{Name: arriving.Name, Folder: arriving.Folder, File: arriving.File, From: arriving.From})
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": record.Path})
}

func (s *Server) offered(w http.ResponseWriter, r *http.Request) {
	list, err := s.Outbox.WaitingWithHashes(phoneOf(r).ID)
	if err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": list})
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	phone, name := phoneOf(r).ID, r.PathValue("name")
	f, info, err := s.Outbox.Read(phone, name)
	if err != nil {
		fail(w, err, 0)
		return
	}
	defer f.Close()
	s.activity.touch()
	defer s.activity.touch()
	var from, to int64
	if n, _ := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); n == 2 {
		defer s.Outbox.Progress(phone, name, min(to, info.Size()-1)+1)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", info.ModTime(), f) // handles Range, so downloads resume
}

func (s *Server) received(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	if err := s.Outbox.Received(phoneOf(r).ID, in.ID); err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
