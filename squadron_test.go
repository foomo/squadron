package squadron_test

import (
	"os"
	"path"
	"strings"
	"testing"

	testingx "github.com/foomo/go/testing"
	tagx "github.com/foomo/go/testing/tag"
	"github.com/foomo/squadron"
	"github.com/foomo/squadron/internal/testutils"
	"github.com/foomo/squadron/internal/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigSimpleSnapshot(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	t.Setenv("PROJECT_ROOT", ".")

	tests := []struct {
		name     string
		files    []string
		squadron string
		units    []string
		tags     []string
	}{
		{
			name:  "blank",
			files: []string{"squadron.yaml"},
		},
		{
			name:  "simple",
			files: []string{"squadron.yaml"},
		},
		{
			name:  "extends",
			files: []string{"squadron.yaml"},
		},
		{
			name:  "override",
			files: []string{"squadron.yaml", "squadron.override.yaml"},
		},
		{
			name:  "global",
			files: []string{"squadron.yaml", "squadron.override.yaml"},
		},
		{
			name:  "vars",
			files: []string{"squadron.yaml", "squadron.override.yaml"},
		},
		{
			name:  "template",
			files: []string{"squadron.yaml"},
		},
		{
			name:  "tags",
			tags:  []string{"backend", "-skip"},
			files: []string{"squadron.yaml"},
		},
		{
			name:  "tags-or",
			tags:  []string{"frontend", "backend"},
			files: []string{"squadron.yaml"},
		},
		{
			name:  "tags-exclude",
			tags:  []string{"-skip"},
			files: []string{"squadron.yaml"},
		},
		{
			name:  "bake",
			files: []string{"squadron.yaml"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(tt *testing.T) {
			runTestConfig(tt, test.name, test.files, test.squadron, test.units, test.tags)
		})
	}
}

func TestFilterConfigUnknownTag(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	t.Setenv("PROJECT_ROOT", ".")

	tests := []struct {
		name string
		tags []string
	}{
		{
			name: "unknown include",
			tags: []string{"fronend"},
		},
		{
			name: "unknown exclude",
			tags: []string{"-skipp"},
		},
		{
			name: "unknown next to a known tag",
			tags: []string{"backend", "fronend"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(tt *testing.T) {
			var cwd string

			ctx := tt.Context()
			require.NoError(tt, util.ValidatePath(".", &cwd))

			sq := squadron.New(cwd, "default", []string{path.Join("testdata", "tags", "squadron.yaml")})
			require.NoError(tt, sq.MergeConfigFiles(ctx))

			require.ErrorContains(tt, sq.FilterConfig(ctx, "", nil, test.tags), "tag not found:")
		})
	}
}

func runTestConfig(t *testing.T, name string, files []string, squadronName string, unitNames, tags []string) {
	t.Helper()

	var cwd string

	// snapshots depend on $SHELL (testdata/template); pin it for hermetic runs
	t.Setenv("SHELL", "/bin/zsh")

	ctx := t.Context()
	require.NoError(t, util.ValidatePath(".", &cwd))

	for i, file := range files {
		files[i] = path.Join("testdata", name, file)
	}

	sq := squadron.New(cwd, "default", files)

	t.Run("merge", func(tt *testing.T) {
		require.NoError(t, sq.MergeConfigFiles(ctx), "failed to merge files")
	})

	t.Run("filter", func(tt *testing.T) {
		require.NoError(t, sq.FilterConfig(ctx, squadronName, unitNames, tags), "failed to filter config")
		testutils.Snapshot(t, path.Join("testdata", name, "snapshop-config-norender.yaml"), sq.ConfigYAML())
	})

	t.Run("render", func(tt *testing.T) {
		require.NoError(t, sq.RenderConfig(ctx), "failed to render config")
		testutils.Snapshot(t, path.Join("testdata", name, "snapshop-config.yaml"), sq.ConfigYAML())
	})

	t.Run("rerender", func(tt *testing.T) {
		require.NoError(t, sq.RenderConfig(ctx), "failed to render config")
		testutils.Snapshot(t, path.Join("testdata", name, "snapshop-config.yaml"), sq.ConfigYAML())
	})

	t.Run("template", func(tt *testing.T) {
		out, err := sq.Template(ctx, nil, 1)
		require.NoError(t, err)
		testutils.Snapshot(t, path.Join("testdata", name, "snapshop-template.yaml"), out)
	})

	t.Run("bakefile", func(tt *testing.T) {
		bakefile, err := sq.Bakefile(ctx)
		require.NoError(t, err)

		if len(bakefile) == 0 {
			return
		}

		lines := strings.Split(string(bakefile), "\n")
		for i, s := range lines {
			if strings.Contains(s, "org.opencontainers.image") {
				lines[i] = "    # test"
			}
		}

		bakefile = []byte(strings.Join(lines, "\n"))
		// out, err := bakefile.HCL()
		require.NoError(t, err)
		testutils.Snapshot(t, path.Join("testdata", name, "snapshop-bakefile.hcl"), string(bakefile))
	})
}

func TestFlux(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	var cwd string

	ctx := t.Context()
	require.NoError(t, util.ValidatePath(".", &cwd))

	sq := squadron.New(cwd, "test-{{.Squadron}}", []string{path.Join("testdata", "flux", "squadron.yaml")})
	require.NoError(t, sq.MergeConfigFiles(ctx))
	require.NoError(t, sq.FilterConfig(ctx, "", nil, nil))
	require.NoError(t, sq.RenderConfig(ctx))

	// compare as plain string: testutils.Snapshot only compares the first yaml document
	snapshot := func(name, out string) {
		golden := path.Join("testdata", "flux", name)
		if *testutils.UpdateFlag {
			require.NoError(t, os.WriteFile(golden, []byte(out), 0600))
		}

		expected, err := os.ReadFile(golden)
		require.NoError(t, err)
		require.Equal(t, string(expected), out)
	}

	// empty flux namespace: flux.namespace from the config
	units, err := sq.Flux(ctx, "", []string{"--set", "global.foomo.squadron.fleet=command", "--set=extra.key=value"})
	require.NoError(t, err)

	var out string
	for _, u := range units {
		out += "# " + u.Squadron + "/" + u.Unit + " " + strings.Join(u.Tags, " ") + "\n" + u.YAML
	}

	snapshot("snapshot-flux.yaml", out)

	// flux.tags is rendered with the config templates, then per unit
	assert.Equal(t, []string{
		"oci://registry.example.com/flux/command/crds-mongodb:latest",
		"oci://registry.example.com/flux/command/crds-mongodb:test",
	}, units[0].Tags)

	umbrella, err := sq.FluxUmbrella(ctx, "")
	require.NoError(t, err)
	snapshot("snapshot-flux-umbrella.yaml", umbrella)

	// the flux namespace argument wins over flux.namespace
	units, err = sq.Flux(ctx, "other", nil)
	require.NoError(t, err)
	assert.Contains(t, units[0].YAML, "namespace: other\n")
	assert.NotContains(t, units[0].YAML, "namespace: command-operators")
}

func TestFluxErrors(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	tests := []struct {
		file     string
		helmArgs []string
		err      string
	}{
		{file: "file.yaml", err: "is unsupported for flux"},
		{file: "kustomize.yaml", err: "kustomize is unsupported for flux"},
		{file: "helmarg.yaml", err: `helm arg "--atomic" is unsupported for flux`},
		{file: "helmarg.yaml", helmArgs: []string{"--atomic"}, err: "unsupported passthrough arg for flux: --atomic"},
		{file: "helmarg.yaml", helmArgs: []string{"--set", "novalue"}, err: "invalid --set value"},
		{file: "helmarg.yaml", helmArgs: []string{"--set", "a=1,b=2"}, err: "unsupported --set syntax for flux"},
		{file: "helmarg.yaml", helmArgs: []string{"--set", "a[0]=1"}, err: "unsupported --set syntax for flux"},
		{file: "duplicate-name.yaml", err: "release name app already used by a/u"},
		{file: "repo-name.yaml", err: "map to the same name charts-example-com-x"},
		{file: "duplicate-tag.yaml", err: "flux tag oci://registry.example.com/flux/a:latest already used by a/u"},
	}

	for _, test := range tests {
		t.Run(test.err, func(tt *testing.T) {
			var cwd string

			ctx := tt.Context()
			require.NoError(tt, util.ValidatePath(".", &cwd))

			sq := squadron.New(cwd, "default", []string{path.Join("testdata", "flux-errors", test.file)})
			require.NoError(tt, sq.MergeConfigFiles(ctx))
			require.NoError(tt, sq.RenderConfig(ctx))

			_, err := sq.Flux(ctx, "flux-system", test.helmArgs)
			require.ErrorContains(tt, err, test.err)
		})
	}
}

func TestPushFluxMissingTags(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	var cwd string

	ctx := t.Context()
	require.NoError(t, util.ValidatePath(".", &cwd))

	sq := squadron.New(cwd, "default", []string{path.Join("testdata", "flux-errors", "helmarg.yaml")})
	require.NoError(t, sq.MergeConfigFiles(ctx))
	require.ErrorContains(t, sq.PushFlux(ctx, nil, nil), "missing flux.tags in config")
	require.ErrorContains(t, sq.PushFluxUmbrella(ctx, "", nil), "missing flux.umbrella.tags in config")
}

func TestFluxUmbrellaErrors(t *testing.T) {
	testingx.Tags(t, tagx.Short)

	tests := []struct {
		file string
		err  string
	}{
		{file: "no-tags.yaml", err: "missing flux.tags in config"},
		{file: "missing-tag.yaml", err: "flux tag oci://registry.example.com/flux/a-u has no tag"},
	}

	for _, test := range tests {
		t.Run(test.err, func(tt *testing.T) {
			var cwd string

			ctx := tt.Context()
			require.NoError(tt, util.ValidatePath(".", &cwd))

			sq := squadron.New(cwd, "default", []string{path.Join("testdata", "flux-errors", test.file)})
			require.NoError(tt, sq.MergeConfigFiles(ctx))
			require.NoError(tt, sq.RenderConfig(ctx))

			_, err := sq.FluxUmbrella(ctx, "flux-system")
			require.ErrorContains(tt, err, test.err)
		})
	}
}
