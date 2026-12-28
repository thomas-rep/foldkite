// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"foldkite/internal/outbox"
	"foldkite/internal/store"
)

func (f *fixture) chooseFolder(dir string) int {
	f.t.Helper()
	return f.post("/folder?path="+url.QueryEscape(dir), "").Code
}

func TestChangeFolder(t *testing.T) {
	f := newFixture(t)
	first := f.Folder()
	one := photo("IMG_1.HEIC", "one")
	f.upload(f.token, one, "one")

	chosen := t.TempDir()
	if code := f.chooseFolder(chosen); code != http.StatusOK {
		t.Fatal(code)
	}
	want := filepath.Join(chosen, store.HomeFolder)
	st := f.state()
	if st.Folder != want || f.shell.kept != want || st.PhotoCount != 1 || len(st.Photos) != 1 || st.Missing {
		t.Fatal(st, f.shell.kept)
	}
	two := photo("IMG_2.HEIC", "two")
	f.upload(f.token, two, "two")
	if _, err := os.Stat(filepath.Join(want, "Photos", two.Folder, "IMG_2.HEIC")); err != nil {
		t.Fatal(err)
	}
	// Files for phones follow.
	f.want(http.StatusOK, f.post("/send?name=a.txt&to="+phoneOne, "hello"))
	if _, err := os.Stat(filepath.Join(want, store.OutboxFolder, "a.txt")); err != nil {
		t.Fatal(err)
	}
	// What still waits for a phone comes along, but not in the middle of a transfer.
	f.want(http.StatusPartialContent, f.fromPhone(f.token, "GET", "/v1/outbox/a.txt", "", "Range", "bytes=0-1"))
	if code := f.chooseFolder(first); code != http.StatusConflict {
		t.Fatal("changed while a file is on its way:", code)
	}
	f.want(http.StatusOK, f.post("/unsend?name=a.txt", ""))
	f.want(http.StatusOK, f.post("/send?name=b.txt&to="+phoneOne, "later"))
	var offered struct{ Files []outbox.File }
	f.decode(f.fromPhone(f.token, "GET", "/v1/outbox", ""), &offered)
	f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/received", toJSON(map[string]string{"id": "none"}))) // forgets a.txt
	if code := f.chooseFolder(first); code != http.StatusOK {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(want, store.OutboxFolder, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("still in the old folder", err)
	}
	if w := f.fromPhone(f.token, "GET", "/v1/outbox/b.txt", ""); w.Body.String() != "later" {
		t.Fatal(w.Code, w.Body)
	}
	f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/received", toJSON(map[string]string{"id": offered.Files[0].ID})))
	if to := f.state().Outbox[0].To[0]; to.State != outbox.Done {
		t.Fatal(to)
	}
	// One of our folders is used as it is, and choosing the same one is no change.
	for _, dir := range []string{want, first, first} {
		if code := f.chooseFolder(dir); code != http.StatusOK || f.Folder() != dir {
			t.Fatal(code, f.Folder())
		}
	}
	if st := f.state(); st.PhotoCount != 2 || len(st.Photos) != 2 || f.Received() != 2 {
		t.Fatal(st)
	}
}

// A phone that has compared its photos with one folder must learn about another.
func TestPhoneNoticesChangeOfFolder(t *testing.T) {
	f := newFixture(t)
	records := func() string {
		var ping struct{ Records string }
		f.decode(f.fromPhone(f.token, "GET", "/v1/ping", ""), &ping)
		return ping.Records
	}
	before := records()
	it := photo("IMG_1.HEIC", "one")
	f.upload(f.token, it, "one")
	if before == "" || records() != before {
		t.Fatal("changed without a reason")
	}
	f.want(http.StatusOK, f.post("/folder?path="+url.QueryEscape(t.TempDir()), ""))
	if records() == before {
		t.Fatal("the phone does not notice")
	}
}

func TestFolderStaysWhileReceiving(t *testing.T) {
	f := newFixture(t)
	first := f.Folder()
	it := photo("IMG_1.HEIC", "content")
	f.begin(f.token, it)
	if code := f.chooseFolder(t.TempDir()); code != http.StatusConflict {
		t.Fatal(code)
	}
	f.finishUpload(it, "content")

	// A request that is still being answered. The others go on meanwhile.
	body, writer := io.Pipe()
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		r, _ := http.NewRequest(http.MethodPost, "/send?name=a.txt&to="+phoneOne, body)
		r.Host = windowHost
		r.Header.Set("Origin", "http://"+windowHost)
		r.Header.Set("Cookie", f.cookie())
		f.window.ServeHTTP(discard{}, r)
	}()
	_, _ = writer.Write([]byte("x")) // returns once the request is being read
	if code := f.chooseFolder(t.TempDir()); code != http.StatusConflict || f.state().Folder != first {
		t.Fatal(code)
	}
	writer.CloseWithError(io.ErrUnexpectedEOF)
	<-sent
	if code := f.chooseFolder(t.TempDir()); code != http.StatusOK {
		t.Fatal(code)
	}
}

func (f *fixture) finishUpload(it store.Item, content string) {
	f.t.Helper()
	f.want(http.StatusOK, f.chunk(f.token, it, 0, content))
	f.finish(f.token, it, content)
}

type discard struct{}

func (discard) Header() http.Header         { return http.Header{} }
func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) WriteHeader(int)             {}

func TestUnusableFolder(t *testing.T) {
	f := newFixture(t)
	first := f.Folder()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, store.HomeFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", "relative", file, filepath.Join(blocked, "missing"), blocked} {
		if code := f.chooseFolder(dir); code != http.StatusUnprocessableEntity {
			t.Error(dir, code)
		}
	}
	if f.Folder() != first || f.shell.kept != "" {
		t.Fatal(f.Folder())
	}
}

func TestFolderOnADisconnectedDrive(t *testing.T) {
	f := newFixture(t)
	f.upload(f.token, photo("IMG_1.HEIC", "one"), "one")
	if err := f.Store.Close(); err != nil { // Windows does not rename a folder with open files
		t.Fatal(err)
	}
	if err := os.Rename(f.Folder(), f.Folder()+"-away"); err != nil {
		t.Fatal(err)
	}
	if st := f.state(); !st.Missing || st.Outbox == nil || len(st.Photos) != 0 {
		t.Fatal(st)
	}
	if code := f.chooseFolder(t.TempDir()); code != http.StatusOK || f.state().Missing {
		t.Fatal(code)
	}
	if list, err := f.Outbox.List(); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestFormerFolderIsRemovedOnlyWhenEmpty(t *testing.T) {
	f := newFixture(t)
	first := f.Folder()
	f.upload(f.token, photo("IMG_1.HEIC", "one"), "one")
	f.want(http.StatusOK, f.post("/send?name=a.txt&to="+phoneOne, "hello"))
	f.want(http.StatusOK, f.post("/unsend?name=a.txt", ""))
	former := func() string {
		var got struct{ Folders []store.Former }
		f.decode(f.get("/folders"), &got)
		if len(got.Folders) == 0 {
			return ""
		}
		if len(got.Folders) != 1 || got.Folders[0].Path != first {
			t.Fatal(got)
		}
		return string(got.Folders[0].State)
	}
	remove := func(path string) int { return f.post("/folder/remove?path="+url.QueryEscape(path), "").Code }
	if former() != "" || remove(first) == http.StatusOK {
		t.Fatal("the folder in use")
	}
	if code := f.chooseFolder(t.TempDir()); code != http.StatusOK {
		t.Fatal(code)
	}
	if former() != "used" || remove(first) == http.StatusOK {
		t.Fatal(former())
	}
	if err := os.Rename(filepath.Join(first, "Photos"), filepath.Join(f.Folder(), "Photos")); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(first, "my notes.txt")
	if err := os.WriteFile(own, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if former() != "mixed" || remove(first) == http.StatusOK {
		t.Fatal(former())
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if remove(t.TempDir()) == http.StatusOK || remove(f.Folder()) == http.StatusOK {
		t.Fatal("removed another folder")
	}
	if former() != "empty" || remove(first) != http.StatusOK || former() != "" {
		t.Fatal(former())
	}
	if _, err := os.Stat(first); err == nil {
		t.Fatal("still there")
	}
	if st := f.state(); len(st.Photos) != 1 || st.PhotoCount != 1 {
		t.Fatal(st)
	}
}
