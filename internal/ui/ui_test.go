package ui_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/foomo/squadron/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clearAgentEnvs(t *testing.T) {
	t.Helper()

	for _, name := range ui.AgentEnvs {
		t.Setenv(name, "")
	}
}

func TestResolveFormat(t *testing.T) {
	tests := []struct {
		name  string
		value string
		agent string
		want  ui.Format
		err   bool
	}{
		{name: "default", want: ui.FormatText},
		{name: "agent", agent: "1", want: ui.FormatJSON},
		{name: "explicit text beats agent", value: "text", agent: "1", want: ui.FormatText},
		{name: "explicit json", value: "json", want: ui.FormatJSON},
		{name: "invalid", value: "yaml", err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearAgentEnvs(t)
			t.Setenv("CLAUDECODE", tt.agent)

			f, err := ui.ResolveFormat(tt.value)
			if tt.err {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, f)
		})
	}
}

func TestResultAndLogs(t *testing.T) {
	clearAgentEnvs(t)

	var stdout, stderr bytes.Buffer

	ui.Stdout, ui.Stderr = &stdout, &stderr

	t.Cleanup(func() { ui.Stdout, ui.Stderr = os.Stdout, os.Stderr })

	require.NoError(t, ui.Setup(ui.Options{Format: "json"}))

	ui.Info("merging configs")
	slog.Debug("❯ helm status")

	p := ui.NewProgress()
	task := p.NewTask("unit")
	task.Play()
	_, _ = task.Write([]byte("helm output\n"))
	task.Success()
	p.Stop()

	require.NoError(t, ui.Result(map[string]any{"results": p.Results()}, func() string { return "text" }))

	var out struct {
		Results []ui.TaskResult `json:"results"`
	}

	require.NoError(t, json.Unmarshal(stdout.Bytes(), &out), stdout.String())
	require.Len(t, out.Results, 1)
	assert.Equal(t, ui.StatusSuccess, out.Results[0].Status)
	assert.Empty(t, stderr.String(), "internal logs are discarded without debug")

	// debug streams internal logs to stderr, never stdout
	stdout.Reset()

	require.NoError(t, ui.Setup(ui.Options{Format: "json", Debug: true}))
	slog.Debug("❯ helm status")
	require.NoError(t, ui.Result(map[string]any{}, nil))
	assert.Contains(t, stderr.String(), "❯ helm status")
	assert.JSONEq(t, "{}", stdout.String())

	// text format prints the text result only
	stdout.Reset()

	require.NoError(t, ui.Setup(ui.Options{Format: "text"}))
	require.NoError(t, ui.Result(map[string]any{}, func() string { return "text" }))
	assert.Equal(t, "text\n", stdout.String())
}

func TestStep(t *testing.T) {
	clearAgentEnvs(t)
	t.Setenv("CI", "1") // force line mode

	var stderr bytes.Buffer

	ui.Stderr = &stderr

	t.Cleanup(func() { ui.Stderr = os.Stderr })

	require.NoError(t, ui.Setup(ui.Options{Format: "text"}))
	require.NoError(t, ui.Step("merging configs", func() error { return nil }))

	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	require.Len(t, lines, 2, stderr.String())
	assert.Contains(t, lines[0], "⎈ merging configs")
	assert.Regexp(t, `✓ merging configs  ⏱ \d`, lines[1])

	stderr.Reset()

	p := ui.NewProgress()
	task := p.NewTask("pushing", "img:1")
	task.Play()
	task.Size("245 MB")
	task.Success()
	p.Stop()
	assert.Regexp(t, `✓ pushing  img:1  ◳ +245 MB  ⏱ `, stderr.String())

	stderr.Reset()

	err := ui.Step("rendering config", func() error { return errors.New("boom") })
	require.EqualError(t, err, "boom")
	assert.Contains(t, stderr.String(), "⛌ rendering config")
	assert.NotContains(t, stderr.String(), "boom", "the caller prints the error")

	stderr.Reset()

	require.NoError(t, ui.Setup(ui.Options{Format: "json"}))
	require.NoError(t, ui.Step("merging configs", func() error { return nil }))
	assert.Empty(t, stderr.String())
}

func TestTruncateLeft(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "short:1", ui.TruncateLeft("short:1", 10))
	assert.Equal(t, "…ontend:1.2.3", ui.TruncateLeft("registry.example.com/team/frontend:1.2.3", 13))
}
