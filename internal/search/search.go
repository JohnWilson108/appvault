// Package search is the built-in replacement for reaching for fd and grep:
// one pass over the snapshot or a directory, matching names and contents with
// line numbers, no external binary and no index to keep in sync.
package search

import (
	"bufio"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Options is what the user typed plus how to interpret it.
type Options struct {
	Query         string   `json:"query"`
	Content       bool     `json:"content"`            // also search inside files
	Regex         bool     `json:"regex"`              // treat Query as a regexp
	CaseSensitive bool     `json:"case_sensitive"`     // default is case-insensitive
	Exts          []string `json:"exts,omitempty"`     // ".json", "yaml" or "json"
	Profiles      bool     `json:"profiles,omitempty"` // include the profile YAML library
	Limit         int      `json:"limit,omitempty"`
	PerFile       int      `json:"per_file,omitempty"`
	MaxFileSize   int64    `json:"max_file_size,omitempty"`
}

// Match is one hit.
type Match struct {
	Kind   string `json:"kind"`   // file | content
	Origin string `json:"origin"` // file | profile
	App    string `json:"app,omitempty"`
	Rel    string `json:"rel"`
	Line   int    `json:"line,omitempty"`
	Text   string `json:"text,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

// Result is a finished search.
type Result struct {
	Query     string  `json:"query"`
	Snapshot  string  `json:"snapshot,omitempty"`
	Matches   int     `json:"matches"`
	Files     int     `json:"files"` // files examined
	Bytes     int64   `json:"bytes"` // bytes examined
	TookMS    int64   `json:"took_ms"`
	Truncated bool    `json:"truncated"`
	Results   []Match `json:"results"`
}

// Searcher accumulates matches across several inputs.
type Searcher struct {
	opts  Options
	re    *regexp.Regexp
	query string
	lower string
	res   Result
	full  bool
	seen  map[string]bool
}

// New compiles the matcher.
func New(o Options) (*Searcher, error) {
	o.Query = strings.TrimSpace(o.Query)
	if o.Limit <= 0 {
		o.Limit = 200
	}
	if o.PerFile <= 0 {
		o.PerFile = 3
	}
	if o.MaxFileSize <= 0 {
		o.MaxFileSize = 8 << 20
	}
	s := &Searcher{opts: o, query: o.Query, lower: strings.ToLower(o.Query), seen: map[string]bool{}}
	s.res = Result{Query: o.Query, Results: []Match{}}
	if o.Regex && o.Query != "" {
		expr := o.Query
		if !o.CaseSensitive {
			expr = "(?i)" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, err
		}
		s.re = re
	}
	return s, nil
}

// Empty reports whether there is nothing to look for.
func (s *Searcher) Empty() bool { return s.query == "" }

func (s *Searcher) nameHit(name string) bool {
	if s.query == "" {
		return false
	}
	if s.re != nil {
		return s.re.MatchString(name)
	}
	if s.opts.CaseSensitive {
		return strings.Contains(name, s.query)
	}
	return strings.Contains(strings.ToLower(name), s.lower)
}

func (s *Searcher) lineHit(line string) (int, int) { // start, end of the match
	if s.re != nil {
		loc := s.re.FindStringIndex(line)
		if loc == nil {
			return -1, -1
		}
		return loc[0], loc[1]
	}
	if s.opts.CaseSensitive {
		i := strings.Index(line, s.query)
		return i, i + len(s.query)
	}
	i := strings.Index(strings.ToLower(line), s.lower)
	if i < 0 {
		return -1, -1
	}
	return i, i + len(s.query)
}

func (s *Searcher) wanted(name string) bool {
	if len(s.opts.Exts) == 0 {
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	for _, want := range s.opts.Exts {
		w := strings.ToLower(strings.TrimSpace(want))
		if w == "" {
			continue
		}
		if !strings.HasPrefix(w, ".") {
			w = "." + w
		}
		if ext == w {
			return true
		}
	}
	return false
}

func (s *Searcher) add(m Match) {
	if s.full {
		s.res.Truncated = true
		return
	}
	key := m.Kind + "|" + m.App + "|" + m.Rel + "|" + itoa(m.Line)
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	s.res.Results = append(s.res.Results, m)
	s.res.Matches++
	if len(s.res.Results) >= s.opts.Limit {
		s.full = true
		s.res.Truncated = true
	}
}

// ScanName records a hit on the file name itself.
func (s *Searcher) ScanName(kind, app, rel string, size int64) {
	if !s.wanted(rel) || !s.nameHit(rel) {
		return
	}
	s.add(Match{Kind: kind, Origin: kind, App: app, Rel: rel, Size: size})
}

// ScanText searches an in-memory document (used for profiles).
func (s *Searcher) ScanText(kind, app, rel, content string) {
	if !s.wanted(rel) {
		return
	}
	s.res.Files++
	s.res.Bytes += int64(len(content))
	s.ScanName(kind, app, rel, int64(len(content)))
	if !s.opts.Content || s.query == "" || s.full {
		return
	}
	s.scanLines(kind, app, rel, strings.Split(content, "\n"))
}

// ScanFile searches a file on disk without loading it whole.
func (s *Searcher) ScanFile(kind, app, rel, abs string) {
	if s.full {
		s.res.Truncated = true
		return
	}
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		return
	}
	if !s.wanted(rel) {
		return
	}
	s.res.Files++
	s.ScanName(kind, app, rel, fi.Size())
	if !s.opts.Content || s.query == "" || s.full || fi.Size() > s.opts.MaxFileSize {
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		return
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if int64(len(lines)) > 400000 {
			break
		}
	}
	if err := sc.Err(); err != nil && err != io.EOF {
		return
	}
	s.res.Bytes += fi.Size()
	s.scanLines(kind, app, rel, lines)
}

func (s *Searcher) scanLines(kind, app, rel string, lines []string) {
	hits := 0
	for i, line := range lines {
		start, _ := s.lineHit(line)
		if start < 0 {
			continue
		}
		s.add(Match{Kind: "content", Origin: kind, App: app, Rel: rel, Line: i + 1, Text: clip(line, start)})
		hits++
		if hits >= s.opts.PerFile || s.full {
			return
		}
	}
}

// Result returns what has been found so far.
func (s *Searcher) Result(since time.Time) Result {
	out := s.res
	out.TookMS = time.Since(since).Milliseconds()
	sort.SliceStable(out.Results, func(i, j int) bool {
		a, b := out.Results[i], out.Results[j]
		if (a.Kind != "content") != (b.Kind != "content") {
			return a.Kind != "content" // name hits first
		}
		if a.App != b.App {
			return a.App < b.App
		}
		return a.Rel < b.Rel
	})
	return out
}

// Walk is a small fd: it visits regular files below root, skipping the noise a
// configuration tree always has, and hands each one to the searcher.
func Walk(root string, s *Searcher, skipDirs ...string) error {
	skip := map[string]bool{}
	for _, d := range skipDirs {
		skip[strings.ToLower(d)] = true
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if path != root && (skip[name] || strings.HasPrefix(name, ".git")) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		s.ScanFile("file", "", filepath.ToSlash(rel), path)
		return nil
	})
}

func clip(line string, at int) string {
	line = strings.TrimRight(line, "\r")
	if len(line) > 200 {
		// Keep the match visible instead of always showing the head.
		start := at - 60
		if start < 0 {
			start = 0
		}
		end := start + 200
		if end > len(line) {
			end = len(line)
			start = end - 200
			if start < 0 {
				start = 0
			}
		}
		prefix := ""
		if start > 0 {
			prefix = "…"
		}
		return prefix + strings.TrimSpace(line[start:end]) + "…"
	}
	return strings.TrimSpace(line)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}
