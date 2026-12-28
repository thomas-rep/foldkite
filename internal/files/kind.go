// SPDX-License-Identifier: GPL-3.0-only

package files

import (
	"path/filepath"
	"strings"
)

// Kind is what a file shows, judged by its extension.
type Kind string

const (
	Photo Kind = "photo"
	Video Kind = "video"
	Other Kind = "file"
)

// KindOf sorts a file by its extension.
func KindOf(name string) Kind {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".heic", ".heif", ".jpg", ".jpeg", ".png", ".gif", ".webp", ".tif", ".tiff", ".bmp", ".avif", ".jxl",
		".dng", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2":
		return Photo
	case ".mov", ".mp4", ".m4v", ".3gp", ".avi", ".mkv", ".mpg", ".mpeg":
		return Video
	}
	return Other
}

// OpensDirectly reports whether a file may be opened with one click. Anything
// that is not known to be harmless, above all programs and scripts, is only
// shown in its folder.
func OpensDirectly(name string) bool {
	if KindOf(name) != Other {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf", ".txt", ".md", ".csv", ".rtf",
		".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx",
		".zip", ".rar", ".7z",
		".mp3", ".m4a", ".wav", ".flac", ".aac":
		return true
	}
	return false
}
