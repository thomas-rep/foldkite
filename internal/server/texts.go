// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"io"
	"net/http"
	"slices"

	"foldkite/internal/outbox"
	"foldkite/internal/texts"
)

// Texts and links. The first three are for phones, the others for the window.

func (s *Server) receiveText(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Text string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	phone := phoneOf(r).ID
	isNew, err := s.Texts.Receive(in.ID, in.Text, phone)
	if err != nil {
		fail(w, err, 0)
		return
	}
	if isNew {
		s.Notices.AddText(phone)
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) offeredTexts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"texts": s.Texts.Waiting(phoneOf(r).ID)})
}

func (s *Server) receivedTexts(w http.ResponseWriter, r *http.Request) {
	var in struct{ IDs []string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err, 0)
		return
	}
	if err := s.Texts.Received(phoneOf(r).ID, in.IDs); err != nil {
		fail(w, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) listTexts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Texts.List())
}

// sendText keeps the text in the body for phones. They need not be online.
func (s *Server) sendText(r *http.Request) error {
	text, err := io.ReadAll(io.LimitReader(r.Body, texts.MaxLength+1))
	if err != nil {
		return errMalformed
	}
	var to []string
	chosen := chosenPhones(r)
	for _, p := range s.Phones.List() {
		if slices.Contains(chosen, p.ID) {
			to = append(to, p.ID)
		}
	}
	if len(to) == 0 {
		return outbox.ErrNoTarget
	}
	return s.Texts.Send(string(text), to)
}

func (s *Server) removeText(r *http.Request) error { return s.Texts.Remove(r.PathValue("id")) }
