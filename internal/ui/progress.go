package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusRunning Status = "running"
	StatusInfo    Status = "info"
	StatusSuccess Status = "success"
	StatusWarning Status = "warning"
	StatusFailed  Status = "failed"
	// StatusCanceled tasks are not printed one by one but summarized in one
	// line, they only stopped because another task failed
	StatusCanceled Status = "canceled"
)

// TaskResult is the JSON representation of a finished task.
type TaskResult struct {
	Name     string `json:"name"`
	Image    string `json:"image,omitempty"`
	Status   Status `json:"status"`
	Message  string `json:"message,omitempty"`
	Size     string `json:"size,omitempty"`
	Duration string `json:"duration,omitempty"`
}

type mode int

const (
	modeSilent mode = iota
	modeLine
	modeTUI
)

const (
	// heightMargin keeps the live area smaller than the terminal.
	heightMargin = 4
	// sizeWidth and durationWidth right align the values of these columns
	sizeWidth     = 8
	durationWidth = 8
	// minImageWidth keeps a shortened image readable on narrow terminals
	minImageWidth = 16
)

var (
	liveMu sync.Mutex
	// live is the progress currently rendering on the terminal; status lines
	// are printed through it so they do not garble the live area
	live *Progress
)

// Progress tracks parallel tasks. Text format renders live spinners on a
// terminal and one line per state change otherwise; JSON format renders
// nothing and only collects the results.
type Progress struct {
	mode    mode
	mu      sync.Mutex
	tasks   []*Task
	program *tea.Program
	done    chan struct{}
	stop    sync.Once
}

func NewProgress() *Progress {
	p := &Progress{mode: modeLine}

	switch {
	case JSON():
		p.mode = modeSilent
	case Debug(), os.Getenv("CI") != "":
	default:
		if f, ok := Stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			p.mode = modeTUI
		}
	}

	if p.mode == modeTUI {
		p.done = make(chan struct{})
		p.program = tea.NewProgram(model{p: p},
			tea.WithOutput(Stderr),
			tea.WithInput(nil),
			tea.WithoutSignalHandler(),
		)

		liveMu.Lock()
		if live == nil {
			live = p
		}
		liveMu.Unlock()

		go func() {
			defer close(p.done)

			if _, err := p.program.Run(); err != nil {
				slog.Error("progress renderer failed", "error", err)
			}
		}()
	}

	return p
}

// NewTask adds a task; the optional images are shown in their own column.
func (p *Progress) NewTask(name string, image ...string) *Task {
	t := &Task{p: p, name: name, image: strings.Join(image, ", "), status: StatusPending}

	p.mu.Lock()
	p.tasks = append(p.tasks, t)
	p.mu.Unlock()

	return t
}

// Stop ends live rendering and prints the task messages and the number of
// canceled tasks; it is safe to call multiple times.
func (p *Progress) Stop() {
	p.stop.Do(func() {
		liveMu.Lock()
		if live == p {
			live = nil
		}
		liveMu.Unlock()

		if p.program != nil {
			p.program.Send(tea.Quit())
			<-p.done
		}

		if p.mode == modeSilent {
			return
		}

		// messages, e.g. errors, follow the rows once the live area is gone
		var (
			canceled int
			details  []string
		)

		p.mu.Lock()
		for _, t := range p.tasks {
			t.mu.Lock()
			switch {
			case t.status == StatusCanceled:
				canceled++
			case t.finished() && t.message != "":
				details = append(details, t.details())
			}
			t.mu.Unlock()
		}
		p.mu.Unlock()

		for _, line := range details {
			_, _ = lipgloss.Fprintln(Stderr, line)
		}

		if canceled > 0 {
			_, _ = lipgloss.Fprintln(Stderr, prefix(styleWarning.Render(iconWarning))+" "+styleWarning.Render(fmt.Sprintf("%d canceled", canceled)))
		}
	})
}

// Step runs fn as a single task: a live spinner on a terminal that resolves in
// place, one line per state change otherwise and nothing in JSON format.
func Step(name string, fn func() error) error {
	p := NewProgress()
	defer p.Stop()

	t := p.NewTask(name)
	t.Play()

	if err := fn(); err != nil {
		// the returned error is printed by the caller
		t.Fail()
		return err
	}

	t.Success()

	return nil
}

// Results returns the finished tasks in creation order.
func (p *Progress) Results() []TaskResult {
	p.mu.Lock()
	defer p.mu.Unlock()

	ret := make([]TaskResult, 0, len(p.tasks))
	for _, t := range p.tasks {
		t.mu.Lock()
		if t.finished() {
			ret = append(ret, TaskResult{
				Name:     t.name,
				Image:    t.image,
				Status:   t.status,
				Message:  t.message,
				Size:     t.size,
				Duration: t.duration.Round(time.Millisecond).String(),
			})
		}
		t.mu.Unlock()
	}

	return ret
}

// columns returns the widths that align the name and image columns of all
// tasks; p.mu must be held.
func (p *Progress) columns() columns {
	var ret columns

	for _, t := range p.tasks {
		ret.name = max(ret.name, lipgloss.Width(t.name))
		ret.image = max(ret.image, lipgloss.Width(t.image))
	}

	ret.rows = len(p.tasks)
	ret.width = terminalWidth()

	// shorten the image column when the row does not fit the terminal
	if width := ret.width; width > 0 && ret.image > 0 {
		// icon, name, image, size and duration cells with their separators
		fixed := lipgloss.Width(prefix(iconInfo)) + 1 + ret.name + 2 + 2 + 2 + sizeWidth + 2 + 2 + durationWidth
		ret.image = min(ret.image, max(width-fixed, minImageWidth))
	}

	return ret
}

func (p *Progress) lockedColumns() columns {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.columns()
}

func (p *Progress) emit(line string) {
	switch p.mode {
	case modeTUI:
		p.program.Println(fit(line))
	case modeLine:
		_, _ = lipgloss.Fprintln(Stderr, line)
	case modeSilent:
	}
}

// Task is a single unit of work within a Progress.
type Task struct {
	p        *Progress
	mu       sync.Mutex
	name     string
	image    string // immutable like name, read without mu
	status   Status
	message  string
	size     string
	detail   string
	start    time.Time
	duration time.Duration
}

// Start marks the task as queued.
func (t *Task) Start(message ...string) {
	t.mu.Lock()
	t.message = strings.Join(message, " ")
	t.mu.Unlock()
}

// Play marks the task as running.
func (t *Task) Play() {
	c := t.p.lockedColumns()

	t.mu.Lock()
	t.status = StatusRunning
	t.start = time.Now()
	line := t.render(c, -1)
	t.mu.Unlock()

	slog.Debug("task started", "task", t.name)

	if t.p.mode == modeLine {
		t.p.emit(line)
	}
}

// Detail sets a note shown while the task is running, e.g. its current step.
func (t *Task) Detail(detail string) {
	t.mu.Lock()
	t.detail = detail
	t.mu.Unlock()
}

// Size sets a size shown in front of the duration once the task finished.
func (t *Task) Size(size string) {
	t.mu.Lock()
	t.size = size
	t.mu.Unlock()
}

func (t *Task) Info(message ...string)    { t.finish(StatusInfo, message) }
func (t *Task) Success(message ...string) { t.finish(StatusSuccess, message) }
func (t *Task) Warning(message ...string) { t.finish(StatusWarning, message) }
func (t *Task) Fail(message ...string)    { t.finish(StatusFailed, message) }
func (t *Task) Cancel()                   { t.finish(StatusCanceled, nil) }

// Write receives subprocess output and forwards it to the internal log.
func (t *Task) Write(p []byte) (int, error) {
	for line := range strings.SplitSeq(string(p), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			slog.Debug(line, "task", t.name)
		}
	}

	return len(p), nil
}

func (t *Task) finish(status Status, message []string) {
	c := t.p.lockedColumns()

	t.mu.Lock()
	t.status = status
	t.message = strings.Join(message, " ")

	if !t.start.IsZero() {
		t.duration = time.Since(t.start)
	}

	line := t.render(c, 0)
	t.mu.Unlock()

	log := slog.Info

	switch status {
	case StatusWarning, StatusCanceled:
		log = slog.Warn
	case StatusFailed:
		log = slog.Error
	default:
	}

	log("task "+string(status), "task", t.name, "message", t.message, "duration", t.duration)

	if status != StatusCanceled {
		t.p.emit(line)
	}
}

func (t *Task) finished() bool {
	switch t.status {
	case StatusPending, StatusRunning:
		return false
	default:
		return true
	}
}

// columns holds the widths of the aligned task columns.
type columns struct {
	name  int
	image int
	rows  int
	width int // terminal width, 0 without terminal
}

// render must be called with t.mu held. A task renders as a table row:
// status, name, image, then size and duration or the running detail. A
// negative frame renders a running task without spinner, for line mode.
func (t *Task) render(c columns, frame int) string {
	icon := t.icon(frame)

	// left: name, image and running detail; right: size and duration
	left := []string{prefix(icon) + " " + padRight(t.name, c.name)}
	if c.image > 0 {
		image := truncateLeft(t.image, c.image)
		left = append(left, padRight(styleMuted.Render(image), c.image))
	}

	var right []string

	switch {
	case t.status == StatusRunning && t.detail != "":
		left = append(left, styleMuted.Render(t.detail))
	case t.finished():
		if c.image > 0 {
			size := strings.Repeat(" ", sizeWidth+2)
			if t.size != "" {
				size = iconSize + " " + padLeft(t.size, sizeWidth)
			}

			right = append(right, styleMuted.Render(size))
		}

		if t.duration > 0 {
			duration := t.duration.Round(time.Millisecond).String()
			if c.rows > 1 || c.width > 0 {
				duration = padLeft(duration, durationWidth)
			}

			right = append(right, styleMuted.Render(iconTimer+" "+duration))
		}
	}

	line := strings.TrimRight(strings.Join(left, "  "), " ")

	if len(right) > 0 {
		stats := strings.Join(right, "  ")

		// align the stats to the right edge of the terminal
		gap := 2
		if c.width > 0 {
			gap = max(c.width-lipgloss.Width(line)-lipgloss.Width(stats), gap)
		}

		line += strings.Repeat(" ", gap) + stats
	}

	return line
}

// icon returns the status icon; a negative frame renders a running task
// without spinner. Must be called with t.mu held.
func (t *Task) icon(frame int) string {
	var icon string

	switch t.status {
	case StatusPending:
		icon = styleMuted.Render(iconPending)
	case StatusRunning:
		if frame < 0 {
			icon = styleInfo.Render(iconInfo)
		} else {
			icon = styleInfo.Render(spinner.MiniDot.Frames[frame%len(spinner.MiniDot.Frames)])
		}
	case StatusInfo:
		icon = styleInfo.Render(iconInfo)
	case StatusSuccess:
		icon = styleSuccess.Render(iconSuccess)
	case StatusWarning:
		icon = styleWarning.Render(iconWarning)
	case StatusFailed:
		icon = styleError.Render(iconError)
	case StatusCanceled:
		icon = styleWarning.Render(iconWarning)
	}

	return icon
}

// details renders the message of a finished task below its name; must be
// called with t.mu held.
func (t *Task) details() string {
	// tabs have no measurable width, the terminal expands them
	message := strings.ReplaceAll(strings.TrimSpace(t.message), "\t", "    ")

	return prefix(t.icon(0)) + " " + t.name + "\n  " + strings.ReplaceAll(message, "\n", "\n  ")
}

// fit hard wraps lines printed above the live area to the terminal; a line
// the terminal wraps itself would leave a copy of the live area behind.
func fit(line string) string {
	if width := terminalWidth(); width > 0 {
		return ansi.Hardwrap(line, width, true)
	}

	return line
}

// terminalWidth returns the usable width of the stderr terminal, 0 without
// one. The last column stays free: a line filling it or a character the
// terminal draws wider than measured would wrap and garble the live area.
func terminalWidth() int {
	if f, ok := Stderr.(*os.File); ok {
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 1 {
			return width - 1
		}
	}

	return 0
}

// truncateLeft shortens s to width keeping its end, e.g. the tag of an image.
func truncateLeft(s string, width int) string {
	if w := lipgloss.Width(s); w > width {
		return ansi.TruncateLeft(s, w-width+1, "…")
	}

	return s
}

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}

func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(s), 0)) + s
}

// ------------------------------------------------------------------------------------------------
// ~ Context
// ------------------------------------------------------------------------------------------------

type contextKey struct{}

func ContextWithTask(ctx context.Context, t *Task) context.Context {
	return context.WithValue(ctx, contextKey{}, t)
}

func TaskFromContext(ctx context.Context) (*Task, bool) {
	t, ok := ctx.Value(contextKey{}).(*Task)
	return t, ok
}

// ------------------------------------------------------------------------------------------------
// ~ Live renderer
// ------------------------------------------------------------------------------------------------

type tickMsg struct{}

// model renders the pending and running tasks; finished tasks are printed
// above the live area through Program.Println.
type model struct {
	p      *Progress
	frame  int
	height int
}

func (m model) Init() tea.Cmd {
	return tick()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.frame++
		return m, tick()
	case tea.WindowSizeMsg:
		m.height = msg.Height
	}

	return m, nil
}

func (m model) View() tea.View {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()

	// running tasks first, so they stay visible when the area is capped
	var running, pending []string

	c := m.p.columns()

	for _, t := range m.p.tasks {
		t.mu.Lock()
		switch t.status {
		case StatusRunning:
			running = append(running, t.render(c, m.frame))
		case StatusPending:
			pending = append(pending, t.render(c, m.frame))
		default:
		}
		t.mu.Unlock()
	}

	lines := slices.Concat(running, pending)

	// cap the live area to the terminal, it can not update lines scrolled out of view
	if limit := m.height - heightMargin; m.height > 0 && len(lines) > limit {
		limit = max(limit-1, 0)
		lines = append(lines[:limit], styleMuted.Render(fmt.Sprintf("  … %d more", len(lines)-limit)))
	}

	// wrapped lines would garble the live area
	if width := terminalWidth(); width > 0 {
		for i, line := range lines {
			lines[i] = ansi.Truncate(line, width, "…")
		}
	}

	return tea.NewView(strings.Join(lines, "\n"))
}

func tick() tea.Cmd {
	return tea.Tick(spinner.MiniDot.FPS, func(time.Time) tea.Msg { return tickMsg{} })
}
