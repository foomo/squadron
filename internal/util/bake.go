package util

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/foomo/squadron/internal/ui"
)

const (
	// bakeDetailLength caps the step shown on a running target
	bakeDetailLength = 60
	// bakeLogLines is the number of log lines shown for a failed target
	bakeLogLines = 20
)

// bakeVertexRegex splits a vertex name like `[target 2/5] RUN make` into
// target, step and command; the step is empty for `[target] exporting to image`
var bakeVertexRegex = regexp.MustCompile(`^\[(\S+?)(?: ([^\]]+))?\] (.*)$`)

// BakeProgress reads the output of `docker buildx bake --progress=rawjson` and
// reports the progress of each target to its task.
type BakeProgress struct {
	names    []string
	tasks    map[string]*ui.Task
	started  map[string]bool
	finished map[string]bool
	failed   []string
	size     func(target string) string
	vertexes map[string]string   // vertex digest to target
	logs     map[string][]string // target to log lines
	buf      []byte
	output   strings.Builder
}

type bakeStatus struct {
	Vertexes []struct {
		Digest    string     `json:"digest"`
		Name      string     `json:"name"`
		Started   *time.Time `json:"started"`
		Completed *time.Time `json:"completed"`
		Error     string     `json:"error"`
	} `json:"vertexes"`
	Logs []struct {
		Vertex string `json:"vertex"`
		Data   []byte `json:"data"`
	} `json:"logs"`
}

// NewBakeProgress returns a progress for the given tasks by target name, in
// the order of names. The optional size returns the image size shown on a
// successful target.
func NewBakeProgress(names []string, tasks map[string]*ui.Task, size func(target string) string) *BakeProgress {
	return &BakeProgress{
		names:    names,
		tasks:    tasks,
		size:     size,
		started:  map[string]bool{},
		finished: map[string]bool{},
		vertexes: map[string]string{},
		logs:     map[string][]string{},
	}
}

func (b *BakeProgress) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)

	for {
		i := bytes.IndexByte(b.buf, '\n')
		if i < 0 {
			break
		}

		b.line(b.buf[:i])
		b.buf = b.buf[i+1:]
	}

	return len(p), nil
}

// Output returns everything that was not a status update, e.g. the final error.
func (b *BakeProgress) Output() string {
	return strings.TrimSpace(b.output.String() + string(b.buf))
}

// Failed returns the names of the failed targets.
func (b *BakeProgress) Failed() []string {
	return b.failed
}

// Finish resolves all unfinished targets: skipped or up-to-date targets
// succeeded, if the bake failed they were canceled.
func (b *BakeProgress) Finish(err error) {
	for _, name := range b.names {
		if b.finished[name] {
			continue
		}

		b.play(name)

		if err != nil {
			b.finish(name, ui.StatusCanceled, "")
		} else {
			b.finish(name, ui.StatusSuccess, "")
		}
	}
}

func (b *BakeProgress) line(line []byte) {
	var status bakeStatus
	if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &status) != nil {
		b.output.Write(line)
		b.output.WriteByte('\n')

		return
	}

	for _, l := range status.Logs {
		if target, ok := b.vertexes[l.Vertex]; ok {
			b.logs[target] = append(b.logs[target], strings.Split(strings.TrimRight(string(l.Data), "\n"), "\n")...)
		}
	}

	for _, v := range status.Vertexes {
		m := bakeVertexRegex.FindStringSubmatch(v.Name)
		if m == nil {
			continue
		}

		target, step, command := m[1], m[2], m[3]
		if _, ok := b.tasks[target]; !ok || b.finished[target] {
			continue
		}

		b.vertexes[v.Digest] = target
		b.play(target)

		switch {
		case strings.Contains(v.Error, "context canceled"):
			b.finish(target, ui.StatusCanceled, "")
		case v.Error != "":
			b.failed = append(b.failed, target)
			b.finish(target, ui.StatusFailed, strings.Join(slices.Concat(b.tail(target), []string{v.Error}), "\n"))
		case step == "" && v.Completed != nil && strings.HasPrefix(command, "exporting to"):
			b.finish(target, ui.StatusSuccess, "")
		case step != "" && step != "internal" && v.Started != nil && v.Completed == nil:
			b.tasks[target].Detail(truncate(step+" "+strings.Join(strings.Fields(command), " "), bakeDetailLength))
		}
	}
}

func (b *BakeProgress) play(target string) {
	if !b.started[target] {
		b.started[target] = true
		b.tasks[target].Play()
	}
}

func (b *BakeProgress) finish(target string, status ui.Status, message string) {
	b.finished[target] = true

	t := b.tasks[target]

	switch status {
	case ui.StatusFailed:
		t.Fail(message)
	case ui.StatusCanceled:
		t.Cancel()
	default:
		if b.size != nil {
			t.Size(b.size(target))
		}

		t.Success()
	}
}

func (b *BakeProgress) tail(target string) []string {
	lines := b.logs[target]

	return lines[max(len(lines)-bakeLogLines, 0):]
}

func truncate(s string, length int) string {
	if r := []rune(s); len(r) > length {
		return string(r[:length-1]) + "…"
	}

	return s
}
