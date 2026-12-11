package util

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// pushedLayerRegex matches the layers docker push uploaded, not those that
// already existed or were mounted from another repository
var pushedLayerRegex = regexp.MustCompile(`(?m)^([0-9a-f]{12}): Pushed\s*$`)

type DockerCmd struct {
	Cmd
	Options []string
}

func NewDockerCommand() *DockerCmd {
	return &DockerCmd{*NewCommand("docker"), []string{}}
}

func (c *DockerCmd) Bake(in io.Reader) *Cmd {
	return c.Stdin(in).Args("buildx", "bake", "--allow", "fs.read=*", "all", "-f", "-")
}

func (c *DockerCmd) Build(workDir string) *Cmd {
	return c.Cwd(workDir).Args("buildx", "build", ".")
}

func (c *DockerCmd) Push(image string) *Cmd {
	return c.Args("push", image)
}

// ImageSize returns the size of a local image as docker images reports it.
func ImageSize(ctx context.Context, image string) (int64, error) {
	var stdout bytes.Buffer
	if _, err := NewDockerCommand().Args("image", "inspect", "--format", "{{.Size}}", image).Stdout(&stdout).Run(ctx); err != nil {
		return 0, err
	}

	return strconv.ParseInt(strings.TrimSpace(stdout.String()), 10, 64)
}

// PushedLayers returns the short ids of the layers listed as pushed in the
// output of docker push.
func PushedLayers(output string) []string {
	var ret []string
	for _, m := range pushedLayerRegex.FindAllStringSubmatch(output, -1) {
		ret = append(ret, m[1])
	}

	return ret
}

// PushedSize returns the compressed size of the layers docker push uploaded.
// The sizes are read from the pushed manifests in the registry.
func PushedSize(ctx context.Context, image, output string) (int64, error) {
	layers := PushedLayers(output)
	if len(layers) == 0 {
		return 0, nil
	}

	repository := Repository(image)

	type descriptor struct {
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	}

	// blob sizes by digest hex, from the manifest or all manifests of an index
	blobs := map[string]int64{}

	refs := []string{image}
	for len(refs) > 0 {
		ref := refs[0]
		refs = refs[1:]

		var stdout bytes.Buffer
		if _, err := NewDockerCommand().Args("buildx", "imagetools", "inspect", "--raw", ref).Stdout(&stdout).Run(ctx); err != nil {
			return 0, err
		}

		var manifest struct {
			Config    descriptor   `json:"config"`
			Layers    []descriptor `json:"layers"`
			Manifests []descriptor `json:"manifests"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &manifest); err != nil {
			return 0, errors.Wrap(err, "failed to parse manifest of "+ref)
		}

		for _, d := range slices.Concat(manifest.Layers, manifest.Manifests, []descriptor{manifest.Config}) {
			blobs[strings.TrimPrefix(d.Digest, "sha256:")] = d.Size
		}

		for _, d := range manifest.Manifests {
			refs = append(refs, repository+"@"+d.Digest)
		}
	}

	var ret int64

	for _, layer := range layers {
		var found bool

		for digest, size := range blobs {
			if strings.HasPrefix(digest, layer) {
				ret += size
				found = true

				break
			}
		}

		// e.g. the classic image store prints uncompressed layer ids
		if !found {
			return 0, errors.Errorf("pushed layer %s not found in manifest of %s", layer, image)
		}
	}

	return ret, nil
}

// Repository returns the image reference without tag and digest.
func Repository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		image = image[:i]
	}

	return image
}
