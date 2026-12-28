// SPDX-License-Identifier: GPL-3.0-only

// Package store receives files from phones and keeps track of what has arrived.
//
// A file grows in the hidden folder ".partial" and gets its real name only after
// its checksum was verified. Whatever is visible outside that folder is complete.
package store

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"foldkite/internal/files"
)

// MaxRecent is how many photos, and how many other files, are listed at once.
const MaxRecent = 240

const (
	abandonedAfter = 30 * 24 * time.Hour
	spareSpace     = 100 << 20 // left free on the disk

	workFolder  = ".partial"
	indexFile   = "received.jsonl"
	photoFolder = "Photos"
	fileFolder  = "Files"
	placesFile  = "places.json"
)

// HomeFolder is what a folder for received files is called. It is created in the
// folder the user chooses.
const HomeFolder = "Foldkite"

// OutboxFolder is next to the received files, so that the user can look into it.
const OutboxFolder = "ToPhone"

// What an Item can be.
const (
	KindPhoto = "photo" // from the photo library, sent in bulk
	KindFile  = "file"  // chosen by hand
)

// Errors a phone can react to.
var (
	ErrOffset   = errors.New("offset mismatch")
	ErrChecksum = errors.New("checksum mismatch")
	ErrUnknown  = errors.New("unknown upload")
	ErrSpace    = errors.New("not enough disk space")
	ErrInvalid  = errors.New("invalid upload")
)

var (
	hashPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	folderPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)
)

// Item describes a file a phone wants to send.
type Item struct {
	Key     string `json:"key"`     // SHA-256 in hex, chosen by the phone, stable across retries
	Name    string `json:"name"`    // original file name
	Size    int64  `json:"size"`    // bytes
	Created int64  `json:"created"` // Unix milliseconds, 0 if unknown
	Folder  string `json:"folder"`  // "2026-12" for photos, empty otherwise
	Kind    string `json:"kind"`    // KindPhoto or KindFile
	Auto    bool   `json:"auto"`    // sent by an automatic backup
	Again   bool   `json:"again"`   // a photo the user picked in another app, see chosen
	From    string `json:"from"`    // ID of the phone, filled in by the server
}

// chosen reports whether the user picked this very file. It is then wanted even if
// it has been here before, unlike photos that are sent in bulk.
func (it Item) chosen() bool { return it.Kind == KindFile || it.Again }

func (it Item) valid() bool {
	return hashPattern.MatchString(it.Key) && it.Size >= 0 && it.Name != "" &&
		(it.Folder == "" || folderPattern.MatchString(it.Folder))
}

// Record describes a received file.
type Record struct {
	Key  string `json:"key"`
	Path string `json:"path"` // below the root, with forward slashes
	Size int64  `json:"size"`
	At   int64  `json:"at"` // Unix milliseconds
	From string `json:"from,omitempty"`
	// Created is when it was taken or last changed, 0 if unknown. See Taken.
	Created int64 `json:"created,omitempty"`
	// Root is the folder it was put in, if the user has chosen another one since.
	Root string `json:"root,omitempty"`
	// Sum is its SHA-256 in hex. Records of early versions do not have it.
	Sum string `json:"sum,omitempty"`
}

// isFile tells files chosen by hand from photos sent from the library.
func (r Record) isFile() bool { return strings.HasPrefix(r.Path, fileFolder+"/") }

// Store owns the folder for received files. It is safe for use by several
// goroutines.
//
// The length of a .part file is the only record of an upload's progress, so a
// crash can never make it lie.
type Store struct {
	root    string
	work    string
	session string

	mu        sync.Mutex
	received  map[string]Record
	photos    []arrival         // all of them, oldest first; only ever appended to
	files     []Record          // the latest files chosen by hand, oldest first
	fileCount int               // how many of received are files chosen by hand
	placed    map[string]string // the key of the last file received at each place, see placeKey
	former    []string          // folders used before this one
	reachable reachablePlaces
	taken     takenOrder
	index     *os.File
	uploads   map[string]*upload

	naming sync.Mutex // serialises choosing a free name and renaming onto it, and removing folders
}

// arrival is a photo in the order of receiving. Its Record is in Store.received.
type arrival struct {
	key string
	at  int64
}

// upload lets one goroutine at a time work on an upload.
type upload struct {
	sync.Mutex
	users int           // counted with Store.mu held
	grown chan struct{} // closed and replaced when a chunk has been added
}

// Open prepares a folder and reads what arrived there earlier.
func Open(root string) (*Store, error) {
	s := &Store{root: root, work: filepath.Join(root, workFolder), session: rand.Text(),
		received: map[string]Record{}, placed: map[string]string{}, uploads: map[string]*upload{}}
	if err := os.MkdirAll(s.work, 0o755); err != nil {
		return nil, err
	}
	if err := files.Hide(s.work); err != nil {
		log.Printf("%s: %v", s.work, err)
	}
	s.readPlaces()
	index, err := s.openIndex()
	if err != nil {
		return nil, err
	}
	if err := s.readIndex(index); err != nil {
		index.Close()
		return nil, err
	}
	s.index = index
	s.removeAbandoned()
	s.removeEmptyMonths()
	return s, nil
}

func (s *Store) openIndex() (*os.File, error) {
	return os.OpenFile(filepath.Join(s.work, indexFile), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
}

func (s *Store) readIndex(index io.ReadWriter) error {
	r := bufio.NewReader(index)
	last := byte('\n')
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			last = line[len(line)-1]
			var rec Record
			if json.Unmarshal(line, &rec) == nil && rec.Key != "" && filepath.IsLocal(filepath.FromSlash(rec.Path)) {
				s.remember(rec)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if last != '\n' { // a crash cut the last line short; keep it from swallowing the next one
		_, err := index.Write([]byte{'\n'})
		return err
	}
	return nil
}

// removeAbandoned frees the space of uploads nobody has continued for a month.
func (s *Store) removeAbandoned() {
	entries, _ := os.ReadDir(s.work)
	for _, e := range entries {
		key, isItem := strings.CutSuffix(e.Name(), ".json")
		if !isItem || !hashPattern.MatchString(key) {
			continue
		}
		// Written again every time the phone takes the upload up.
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > abandonedAfter {
			_ = os.Remove(s.partPath(key))
			_ = os.Remove(s.itemPath(key))
		}
	}
}

// Close releases the index. No other method may be called afterwards.
func (s *Store) Close() error { return s.index.Close() }

// Root is the folder that holds everything received.
func (s *Store) Root() string { return s.root }

// WorkFolder is hidden and holds unfinished files and the program's own notes.
func (s *Store) WorkFolder() string { return s.work }

// Session is another text every time a folder is opened. It tells a phone that
// what it was told about received files may no longer be right.
func (s *Store) Session() string { return s.session }

// remember is called with s.mu held, or before the store is shared.
func (s *Store) remember(r Record) {
	_, known := s.received[r.Key]
	s.received[r.Key] = r
	s.placed[placeKey(s.rootOf(r), r.Path)] = r.Key
	if r.Root != "" && !slices.Contains(s.former, r.Root) {
		s.former = append(s.former, r.Root)
	}
	if !r.isFile() {
		s.photos = append(s.photos, arrival{r.Key, r.At})
		return
	}
	if !known {
		s.fileCount++
	}
	s.files = append(s.files, r)
	if n := len(s.files); n > 2*MaxRecent {
		s.files = append([]Record(nil), s.files[n-MaxRecent:]...)
	}
}

// Known returns those of the keys that have already been received.
func (s *Store) Known(keys []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := []string{}
	for _, k := range keys {
		if _, ok := s.received[k]; ok {
			known = append(known, k)
		}
	}
	return known
}

// Stored returns the sizes of those of the keys whose file is still where it was
// put and still as long as it was. Known remembers files the user has deleted or
// moved; Stored is for a phone that is about to delete its own copy.
func (s *Store) Stored(keys []string) map[string]int64 {
	stored := map[string]int64{}
	for _, k := range keys {
		r, ok := s.lookUp(k)
		if !ok || s.isReplaced(r) {
			continue
		}
		if fi, err := os.Stat(s.PathOf(r)); err == nil && fi.Mode().IsRegular() && fi.Size() == r.Size {
			stored[k] = r.Size
		}
	}
	return stored
}

// Counts returns how many photos and how many other files have been received.
func (s *Store) Counts() (photos, files int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.received) - s.fileCount, s.fileCount
}

// RecentPhotos returns the photos that arrived last, newest first. The ones
// before them start at the position older, see PhotosBefore.
func (s *Store) RecentPhotos() (list []Record, older int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.photosBefore(len(s.photos))
}

// PhotosBefore returns the photos that arrived before a position, newest first,
// and the position to go on at. That is 0 after the very first photo. Positions
// stay valid for as long as the Store is open.
func (s *Store) PhotosBefore(position int) (list []Record, older int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.photosBefore(min(max(position, 0), len(s.photos)))
}

// photosBefore is called with s.mu held.
func (s *Store) photosBefore(position int) (list []Record, older int) {
	for position > 0 && len(list) < MaxRecent {
		position--
		a := s.photos[position]
		if r := s.received[a.key]; r.At == a.at && !s.isRepeated(r) { // otherwise it was received again later
			list = append(list, r)
		}
	}
	return list, position
}

// isRepeated reports whether another photo has arrived at the same place since. A
// photo that was shared from another app and then sent from the library has two
// keys, but is stored once. It is called with s.mu held.
func (s *Store) isRepeated(r Record) bool {
	last := s.placed[placeKey(s.rootOf(r), r.Path)]
	_, ok := s.received[last]
	return ok && last != r.Key
}

// isReplaced reports whether a file with other content has arrived at the same place
// since, which only happens after this one was deleted or moved.
func (s *Store) isReplaced(r Record) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.received[s.placed[placeKey(s.rootOf(r), r.Path)]]
	return ok && last.Sum != "" && r.Sum != "" && last.Sum != r.Sum
}

// RecentFiles returns the files chosen by hand that arrived last, newest first.
func (s *Store) RecentFiles() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return newestFirst(s.files)
}

// newestFirst lists each file once, although it may have been received again.
func newestFirst(list []Record) []Record {
	seen, out := map[string]bool{}, []Record{}
	for i := len(list) - 1; i >= 0 && len(out) < MaxRecent; i-- {
		if r := list[i]; !seen[r.Key] {
			seen[r.Key] = true
			out = append(out, r)
		}
	}
	return out
}

// Path finds a received file on disk. The user may have moved it since.
func (s *Store) Path(key string) (string, bool) {
	s.mu.Lock()
	r, ok := s.received[key]
	s.mu.Unlock()
	return s.PathOf(r), ok
}

// forgetMissing lets a chosen file be sent again after it was deleted or moved on
// the PC. Photos sent in bulk are not chosen, so those deleted here stay deleted.
func (s *Store) forgetMissing(key string) {
	path, ok := s.Path(key)
	if !ok {
		return
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, known := s.received[key]
	if known && r.isFile() {
		s.fileCount--
	}
	delete(s.received, key)
}

func (s *Store) lookUp(key string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.received[key]
	return r, ok
}

// add writes a received file down before anybody is told about it.
func (s *Store) add(r Record) error {
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	line = append(line, '\n')
	if _, err := s.index.Write(line); err != nil {
		// The disk may have been disconnected for a while. Then only a new handle works.
		index, openErr := s.openIndex()
		if openErr != nil {
			return errors.Join(err, openErr)
		}
		_ = s.index.Close()
		s.index = index
		// The first attempt may have left half a line.
		if _, err := s.index.Write(append([]byte{'\n'}, line...)); err != nil {
			return err
		}
	}
	s.remember(r)
	return nil
}

func (s *Store) partPath(key string) string { return filepath.Join(s.work, key+".part") }
func (s *Store) itemPath(key string) string { return filepath.Join(s.work, key+".json") }

// lock gives the caller an upload for itself until it calls the result.
func (s *Store) lock(key string) (unlock func()) {
	u, done := s.use(key)
	u.Lock()
	return func() {
		u.Unlock()
		done()
	}
}

// use returns an upload, the same one for everybody who works on it. It is
// forgotten when the last of them is done.
func (s *Store) use(key string) (u *upload, done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u = s.uploads[key]
	if u == nil {
		u = &upload{grown: make(chan struct{})}
		s.uploads[key] = u
	}
	u.users++
	return u, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if u.users--; u.users == 0 {
			delete(s.uploads, key)
		}
	}
}
