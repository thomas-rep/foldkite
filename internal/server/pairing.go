// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"log"
	"os"
	"sync"
	"time"
)

// pairingWindow is how long the QR code stays good after it was last on the
// screen. At any other time an old photo of it lets nobody in.
const pairingWindow = 3 * time.Minute

type pairing struct {
	mark string

	mu    sync.Mutex
	until time.Time
	scans int  // grows whenever a phone scans the code, so the window can react
	ever  bool // a phone has connected at some time
}

func openPairing(mark string, ever bool) pairing {
	_, err := os.Stat(mark)
	return pairing{mark: mark, ever: ever || err == nil}
}

// allow is called while the window shows the QR code.
func (p *pairing) allow() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.until = time.Now().Add(pairingWindow)
}

func (p *pairing) allowed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.until)
}

func (p *pairing) scanned() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scans++
}

// connected notes that a paired phone made a request.
func (p *pairing) connected() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ever {
		return
	}
	p.ever = true
	if err := os.WriteFile(p.mark, nil, 0o600); err != nil {
		log.Printf("pairing: %v", err)
	}
}

func (p *pairing) state() (ever bool, scans int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ever, p.scans
}
