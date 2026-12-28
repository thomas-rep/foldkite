// SPDX-License-Identifier: GPL-3.0-only

package updates

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// github answers like GitHub, without a network.
type github struct {
	tag     string // "" means that there is no release
	private bool   // the repository cannot be seen
	offline bool
	asked   []*http.Request
}

func (g *github) RoundTrip(r *http.Request) (*http.Response, error) {
	g.asked = append(g.asked, r)
	if g.offline {
		return nil, errors.New("offline")
	}
	res := &http.Response{StatusCode: http.StatusFound, Header: http.Header{}, Body: http.NoBody, Request: r}
	switch {
	case g.private:
		res.StatusCode, res.Status = http.StatusNotFound, "404 Not Found"
	case g.tag == "":
		res.Header.Set("Location", "https://github.com/thomas-rep/foldkite/releases")
	default:
		res.Header.Set("Location", "https://github.com/thomas-rep/foldkite/releases/tag/"+g.tag)
	}
	return res, nil
}

func open(path string, g *github) *Checker {
	c := Open(path, "1.9.0")
	c.client.Transport = g
	return c
}

func TestNewerVersionIsFound(t *testing.T) {
	for tag, want := range map[string]string{
		"v1.10.0": "1.10.0", "v2.0.0": "2.0.0", "v1.9.1": "1.9.1",
		"v1.9.0": "", "v1.8.9": "", "v0.99.99": "", "": "",
		"v2.0": "", "2.0.0": "", "v2.0.0-beta": "", "v99999999999999999999.0.0": "", "v2.0.0%0A": "",
	} {
		c := open(filepath.Join(t.TempDir(), "updates.json"), &github{tag: tag})
		c.check(t.Context())
		if got := c.Available(); got != want || c.failed {
			t.Errorf("%q: got %q, want %q", tag, got, want)
		}
	}
}

func TestRequestSaysNothingAboutTheUser(t *testing.T) {
	g := &github{tag: "v2.0.0"}
	open(filepath.Join(t.TempDir(), "updates.json"), g).check(t.Context())
	if len(g.asked) != 1 { // the redirect is not followed
		t.Fatal(len(g.asked))
	}
	r := g.asked[0]
	if r.URL.String() != Page || r.Method != http.MethodHead || len(r.Header) != 1 || r.UserAgent() != "Foldkite" {
		t.Fatal(r.Method, r.URL, r.Header)
	}
}

func TestOncePerDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.json")
	synctest.Test(t, func(t *testing.T) {
		run := func(g *github, d time.Duration) *Checker {
			c := open(path, g)
			ctx, stop := context.WithCancel(t.Context())
			go c.Run(ctx)
			time.Sleep(d)
			stop()
			synctest.Wait()
			return c
		}
		g := &github{tag: "v2.0.0"}
		if c := run(g, time.Minute); len(g.asked) != 1 || c.Available() != "2.0.0" {
			t.Fatal("at first:", len(g.asked), c.Available())
		}
		if c := run(g, 12*time.Hour); len(g.asked) != 1 || c.Available() != "2.0.0" {
			t.Fatal("after a restart:", len(g.asked), c.Available())
		}
		run(g, 72*time.Hour)
		if n := len(g.asked); n < 3 || n > 4 {
			t.Fatal("in three days:", n)
		}

		time.Sleep(48 * time.Hour)
		g = &github{offline: true}
		if c := run(g, 150*time.Minute); len(g.asked) != 4 || c.Available() != "2.0.0" {
			t.Fatal("offline:", len(g.asked), c.Available())
		}
		g = &github{private: true}
		if c := run(g, 30*time.Second); len(g.asked) != 1 || !c.failed {
			t.Fatal("not found:", len(g.asked))
		}
	})
}

func TestSwitchedOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.json")
	synctest.Test(t, func(t *testing.T) {
		g := &github{tag: "v2.0.0"}
		c := open(path, g)
		if !c.Enabled() {
			t.Fatal("off at first")
		}
		if err := c.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
		c = open(path, g) // is remembered
		ctx, stop := context.WithCancel(t.Context())
		go c.Run(ctx)
		time.Sleep(72 * time.Hour)
		if c.Enabled() || len(g.asked) != 0 {
			t.Fatal(c.Enabled(), len(g.asked))
		}
		if err := c.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // asks at once
		if len(g.asked) != 1 || c.Available() != "2.0.0" {
			t.Fatal(len(g.asked), c.Available())
		}
		if err := c.SetEnabled(false); err != nil || c.Available() != "" {
			t.Fatal(err, c.Available())
		}
		stop()
		synctest.Wait()
	})
}

func TestStatus(t *testing.T) {
	g := &github{offline: true}
	c := open(filepath.Join(t.TempDir(), "updates.json"), g)
	expect := func(want Status) {
		t.Helper()
		if got := c.Status(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	expect(Unknown)
	c.check(t.Context())
	expect(Failed)
	g.offline = false // and no release yet
	c.check(t.Context())
	expect(Current)
	g.tag = "v2.0.0"
	c.check(t.Context())
	expect(Newer)
	if err := c.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	expect(Unknown)
}

func TestDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.json")
	if err := os.WriteFile(path, []byte(`{"latest":"<b>9"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := open(path, &github{}); !c.Enabled() || c.Available() != "" {
		t.Fatal(c.state)
	}
}
