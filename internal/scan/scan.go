// Package scan walks the paths declared by a profile and turns them into
// snapshot items, applying include/exclude filters and secret redaction.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/JohnWilson108/appvault/internal/manifest"
	"github.com/JohnWilson108/appvault/internal/vars"
)

// DefaultMaxFileSize is the per-file ceiling used when a source does not set
// max_file_size. Anything larger is almost always cache, not configuration.
const DefaultMaxFileSize int64 = 8 << 20

// Entry is a file selected by a source, before its content is read.
type Entry struct {
	Rel  string // slash-separated path relative to the source root
	Abs  string
	Size int64
}

// Item is a file read into memory for packing.
type Item struct {
	Entry
	SHA256   string
	Redacted bool
	Content  []byte
}

// Evaluate resolves a source to a list of files without reading them.
// The returned notes explain anything that was skipped on purpose.
func Evaluate(src manifest.FileSource) ([]Entry, []string, error) {
	root := vars.Expand(src.From)
	if missing := vars.Unresolved(src.From); len(missing) > 0 {
		return nil, nil, errors.New("unresolved variable %" + missing[0] + "%")
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, err
	}
	maxSize := src.MaxSize
	if maxSize <= 0 {
		maxSize = DefaultMaxFileSize
	}

	var entries []Entry
	var notes []string
	add := func(abs, rel string, size int64) {
		rel = filepath.ToSlash(rel)
		if len(src.Include) > 0 && !manifest.MatchAny(src.Include, rel) {
			return
		}
		if manifest.MatchAny(src.Exclude, rel) {
			return
		}
		if size > maxSize {
			notes = append(notes, "skipped "+rel+" ("+human(size)+" > limit)")
			return
		}
		entries = append(entries, Entry{Rel: rel, Abs: abs, Size: size})
	}

	if !info.IsDir() {
		add(root, filepath.Base(root), info.Size())
		return entries, notes, nil
	}

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Permission problems on a single file must not abort the pack.
			notes = append(notes, "unreadable "+path)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			notes = append(notes, "unreadable "+path)
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		add(path, rel, fi.Size())
		return nil
	})
	if walkErr != nil {
		return nil, notes, walkErr
	}
	return entries, notes, nil
}

// Read evaluates a source and loads every selected file, hashing and
// redacting as needed.
func Read(src manifest.FileSource, patterns []*regexp.Regexp, redact bool) ([]Item, []string, error) {
	entries, notes, err := Evaluate(src)
	if err != nil {
		return nil, notes, err
	}
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		raw, err := os.ReadFile(e.Abs)
		if err != nil {
			notes = append(notes, "unreadable "+e.Rel)
			continue
		}
		item := Item{Entry: e, Content: raw}
		if redact && len(patterns) > 0 {
			if masked, changed := Redact(e.Rel, raw, patterns); changed {
				item.Content = masked
				item.Redacted = true
			}
		}
		item.Entry.Size = int64(len(item.Content))
		sum := sha256.Sum256(item.Content)
		item.SHA256 = hex.EncodeToString(sum[:])
		items = append(items, item)
	}
	return items, notes, nil
}

func human(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	i := -1
	for f >= unit && i < len(units)-1 {
		f /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
