// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"foldkite/internal/desktop"
	"foldkite/internal/i18n"
	"foldkite/internal/server"
)

const (
	name       = "Foldkite"
	version    = "1.0.0" // also in winres.json; a release is tagged with it
	maxLogSize = 1 << 20
)

// defaultPaths returns the folder for received files and the identity file.
func defaultPaths() (folder, config string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	settings, err := os.UserConfigDir()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(home, name), filepath.Join(settings, name, "config.json"), nil
}

// runningCopy is a copy of the program that already holds the window's port.
type runningCopy struct{ host, showKey string }

// takeOver shows the window of the running copy, which is what the user wants
// when starting the program twice. If the port belongs to another program,
// handled is false.
func (c runningCopy) takeOver(background bool) (handled bool, err error) {
	if c.title() != name {
		return false, nil
	}
	if background {
		return true, nil
	}
	desktop.AllowForeground()
	return true, c.show()
}

// title returns the title of the page served on the port, or nothing.
func (c runningCopy) title() string {
	client := &http.Client{Timeout: 3 * time.Second}
	r, err := client.Get("http://" + c.host + "/")
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	_, rest, _ := strings.Cut(string(b), "<title>")
	title, _, _ := strings.Cut(rest, "</title>")
	return title
}

func (c runningCopy) show() error {
	r, err := http.NewRequest(http.MethodPost, "http://"+c.host+server.ShowPath, nil)
	if err != nil {
		return err
	}
	r.Header.Set("Origin", "http://"+c.host)
	r.Header.Set(server.ShowHeader, c.showKey)
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK { // an older version, or started by another user of this PC
		return &i18n.Error{Key: "error.otherCopy", Err: fmt.Errorf("status %d", res.StatusCode)}
	}
	return nil
}

// cappedLog starts over when it is full. The program can run for months, and
// everybody in the network can cause messages.
type cappedLog struct{ *os.File }

func (l cappedLog) Write(b []byte) (int, error) {
	if fi, err := l.Stat(); err == nil && fi.Size() > maxLogSize {
		// By name, because Windows does not cut a file that is open for appending.
		_ = os.Truncate(l.Name(), 0)
	}
	return l.File.Write(b)
}

// logToFile replaces the console window. Crashes are recorded there as well.
func logToFile(path string) {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(cappedLog{f})
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}
