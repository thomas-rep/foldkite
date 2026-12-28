// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecondCopyRecognisesTheFirst(t *testing.T) {
	for title, want := range map[string]bool{name: true, "Another program": false} {
		page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<title>" + title + "</title>"))
		}))
		defer page.Close()
		c := runningCopy{host: strings.TrimPrefix(page.URL, "http://")}
		handled, err := c.takeOver(true)
		if handled != want || err != nil {
			t.Errorf("%s: %v, %v", title, handled, err)
		}
	}
}

func TestLogDoesNotGrowForever(t *testing.T) {
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line := []byte(strings.Repeat("x", 1000))
	for range 3 * maxLogSize / len(line) {
		if _, err := (cappedLog{f}).Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if fi, err := f.Stat(); err != nil || fi.Size() > maxLogSize+int64(len(line)) || fi.Size() == 0 {
		t.Fatal(fi.Size(), err)
	}
}

// Users are told about a new version by comparing these.
func TestVersionIsTheSameEverywhere(t *testing.T) {
	var resource struct {
		Version map[string]map[string]struct {
			Fixed map[string]string
			Info  map[string]map[string]string
		} `json:"RT_VERSION"`
	}
	b, err := os.ReadFile("winres.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &resource); err != nil {
		t.Fatal(err)
	}
	v := resource.Version["#1"]["0409"]
	for _, got := range []string{v.Info["0409"]["FileVersion"], v.Info["0409"]["ProductVersion"],
		strings.TrimSuffix(v.Fixed["file_version"], ".0"), strings.TrimSuffix(v.Fixed["product_version"], ".0")} {
		if got != version {
			t.Errorf("winres.json has version %q, the program %q", got, version)
		}
	}
	for _, arch := range []string{"amd64", "arm64"} {
		b, err := os.ReadFile("rsrc_windows_" + arch + ".syso")
		if err != nil {
			t.Fatal(err)
		}
		// UTF-16, with zeros in between
		text := strings.ReplaceAll(string(b), "\x00", "")
		_, rest, ok := strings.Cut(text, "ProductVersion")
		if !ok || !strings.HasPrefix(rest, version) {
			t.Errorf("%s: make the resource again, see README.md", arch)
		}
	}
	changes, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(changes), "\n## "+version+"\n") {
		t.Errorf("CHANGELOG.md does not mention %s", version)
	}
}
