package squadron_test

import (
	"strings"
	"testing"

	testingx "github.com/foomo/go/testing"
	tagx "github.com/foomo/go/testing/tag"
	"github.com/foomo/squadron"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatDiff(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	lines := func(n int, replace map[int]string) string {
		var b strings.Builder

		for i := 1; i <= n; i++ {
			if v, ok := replace[i]; ok {
				b.WriteString(v + "\n")
			} else {
				b.WriteString("line " + strings.Repeat("x", i%3) + "\n")
			}
		}

		return b.String()
	}

	before := lines(20, map[int]string{5: "port: 80", 15: "replicas: 1"})
	after := lines(20, map[int]string{5: "port: 8080", 15: "replicas: 2"})

	t.Run("changes", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", before, after, false)
		require.NoError(t, err)
		assert.Equal(t, `--- a/demo/frontend
+++ b/demo/frontend
@@ -2,7 +2,7 @@
 line xx
 line
 line x
-port: 80
+port: 8080
 line
 line x
 line xx
@@ -12,7 +12,7 @@
 line
 line x
 line xx
-replicas: 1
+replicas: 2
 line x
 line xx
 line
`, out)
	})

	t.Run("full", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", before, after, true)
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(out, "@@ -1,20 +1,20 @@"))
		assert.Equal(t, 2+1+20+2, strings.Count(out, "\n"))
	})

	t.Run("no changes", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", before, before, false)
		require.NoError(t, err)
		assert.Empty(t, out)
	})

	t.Run("whitespace only", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", "a: 1\n\n\n---\nb: 2  \n\n", "a: 1\n---\nb: 2\n", false)
		require.NoError(t, err)
		assert.Empty(t, out)
	})

	t.Run("blank line in block scalar", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", "data: |\n  a\n\n  b\n", "data: |\n  a\n  b\n", false)
		require.NoError(t, err)
		assert.Equal(t, "--- a/demo/frontend\n+++ b/demo/frontend\n@@ -1,4 +1,3 @@\n data: |\n   a\n-\n   b\n", out)
	})

	t.Run("new install", func(t *testing.T) {
		out, err := squadron.FormatDiff("demo/frontend", "", "a: 1\nb: 2\n", false)
		require.NoError(t, err)
		assert.Equal(t, "--- a/demo/frontend\n+++ b/demo/frontend\n@@ -0,0 +1,2 @@\n+a: 1\n+b: 2\n", out)
	})
}
