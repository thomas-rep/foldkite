// SPDX-License-Identifier: GPL-3.0-only

// Package texts keeps the texts and links exchanged with phones.
//
// Unlike a file, a text waits for a phone that is away: it is small, and the
// phone is usually locked while its user is typing on the PC.
package texts

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"foldkite/internal/files"
	"foldkite/internal/identity"
)

const (
	// MaxLength is how many bytes a text may have. Phones know this number too.
	MaxLength = 100_000
	// maxKept and maxTotal limit what is remembered; the oldest go first.
	maxKept  = 200
	maxTotal = 4 << 20
)

var (
	// ErrInvalid means that a text is empty, too long or malformed.
	ErrInvalid = errors.New("invalid text")
	// ErrUnknown means that there is no such text any more.
	ErrUnknown = errors.New("unknown text")
)

// Text is one text or link. It either came from a phone or goes to some.
type Text struct {
	ID   string   `json:"id"`
	Text string   `json:"text"`
	At   int64    `json:"at"`             // Unix milliseconds
	From string   `json:"from,omitempty"` // ID of the phone, empty if it was written here
	To   []Target `json:"to,omitempty"`
}

// Target is a phone a text was sent to.
type Target struct {
	Phone string `json:"phone"`
	Done  bool   `json:"done"`
}

// Offer is what a phone is given.
type Offer struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// Texts is safe for use by several goroutines.
type Texts struct {
	path string

	mu      sync.Mutex
	list    []Text // the oldest first
	version int64
}

// Open reads the texts kept so far.
func Open(path string) *Texts {
	// Starting with the time, the window notices a restart of the program.
	t := &Texts{path: path, version: time.Now().UnixMilli()}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &t.list)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("%s: %v; starting over", path, err)
		t.list = nil
	}
	return t
}

// replace is called with t.mu held.
func (t *Texts) replace(next []Text) error {
	total := 0
	for i, one := range slices.Backward(next) {
		if total += len(one.Text); total > maxTotal || len(next)-i > maxKept {
			next = slices.Clone(next[i+1:])
			break
		}
	}
	if err := files.WriteJSON(t.path, next); err != nil {
		return err
	}
	t.list = next
	t.version++
	return nil
}

func isValid(text string) bool {
	return strings.TrimSpace(text) != "" && len(text) <= MaxLength && utf8.ValidString(text)
}

// Receive stores a text from a phone. Repeating it with the same ID is harmless;
// isNew is false then.
func (t *Texts) Receive(id, text, phone string) (isNew bool, err error) {
	if !identity.ValidID(id) || !isValid(text) {
		return false, ErrInvalid
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if slices.ContainsFunc(t.list, func(one Text) bool { return one.ID == id && one.From == phone }) {
		return false, nil
	}
	// Another phone must not be able to take an ID.
	if slices.ContainsFunc(t.list, func(one Text) bool { return one.ID == id }) {
		return false, ErrInvalid
	}
	return true, t.replace(append(slices.Clone(t.list), Text{ID: id, Text: text, At: time.Now().UnixMilli(), From: phone}))
}

// Send keeps a text for phones to fetch.
func (t *Texts) Send(text string, phones []string) error {
	if !isValid(text) || len(phones) == 0 {
		return ErrInvalid
	}
	one := Text{ID: identity.Secret(16), Text: text, At: time.Now().UnixMilli()}
	for _, phone := range phones {
		one.To = append(one.To, Target{Phone: phone})
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.replace(append(slices.Clone(t.list), one))
}

func isWaitingFor(one Text, phone string) bool {
	return slices.Contains(one.To, Target{Phone: phone})
}

// Count returns how many texts wait for a phone.
func (t *Texts) Count(phone string) (n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, one := range t.list {
		if isWaitingFor(one, phone) {
			n++
		}
	}
	return n
}

// Waiting returns the texts a phone does not have yet, the oldest first.
func (t *Texts) Waiting(phone string) []Offer {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []Offer{}
	for _, one := range t.list {
		if isWaitingFor(one, phone) {
			out = append(out, Offer{one.ID, one.Text, one.At})
		}
	}
	return out
}

// Received notes that a phone has some texts.
func (t *Texts) Received(phone string, ids []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	next, changed := slices.Clone(t.list), false
	for i, one := range next {
		if !slices.Contains(ids, one.ID) || !isWaitingFor(one, phone) {
			continue
		}
		next[i].To = slices.Clone(one.To)
		next[i].To[slices.Index(one.To, Target{Phone: phone})].Done = true
		changed = true
	}
	if !changed {
		return nil
	}
	return t.replace(next)
}

// Remove deletes a text here. A phone that already has it keeps it.
func (t *Texts) Remove(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := slices.IndexFunc(t.list, func(one Text) bool { return one.ID == id })
	if i < 0 {
		return ErrUnknown
	}
	return t.replace(slices.Delete(slices.Clone(t.list), i, i+1))
}

// Forget drops a removed phone from texts it has not received.
func (t *Texts) Forget(phone string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	next, changed := slices.Clone(t.list), false
	for i, one := range next {
		if isWaitingFor(one, phone) {
			next[i].To = slices.DeleteFunc(slices.Clone(one.To), func(to Target) bool { return to.Phone == phone })
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return t.replace(next)
}

// List returns all texts, the latest first.
func (t *Texts) List() []Text {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := append([]Text{}, t.list...) // never nil, which would not be a list in JSON
	slices.Reverse(list)
	return list
}

// Summary is enough for the window to know when to ask for the list again.
type Summary struct {
	Version int64 `json:"version"` // another one after every change
	Count   int   `json:"count"`
	Latest  int64 `json:"latest"` // when the last one from a phone arrived
}

// Summary describes the current list.
func (t *Texts) Summary() Summary {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Summary{Version: t.version, Count: len(t.list)}
	for _, one := range t.list {
		if one.From != "" {
			s.Latest = max(s.Latest, one.At)
		}
	}
	return s
}
