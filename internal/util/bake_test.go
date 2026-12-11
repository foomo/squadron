package util_test

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBakeProgress(t *testing.T) {
	t.Setenv("CI", "1") // force line mode

	var stderr bytes.Buffer

	ui.Stderr = &stderr

	t.Cleanup(func() { ui.Stderr = os.Stderr })

	require.NoError(t, ui.Setup(ui.Options{Format: "text"}))

	names := []string{"squadron-sq-api-app", "squadron-sq-web-app", "squadron-sq-skipped-app"}

	tests := []struct {
		name   string
		file   string
		err    error
		want   []ui.Status
		failed bool
	}{
		{
			name: "success",
			file: "testdata/bake-rawjson-success.txt",
			// the skipped target is up to date
			want: []ui.Status{ui.StatusSuccess, ui.StatusSuccess, ui.StatusSuccess},
		},
		{
			name:   "failure",
			file:   "testdata/bake-rawjson-failure.txt",
			err:    errors.New("exit status 1"),
			want:   []ui.Status{ui.StatusCanceled, ui.StatusFailed, ui.StatusCanceled},
			failed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := os.ReadFile(tt.file)
			require.NoError(t, err)

			p := ui.NewProgress()
			tasks := map[string]*ui.Task{}

			for _, name := range names {
				tasks[name] = p.NewTask(name, name+":latest")
			}

			progress := util.NewBakeProgress(names, tasks, func(target string) string { return "1 MB" })

			// small chunks split the json lines
			for chunk := range slices.Chunk(data, 100) {
				_, err := progress.Write(chunk)
				require.NoError(t, err)
			}

			progress.Finish(tt.err)
			p.Stop()

			if !tt.failed {
				assert.Regexp(t, `✓ squadron-sq-api-app +squadron-sq-api-app:latest +◳ +1 MB  ⏱`, stderr.String())
			}

			var got []ui.Status
			for _, r := range p.Results() {
				got = append(got, r.Status)
			}

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.failed, len(progress.Failed()) > 0)

			if tt.failed {
				failed := p.Results()[1]
				assert.Contains(t, failed.Message, "hello-b", "log tail")
				assert.Contains(t, failed.Message, "did not complete successfully")
				assert.Contains(t, progress.Output(), "ERROR: target squadron-sq-web-app: failed to solve")
			} else {
				assert.Empty(t, progress.Output())
			}
		})
	}
}
