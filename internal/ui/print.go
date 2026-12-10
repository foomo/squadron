package ui

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	styleInfo    = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	styleSuccess = lipgloss.NewStyle().Foreground(lipgloss.Green)
	styleWarning = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	styleError   = lipgloss.NewStyle().Foreground(lipgloss.Red)
	styleMuted   = lipgloss.NewStyle().Faint(true)
)

const (
	iconInfo    = "⎈"
	iconSuccess = "✓"
	iconWarning = "⚠"
	iconError   = "⛌"
	iconPending = "⏸"
	iconTimer   = "⏱"
	iconSize    = "◳"
)

// Info prints a status line on stderr.
func Info(msg string) {
	slog.Info(msg)
	status(styleInfo.Render(iconInfo), msg)
}

// Success prints a success line on stderr.
func Success(msg string) {
	slog.Info(msg)
	status(styleSuccess.Render(iconSuccess), msg)
}

// SuccessStat prints a success line on stderr with stat greyed out and
// aligned to the right edge of the terminal, like the task stats.
func SuccessStat(msg, stat string) {
	slog.Info(msg, "stat", stat)

	icon := styleSuccess.Render(iconSuccess)
	stat = styleMuted.Render(stat)
	status(icon, msg+statGap(prefix(icon)+" "+msg, stat)+stat)
}

// AlignRight appends stat greyed out and aligned to the right edge of the
// terminal to line, like the task stats.
func AlignRight(line, stat string) string {
	stat = styleMuted.Render(stat)
	return line + statGap(line, stat) + stat
}

// statGap returns the spaces between line and stat: the stat ends at the
// terminal edge, or follows after two spaces without terminal.
func statGap(line, stat string) string {
	gap := 2
	if width := terminalWidth(); width > 0 {
		gap = max(width-lipgloss.Width(line)-lipgloss.Width(stat), gap)
	}

	return strings.Repeat(" ", gap)
}

// InfoTable prints one status line per row with aligned columns.
func InfoTable(rows [][]string) {
	var widths []int

	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}

			widths[i] = max(widths[i], lipgloss.Width(cell))
		}
	}

	// shorten the last column when the rows do not fit the terminal
	if width := terminalWidth(); width > 0 && len(widths) > 1 {
		fixed := lipgloss.Width(prefix(iconInfo)) + 1
		for _, w := range widths[:len(widths)-1] {
			fixed += w + 2
		}

		widths[len(widths)-1] = min(widths[len(widths)-1], max(width-fixed, minImageWidth))
	}

	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			if i == len(widths)-1 {
				cell = truncateLeft(cell, widths[i])
			}

			if i > 0 {
				cell = styleMuted.Render(cell)
			}

			cells[i] = padRight(cell, widths[i])
		}

		Info(strings.TrimRight(strings.Join(cells, "  "), " "))
	}
}

// Warn prints a warning line on stderr.
func Warn(msg string) {
	slog.Warn(msg)
	status(styleWarning.Render(iconWarning), msg)
}

// Error prints an error line on stderr.
func Error(msg string) {
	slog.Error(msg)
	status(styleError.Render(iconError), msg)
}

// Result writes the command result to stdout: v as JSON in JSON format,
// text() otherwise.
func Result(v any, text func() string) error {
	if JSON() {
		enc := json.NewEncoder(Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)

		return enc.Encode(v)
	}

	if text == nil {
		return nil
	}

	_, err := lipgloss.Fprintln(Stdout, text())

	return err
}

// status prints msg on stderr unless the output is JSON or the debug logger
// already streams it to stderr.
func status(icon, msg string) {
	if JSON() || Debug() {
		return
	}

	line := prefix(icon) + " " + msg

	liveMu.Lock()
	p := live
	liveMu.Unlock()

	if p != nil {
		p.program.Println(fit(line))
		return
	}

	_, _ = lipgloss.Fprintln(Stderr, line)
}

func prefix(icon string) string {
	if scope != "" {
		return fmt.Sprintf("%s %s", icon, styleMuted.Render(scope))
	}

	return icon
}
