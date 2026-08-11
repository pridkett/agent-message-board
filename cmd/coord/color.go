package main

import (
	"io"
	"os"
	"regexp"
	"strings"
)

// styles carries the ANSI sequences used by the help renderer. The zero
// value renders plain text; ansiStyles() renders color. Help output is
// the only colorized surface — JSON stdout and snippet Markdown stay
// byte-identical everywhere.
type styles struct {
	enabled bool
	reset   string
	bold    string
	dim     string
	accent  string
	title   string
}

func plainStyles() styles { return styles{} }

func ansiStyles() styles {
	return styles{
		enabled: true,
		reset:   "\x1b[0m",
		bold:    "\x1b[1m",
		dim:     "\x1b[2m",
		accent:  "\x1b[36m",
		title:   "\x1b[1;36m",
	}
}

func (s styles) b(text string) string {
	if !s.enabled {
		return text
	}
	return s.bold + text + s.reset
}

func (s styles) d(text string) string {
	if !s.enabled {
		return text
	}
	return s.dim + text + s.reset
}

func (s styles) a(text string) string {
	if !s.enabled {
		return text
	}
	return s.accent + text + s.reset
}

func (s styles) t(text string) string {
	if !s.enabled {
		return text
	}
	return s.title + text + s.reset
}

// styleFor picks the style for a writer: color iff the writer is a TTY
// and nothing opts out (spec §2: --no-color, NO_COLOR, and TERM=dumb all
// disable color; color is always off when stdout is not a TTY).
func styleFor(w io.Writer, noColor bool, env map[string]string) styles {
	if shouldColor(isTTYWriter(w), noColor, env) {
		return ansiStyles()
	}
	return plainStyles()
}

func shouldColor(isTTY, noColor bool, env map[string]string) bool {
	if !isTTY || noColor {
		return false
	}
	if env["NO_COLOR"] != "" {
		return false
	}
	if env["TERM"] == "dumb" {
		return false
	}
	return true
}

// isTTYWriter reports whether w is a character device — the boring,
// dependency-free TTY heuristic (no x/term without an ADR).
func isTTYWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

var (
	columnGap = regexp.MustCompile(`\s{2,}`)
	// accentLead matches first columns worth highlighting: flags,
	// commands, env vars, exit codes, numbered command steps.
	accentLead = regexp.MustCompile(`^(--|\$|coord( |$)|go( |$)|just( |$)|git( |$)|\d+\. |[A-Z][A-Z0-9_]*(/[A-Z][A-Z0-9_]*)?$|\d+$)`)
)

// colorizeColumns styles one indented reference line: the leading
// column (flag, command, env var) is accented and trailing # comments
// are dimmed. Lines it does not recognize pass through unchanged.
func colorizeColumns(line string, s styles) string {
	if !s.enabled {
		return line
	}
	trimmed := strings.TrimLeft(line, " ")
	indent := line[:len(line)-len(trimmed)]
	if trimmed == "" {
		return line
	}
	if strings.HasPrefix(trimmed, "#") {
		return indent + s.d(trimmed)
	}
	head, rest := trimmed, ""
	if loc := columnGap.FindStringIndex(trimmed); loc != nil {
		head, rest = trimmed[:loc[0]], trimmed[loc[0]:]
	}
	if !accentLead.MatchString(head) {
		return line
	}
	if i := strings.Index(rest, "#"); i >= 0 {
		rest = rest[:i] + s.d(rest[i:])
	}
	return indent + s.a(head) + rest
}

// colorizeBlock applies line-based styling to a preformatted text block:
// the first line is the title, unindented lines ending in ':' are
// section headers, and indented lines get column styling.
func colorizeBlock(text string, s styles) string {
	if !s.enabled {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, " "):
			lines[i] = colorizeColumns(line, s)
		case i == 0 && line != "":
			lines[i] = s.t(line)
		case line != "" && strings.HasSuffix(line, ":"):
			lines[i] = s.b(line)
		}
	}
	return strings.Join(lines, "\n")
}
