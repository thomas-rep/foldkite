// SPDX-License-Identifier: GPL-3.0-only

// Package phones remembers the paired iPhones and which of them are online.
//
// The QR code only lets a phone introduce itself. After that each phone has a
// secret of its own, so that files can be sent to one of them and one can be
// removed without the others noticing.
package phones

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"foldkite/internal/files"
	"foldkite/internal/identity"
)

// OnlineWindow is how long a phone counts as online after a request. The open
// app sends one every four seconds.
const OnlineWindow = 15 * time.Second

const (
	maxNameLength = 30
	defaultName   = "iPhone"
)

// ErrInvalid means that a request names no known phone or is malformed.
var ErrInvalid = errors.New("invalid phone")

// Phone is one paired iPhone.
type Phone struct {
	ID    string `json:"id"` // chosen by the phone, survives pairing again
	Name  string `json:"name"`
	Token string `json:"token"`

	seen time.Time
}

func (p *Phone) online() bool { return time.Since(p.seen) < OnlineWindow }

// Status is what the window shows about a phone.
type Status struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

// Registry is safe for use by several goroutines.
type Registry struct {
	path string

	mu     sync.Mutex
	phones []*Phone
}

// Open reads the phones paired so far.
func Open(path string) (*Registry, error) {
	r := &Registry{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil { // going on would replace the file with an empty list
		return nil, err
	}
	if err := json.Unmarshal(b, &r.phones); err != nil {
		log.Printf("%s: %v; phones have to pair again", path, err)
		r.phones = nil
	}
	return r, nil
}

// find is called with r.mu held.
func (r *Registry) find(id string) *Phone {
	for _, p := range r.phones {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// replace is called with r.mu held.
func (r *Registry) replace(next []*Phone) error {
	if err := files.WriteJSON(r.path, next); err != nil {
		return err
	}
	r.phones = next
	return nil
}

// Pair returns the secret for a phone. Asking again returns the same one,
// because the first answer may have been lost.
func (r *Registry) Pair(id, name string) (token string, err error) {
	if !identity.ValidID(id) {
		return "", ErrInvalid
	}
	if name = cleanName(name); name == "" {
		name = defaultName
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil {
		p.seen = time.Now()
		return p.Token, nil
	}
	p := &Phone{ID: id, Name: r.uniqueName(name), Token: identity.Secret(32), seen: time.Now()}
	if err := r.replace(append(slices.Clone(r.phones), p)); err != nil {
		return "", err
	}
	return p.Token, nil
}

// uniqueName is called with r.mu held.
func (r *Registry) uniqueName(name string) string {
	unique := name
	for n := 2; slices.ContainsFunc(r.phones, func(p *Phone) bool { return p.Name == unique }); n++ {
		unique = fmt.Sprintf("%s (%d)", name, n)
	}
	return unique
}

// Rename changes the name shown on this PC.
func (r *Registry) Rename(id, name string) error {
	name = cleanName(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil || name == "" {
		return ErrInvalid
	}
	old := p.Name
	p.Name = name
	if err := r.replace(r.phones); err != nil {
		p.Name = old
		return err
	}
	return nil
}

// Remove locks a phone out.
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.find(id) == nil {
		return ErrInvalid
	}
	return r.replace(slices.DeleteFunc(slices.Clone(r.phones), func(p *Phone) bool { return p.ID == id }))
}

// Authenticate finds the phone a secret belongs to and notes that it is online.
func (r *Registry) Authenticate(token string) (Phone, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.phones {
		if SameSecret(token, p.Token) {
			p.seen = time.Now()
			return *p, true
		}
	}
	return Phone{}, false
}

// Touch notes that a phone is online.
func (r *Registry) Touch(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil {
		p.seen = time.Now()
	}
}

// LastSeen returns when a phone last made a request, or the zero time.
func (r *Registry) LastSeen(id string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil {
		return p.seen
	}
	return time.Time{}
}

// List returns all phones in the order they were paired.
func (r *Registry) List() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Status, 0, len(r.phones))
	for _, p := range r.phones {
		out = append(out, Status{p.ID, p.Name, p.online()})
	}
	return out
}

// SameSecret compares without revealing by its duration how much was right. An
// empty secret matches nothing.
func SameSecret(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > maxNameLength {
		name = strings.TrimSpace(string(r[:maxNameLength]))
	}
	return name
}
