// SPDX-License-Identifier: GPL-3.0-only

// Package web holds the page shown in the window.
package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// ContentSecurityPolicy lets the page run its own scripts and nothing else,
// should a file name ever find a way to be taken for HTML.
const ContentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

//go:embed static
var embedded embed.FS

var static = func() fs.FS {
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	return sub
}()

// IsAsset reports whether a path belongs to the page itself. These files are the
// same for everybody and hold no secret.
func IsAsset(path string) bool {
	if path == "/" {
		return true
	}
	fi, err := fs.Stat(static, strings.TrimPrefix(path, "/"))
	return err == nil && fi.Mode().IsRegular()
}

const themeMark = `<html lang="en" data-theme="auto">`

// Handler serves the files of the page. theme returns "auto", "light" or "dark";
// it is part of the HTML, or the other colours would flash up first.
func Handler(theme func() string) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			page, err := fs.ReadFile(static, "index.html")
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			mark := strings.Replace(themeMark, "auto", theme(), 1)
			_, _ = w.Write(bytes.Replace(page, []byte(themeMark), []byte(mark), 1))
			return
		}
		if strings.HasSuffix(r.URL.Path, ".js") {
			// Windows may have another type for it in the registry, and then the
			// page would refuse to run its scripts.
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		files.ServeHTTP(w, r)
	})
}
