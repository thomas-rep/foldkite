// SPDX-License-Identifier: GPL-3.0-only

package outbox

import (
	"cmp"
	"slices"
	"time"
)

// This file is the side the window sees.

// Sent is a file in the outbox and how far it has got.
type Sent struct {
	Name string   `json:"name"`
	Size int64    `json:"size"`
	At   int64    `json:"at"`  // Unix milliseconds
	Old  bool     `json:"old"` // delivered before phones were told apart
	To   []Target `json:"to"`
}

// Target is a phone a file was sent to.
type Target struct {
	ID     string `json:"id"`
	Name   string `json:"name"` // empty if the phone has been removed
	State  State  `json:"state"`
	Offset int64  `json:"offset"` // bytes fetched so far, while it is on its way
}

// List returns the files in the outbox, the latest first.
func (o *Outbox) List() ([]Sent, error) {
	entries, err := o.entries()
	if err != nil {
		return []Sent{}, err
	}
	names := map[string]string{}
	for _, p := range o.phones.List() {
		names[p.ID] = p.Name
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.expire()
	list := make([]Sent, 0, len(entries))
	for _, e := range entries {
		sent := Sent{Name: e.name, Size: e.info.Size(), At: e.info.ModTime().UnixMilli(), To: []Target{}}
		if p := o.parcels[e.id]; p != nil {
			sent.Old, sent.At = p.Old, max(sent.At, p.At)
			for id, t := range p.To {
				sent.To = append(sent.To, Target{ID: id, Name: names[id], State: t.State, Offset: o.offset(id, e, t)})
			}
		}
		slices.SortFunc(sent.To, func(a, b Target) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
		})
		list = append(list, sent)
	}
	slices.SortStableFunc(list, func(a, b Sent) int { return cmp.Compare(b.At, a.At) })
	return list, nil
}

// offset is called with o.mu held.
func (o *Outbox) offset(phone string, e entry, t *target) int64 {
	d, ok := o.downloads[downloadKey{phone, e.name}]
	if !ok || t.State != Waiting || time.Since(d.at) > progressWindow {
		return 0
	}
	return min(d.offset, e.info.Size())
}
