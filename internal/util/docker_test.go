package util_test

import (
	"testing"

	"github.com/foomo/squadron/internal/util"
	"github.com/stretchr/testify/assert"
)

func TestPushedLayers(t *testing.T) {
	t.Parallel()

	output := `The push refers to repository [localhost:5000/alpine]
9da433b04da5: Pushed
1c3ba173e3fb: Layer already exists
2a1b3c4d5e6f: Mounted from library/alpine
abcdef012345: Pushed
t1: digest: sha256:ca854714302d4ae20c984954864dd1e314230ddbf2164d78300429d975f9c306 size: 1025`

	assert.Equal(t, []string{"9da433b04da5", "abcdef012345"}, util.PushedLayers(output))
	assert.Empty(t, util.PushedLayers("9da433b04da5: Layer already exists"))
}

func TestRepository(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"alpine":                               "alpine",
		"alpine:3":                             "alpine",
		"localhost:5000/alpine":                "localhost:5000/alpine",
		"localhost:5000/alpine:t1":             "localhost:5000/alpine",
		"ghcr.io/foo/bar:1.2@sha256:abc":       "ghcr.io/foo/bar",
		"localhost:5000/alpine@sha256:abcdef0": "localhost:5000/alpine",
	} {
		assert.Equal(t, want, util.Repository(in), in)
	}
}
