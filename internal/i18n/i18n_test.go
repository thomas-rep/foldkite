// SPDX-License-Identifier: GPL-3.0-only

package i18n

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

func placeholders(text string) []string {
	found := placeholder.FindAllString(text, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

// A translation is complete if it has the same texts as English with the same
// placeholders.
func TestTranslationsAreComplete(t *testing.T) {
	for _, language := range Languages {
		catalog := load(language)
		for key, message := range catalog {
			if _, ok := english[key]; !ok {
				t.Errorf("%s: %q is not in en.json", language, key)
			}
			if message.Other == "" {
				t.Errorf("%s: %q is empty", language, key)
			}
		}
		for key, message := range english {
			got, want := placeholders(catalog[key].Other), placeholders(message.Other)
			if _, ok := catalog[key]; !ok {
				t.Errorf("%s: %q is missing", language, key)
			} else if !slices.Equal(got, want) {
				t.Errorf("%s: %q has placeholders %v, want %v", language, key, got, want)
			}
		}
	}
}

// Every text used in the program exists, and every text is used.
func TestTextsMatchTheProgram(t *testing.T) {
	quoted := regexp.MustCompile("[\"'`]([a-z][A-Za-z]*(?:\\.[A-Za-z0-9]+)?)[\"'`]")
	required := []*regexp.Regexp{
		regexp.MustCompile(`data-i18n(?:-[a-z-]+)?="([^"]+)"`),
		regexp.MustCompile(`\bt\("([^"]+)"[,)]`),
		regexp.MustCompile(`(?:\.Text\(|Key: )"([^"]+)"`),
	}
	used := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, _ fs.DirEntry, err error) error {
		ext := filepath.Ext(path)
		if err != nil || !slices.Contains([]string{".go", ".js", ".html"}, ext) || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range quoted.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
		for _, pattern := range required {
			for _, m := range pattern.FindAllStringSubmatch(string(b), -1) {
				if _, ok := english[m[1]]; !ok {
					t.Errorf("%s: there is no text %q", path, m[1])
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range slices.Sorted(maps.Keys(english)) {
		// The names of kinds are put together from the list in files.js.
		if !used[key] && !used[strings.TrimPrefix(key, "kind.")] {
			t.Errorf("the text %q is not used", key)
		}
	}
}

func TestText(t *testing.T) {
	c := Catalog{"files": {One: "{n} file from {name}", Other: "{n} files from {name}"}}
	for n, want := range map[int]string{1: "1 file from {n}", 2: "2 files from {n}"} {
		if got := c.text("files", Args{"n": n, "name": "{n}"}); got != want { // names are not placeholders
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := c.text("missing", nil); got != "missing" {
		t.Error(got)
	}
}

func TestLanguageOfWindows(t *testing.T) {
	for want, systems := range map[string][][]string{
		Chinese: {{"zh-CN"}, {"zh-Hans-CN", "en-US"}, {"fr-FR", "zh-TW"}, {"zh_CN.UTF-8"}},
		English: {{"en-US", "zh-CN"}, {"fr-FR"}, {""}, nil},
	} {
		for _, system := range systems {
			if got := matchLanguage(system); got != want {
				t.Errorf("%v: got %s, want %s", system, got, want)
			}
		}
	}
}

func TestChoiceIsRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	tr := New(path, []string{"zh-CN"})
	if choice, language := tr.Language(); choice != Auto || language != Chinese {
		t.Fatal(choice, language)
	}
	if err := tr.Choose(English); err != nil {
		t.Fatal(err)
	}
	tr = New(path, []string{"zh-CN"})
	if choice, language := tr.Language(); choice != English || language != English {
		t.Fatal(choice, language)
	}
	if err := tr.Choose("../en"); !errors.Is(err, ErrUnknownLanguage) {
		t.Fatal(err)
	}
	if err := tr.Choose(Auto); err != nil {
		t.Fatal(err)
	}
	if _, language := tr.Language(); language != Chinese {
		t.Fatal(language)
	}
}

func TestExplain(t *testing.T) {
	tr := New(filepath.Join(t.TempDir(), "settings.json"), []string{"zh-CN"})
	err := &Error{Key: "error.port", Args: Args{"port": 53530}, Err: errors.New("in use")}
	if got := tr.Explain(err); !strings.Contains(got, "53530") || !strings.HasSuffix(got, "(in use)") || got == err.Error() {
		t.Fatal(got)
	}
	if got := tr.Explain(errors.New("plain")); got != "plain" {
		t.Fatal(got)
	}
}
