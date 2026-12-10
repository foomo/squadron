// Package ui owns everything squadron writes to the terminal.
//
// Stream contract:
//   - stdout: the command result only (text or a single JSON document)
//   - stderr: user facing progress and status lines (text format only)
//   - slog.Default(): internal logs, discarded unless --debug streams them
//     to stderr
package ui

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"charm.land/log/v2"
)

type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

type Options struct {
	// Format is the requested output format, empty means auto detect
	Format string
	// Debug streams internal logs to stderr
	Debug bool
}

// AgentEnvs are environment variables set by coding agents. If any is set
// and no format was requested, output defaults to JSON.
var AgentEnvs = []string{
	"CLAUDECODE",
	"CURSOR_AGENT",
	"GEMINI_CLI",
	"CODEX_SANDBOX",
	"OPENCODE",
	"AGENT",
}

var (
	Stdout io.Writer = os.Stdout
	Stderr io.Writer = os.Stderr

	format = FormatText
	debug  bool
	scope  string
)

func init() {
	// internal logs stay silent until Setup configures a sink
	slog.SetDefault(slog.New(slog.DiscardHandler))
}

// JSON returns true if results must be written as JSON.
func JSON() bool {
	return format == FormatJSON
}

// Debug returns true if debug output was requested.
func Debug() bool {
	return debug
}

// Setup configures the output format and the internal logger.
func Setup(o Options) error {
	f, err := ResolveFormat(o.Format)
	if err != nil {
		return err
	}

	format = f
	debug = o.Debug
	scope = os.Getenv("SQUADRON_SCOPE")

	handler := slog.DiscardHandler
	if o.Debug {
		handler = log.NewWithOptions(Stderr, log.Options{
			Level:           log.DebugLevel,
			Prefix:          scope,
			ReportTimestamp: true,
		})
	}

	logger := slog.New(handler)
	if scope != "" {
		logger = logger.With("scope", scope)
	}

	slog.SetDefault(logger)

	return nil
}

// ResolveFormat returns the requested format or, if empty, JSON when running
// inside a coding agent and text otherwise.
func ResolveFormat(value string) (Format, error) {
	switch Format(value) {
	case FormatText, FormatJSON:
		return Format(value), nil
	case "":
		for _, name := range AgentEnvs {
			if os.Getenv(name) != "" {
				return FormatJSON, nil
			}
		}

		return FormatText, nil
	default:
		return "", fmt.Errorf("invalid format %q, expected %q or %q", value, FormatText, FormatJSON)
	}
}
