// SPDX-License-Identifier: GPL-3.0-only

// Package updates finds out whether there is a newer version of the program. It
// only tells the user: nothing is downloaded or installed.
//
// This is the only part of the program that connects to the internet. It asks
// GitHub where the latest release is, once a day, and sends nothing about the
// user, the PC or the version in use.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"sync"
	"time"

	"foldkite/internal/files"
)

// Page is where the user downloads the latest version. GitHub redirects it to
// the page of that release, whose address ends in the version.
const Page = "https://github.com/thomas-rep/foldkite/releases/latest"

const (
	startDelay = 2 * time.Second
	soon       = time.Minute    // after the first failure: when Windows has just started, the network is not ready
	interval   = 24 * time.Hour // between two answers
	retry      = time.Hour      // to look whether it is time, and after more failures
	timeout    = 20 * time.Second
)

// Checker is safe for use by several goroutines.
type Checker struct {
	path    string // where the state is kept
	current string
	client  http.Client
	wake    chan struct{} // the user has switched the check on

	mu     sync.Mutex
	state  state
	failed bool // the last attempt
}

type state struct {
	Off     bool      `json:"off"`
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"` // without the "v"; empty if there is no release
}

// Open reads what an earlier run found out. current is the version in use.
func Open(path, current string) *Checker {
	c := &Checker{path: path, current: current, wake: make(chan struct{}, 1)}
	c.client = http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &c.state)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("%s: %v", path, err)
	}
	return c
}

// Available returns the newer version, or nothing.
func (c *Checker) Available() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Off || !newer(c.state.Latest, c.current) {
		return ""
	}
	return c.state.Latest
}

// Status is what came of the last attempt to look for a new version.
type Status string

// The values of Status, as the window knows them.
const (
	Unknown Status = ""       // not looked yet, or switched off
	Current Status = "latest" // there is nothing newer
	Newer   Status = "newer"
	Failed  Status = "failed"
)

// Status describes the last attempt.
func (c *Checker) Status() Status {
	available := c.Available()
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.state.Off:
		return Unknown
	case available != "":
		return Newer
	case c.failed:
		return Failed
	case c.state.Checked.IsZero():
		return Unknown
	}
	return Current
}

// Version returns the version in use.
func (c *Checker) Version() string { return c.current }

// Enabled reports whether the program may look for new versions.
func (c *Checker) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.state.Off
}

// SetEnabled switches the check on or off and remembers it.
func (c *Checker) SetEnabled(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.state
	next.Off = !on
	if err := files.WriteJSON(c.path, next); err != nil {
		return err
	}
	c.state = next
	if on {
		select {
		case c.wake <- struct{}{}:
		default: // already awake
		}
	}
	return nil
}

// Run looks for new versions until the context ends.
func (c *Checker) Run(ctx context.Context) {
	wait := startDelay
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		case <-time.After(wait):
		}
		wait = retry
		if c.due(time.Now()) && c.check(ctx) {
			wait = soon
		}
	}
}

func (c *Checker) due(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	since := now.Sub(c.state.Checked)
	return !c.state.Off && (since >= interval || since < 0) // negative: the clock was wrong
}

// check asks once. It reports whether this was the first failure in a row.
func (c *Checker) check(ctx context.Context) (firstFailure bool) {
	latest, err := c.latest(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		firstFailure = !c.failed
		if firstFailure { // a PC without internet would fill the log
			log.Printf("look for a new version: %v", err)
		}
		c.failed = true
		return firstFailure
	}
	c.failed = false
	c.state.Checked, c.state.Latest = time.Now(), latest
	if err := files.WriteJSON(c.path, c.state); err != nil {
		log.Printf("%s: %v", c.path, err)
	}
	return false
}

// latest asks GitHub for the latest version. Without a release the answer leads
// to a page that is not a version.
func (c *Checker) latest(ctx context.Context) (string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodHead, Page, nil)
	if err != nil {
		return "", err
	}
	r.Header.Set("User-Agent", "Foldkite") // GitHub wants one; the default names the Go version
	res, err := c.client.Do(r)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	to, err := res.Location()
	if err != nil {
		return "", fmt.Errorf("%s: %s", Page, res.Status)
	}
	version := path.Base(to.Path)
	if _, ok := parse(version); !ok {
		return "", nil
	}
	return version[1:], nil
}

var pattern = regexp.MustCompile(`^v(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

func parse(tag string) (numbers [3]int, ok bool) {
	m := pattern.FindStringSubmatch(tag)
	if m == nil {
		return numbers, false
	}
	for i := range numbers {
		numbers[i], _ = strconv.Atoi(m[i+1])
	}
	return numbers, true
}

// newer compares by number: 1.10.0 comes after 1.9.0.
func newer(version, than string) bool {
	a, okA := parse("v" + version)
	b, okB := parse("v" + than)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
