package util_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/foomo/squadron/internal/util"
)

func TestHighlightDiff(t *testing.T) {
	in := "--- a/general/temporal\n+++ b/general/temporal\n@@ -1,2 +1,2 @@\n kind: Job\n-  name: a\n+  name: b\n"
	out := util.HighlightDiff(in)
	assert.NotContains(t, out, "a/general/temporal")
	assert.NotContains(t, out, "b/general/temporal")
	assert.Contains(t, out, " 📜 | general/temporal  ")
	assert.Contains(t, out, "± 2")
	assert.Contains(t, out, "name: b")
	assert.Contains(t, out, "⋮ line 1")
	assert.NotContains(t, out, "@@")
}
