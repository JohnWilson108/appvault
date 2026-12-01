package sources

import (
	"strings"
	"unicode"
)

// parseWinget reads the table printed by `winget list`. The output is a fixed
// layout, not a machine format: columns are separated by padding whose width
// depends on the widest cell, and Chinese names count as two columns, so cells
// have to be sliced by display width rather than by byte offset.
func parseWinget(out string) []App {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")

	dash := -1
	for i, line := range lines {
		if isDashLine(line) {
			dash = i
			break
		}
	}
	if dash < 1 {
		return nil
	}

	// winget prints one long rule under the header, not a dashed grid, so the
	// column boundaries come from where the header labels start.
	header := lines[dash-1]
	cols := headerColumns(header)
	if len(cols) < 3 {
		return nil
	}
	nameIdx, idIdx, verIdx, srcIdx := -1, -1, -1, -1
	for i, c := range cols {
		h := strings.ToLower(strings.TrimSpace(sliceWidth(header, c[0], c[1])))
		switch {
		case h == "name" || h == "名称":
			nameIdx = i
		case h == "id":
			idIdx = i
		case h == "version" || h == "版本":
			verIdx = i
		case h == "source" || h == "源" || h == "來源":
			srcIdx = i
		}
	}
	if nameIdx < 0 {
		nameIdx = 0
	}

	var apps []App
	for _, line := range lines[dash+1:] {
		if strings.TrimSpace(line) == "" || isDashLine(line) {
			continue
		}
		// Spinner frames and progress lines carry no cells.
		if strings.ContainsAny(line, "◒◐◓◑▄▀█") && len(cols) > 0 && strings.TrimSpace(sliceWidth(line, cols[0][0], cols[0][1])) == "" {
			continue
		}
		cells := make([]string, len(cols))
		for i, c := range cols {
			cells[i] = strings.TrimSpace(sliceWidth(line, c[0], c[1]))
		}
		name := cells[nameIdx]
		if !hasWord(name) {
			continue // spinner frames, "\", "-" and other progress artefacts
		}
		app := App{Name: name}
		if idIdx >= 0 && idIdx < len(cells) {
			app.ID = cells[idIdx]
		}
		if verIdx >= 0 && verIdx < len(cells) {
			app.Version = cells[verIdx]
		}
		if srcIdx >= 0 && srcIdx < len(cells) {
			app.Publisher = cells[srcIdx] // winget's source column, kept for display
		}
		apps = append(apps, app)
	}
	return apps
}

// hasWord reports whether the cell contains at least one letter or digit, which
// is what separates a real program name from a spinner frame or a stray slash.
func hasWord(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func isDashLine(line string) bool {
	t := strings.TrimSpace(line)
	if len(t) < 6 {
		return false
	}
	for _, r := range t {
		if r != '-' {
			return false
		}
	}
	return true
}

// headerColumns splits the header row into display-column ranges, one per
// label. A column runs from the start of its label to the start of the next.
func headerColumns(header string) [][2]int {
	var starts []int
	w := 0
	prevSpace := true
	for _, r := range header {
		if r == ' ' || r == '\t' {
			prevSpace = true
			w += runeWidth(r)
			continue
		}
		if prevSpace {
			starts = append(starts, w)
			prevSpace = false
		}
		w += runeWidth(r)
	}
	out := make([][2]int, 0, len(starts))
	for i, s := range starts {
		end := 1 << 30
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		out = append(out, [2]int{s, end})
	}
	return out
}

// sliceWidth returns the runes of line between display columns [start, end).
func sliceWidth(line string, start, end int) string {
	var b strings.Builder
	w := 0
	for _, r := range line {
		rw := runeWidth(r)
		if w >= start && w+rw <= end {
			b.WriteRune(r)
		}
		w += rw
		if w >= end {
			break
		}
	}
	return b.String()
}

// runeWidth approximates wcwidth for the scripts that show up in program names.
func runeWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 32:
		return 0
	case r < 0x1100:
		return 1
	case r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1FAFF:
		return 2
	}
	return 1
}
