package util_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/foomo/squadron/internal/util"
	errorsx "github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
)

func TestSprintError(t *testing.T) {
	err := errors.New("test error")
	err = errorsx.Wrap(err, "1 wrap")
	err = errorsx.WithMessage(err, "2 with message")

	ret := util.SprintError(err)
	assert.Len(t, strings.Split(ret, "\n"), 3)
}

func TestSourceContext(t *testing.T) {
	t.Parallel()

	source := []byte("a: 1\nb: 2\nc 3\nd: 4\ne: 5\n")

	tests := map[string]string{
		"yaml":     "error converting YAML to JSON: yaml: line 3: could not find expected ':'",
		"yaml v3":  "yaml: unmarshal errors:\n  line 3: cannot unmarshal !!str `x` into int",
		"template": `template: squadron:3:5: executing "squadron" at <.Foo>: map has no entry for key "Foo"`,
		"hcl":      "parsing hcl: -.hcl:3,9-4,1: Invalid expression",
	}
	for name, msg := range tests {
		assert.Equal(t, "  2 | b: 2\n> 3 | c 3\n  4 | d: 4", util.SourceContext(msg, source, 1), name)
	}

	assert.Empty(t, util.SourceContext("other", source, 1))
	assert.Empty(t, util.SourceContext("yaml: line 99: x", source, 1))
}
