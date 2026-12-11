package squadron_test

import (
	"testing"

	testingx "github.com/foomo/go/testing"
	tagx "github.com/foomo/go/testing/tag"
	"github.com/foomo/squadron"
	"github.com/stretchr/testify/assert"
)

func TestFormatBytes(t *testing.T) {
	testingx.Tags(t, tagx.Short)
	t.Parallel()

	for in, want := range map[int64]string{
		0:             "0 B",
		999:           "999 B",
		1000:          "1.0 kB",
		245_300_000:   "245.3 MB",
		1_500_000_000: "1.5 GB",
	} {
		assert.Equal(t, want, squadron.FormatBytes(in))
	}
}
