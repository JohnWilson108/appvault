package cli

import (
	"fmt"
	"os"
	"strings"
)

var colorOn = func() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return !strings.EqualFold(os.Getenv("TERM"), "dumb")
}()

const (
	ansiReset  = "\x1b[0m"
	ansiDim    = "\x1b[2m"
	ansiBold   = "\x1b[1m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
)

func paint(code, s string) string {
	if !colorOn {
		return s
	}
	return code + s + ansiReset
}

func dim(s string) string    { return paint(ansiDim, s) }
func bold(s string) string   { return paint(ansiBold, s) }
func green(s string) string  { return paint(ansiGreen, s) }
func yellow(s string) string { return paint(ansiYellow, s) }
func red(s string) string    { return paint(ansiRed, s) }
func cyan(s string) string   { return paint(ansiCyan, s) }

// heading prints a blank line plus a bold title, the standard section break.
func heading(title string) {
	fmt.Printf("\n%s\n", bold(title))
}

func note(format string, a ...any) {
	fmt.Printf("  %s\n", dim(fmt.Sprintf(format, a...)))
}

func okLine(format string, a ...any) {
	fmt.Printf("  %s  %s\n", green("ok"), fmt.Sprintf(format, a...))
}

func warnLine(format string, a ...any) {
	fmt.Printf("  %s  %s\n", yellow("!"), fmt.Sprintf(format, a...))
}

func failLine(format string, a ...any) {
	fmt.Printf("  %s  %s\n", red("x"), fmt.Sprintf(format, a...))
}

func infoLine(format string, a ...any) {
	fmt.Printf("  %s  %s\n", cyan("·"), fmt.Sprintf(format, a...))
}

// pad right-aligns s into n display columns, treating CJK runes as width 2.
func pad(s string, n int) string {
	if d := n - displayWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// plural renders "1 file" / "3 files".
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case r >= 0x1100 && r <= 0x115F,
			r >= 0x2E80 && r <= 0xA4CF,
			r >= 0xAC00 && r <= 0xD7A3,
			r >= 0xF900 && r <= 0xFAFF,
			r >= 0xFE30 && r <= 0xFE6F,
			r >= 0xFF00 && r <= 0xFF60,
			r >= 0xFFE0 && r <= 0xFFE6:
			w += 2
		default:
			w++
		}
	}
	return w
}
