// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"foldkite/internal/i18n"
	"foldkite/internal/identity"
	"foldkite/internal/notices"
	"foldkite/internal/outbox"
	"foldkite/internal/phones"
	"foldkite/internal/store"
	"foldkite/internal/texts"
	"foldkite/internal/theme"
	"foldkite/internal/updates"
)

const (
	windowHost = "127.0.0.1:53531"
	phoneOne   = "phone-one"
	phoneTwo   = "phone-two"
)

// fakeShell notes what it was asked to open.
type fakeShell struct {
	opened, revealed []string
	autostart        bool
	copied           []string
	kept             string // folder to remember
}

func (s *fakeShell) Open(target string) error       { s.opened = append(s.opened, target); return nil }
func (s *fakeShell) Reveal(path string) error       { s.revealed = append(s.revealed, path); return nil }
func (*fakeShell) Recycle(path string) error        { return os.RemoveAll(path) }
func (s *fakeShell) Copy(paths []string) error      { s.copied = paths; return nil }
func (*fakeShell) Thumbnail(string) ([]byte, error) { return nil, errors.New("no decoder") }
func (s *fakeShell) Autostart() bool                { return s.autostart }
func (s *fakeShell) SetAutostart(on bool) error     { s.autostart = on; return nil }
func (*fakeShell) ShowWindow() error                { return nil }

type fixture struct {
	*Server
	t      *testing.T
	shell  *fakeShell
	phone  http.Handler
	window http.Handler
	token  string // of phoneOne
}

// newFixture returns a server that one phone is paired with.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	settings := t.TempDir()
	id, err := identity.Load(filepath.Join(settings, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	received, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	registry, err := phones.Open(filepath.Join(settings, "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := registry.Pair(phoneOne, "iPhone")
	if err != nil {
		t.Fatal(err)
	}
	sending, err := OpenOutbox(received, registry)
	if err != nil {
		t.Fatal(err)
	}
	shell := &fakeShell{}
	s := New(Options{Identity: id, Store: received, Phones: registry, Outbox: sending,
		Translator: i18n.New(filepath.Join(settings, "settings.json"), nil), Shell: shell,
		PairedMark: filepath.Join(settings, "paired"),
		KeepFolder: func(path string) error { shell.kept = path; return nil },
		Updates:    updates.Open(filepath.Join(settings, "updates.json"), "1.0.0"),
		Theme:      theme.Open(settings),
		Notices:    notices.Open(filepath.Join(settings, "notices.json")),
		Texts:      texts.Open(filepath.Join(settings, "texts.json"))})
	t.Cleanup(func() { s.Close() })
	return &fixture{s, t, shell, s.PhoneHandler(), s.WindowHandler(windowHost), token}
}

func do(h http.Handler, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = windowHost
	for name, value := range header {
		r.Header.Set(name, value)
	}
	if host := header["Host"]; host != "" {
		r.Host = host
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// fromPhone makes a request with the secret of a phone. More headers may follow
// as name and value.
func (f *fixture) fromPhone(token, method, target, body string, more ...string) *httptest.ResponseRecorder {
	header := map[string]string{"Authorization": "Bearer " + token}
	for i := 0; i < len(more); i += 2 {
		header[more[i]] = more[i+1]
	}
	return do(f.phone, method, target, body, header)
}

func (f *fixture) cookie() string { return CookieName + "=" + f.Identity.WindowKey() }

func (f *fixture) get(target string) *httptest.ResponseRecorder {
	return do(f.window, http.MethodGet, target, "", map[string]string{"Cookie": f.cookie()})
}

func (f *fixture) post(target, body string) *httptest.ResponseRecorder {
	return do(f.window, http.MethodPost, target, body,
		map[string]string{"Cookie": f.cookie(), "Origin": "http://" + windowHost})
}

func (f *fixture) state() (st windowState) {
	f.t.Helper()
	f.decode(f.get("/state"), &st)
	return st
}

func (f *fixture) decode(w *httptest.ResponseRecorder, v any) {
	f.t.Helper()
	if w.Code != http.StatusOK {
		f.t.Fatal(w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		f.t.Fatal(err, w.Body)
	}
}

func (f *fixture) want(code int, w *httptest.ResponseRecorder) {
	f.t.Helper()
	if w.Code != code {
		f.t.Fatalf("got %d, want %d: %s", w.Code, code, w.Body)
	}
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func photo(name, content string) store.Item {
	return store.Item{Key: sum(name), Name: name, Size: int64(len(content)), Folder: "2026-12", Kind: store.KindPhoto}
}

func document(name, content string) store.Item {
	return store.Item{Key: sum(name), Name: name, Size: int64(len(content)), Kind: store.KindFile}
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (f *fixture) begin(token string, it store.Item) {
	f.t.Helper()
	f.want(http.StatusOK, f.fromPhone(token, "POST", "/v1/begin", toJSON(it)))
}

func (f *fixture) chunk(token string, it store.Item, offset int, chunk string) *httptest.ResponseRecorder {
	return f.fromPhone(token, "PUT", fmt.Sprintf("/v1/data/%s?offset=%d", it.Key, offset), chunk, "X-Sha256", sum(chunk))
}

func (f *fixture) finish(token string, it store.Item, content string) {
	f.t.Helper()
	f.want(http.StatusOK, f.fromPhone(token, "POST", "/v1/finish/"+it.Key, toJSON(map[string]string{"sha256": sum(content)})))
}

// upload sends a whole file.
func (f *fixture) upload(token string, it store.Item, content string) {
	f.t.Helper()
	f.begin(token, it)
	f.want(http.StatusOK, f.chunk(token, it, 0, content))
	f.finish(token, it, content)
}

func TestPhonesNeedTheirSecret(t *testing.T) {
	f := newFixture(t)
	for _, token := range []string{"", "nope", f.Identity.Token()} {
		f.want(http.StatusUnauthorized, f.fromPhone(token, "GET", "/v1/ping", ""))
	}
	f.want(http.StatusOK, f.fromPhone(f.token, "GET", "/v1/ping", ""))
}

func TestUpload(t *testing.T) {
	f := newFixture(t)
	const content = "hello world"
	it := photo("a.txt", content)
	f.begin(f.token, it)
	f.want(http.StatusOK, f.chunk(f.token, it, 0, content[:5]))

	w := f.chunk(f.token, it, 0, content) // the phone missed the last answer
	f.want(http.StatusConflict, w)
	if !strings.Contains(w.Body.String(), `"offset":5`) {
		t.Fatal(w.Body)
	}
	damaged := f.fromPhone(f.token, "PUT", "/v1/data/"+it.Key+"?offset=5", "WRONG!", "X-Sha256", sum(content[5:]))
	f.want(http.StatusUnprocessableEntity, damaged)
	f.want(http.StatusOK, f.chunk(f.token, it, 5, content[5:]))
	f.finish(f.token, it, content)

	path, _ := f.Store.Path(it.Key)
	if b, err := os.ReadFile(path); err != nil || string(b) != content {
		t.Fatalf("%q, %v", b, err)
	}
	var known struct{ Known []string }
	f.decode(f.fromPhone(f.token, "POST", "/v1/known", toJSON(map[string]any{"keys": []string{it.Key, sum("x")}})), &known)
	if len(known.Known) != 1 {
		t.Fatal(known)
	}
	var stored struct{ Stored map[string]int64 }
	ask := func() {
		stored.Stored = nil
		f.decode(f.fromPhone(f.token, "POST", "/v1/stored", toJSON(map[string]any{"keys": []string{it.Key, sum("x")}})), &stored)
	}
	if ask(); len(stored.Stored) != 1 || stored.Stored[it.Key] != int64(len(content)) {
		t.Fatal(stored)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if ask(); stored.Stored == nil || len(stored.Stored) != 0 {
		t.Fatal("the phone would delete the last copy:", stored)
	}
}

func TestErrorsForPhones(t *testing.T) {
	f := newFixture(t)
	unknown := sum("unknown")
	huge := photo("huge", "")
	huge.Size = 1 << 60
	for _, c := range []struct {
		method, target, body string
		code                 int
		name                 string
	}{
		{"POST", "/v1/begin", "{", 400, "bad"},
		{"POST", "/v1/begin", "{}", 400, "bad"},
		{"POST", "/v1/begin", toJSON(huge), 507, "space"},
		{"PUT", "/v1/data/" + unknown + "?offset=x", "", 400, "bad"},
		{"PUT", "/v1/data/" + unknown + "?offset=0", "x", 422, "chunk"},
		{"POST", "/v1/finish/" + unknown, `{"sha256":"` + unknown + `"}`, 404, "unknown"},
		{"GET", "/v1/outbox/none.pdf", "", 404, "unknown"},
		{"GET", "/v1/outbox/..%2F.partial%2Freceived.jsonl", "", 400, "bad"},
	} {
		w := f.fromPhone(f.token, c.method, c.target, c.body)
		var got struct{ Error string }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != c.code || got.Error != c.name {
			t.Errorf("%s %s: %d %s, want %d %s", c.method, c.target, w.Code, w.Body, c.code, c.name)
		}
	}
}

// A phone that leaves Wi-Fi range never closes its connection.
func TestSilentConnectionDoesNotBlockResume(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(f.phone)
	defer srv.Close()
	content := strings.Repeat("x", 100_000)
	it := photo("a.mov", content)
	f.begin(f.token, it)
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "PUT /v1/data/%s?offset=0 HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\n\r\n%s",
		it.Key, f.token, len(content), content[:40_000])
	time.Sleep(200 * time.Millisecond) // the request is now stuck halfway

	start := time.Now()
	f.upload(f.token, it, content) // fails if half a chunk was kept
	if time.Since(start) > time.Second {
		t.Fatal("blocked for", time.Since(start))
	}
}

// The open app relies on this answer to follow address changes and to offer files.
func TestPing(t *testing.T) {
	f := newFixture(t)
	f.want(http.StatusOK, f.post("/send?name=a.txt&to="+phoneOne, "hello"))
	var ping struct {
		ID, Name string
		Hosts    []string
		Free     int64
		Waiting  []outbox.File
	}
	f.decode(f.fromPhone(f.token, "GET", "/v1/ping", ""), &ping)
	if ping.ID != f.Identity.ID() || len(ping.Hosts) == 0 || ping.Free == 0 || len(ping.Waiting) != 1 || ping.Waiting[0].Size != 5 {
		t.Fatal(ping)
	}
}

func TestDownload(t *testing.T) {
	f := newFixture(t)
	const name = "报告 1%.pdf"
	f.want(http.StatusOK, f.post("/send?name="+url.QueryEscape(name)+"&to="+phoneOne, "hello world"))
	var offered struct{ Files []outbox.File }
	f.decode(f.fromPhone(f.token, "GET", "/v1/outbox", ""), &offered)
	if len(offered.Files) != 1 || offered.Files[0].Name != name || offered.Files[0].SHA256 != sum("hello world") {
		t.Fatal(offered)
	}
	w := f.fromPhone(f.token, "GET", "/v1/outbox/"+url.PathEscape(name), "", "Range", "bytes=6-8")
	if w.Code != http.StatusPartialContent || w.Body.String() != "wor" {
		t.Fatal(w.Code, w.Body)
	}
	if to := f.state().Outbox[0].To[0]; to.State != outbox.Waiting || to.Offset != 9 {
		t.Fatal(to)
	}
	f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/received", toJSON(map[string]string{"id": offered.Files[0].ID})))
	if to := f.state().Outbox[0].To[0]; to.State != outbox.Done {
		t.Fatal(to)
	}
}

// Other websites and other users of the PC must not reach the page's data.
func TestWindowIsProtected(t *testing.T) {
	f := newFixture(t)
	own := "http://" + windowHost
	for _, c := range []struct {
		name, method, target string
		header               map[string]string
	}{
		{"DNS rebinding", "GET", "/state", map[string]string{"Cookie": f.cookie(), "Host": "evil.example:53531"}},
		{"another site", "POST", "/show", map[string]string{"Cookie": f.cookie(), "Origin": "http://evil.example"}},
		{"no origin", "POST", "/show", map[string]string{"Cookie": f.cookie()}},
		{"no key", "POST", "/show", map[string]string{"Origin": own}},
		{"wrong key", "GET", "/state?pairing=1", map[string]string{"Cookie": CookieName + "=wrong"}},
		{"code without key", "GET", "/qr.png", nil},
		{"photo without key", "GET", "/thumb/x", nil},
		{"key in the address only", "GET", "/state?k=" + f.Identity.WindowKey(), nil},
	} {
		if w := do(f.window, c.method, c.target, "", c.header); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", c.name, w.Code)
		}
	}
	if f.pairing.allowed() {
		t.Error("a refused request allowed pairing")
	}
	f.want(http.StatusOK, f.post("/show", ""))
	second := map[string]string{ShowHeader: f.Identity.ShowKey(), "Origin": own} // a second copy of the program
	f.want(http.StatusOK, do(f.window, "POST", ShowPath, "", second))
	f.want(http.StatusForbidden, do(f.window, "GET", "/state", "", second))
	f.want(http.StatusOK, f.get("/qr.png"))
}

func TestPageWithoutKeyHoldsNoSecret(t *testing.T) {
	f := newFixture(t)
	w := do(f.window, "GET", "/", "", nil)
	f.want(http.StatusOK, w)
	if w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String(), f.Identity.Token()) {
		t.Fatal("the page gave a secret away")
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal(w.Header())
	}
	w = do(f.window, "GET", "/?k="+f.Identity.WindowKey(), "", nil)
	if !strings.Contains(w.Header().Get("Set-Cookie"), "HttpOnly; SameSite=Strict") {
		t.Fatal(w.Header())
	}
}

// The window shows files while they arrive, then lists them until they are gone.
func TestStateWhileReceiving(t *testing.T) {
	f := newFixture(t)
	if st := f.state(); st.Paired || len(st.Active) != 0 {
		t.Fatal(st)
	}
	content := strings.Repeat("x", 1000)
	it := photo("IMG_1.HEIC", content)
	f.begin(f.token, it)
	f.want(http.StatusOK, f.chunk(f.token, it, 0, content[:600]))
	st := f.state()
	if !st.Paired || len(st.Active) != 1 || st.Active[0].Offset != 600 || st.Active[0].Name != it.Name || st.Speed == 0 {
		t.Fatal(st)
	}
	f.want(http.StatusOK, f.chunk(f.token, it, 600, content[600:]))
	f.finish(f.token, it, content)
	st = f.state()
	if len(st.Active) != 0 || len(st.Photos) != 1 || st.Photos[0].Kind != "photo" || st.Photos[0].From != phoneOne || st.PhotoCount != 1 {
		t.Fatal(st)
	}
	path, _ := f.Store.Path(it.Key)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if st := f.state(); len(st.Photos) != 0 {
		t.Fatal("a deleted photo is still listed", st)
	}
}

func TestActivityFades(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a activity
		a.begin(photo("a.jpg", "hello"), 0)
		a.progress(sum("a.jpg"), 4, 4)
		if uploads, speed := a.current(); len(uploads) != 1 || speed != 1 {
			t.Fatal(uploads, speed)
		}
		time.Sleep(speedWindow + time.Second)
		if uploads, speed := a.current(); len(uploads) != 1 || speed != 0 {
			t.Fatal(uploads, speed)
		}
		time.Sleep(uploadWindow)
		if uploads, _ := a.current(); len(uploads) != 0 {
			t.Fatal(uploads)
		}
	})
}

func TestViewReceived(t *testing.T) {
	f := newFixture(t)
	for name, want := range map[string]string{"a.jpg": "open", "b.exe": "reveal", "c.pdf": "open", "d.bat": "reveal"} {
		it := photo(name, name)
		f.upload(f.token, it, name)
		var got struct{ Action, Path string }
		f.decode(f.post("/view/"+it.Key+"?resolve=1", ""), &got)
		if got.Action != want || filepath.Base(got.Path) != name {
			t.Fatal(name, got)
		}
		f.want(http.StatusOK, f.post("/view/"+it.Key, ""))
	}
	if len(f.shell.opened) != 2 || len(f.shell.revealed) != 2 {
		t.Fatal(f.shell)
	}
	// Unknown keys must not reach the file system.
	f.want(http.StatusNotFound, f.post("/view/"+sum("unknown"), ""))
	f.want(http.StatusNotFound, f.get("/thumb/"+sum("unknown")))
}

// Files chosen by hand are listed apart from photos and can be managed on the PC.
func TestManageFiles(t *testing.T) {
	f := newFixture(t)
	doc := document("报告.pdf", "report")
	f.upload(f.token, doc, "report")
	f.upload(f.token, photo("a.jpg", "report"), "report")
	st := f.state()
	if len(st.Photos) != 1 || len(st.Files) != 1 || st.Files[0].Path != "Files/报告.pdf" || st.PhotoCount != 1 || st.FileCount != 1 {
		t.Fatal(st)
	}
	f.want(http.StatusOK, f.post("/delete/"+doc.Key, ""))
	f.want(http.StatusNotFound, f.post("/delete/"+doc.Key, ""))
	if st := f.state(); len(st.Files) != 0 || len(st.Photos) != 1 {
		t.Fatal(st)
	}

	f.want(http.StatusOK, f.post("/send?name=a%20b.txt&to="+phoneOne, "hello"))
	for _, target := range []string{"/resend?name=..%2Fx", "/unsend?name=..%2Fx", "/resend?name="} {
		f.want(http.StatusBadRequest, f.post(target, ""))
	}
	f.want(http.StatusConflict, f.post("/resend?name=a%20b.txt&to=nobody", ""))
	f.want(http.StatusOK, f.post("/unsend?name=a%20b.txt", ""))
	if st := f.state(); len(st.Outbox) != 0 {
		t.Fatal(st.Outbox)
	}
}

func TestOlderPhotosAndForwarding(t *testing.T) {
	f := newFixture(t)
	first, second := photo("first.jpg", "one"), photo("second.jpg", "two")
	f.upload(f.token, first, "one")
	f.upload(f.token, second, "two")
	if st := f.state(); len(st.Photos) != 2 || st.Older != 0 {
		t.Fatal(st)
	}
	var page struct {
		Photos []receivedFile
		Older  int
	}
	f.decode(f.get("/photos?before=1"), &page)
	if len(page.Photos) != 1 || page.Photos[0].Key != first.Key || page.Photos[0].Kind != "photo" || page.Older != 0 {
		t.Fatal(page)
	}
	f.want(http.StatusBadRequest, f.get("/photos?before=x"))

	f.want(http.StatusOK, f.post("/forward/"+first.Key+"?to="+phoneOne, ""))
	f.want(http.StatusConflict, f.post("/forward/"+first.Key+"?to=nobody", ""))
	f.want(http.StatusNotFound, f.post("/forward/"+sum("unknown")+"?to="+phoneOne, ""))
	if st := f.state(); len(st.Outbox) != 1 || st.Outbox[0].Name != "first.jpg" || st.Outbox[0].Size != 3 || len(st.Photos) != 2 {
		t.Fatal(st)
	}
	f.want(http.StatusOK, f.post("/delete/"+first.Key, ""))
	f.decode(f.get("/photos?before=1"), &page)
	if len(page.Photos) != 0 {
		t.Fatal(page)
	}
}

func TestPhotosInTheOrderTaken(t *testing.T) {
	f := newFixture(t)
	late, early := photo("late.jpg", "one"), photo("early.jpg", "two")
	late.Created, early.Created = 1_700_000_000_000, 1_500_000_000_000
	f.upload(f.token, late, "one")
	f.upload(f.token, early, "two")
	if st := f.state(); st.Photos[0].Key != early.Key || st.Photos[0].Taken != early.Created {
		t.Fatal(st.Photos)
	}
	var page struct {
		Photos []receivedFile
		Next   string
	}
	f.decode(f.get("/photos?by=taken&before="), &page)
	if len(page.Photos) != 2 || page.Photos[0].Key != late.Key || page.Photos[1].Taken != early.Created || page.Next != "" {
		t.Fatal(page)
	}
	f.want(http.StatusBadRequest, f.get("/photos?by=taken&before=x"))
}

func TestCopyAndDrag(t *testing.T) {
	f := newFixture(t)
	one, two := photo("one.jpg", "one"), photo("two.jpg", "two")
	f.upload(f.token, one, "one")
	f.upload(f.token, two, "two")
	keys := func(keys ...string) string { b, _ := json.Marshal(keys); return string(b) }
	var got struct {
		Count int
		Paths []string
	}
	f.decode(f.post("/copy", keys(two.Key, one.Key, sum("unknown"))), &got)
	if got.Count != 2 || len(f.shell.copied) != 2 || filepath.Base(f.shell.copied[0]) != "two.jpg" {
		t.Fatal(got, f.shell.copied)
	}
	f.want(http.StatusOK, f.post("/delete/"+two.Key, ""))
	f.decode(f.post("/paths", keys(one.Key, two.Key)), &got)
	if len(got.Paths) != 1 || !filepath.IsAbs(got.Paths[0]) || filepath.Base(got.Paths[0]) != "one.jpg" {
		t.Fatal(got)
	}
	f.want(http.StatusNotFound, f.post("/copy", keys(two.Key)))
	f.want(http.StatusBadRequest, f.post("/copy", "x"))

	f.want(http.StatusOK, f.post("/send?name=notes.zip&to="+phoneOne, "hello"))
	f.decode(f.post("/paths?sent=1", keys("notes.zip", "../Photos/2026-12/one.jpg", "none.zip")), &got)
	if len(got.Paths) != 1 || filepath.Base(got.Paths[0]) != "notes.zip" {
		t.Fatal(got)
	}
}

func TestSettings(t *testing.T) {
	f := newFixture(t)
	f.want(http.StatusOK, f.post("/autostart?on=1", ""))
	f.want(http.StatusOK, f.post("/language?choice=zh-CN", ""))
	f.want(http.StatusBadRequest, f.post("/language?choice=xx", ""))
	if st := f.state(); !st.Autostart || st.Language != i18n.Chinese || st.Choice != i18n.Chinese {
		t.Fatal(st)
	}
	var texts struct {
		Language string
		Messages map[string]any
	}
	f.decode(f.get("/messages.json"), &texts)
	if texts.Language != i18n.Chinese || texts.Messages["today"] != "今天" {
		t.Fatal(texts)
	}
}

func (f *fixture) pair(secret, id string) (code int, token string) {
	w := f.fromPhone(secret, "POST", "/v1/pair", toJSON(map[string]string{"id": id, "name": "iPhone 16 Pro"}))
	var out struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Token
}

func TestPairing(t *testing.T) {
	f := newFixture(t)
	code := f.Identity.Token()
	if c, _ := f.pair(code, phoneTwo); c != http.StatusUnauthorized {
		t.Fatal("an old photo of the QR code must not let anybody in", c)
	}
	f.want(http.StatusOK, f.get("/state?pairing=1"))
	f.want(http.StatusOK, f.fromPhone(code, "GET", "/v1/ping", ""))
	f.want(http.StatusUnauthorized, f.fromPhone(code, "POST", "/v1/known", `{"keys":[]}`)) // the code alone is not enough
	_, token := f.pair(code, phoneTwo)
	if c, again := f.pair(code, phoneTwo); c != http.StatusOK || token == "" || again != token {
		t.Fatal("pairing must be repeatable: its answer may get lost", c)
	}
	st := f.state()
	if len(st.Phones) != 2 || st.Phones[1].Name != "iPhone 16 Pro" || st.Pairings != 2 {
		t.Fatal(st.Phones, st.Pairings)
	}
	f.want(http.StatusOK, f.post("/device/rename?id="+phoneTwo+"&name="+url.QueryEscape("小明"), ""))
	if st := f.state(); st.Phones[1].Name != "小明" {
		t.Fatal(st.Phones)
	}
}

func TestPairingEndsByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p pairing
		p.allow()
		time.Sleep(pairingWindow - time.Second)
		if !p.allowed() {
			t.Fatal("ended too early")
		}
		time.Sleep(time.Second)
		if p.allowed() {
			t.Fatal("still allowed")
		}
	})
}

func TestRemovedPhoneIsLockedOut(t *testing.T) {
	f := newFixture(t)
	f.want(http.StatusOK, f.get("/state?pairing=1"))
	code := f.Identity.Token()
	_, token := f.pair(code, phoneTwo)
	f.want(http.StatusOK, f.post("/device/remove?id="+phoneTwo, ""))
	f.want(http.StatusUnauthorized, f.fromPhone(token, "GET", "/v1/ping", ""))
	if c, _ := f.pair(code, phoneTwo); c != http.StatusUnauthorized {
		t.Fatal("it got back in with the code it still knows", c)
	}
	f.want(http.StatusOK, f.fromPhone(f.token, "GET", "/v1/ping", "")) // the other one is not affected

	code = f.Identity.Token()
	f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/unpair", "{}"))
	if len(f.Phones.List()) != 0 || f.Identity.Token() != code {
		t.Fatal("a phone that leaves by itself does not change the code")
	}
}

func TestPhoneCannotAddAnother(t *testing.T) {
	f := newFixture(t)
	if code, _ := f.pair(f.token, "accomplice"); code != http.StatusBadRequest {
		t.Error("a paired phone added another one:", code)
	}
	if code, token := f.pair(f.token, phoneOne); code != http.StatusOK || token != f.token {
		t.Error("a phone may repeat its own pairing:", code)
	}
	if n := len(f.Phones.List()); n != 1 {
		t.Error(n, "phones")
	}
}

func TestNewVersionIsShown(t *testing.T) {
	f := newFixture(t)
	if st := f.state(); !st.Updates || st.Update != "" {
		t.Fatal(st.Updates, st.Update)
	}
	path := filepath.Join(t.TempDir(), "updates.json")
	if err := os.WriteFile(path, []byte(`{"latest":"1.1.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f.Updates = updates.Open(path, "1.0.0")
	if st := f.state(); st.Update != "1.1.0" || st.UpdatePage != updates.Page || st.UpdateNote != updates.Newer || st.Version != "1.0.0" {
		t.Fatal(st.Update, st.UpdatePage)
	}
	if w := f.post("/updates?on=0", ""); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if st := f.state(); st.Updates || st.Update != "" {
		t.Fatal(st.Updates, st.Update)
	}
}

func TestNoticeAboutWhatArrived(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		none := func(why string) {
			t.Helper()
			time.Sleep(time.Minute)
			if title, _, ok := f.Notice(); ok {
				t.Fatal(why, title)
			}
		}
		backup := photo("IMG_1.HEIC", "one")
		backup.Auto = true
		f.upload(f.token, backup, "one")
		none("an automatic backup")

		two, three := photo("IMG_2.HEIC", "two"), photo("IMG_3.HEIC", "three")
		f.upload(f.token, two, "two")
		f.begin(f.token, three)
		time.Sleep(10 * time.Second)
		if _, _, ok := f.Notice(); ok {
			t.Fatal("the next one is on its way")
		}
		f.want(http.StatusOK, f.chunk(f.token, three, 0, "three"))
		f.finish(f.token, three, "three")
		f.finish(f.token, three, "three") // the answer was lost
		time.Sleep(10 * time.Second)
		title, text, ok := f.Notice()
		if !ok || title != "Received 2 photos" || text != "From iPhone\nClick to see it in Foldkite" {
			t.Fatal(ok, title, text)
		}
		none("told twice")

		if st := f.state(); st.Show != "" {
			t.Fatal("nobody clicked:", st.Show)
		}
		if err := f.ShowArrived(); err != nil {
			t.Fatal(err)
		}
		if first, second := f.state().Show, f.state().Show; first != "photos" || second != "" {
			t.Fatal(first, second)
		}

		f.want(http.StatusOK, f.post("/notices?on=0", ""))
		if f.state().Notices {
			t.Fatal("still on")
		}
		f.upload(f.token, photo("IMG_4.HEIC", "four"), "four")
		none("switched off")
	})
}

func TestNoticeTexts(t *testing.T) {
	tr := i18n.New(filepath.Join(t.TempDir(), "settings.json"), []string{"zh-CN"})
	for want, b := range map[string]notices.Batch{
		"收到 12 张照片":         {Photos: 12},
		"收到 1 个视频":          {Videos: 1},
		"收到 3 个照片和视频，2 个文件": {Photos: 2, Videos: 1, Files: []string{"a", "b"}},
	} {
		if got, _ := describe(tr, b, nil); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if _, text := describe(tr, notices.Batch{Files: []string{"合同.pdf"}}, []string{"A", "B"}); text != "合同.pdf\n来自 A，B\n点这里在 Foldkite 中查看" {
		t.Error(text)
	}
}

func TestAwakeDuringTransfers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.fromPhone(f.token, "GET", "/v1/ping", "")
		if f.Working() {
			t.Fatal("only connected")
		}
		f.upload(f.token, photo("a.jpg", "hello"), "hello")
		time.Sleep(time.Minute)
		if !f.Working() {
			t.Fatal("the next file may be on its way")
		}
		time.Sleep(workWindow)
		if f.Working() {
			t.Fatal("still awake")
		}
		f.fromPhone(f.token, "GET", "/v1/ping", "") // is there again
		f.want(http.StatusOK, f.post("/send?name=a.pdf&to="+phoneOne, "file"))
		if f.fromPhone(f.token, "GET", "/v1/outbox/a.pdf", ""); !f.Working() {
			t.Fatal("sending to the phone")
		}
	})
}

func TestTexts(t *testing.T) {
	f := newFixture(t)
	if empty := f.get("/texts").Body.String(); empty != "[]\n" {
		t.Errorf("%q", empty)
	}
	link := toJSON(map[string]string{"id": "text-0001", "text": "https://example.com/?a=1&b=<2>"})
	for range 2 { // the answer was lost
		f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/text", link))
	}
	f.want(http.StatusBadRequest, f.fromPhone(f.token, "POST", "/v1/text", toJSON(map[string]string{"id": "text-0002"})))
	f.want(http.StatusUnauthorized, f.fromPhone(f.Identity.Token(), "POST", "/v1/text", link))
	title, text, ok := f.Notice()
	if !ok || title != "Received 1 text" || strings.Contains(text, "example") {
		t.Error(ok, title, text)
	}
	if err := f.ShowArrived(); err != nil || f.state().Show != "texts" {
		t.Error(err)
	}
	var list []texts.Text
	f.decode(f.get("/texts"), &list)
	if len(list) != 1 || list[0].Text != "https://example.com/?a=1&b=<2>" || list[0].From != phoneOne {
		t.Fatal(list)
	}

	// To a phone that has not been seen since the start.
	f.want(http.StatusConflict, f.post("/text?to=stranger", "hello"))
	f.want(http.StatusBadRequest, f.post("/text?to="+phoneOne, " "))
	f.want(http.StatusBadRequest, f.post("/text?to="+phoneOne, strings.Repeat("a", texts.MaxLength+1)))
	f.want(http.StatusOK, f.post("/text?to="+phoneOne+",stranger", "hello\n世界"))
	var ping struct{ TextsWaiting int }
	f.decode(f.fromPhone(f.token, "GET", "/v1/ping", ""), &ping)
	var offered struct{ Texts []texts.Offer }
	f.decode(f.fromPhone(f.token, "GET", "/v1/texts", ""), &offered)
	if ping.TextsWaiting != 1 || len(offered.Texts) != 1 || offered.Texts[0].Text != "hello\n世界" {
		t.Fatal(ping, offered)
	}
	f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/texts/received", toJSON(map[string]any{"ids": []string{offered.Texts[0].ID}})))
	f.decode(f.get("/texts"), &list)
	if !list[0].To[0].Done || f.state().Texts.Count != 2 {
		t.Error(list)
	}
	f.want(http.StatusOK, f.post("/text/remove/"+list[0].ID, ""))
	f.want(http.StatusNotFound, f.post("/text/remove/"+list[0].ID, ""))

	// Unpairing takes back what is still waiting.
	f.want(http.StatusOK, f.post("/text?to="+phoneOne, "late"))
	f.want(http.StatusOK, f.post("/device/remove?id="+phoneOne, ""))
	var after []texts.Text
	f.decode(f.get("/texts"), &after)
	if len(after) != 2 || len(after[0].To) != 0 {
		t.Error(after)
	}
}

func TestSentAgainIsShownAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		for _, name := range []string{"one.pdf", "two.pdf"} {
			f.upload(f.token, document(name, name), name)
			time.Sleep(time.Second)
		}
		time.Sleep(time.Minute)
		f.Notice()
		before := f.state().Files
		one := document("one.pdf", "one.pdf")
		f.want(http.StatusOK, f.fromPhone(f.token, "POST", "/v1/begin", toJSON(one)))
		after := f.state().Files
		if len(after) != 2 || before[0].Path != "Files/two.pdf" || after[0].Path != "Files/one.pdf" || after[0].At <= before[0].At {
			t.Error(before, after)
		}
		time.Sleep(10 * time.Second)
		if title, text, ok := f.Notice(); !ok || title != "Received 1 file" || !strings.HasPrefix(text, "one.pdf") {
			t.Error(ok, title, text)
		}
	})
}
