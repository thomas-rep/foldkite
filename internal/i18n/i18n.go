// SPDX-License-Identifier: GPL-3.0-only

// Package i18n holds every text the user sees, in all languages. The tray menu
// and the window share the same files, one per language, next to this one.
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"foldkite/internal/files"
)

const (
	// Auto follows the language of Windows.
	Auto = "auto"
	// English is used when a language or a text is missing.
	English = "en"
	// Chinese is Simplified Chinese.
	Chinese = "zh-CN"
)

// Languages lists the files in this folder. A new language is added here and in
// matchLanguage.
var Languages = []string{English, Chinese}

// ErrUnknownLanguage means that there are no texts in a language.
var ErrUnknownLanguage = errors.New("unknown language")

//go:embed *.json
var catalogs embed.FS

// Args fills the placeholders of a text: {name} is replaced by Args["name"]. The
// number n also chooses between the singular and the plural.
type Args map[string]any

// Message is a text, with a singular if the language needs one.
type Message struct {
	One   string
	Other string
}

// UnmarshalJSON accepts "text" as well as {"one": "text", "other": "texts"}.
func (m *Message) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &m.Other) == nil {
		return nil
	}
	var forms struct{ One, Other string }
	if err := json.Unmarshal(b, &forms); err != nil {
		return err
	}
	*m = Message(forms)
	return nil
}

// Catalog holds the texts in one language, by key.
type Catalog map[string]Message

func (c Catalog) text(key string, args Args) string {
	m, ok := c[key]
	if !ok {
		return key
	}
	text := m.Other
	if n, isNumber := args["n"].(int); isNumber && n == 1 && m.One != "" {
		text = m.One
	}
	var pairs []string
	for name, value := range args {
		pairs = append(pairs, "{"+name+"}", fmt.Sprint(value))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Raw returns the file with the texts in one language, for the window.
func Raw(language string) ([]byte, error) {
	b, err := catalogs.ReadFile(language + ".json")
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownLanguage, language)
	}
	return b, nil
}

func load(language string) Catalog {
	var c Catalog
	b, err := Raw(language)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		panic(err) // the files are part of the program and covered by tests
	}
	return c
}

var english = load(English)

// Translator finds texts in the language the user chose. It is safe for use by
// several goroutines.
type Translator struct {
	path   string // where the choice is kept
	system string // the language of Windows

	mu       sync.Mutex
	choice   string
	language string
	catalog  Catalog
}

type settings struct {
	Language string `json:"language"`
}

// New reads the user's choice from a file. Without one it follows the system,
// whose languages are given in the order of preference.
func New(path string, system []string) *Translator {
	t := &Translator{path: path, system: matchLanguage(system)}
	var s settings
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Printf("%s: %v", path, err)
		}
	}
	if t.use(s.Language) != nil {
		_ = t.use(Auto)
	}
	return t
}

// matchLanguage picks the first language that is supported.
func matchLanguage(preferred []string) string {
	for _, tag := range preferred {
		primary, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
		switch primary {
		case "zh":
			return Chinese
		case "en":
			return English
		}
	}
	return English
}

func (t *Translator) use(choice string) error {
	language := choice
	if choice == Auto {
		language = t.system
	}
	for _, known := range Languages {
		if known == language {
			t.choice, t.language, t.catalog = choice, language, load(language)
			return nil
		}
	}
	return fmt.Errorf("%w: %q", ErrUnknownLanguage, choice)
}

// Choose changes the language and remembers the choice. Auto follows the system.
func (t *Translator) Choose(choice string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.use(choice); err != nil {
		return err
	}
	return files.WriteJSON(t.path, settings{choice})
}

// Language returns what the user chose, which may be Auto, and the language in use.
func (t *Translator) Language() (choice, language string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.choice, t.language
}

// Text returns a text in the user's language.
func (t *Translator) Text(key string, args Args) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.catalog.text(key, args)
}

// Error is an error with a text for the user. Error returns it in English, for
// the log; Explain returns it in the user's language.
type Error struct {
	Key  string
	Args Args
	Err  error // the cause, may be nil
}

func (e *Error) Error() string { return withCause(english.text(e.Key, e.Args), e.Err) }

func (e *Error) Unwrap() error { return e.Err }

func withCause(text string, cause error) string {
	if cause == nil {
		return text
	}
	return text + " (" + cause.Error() + ")"
}

// Explain describes an error to the user.
func (t *Translator) Explain(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return withCause(t.Text(e.Key, e.Args), e.Err)
	}
	return err.Error()
}
