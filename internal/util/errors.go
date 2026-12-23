package util

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/foomo/squadron/internal/ui"
)

// errorLineRegex matches the line of yaml (`line 12:`), go template
// (`template: name:12:`) and hcl (`file.hcl:12,3`) errors.
var errorLineRegex = regexp.MustCompile(`(?:\bline |template: [^:\s]+:|\.hcl:)(\d+)[:,]`)

func SprintError(err error) string {
	if ui.Debug() {
		return fmt.Sprintf("%+v", err) + "\n"
	}

	var ret strings.Builder

	prefix := "Error: "

	for _, msg := range ErrorMessages(err) {
		ret.WriteString(prefix + msg + "\n")
		prefix = "↪ "
	}

	return strings.TrimSuffix(ret.String(), "\n")
}

// ErrorMessages returns the message of each wrapping layer, outermost first.
func ErrorMessages(err error) []string {
	var ret []string

	for {
		w := errors.Unwrap(err)
		if w == nil {
			return append(ret, err.Error())
		}

		if err.Error() != w.Error() {
			ret = append(ret, strings.TrimSuffix(err.Error(), ": "+w.Error()))
		}

		err = w
	}
}

// SourceContext returns the lines of source around the first line referenced
// in msg by a yaml, go template or hcl error, or an empty string if msg
// references no line of source.
func SourceContext(msg string, source []byte, context int) string {
	m := errorLineRegex.FindStringSubmatch(msg)
	if m == nil {
		return ""
	}

	line, atoiErr := strconv.Atoi(m[1])
	lines := strings.Split(strings.TrimSuffix(string(source), "\n"), "\n")

	if atoiErr != nil || line < 1 || line > len(lines) {
		return ""
	}

	start, end := max(line-context, 1), min(line+context, len(lines))
	width := len(strconv.Itoa(end))

	var ret strings.Builder

	for i := start; i <= end; i++ {
		marker := " "
		if i == line {
			marker = ">"
		}

		fmt.Fprintf(&ret, "%s %*d | %s\n", marker, width, i, lines[i-1])
	}

	return strings.TrimSuffix(ret.String(), "\n")
}
