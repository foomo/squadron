package util

import (
	"bytes"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/foomo/squadron/internal/ui"
)

func Highlight(source string) string {
	out := &numberWriter{
		w:           bytes.NewBufferString(""),
		currentLine: 1,
	}
	// Determine lexer.
	l := lexers.Get("yaml")
	if l == nil {
		l = lexers.Analyse(source)
	}

	if l == nil {
		l = lexers.Fallback
	}

	l = chroma.Coalesce(l)

	// Determine formatter.
	f := formatters.Get("terminal256")
	if f == nil {
		f = formatters.Fallback
	}

	// Determine style.
	s := styles.Get("monokai")
	if s == nil {
		s = styles.Fallback
	}

	it, err := l.Tokenise(source)
	if err != nil {
		ui.Error(err.Error())
	}

	if err = f.Format(out, s, it); err != nil {
		ui.Error(err.Error())
	}

	return out.w.String()
}

func HighlightHCL(source string) string {
	out := &numberWriter{
		w:           bytes.NewBufferString(""),
		currentLine: 1,
	}
	// Determine lexer.
	l := lexers.Get("hcl")
	if l == nil {
		l = lexers.Analyse(source)
	}

	if l == nil {
		l = lexers.Fallback
	}

	l = chroma.Coalesce(l)

	// Determine formatter.
	f := formatters.Get("terminal256")
	if f == nil {
		f = formatters.Fallback
	}

	// Determine style.
	s := styles.Get("monokai")
	if s == nil {
		s = styles.Fallback
	}

	it, err := l.Tokenise(source)
	if err != nil {
		ui.Error(err.Error())
	}

	if err = f.Format(out, s, it); err != nil {
		ui.Error(err.Error())
	}

	return out.w.String()
}

type numberWriter struct {
	w           *bytes.Buffer
	currentLine uint64
	buf         []byte
}

func (w *numberWriter) Write(p []byte) (int, error) {
	// Early return.
	// Can't calculate the line numbers until the line breaks are made, so store them all in a buffer.
	if !bytes.Contains(p, []byte{'\n'}) {
		w.buf = append(w.buf, p...)
		return len(p), nil
	}

	var (
		original = p
		tokenLen uint
	)
	for i, c := range original {
		tokenLen++

		if c != '\n' {
			continue
		}

		token := p[:tokenLen]
		p = original[i+1:]
		tokenLen = 0

		format := "%4d |\t%s%s"
		if w.currentLine > 9999 {
			format = "%d |\t%s%s"
		}

		format = "\033[34m" + format + "\033[0m"

		if _, err := fmt.Fprintf(w.w, format, w.currentLine, string(w.buf), string(token)); err != nil {
			return i + 1, err
		}

		w.buf = w.buf[:0]
		w.currentLine++
	}

	if len(p) > 0 {
		w.buf = append(w.buf, p...)
	}

	return len(original), nil
}

var (
	styleDiffHeader = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	styleDiffHunk   = lipgloss.NewStyle().Faint(true)
	styleDiffDelete = lipgloss.NewStyle().Foreground(lipgloss.Red)
	styleDiffInsert = lipgloss.NewStyle().Foreground(lipgloss.Green)
)

// diffHunkLabel turns "@@ -a,b +c,d @@" into "⋮ line c".
func diffHunkLabel(hunk string) string {
	for f := range strings.FieldsSeq(hunk) {
		if after, ok := strings.CutPrefix(f, "+"); ok {
			start, _, _ := strings.Cut(after, ",")
			return "⋮ line " + start
		}
	}

	return "⋮"
}

// HighlightDiff colors the lines of a unified diff. The "--- a/<name>" and
// "+++ b/<name>" file headers are replaced by a single "⎈ 📜 | <name>" title and
// the "@@ -a,b +c,d @@" hunk headers by a "⋮ line c" marking the skipped
// lines.
func HighlightDiff(source string) string {
	var b strings.Builder

	lines := strings.Split(strings.TrimSuffix(source, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		text := lines[i]

		switch {
		case isDiffHeader(lines, i):
			i++
			text = styleDiffHeader.Render("⎈") + " 📜 | " + strings.TrimPrefix(lines[i], "+++ b/") +
				"  " + styleDiffHunk.Render(fmt.Sprintf("± %d", diffChanges(lines[i+1:])))

			if b.Len() > 0 {
				text = "\n" + text // separate the units
			}
		case strings.HasPrefix(text, "@@"):
			text = styleDiffHunk.Render(diffHunkLabel(text))
		case strings.HasPrefix(text, "-"):
			text = styleDiffDelete.Render(text)
		case strings.HasPrefix(text, "+"):
			text = styleDiffInsert.Render(text)
		}

		b.WriteString(text + "\n")
	}

	return b.String()
}

// isDiffHeader reports whether lines[i] starts a "--- a/" "+++ b/" file header.
func isDiffHeader(lines []string, i int) bool {
	return strings.HasPrefix(lines[i], "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ ")
}

// diffChanges counts the inserted and deleted lines up to the next file header.
func diffChanges(lines []string) int {
	var n int

	for i, line := range lines {
		if isDiffHeader(lines, i) {
			break
		}

		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
			n++
		}
	}

	return n
}
