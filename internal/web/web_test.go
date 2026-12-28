// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(static, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAssets(t *testing.T) {
	for path, wantType := range map[string]string{
		"/": "text/html", "/style.css": "text/css", "/js/main.js": "text/javascript", "/icon.png": "image/png",
	} {
		w := httptest.NewRecorder()
		Handler(func() string { return "auto" }).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if !IsAsset(path) || w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), wantType) {
			t.Errorf("%s: %d %s", path, w.Code, w.Header())
		}
	}
	for _, path := range []string{"/state", "/js", "/js/", "/../web.go", "//", ""} {
		if IsAsset(path) {
			t.Errorf("%q is not part of the page", path)
		}
	}
}

func TestPageStartsInTheChosenTheme(t *testing.T) {
	w := httptest.NewRecorder()
	Handler(func() string { return "dark" }).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Body.String(), `<html lang="en" data-theme="dark">`) {
		t.Error("the page does not know the theme")
	}
}

// The policy forbids code and styles in the HTML; the browser would silently
// ignore them.
func TestPageObeysItsPolicy(t *testing.T) {
	page := read(t, "index.html")
	for _, pattern := range []string{`<style`, `\sstyle=`, `\son[a-z]+=`, `<script[^>]*>[^<]`} {
		if found := regexp.MustCompile(pattern).FindString(page); found != "" {
			t.Errorf("index.html contains %q", found)
		}
	}
}

// Every element the scripts look for by ID exists.
func TestScriptsMatchThePage(t *testing.T) {
	page := read(t, "index.html")
	scripts, err := fs.Glob(static, "js/*.js")
	if err != nil || len(scripts) == 0 {
		t.Fatal(scripts, err)
	}
	for _, script := range scripts {
		for _, m := range regexp.MustCompile(`(?:\$|setText)\("([^"]+)"`).FindAllStringSubmatch(read(t, script), -1) {
			if !strings.Contains(page, `id="`+m[1]+`"`) {
				t.Errorf("%s: there is no element %q", script, m[1])
			}
		}
	}
}
