package util

import (
	"errors"
	"fmt"
	"strings"

	"github.com/foomo/squadron/internal/ui"
)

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
