package squadron

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/aymanbagabas/go-udiff"
	"github.com/foomo/squadron/internal/config"
	"github.com/foomo/squadron/internal/git"
	"github.com/foomo/squadron/internal/jsonschema"
	templatex "github.com/foomo/squadron/internal/template"
	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
	"github.com/miracl/conflate"
	"github.com/pkg/errors"
	"golang.org/x/sync/errgroup"
	yamlv2 "gopkg.in/yaml.v2"
	"gopkg.in/yaml.v3"
)

const (
	errHelmReleaseNotFound = "Error: release: not found"
	// errorContextLines is the number of source lines shown around an error
	errorContextLines = 5
)

type Squadron struct {
	basePath  string
	namespace string
	files     []string
	config    string
	c         config.Config
	results   []ui.TaskResult
}

func New(basePath, namespace string, files []string) *Squadron {
	return &Squadron{
		basePath:  basePath,
		namespace: namespace,
		files:     files,
		c:         config.Config{},
	}
}

// ------------------------------------------------------------------------------------------------
// ~ Getter
// ------------------------------------------------------------------------------------------------

func (sq *Squadron) Namespace(ctx context.Context, squadron, unit string, u *config.Unit) (string, error) {
	var tpl string

	switch {
	case u.Namespace != "":
		tpl = u.Namespace
	case sq.namespace != "":
		tpl = sq.namespace
	default:
		return "default", nil
	}

	return util.RenderTemplateString(tpl, map[string]string{"Squadron": squadron, "Unit": unit})
}

func (sq *Squadron) Config() config.Config {
	return sq.c
}

func (sq *Squadron) ConfigYAML() string {
	return sq.config
}

// Results returns the results of all tasks run so far.
func (sq *Squadron) Results() []ui.TaskResult {
	return sq.results
}

// ------------------------------------------------------------------------------------------------
// ~ Public methods
// ------------------------------------------------------------------------------------------------

func (sq *Squadron) MergeConfigFiles(ctx context.Context) error {
	return ui.Step("📚 | merging configs", func() error {
		return sq.mergeConfigFiles(ctx)
	})
}

func (sq *Squadron) FilterConfig(ctx context.Context, squadron string, units, tags []string) error {
	if len(squadron) > 0 {
		if err := sq.Config().Squadrons.Filter(squadron); err != nil {
			return err
		}
	}

	if len(squadron) > 0 && len(units) > 0 {
		if err := sq.Config().Squadrons[squadron].Filter(units...); err != nil {
			return err
		}
	}

	if filter := config.NewTagFilter(tags); !filter.Empty() {
		validTags := sq.tags()
		for _, tag := range filter.Referenced() {
			if !slices.Contains(validTags, tag) {
				return errors.Errorf("tag not found: `%s`", tag)
			}
		}

		if err := sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
			return value.FilterFn(func(k string, v *config.Unit) bool {
				return filter.Match(v.Tags)
			})
		}); err != nil {
			return err
		}
	}

	sq.c.Trim(ctx)

	value, err := yamlv2.Marshal(sq.c)
	if err != nil {
		return err
	}

	sq.config = string(value)

	return nil
}

func (sq *Squadron) RenderConfig(ctx context.Context) error {
	return ui.Step("📗 | rendering config", func() error {
		return sq.renderConfig(ctx)
	})
}

func (sq *Squadron) Push(ctx context.Context, pushArgs []string, parallel int) error {
	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	type one struct {
		spinner  *ui.Task
		squadron string
		unit     string
		item     any
		image    string
	}

	var all []one

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			for _, name := range v.BuildNames() {
				build := v.Builds[name]
				for _, tag := range build.Tag {
					spinner := printer.NewTask(fmt.Sprintf("🚚 | %s/%s.%s", key, k, name), tag)
					all = append(all, one{
						spinner:  spinner,
						squadron: key,
						unit:     k,
						item:     &build,
						image:    tag,
					})
					spinner.Start()
				}
			}

			for _, name := range v.BakeNames() {
				bake := v.Bakes[name]
				for _, tag := range bake.Tags {
					spinner := printer.NewTask(fmt.Sprintf("🚚 | %s/%s.%s", key, k, name), tag)
					all = append(all, one{
						spinner:  spinner,
						squadron: key,
						unit:     k,
						item:     &bake,
						image:    tag,
					})
					spinner.Start()
				}
			}

			return nil
		})
	})

	for _, a := range all {
		wg.Go(func() error {
			a.spinner.Play()

			ctx := ui.ContextWithTask(ctx, a.spinner)
			if err := ctx.Err(); err != nil {
				a.spinner.Cancel()
				return err
			}

			var cleanArgs []string

			for _, arg := range pushArgs {
				if value, err := util.RenderTemplateString(arg, map[string]any{"Squadron": a.squadron, "Unit": a.unit, "Build": a.item}); err != nil {
					return err
				} else {
					cleanArgs = append(cleanArgs, strings.Split(value, " ")...)
				}
			}

			slog.Debug("running docker push", "image", a.image)

			out, err := util.NewDockerCommand().Push(a.image).Args(cleanArgs...).Run(ctx)
			if err != nil {
				a.spinner.Fail(out)
				return err
			}

			// the size is cosmetic, the push already succeeded
			if size, err := util.PushedSize(ctx, a.image, out); err != nil {
				slog.Debug("failed to read pushed size", "image", a.image, "error", err)
			} else {
				a.spinner.Size(formatBytes(size))
			}

			a.spinner.Success()

			return nil
		})
	}

	return wg.Wait()
}

func (sq *Squadron) BuildDependencies(ctx context.Context, buildArgs []string, parallel int) error {
	dependencies := sq.c.BuildDependencies(ctx)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	run := func(ctx context.Context, name string, build config.Build) error {
		spinner := printer.NewTask("💾 | "+name, build.Tag...)
		spinner.Start()
		spinner.Play()

		ctx = ui.ContextWithTask(ctx, spinner)
		if err := ctx.Err(); err != nil {
			spinner.Cancel()
			return err
		}

		if out, err := build.Build(ctx, "", "", buildArgs); err != nil {
			spinner.Fail(out)
			return err
		}

		spinner.Size(imageSize(ctx, build.Tag))
		spinner.Success()

		return nil
	}

	{ // build sub-depencies
		wg, ctx := errgroup.WithContext(ctx)
		wg.SetLimit(parallel)

		for _, build := range dependencies {
			if len(build.Dependencies) > 0 {
				for _, name := range build.Dependencies {
					if b, ok := dependencies[name]; ok {
						delete(dependencies, name)
						wg.Go(func() error {
							return run(ctx, name, b)
						})
					}
				}
			}
		}

		if err := wg.Wait(); err != nil {
			return err
		}
	}

	{ // build dependencies
		wg, ctx := errgroup.WithContext(ctx)
		wg.SetLimit(parallel)

		for name, build := range dependencies {
			wg.Go(func() error {
				return run(ctx, name, build)
			})
		}

		if err := wg.Wait(); err != nil {
			return err
		}
	}

	return nil
}

func (sq *Squadron) Bakefile(ctx context.Context) ([]byte, error) {
	var out []byte

	err := ui.Step("🥣 | generating bakefile", func() error {
		var err error

		out, err = sq.bakefile(ctx)

		return err
	})

	return out, err
}

func (sq *Squadron) Bake(ctx context.Context, bakefile []byte, args []string) error {
	// no unit defines a bake target, so there is no "all" group to bake
	if len(bakefile) == 0 {
		return nil
	}

	var cleanArgs []string
	for _, arg := range args {
		cleanArgs = append(cleanArgs, strings.Split(arg, " ")...)
	}

	// docker prints the requested result directly, a live spinner would garble it
	if slices.Contains(cleanArgs, "--print") || slices.Contains(cleanArgs, "--list") {
		return sq.bake(ctx, bakefile, cleanArgs)
	}

	// debug streams the docker output, a custom progress type is kept as is
	if ui.Debug() || slices.ContainsFunc(cleanArgs, func(arg string) bool { return strings.HasPrefix(arg, "--progress") }) {
		return ui.Step("🔥 | baking targets", func() error {
			return sq.bake(ctx, bakefile, cleanArgs)
		})
	}

	return sq.bakeTargets(ctx, bakefile, cleanArgs)
}

func (sq *Squadron) Build(ctx context.Context, buildArgs []string, parallel int) error {
	if err := sq.BuildDependencies(ctx, buildArgs, parallel); err != nil {
		return err
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	type one struct {
		spinner  *ui.Task
		squadron string
		unit     string
		item     config.Build
	}

	var all []one

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			for _, name := range v.BuildNames() {
				item := v.Builds[name]
				item.BuildArg = append(item.BuildArg,
					"SQUADRON_NAME="+key,
					"SQUADRON_UNIT_NAME="+k,
				)
				spinner := printer.NewTask(fmt.Sprintf("📦 | %s/%s.%s", key, k, name), item.Tag...)
				all = append(all, one{
					spinner:  spinner,
					squadron: key,
					unit:     k,
					item:     item,
				})
				spinner.Start()
			}

			return nil
		})
	})

	now := time.Now()

	gitInfo, err := git.GetInfo(ctx)
	if err != nil {
		return err
	}

	for _, a := range all {
		wg.Go(func() error {
			a.spinner.Play()

			ctx := ui.ContextWithTask(ctx, a.spinner)
			if err := ctx.Err(); err != nil {
				a.spinner.Cancel()
				return err
			}

			a.item.Label = append(a.item.Label,
				"org.opencontainers.image.source="+gitInfo.URL,
				"org.opencontainers.image.version="+gitInfo.Ref,
				"org.opencontainers.image.created="+now.Format(time.RFC3339),
				"org.opencontainers.image.revision="+gitInfo.Commit,
			)

			if out, err := a.item.Build(ctx, a.squadron, a.unit, buildArgs); errors.Is(ctx.Err(), context.Canceled) {
				a.spinner.Cancel()
				return nil
			} else if err != nil {
				a.spinner.Fail(out)
				return err
			}

			a.spinner.Size(imageSize(ctx, a.item.Tag))
			a.spinner.Success()

			return nil
		})
	}

	return wg.Wait()
}

func (sq *Squadron) Down(ctx context.Context, helmArgs []string, parallel int) error {
	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			wg.Go(func() error {
				spinner := printer.NewTask(fmt.Sprintf("🗑️ | %s/%s", key, k))
				spinner.Start()
				spinner.Play()

				ctx := ui.ContextWithTask(ctx, spinner)
				if err := ctx.Err(); err != nil {
					spinner.Cancel()
					return err
				}

				name := sq.getReleaseName(key, k, v)

				namespace, err := sq.Namespace(ctx, key, k, v)
				if err != nil {
					return err
				}

				if out, err := util.NewHelmCommand().Args("uninstall", name).
					Args("--namespace", namespace).
					Args(helmArgs...).
					Run(ctx); errors.Is(err, context.Canceled) {
					spinner.Cancel()
					return err
				} else if err != nil &&
					strings.TrimSpace(out) != fmt.Sprintf("Error: uninstall: Release not loaded: %s: release: not found", name) {
					spinner.Fail(out)
					return err
				}

				spinner.Success()

				return nil
			})

			return nil
		})
	})

	return wg.Wait()
}

func (sq *Squadron) RenderSchema(ctx context.Context, baseSchema string) (string, error) {
	js := jsonschema.New()
	if err := js.LoadBaseSchema(ctx, baseSchema); err != nil {
		return "", errors.Wrap(err, "failed to load base schema")
	}

	if err := sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			if err := ctx.Err(); err != nil {
				return err
			}

			if v.Chart.Schema == "" {
				return nil
			}

			return js.SetSquadronUnitSchema(ctx, key, k, v.Chart.Schema)
		})
	}); err != nil {
		return "", err
	}

	return js.PrettyString()
}

// Diff returns the line diff between the installed and the local manifests.
// Unless full is set, only the changes and their context lines are returned.
// The sorted names ("squadron/unit") of the units without changes are
// returned as well.
func (sq *Squadron) Diff(ctx context.Context, helmArgs []string, parallel int, full bool) (string, []string, error) {
	var (
		m         sync.Mutex
		ret       bytes.Buffer
		unchanged []string
	)

	write := func(name string, b []byte) error {
		m.Lock()
		defer m.Unlock()

		if len(b) == 0 {
			unchanged = append(unchanged, name)
			return nil
		}

		_, err := ret.Write(b)

		return err
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			wg.Go(func() error {
				spinner := printer.NewTask(fmt.Sprintf("🔍 | %s/%s", key, k))
				spinner.Start()
				spinner.Play()

				ctx := ui.ContextWithTask(ctx, spinner)
				if err := ctx.Err(); err != nil {
					spinner.Cancel()
					return err
				}

				name := sq.getReleaseName(key, k, v)

				namespace, err := sq.Namespace(ctx, key, k, v)
				if err != nil {
					return err
				}

				valueBytes, err := v.ValuesYAML(sq.c.Global)
				if err != nil {
					return err
				}

				manifest, err := exec.CommandContext(ctx, "helm", "get", "manifest", name, "--namespace", namespace).CombinedOutput()
				if err != nil {
					if string(bytes.TrimSpace(manifest)) != errHelmReleaseNotFound {
						spinner.Fail(string(manifest))
						return err
					}
					// no remote installation yet: diff against an empty manifest
					manifest = nil
				}

				cmd := exec.CommandContext(ctx, "helm", "upgrade", name,
					"--install",
					"--namespace", namespace,
					"--set", "global.foomo.squadron.name="+key,
					"--set", "global.foomo.squadron.unit="+k,
					"--hide-notes",
					"--values", "-",
					"--dry-run",
				)
				cmd.Args = append(cmd.Args, v.PostRendererArgs()...)
				cmd.Args = append(cmd.Args, v.HelmArgs...)
				cmd.Stdin = bytes.NewReader(valueBytes)

				if after, ok := strings.CutPrefix(v.Chart.Repository, "file://"); ok {
					cmd.Args = append(cmd.Args, path.Clean(after))
				} else {
					cmd.Args = append(cmd.Args, v.Chart.Name)
					if v.Chart.Repository != "" {
						cmd.Args = append(cmd.Args, "--repo", v.Chart.Repository)
					}

					if v.Chart.Version != "" {
						cmd.Args = append(cmd.Args, "--version", v.Chart.Version)
					}
				}

				cmd.Args = append(cmd.Args, helmArgs...)

				out, err := cmd.CombinedOutput()
				if err != nil {
					spinner.Fail(string(out))
					return err
				}

				_, rendered, ok := strings.Cut(string(out), "\nMANIFEST:\n")
				if !ok {
					spinner.Fail(string(out))
					return errors.New("failed to find manifest in helm output")
				}

				res, err := formatDiff(key+"/"+k, string(manifest), rendered, full)
				if err != nil {
					spinner.Fail(err.Error())
					return errors.Wrap(err, "failed to diff manifests")
				}

				if err := write(key+"/"+k, []byte(res)); err != nil {
					spinner.Fail(res)
					return err
				}

				spinner.Success()

				return nil
			})

			return nil
		})
	})

	if err := wg.Wait(); err != nil {
		return "", nil, err
	}

	slices.Sort(unchanged)

	return ret.String(), unchanged, nil
}

// diffContextLines is the number of unchanged lines shown around a change.
const diffContextLines = 3

// formatDiff returns the unified diff between the manifests labeled with
// name. Unless full is set, only the changes and their context lines are
// included. Trailing whitespace and the blank lines around document
// separators are ignored. An empty string is returned if nothing changed.
func formatDiff(name, before, after string, full bool) (string, error) {
	before, after = trimBlankLines(before), trimBlankLines(after)

	contextLines := diffContextLines
	if full {
		contextLines = max(strings.Count(before, "\n"), strings.Count(after, "\n")) + 1
	}

	return udiff.ToUnified("a/"+name, "b/"+name, before, udiff.Lines(before, after), contextLines)
}

// trimBlankLines removes trailing whitespace from every line and drops the
// blank lines at the start and end of each "---" separated document. Blank
// lines within a document are kept, they can be content of a block scalar.
func trimBlankLines(s string) string {
	var (
		b     strings.Builder
		blank int    // blank lines not written yet
		start = true // no content line since the last separator
	)

	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimRightFunc(line, unicode.IsSpace)

		switch {
		case line == "":
			blank++
			continue
		case line == "---":
			start = true
		case start:
			start = false
		default:
			b.WriteString(strings.Repeat("\n", blank))
		}

		blank = 0

		b.WriteString(line + "\n")
	}

	return b.String()
}

// StatusRow is a single helm release status.
type StatusRow struct {
	Name         string `json:"name"`
	Revision     int    `json:"revision"`
	Status       string `json:"status"`
	User         string `json:"user,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Commit       string `json:"commit,omitempty"`
	Squadron     string `json:"squadron,omitempty"`
	LastDeployed string `json:"lastDeployed,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

func (sq *Squadron) Status(ctx context.Context, helmArgs []string, parallel int) ([]StatusRow, error) {
	var (
		m    sync.Mutex
		rows []StatusRow
	)

	write := func(row StatusRow) {
		m.Lock()
		defer m.Unlock()

		rows = append(rows, row)
	}

	type statusType struct {
		Name      string `json:"name"`
		Version   int    `json:"version"`
		Namespace string `json:"namespace"`
		Info      struct {
			Status        string `json:"status"`
			FirstDeployed string `json:"first_deployed"`
			Deleted       string `json:"deleted"`
			LastDeployed  string `json:"last_deployed"`
			Description   string `json:"description"`
		} `json:"info"`
		user     string `json:"-"`
		branch   string `json:"-"`
		commit   string `json:"-"`
		squadron string `json:"-"`
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			var status statusType

			name := sq.getReleaseName(key, k, v)

			namespace, err := sq.Namespace(ctx, key, k, v)
			if err != nil {
				return errors.Errorf("failed to retrieve namsspace: %s/%s", key, k)
			}

			wg.Go(func() error {
				spinner := printer.NewTask(fmt.Sprintf("📄 | %s/%s", key, k))
				spinner.Start()
				spinner.Play()

				ctx := ui.ContextWithTask(ctx, spinner)
				if err := ctx.Err(); err != nil {
					spinner.Cancel()
					return err
				}

				stdErr := bytes.NewBuffer([]byte{})
				out, err := util.NewHelmCommand().Args("status", name).
					Stderr(stdErr).
					Args("--namespace", namespace, "--output", "json", "--show-desc").
					Args(helmArgs...).Run(ctx)

				if errors.Is(err, context.Canceled) {
					spinner.Cancel()
					return err
				} else if err != nil && string(bytes.TrimSpace(stdErr.Bytes())) == errHelmReleaseNotFound {
					write(StatusRow{Name: name, Status: "not installed"})
					spinner.Success()

					return nil
				} else if err != nil {
					spinner.Fail(stdErr.String())
					return err
				}

				if err := json.Unmarshal([]byte(out), &status); err != nil {
					spinner.Fail(out)
					return errors.Errorf("failed to retrieve status: %s/%s", key, k)
				}

				var (
					notes             []string
					statusDescription Status
				)

				if err := json.Unmarshal([]byte(status.Info.Description), &statusDescription); err == nil {
					status.user = statusDescription.User
					status.branch = statusDescription.Branch
					status.commit = statusDescription.Commit
					status.squadron = statusDescription.Squadron
				} else {
					notes = append(notes, status.Info.Description)
				}

				lastDeployed := status.Info.LastDeployed
				if t, err := time.Parse(time.RFC3339, status.Info.LastDeployed); err == nil {
					lastDeployed = t.Format(time.RFC822)
				}

				write(StatusRow{
					Name:         status.Name,
					Revision:     status.Version,
					Status:       status.Info.Status,
					User:         status.user,
					Branch:       status.branch,
					Commit:       status.commit,
					Squadron:     status.squadron,
					LastDeployed: lastDeployed,
					Notes:        strings.Join(notes, "\n"),
				})

				spinner.Success()

				return nil
			})

			return nil
		})
	})

	if err := wg.Wait(); err != nil {
		return nil, err
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })

	return rows, nil
}

func (sq *Squadron) Rollback(ctx context.Context, revision string, helmArgs []string, parallel int) error {
	if revision != "" {
		helmArgs = append([]string{revision}, helmArgs...)
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			name := sq.getReleaseName(key, k, v)

			namespace, err := sq.Namespace(ctx, key, k, v)
			if err != nil {
				return err
			}

			wg.Go(func() error {
				spinner := printer.NewTask(fmt.Sprintf("♻️ | %s/%s", key, k))
				spinner.Start()
				spinner.Play()

				ctx := ui.ContextWithTask(ctx, spinner)
				if err := ctx.Err(); err != nil {
					spinner.Cancel()
					return err
				}

				stdErr := bytes.NewBuffer([]byte{})

				out, err := util.NewHelmCommand().Args("rollback", name).
					Stderr(stdErr).
					Args(helmArgs...).
					Args("--namespace", namespace).
					Run(ctx)
				if errors.Is(err, context.Canceled) {
					spinner.Cancel()
					return err
				} else if err != nil &&
					string(bytes.TrimSpace(stdErr.Bytes())) != fmt.Sprintf("Error: uninstall: Release not loaded: %s: release: not found", name) {
					spinner.Fail(stdErr.String())
					return err
				}

				spinner.Success(out)

				return nil
			})

			return nil
		})
	})

	return wg.Wait()
}

// UpdateLocalDependencies work around
// https://stackoverflow.com/questions/59210148/error-found-in-chart-yaml-but-missing-in-charts-directory-mysql
func (sq *Squadron) UpdateLocalDependencies(ctx context.Context, parallel int) error {
	// collect unique entrie
	repositories := map[string]struct{}{}

	err := sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			if strings.HasPrefix(v.Chart.Repository, "file:///") {
				repositories[v.Chart.Repository] = struct{}{}
			}

			return nil
		})
	})
	if err != nil {
		return err
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	for repository := range repositories {
		wg.Go(func() error {
			slog.Debug("running helm dependency update", "repository", repository)

			if out, err := util.NewHelmCommand().
				Cwd(path.Clean(strings.TrimPrefix(repository, "file://"))).
				Args("dependency", "update", "--skip-refresh", "--debug").
				Run(ctx); err != nil {
				return errors.Wrap(err, out)
			} else {
				slog.Debug(out)
			}

			return nil
		})
	}

	return wg.Wait()
}

func (sq *Squadron) Up(ctx context.Context, helmArgs []string, status Status, parallel int) error {
	description, err := json.Marshal(status)
	if err != nil {
		return err
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	type one struct {
		spinner  *ui.Task
		squadron string
		unit     string
		item     *config.Unit
	}

	var all []one

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			var priority string
			if v.Priority != 0 {
				priority = fmt.Sprintf(" ☝︎ %d", v.Priority)
			}

			spinner := printer.NewTask(fmt.Sprintf("🚀 | %s/%s", key, k) + priority)
			all = append(all, one{
				spinner:  spinner,
				squadron: key,
				unit:     k,
				item:     v,
			})
			spinner.Start()

			return nil
		})
	})

	sort.Slice(all, func(i, j int) bool {
		return all[i].item.Priority > all[j].item.Priority
	})

	for _, a := range all {
		wg.Go(func() error {
			a.spinner.Play()

			ctx := ui.ContextWithTask(ctx, a.spinner)
			if err := ctx.Err(); err != nil {
				a.spinner.Cancel()
				return err
			}

			name := sq.getReleaseName(a.squadron, a.unit, a.item)

			namespace, err := sq.Namespace(ctx, a.squadron, a.unit, a.item)
			if err != nil {
				a.spinner.Fail(err.Error())
				return err
			}

			valueBytes, err := a.item.ValuesYAML(sq.c.Global)
			if err != nil {
				a.spinner.Fail(err.Error())
				return err
			}

			// install chart
			cmd := util.NewHelmCommand().
				Stdin(bytes.NewReader(valueBytes)).
				Args("upgrade", name, "--install").
				Args("--set", "global.foomo.squadron.name="+a.squadron).
				Args("--set", "global.foomo.squadron.unit="+a.unit).
				Args("--description", string(description)).
				Args("--namespace", namespace).
				Args("--dependency-update").
				Args(a.item.PostRendererArgs()...).
				Args(a.item.HelmArgs...).
				Args("--values", "-").
				Args(helmArgs...)

			if after, ok := strings.CutPrefix(a.item.Chart.Repository, "file://"); ok {
				cmd.Args(path.Clean(after))
			} else {
				cmd.Args(a.item.Chart.Name)

				if a.item.Chart.Repository != "" {
					cmd.Args("--repo", a.item.Chart.Repository)
				}

				if a.item.Chart.Version != "" {
					cmd.Args("--version", a.item.Chart.Version)
				}
			}

			out, err := cmd.Run(ctx)
			if errors.Is(err, context.Canceled) {
				a.spinner.Cancel()
				return err
			} else if err != nil {
				a.spinner.Fail(out)
				return err
			}

			a.spinner.Success()

			return nil
		})
	}

	return wg.Wait()
}

func (sq *Squadron) Template(ctx context.Context, helmArgs []string, parallel int) (string, error) {
	var (
		m   sync.Mutex
		ret bytes.Buffer
	)

	write := func(b []byte) error {
		m.Lock()
		defer m.Unlock()

		_, err := ret.Write(b)

		return err
	}

	wg, ctx := errgroup.WithContext(ctx)
	wg.SetLimit(parallel)

	printer := ui.NewProgress()
	defer sq.collect(printer)

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			wg.Go(func() error {
				spinner := printer.NewTask(fmt.Sprintf("🧾 | %s/%s", key, k))
				spinner.Start()
				spinner.Play()

				ctx := ui.ContextWithTask(ctx, spinner)
				if err := ctx.Err(); err != nil {
					spinner.Cancel()
					return err
				}

				name := sq.getReleaseName(key, k, v)

				namespace, err := sq.Namespace(ctx, key, k, v)
				if err != nil {
					spinner.Fail(err.Error())
					return errors.Errorf("failed to retrieve namsspace: %s/%s", key, k)
				}

				out, err := v.Template(ctx, name, key, k, namespace, sq.c.Global, helmArgs)
				if err != nil {
					spinner.Fail(string(out))
					return err
				}

				if err := write(out); err != nil {
					spinner.Fail(string(out))
					return err
				}

				spinner.Success()

				return nil
			})

			return nil
		})
	})

	if err := wg.Wait(); err != nil {
		return "", err
	}

	return ret.String(), nil
}

// collect stops the progress and keeps its results.
func (sq *Squadron) mergeConfigFiles(ctx context.Context) error {
	mergedFiles, err := conflate.FromFiles(sq.files...)
	if err != nil {
		return errors.Wrap(err, "failed to conflate files"+conflateErrorContext(sq.files))
	}

	fileBytes, err := mergedFiles.MarshalYAML()
	if err != nil {
		return errors.Wrap(err, "failed to marshal yaml")
	}

	if err := yaml.Unmarshal(fileBytes, &sq.c); err != nil {
		return wrapSource(err, "failed to unmarshal yaml", string(fileBytes), func(s string) string { return s })
	}

	if sq.c.Version != config.Version {
		ui.Error(string(fileBytes))
		return errors.New("Please upgrade your YAML definition to from '" + sq.c.Version + "' to '" + config.Version + "'")
	}

	sq.c.Trim(ctx)

	value, err := yamlv2.Marshal(sq.c)
	if err != nil {
		ui.Error(string(fileBytes))
		return errors.Wrap(err, "failed to marshal yaml")
	}

	sq.config = string(value)

	return nil
}

// conflateErrorContext returns the name of the first file that fails to load
// and, for yaml syntax errors, the lines around the reported line.
func conflateErrorContext(files []string) string {
	for _, file := range files {
		_, err := conflate.FromFiles(file)
		if err == nil {
			continue
		}

		ret := " in " + file

		if source, readErr := os.ReadFile(file); readErr == nil {
			if snippet := util.SourceContext(err.Error(), source, errorContextLines); snippet != "" {
				ret += ":\n" + snippet
			}
		}

		return ret
	}

	return ""
}

// wrapSource wraps err with msg and the lines of source around the line the
// error refers to. Without such a line it prints the whole source instead.
func wrapSource(err error, msg, source string, highlight func(string) string) error {
	if snippet := util.SourceContext(msg+"\n"+err.Error(), []byte(source), errorContextLines); snippet != "" {
		return errors.Wrap(err, msg+":\n"+snippet)
	}

	ui.Error(highlight(source))

	return errors.Wrap(err, msg)
}

func (sq *Squadron) renderConfig(ctx context.Context) error {
	var (
		tv   templatex.Vars
		vars map[string]any
	)

	if err := yaml.Unmarshal([]byte(sq.config), &vars); err != nil {
		return errors.Wrap(err, "failed to render config")
	}

	// execute again with loaded template vars
	tv = templatex.Vars{}
	if value, ok := vars["global"]; ok {
		tv.Add("Global", value)
	}

	if value, ok := vars["vars"]; ok {
		tv.Add("Vars", value)
	}

	if value, ok := vars["squadron"]; ok {
		tv.Add("Squadron", value)
	}

	out1, err := templatex.ExecuteFileTemplate(ctx, sq.config, tv, false)
	if err != nil {
		return wrapSource(err, "failed to execute initial file template", sq.config, util.Highlight)
	}

	// re-execute for rendering copied values
	out2, err := templatex.ExecuteFileTemplate(ctx, string(out1), tv, false)
	if err != nil {
		return wrapSource(err, "failed to re-execute initial file template", string(out1), util.Highlight)
	}

	if err := yaml.Unmarshal(out2, &vars); err != nil {
		return wrapSource(err, "failed to unmarshal vars", string(out2), util.Highlight)
	}

	// execute again with loaded template vars
	tv = templatex.Vars{}
	if value, ok := vars["global"]; ok {
		tv.Add("Global", value)
	}

	if value, ok := vars["vars"]; ok {
		tv.Add("Vars", value)
	}

	if value, ok := vars["squadron"]; ok {
		tv.Add("Squadron", value)
	}

	out3, err := templatex.ExecuteFileTemplate(ctx, sq.config, tv, true)
	if err != nil {
		return wrapSource(err, "failed to execute second file template", sq.config, util.Highlight)
	}

	if err := yaml.Unmarshal(out3, &sq.c); err != nil {
		return wrapSource(err, "failed to unmarshal vars", string(out3), util.Highlight)
	}

	sq.config = string(out3)

	return nil
}

func (sq *Squadron) bakefile(ctx context.Context) ([]byte, error) {
	c := &config.Bake{
		Groups:  nil,
		Targets: nil,
	}
	g := &config.BakeGroup{
		Name: "all",
	}

	gitInfo, err := git.GetInfo(ctx)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	err = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			for _, name := range v.BakeNames() {
				item := v.Bakes[name]

				item.Name = bakeTargetName(key, k, name)
				if item.Args == nil {
					item.Args = make(map[string]string)
				}

				item.Args["SQUADRON_NAME"] = key
				item.Args["SQUADRON_UNIT_NAME"] = k

				if item.Labels == nil {
					item.Labels = make(map[string]string)
				}

				item.Labels["org.opencontainers.image.source"] = gitInfo.URL
				item.Labels["org.opencontainers.image.version"] = gitInfo.Ref
				item.Labels["org.opencontainers.image.created"] = now.Format(time.RFC3339)
				item.Labels["org.opencontainers.image.revision"] = gitInfo.Commit

				// Workaround
				if typ := os.Getenv("SQUADRON_BAKE_CACHE_TYPE"); typ != "" {
					var scope string
					if value := os.Getenv("SQUADRON_BAKE_CACHE_SCOPE"); value != "" {
						scope = value + "-"
					}

					switch typ {
					case "gha":
						item.CacheFrom = append(item.CacheFrom, map[string]string{
							"type":  typ,
							"scope": scope + item.Name,
						})
						item.CacheTo = append(item.CacheTo, map[string]string{
							"type":  typ,
							"scope": scope + item.Name,
							"mode":  "max",
						})
					case "local":
						if src := os.Getenv("SQUADRON_BAKE_CACHE_FROM"); src != "" {
							item.CacheFrom = append(item.CacheFrom, map[string]string{
								"type": typ,
								"src":  src + "/" + scope + item.Name,
							})
						}

						if dest := os.Getenv("SQUADRON_BAKE_CACHE_TO"); dest != "" {
							item.CacheTo = append(item.CacheTo, map[string]string{
								"type": typ,
								"dest": dest + "/" + scope + item.Name,
								"mode": "max",
							})
						}
					default:
						data := map[string]any{"Squadron": key, "Unit": k, "Bake": item}

						if src := os.Getenv("SQUADRON_BAKE_CACHE_FROM"); src != "" {
							for s := range strings.SplitSeq(src, ";") {
								str, err := util.RenderTemplateString(s, data)
								if err != nil {
									return errors.Wrap(err, "failed to render bake cache-from template: "+s)
								}

								item.CacheFrom = append(item.CacheFrom, util.StringToMap("type="+typ+","+str))
							}
						}

						if src := os.Getenv("SQUADRON_BAKE_CACHE_TO"); src != "" {
							for s := range strings.SplitSeq(src, ";") {
								str, err := util.RenderTemplateString(s, data)
								if err != nil {
									return errors.Wrap(err, "failed to render bake cache-to template: "+s)
								}

								item.CacheTo = append(item.CacheTo, util.StringToMap("type="+typ+","+str))
							}
						}
					}
				}

				g.Targets = append(g.Targets, item.Name)
				c.Targets = append(c.Targets, &item)
			}

			return nil
		})
	})
	if err != nil {
		return nil, err
	}

	if len(c.Targets) == 0 {
		return []byte{}, nil
	}

	c.Groups = append(c.Groups, g)

	out, err := c.HCL()
	if err != nil {
		return nil, err
	}

	out = []byte(sq.Config().Bake + "\n" + string(out))

	return out, nil
}

func (sq *Squadron) bake(ctx context.Context, bakefile []byte, args []string) error {
	start := time.Now()

	cmd := util.NewDockerCommand().Bake(bytes.NewReader(bakefile)).Args(args...)

	switch {
	case slices.Contains(args, "--print"), slices.Contains(args, "--list"):
		// docker prints the requested result
		cmd.Stdout(ui.Stdout)
		cmd.Stderr(ui.Stderr)
	case ui.Debug():
		cmd.Stdout(ui.Stderr)
		cmd.Stderr(ui.Stderr)
	}

	out, err := cmd.Run(ctx)
	if err != nil {
		sq.results = append(sq.results, ui.TaskResult{Name: "bake", Status: ui.StatusFailed, Message: out, Duration: time.Since(start).Round(time.Millisecond).String()})

		if ui.Debug() {
			return err
		}

		// only an hcl error refers to the bakefile, build logs can contain e.g. `bash: line 1:`
		if strings.Contains(out, ".hcl:") {
			return wrapSource(err, out, string(bakefile)+"\n", util.HighlightHCL)
		}

		ui.Error(util.HighlightHCL(string(bakefile) + "\n"))

		return errors.Wrap(err, out)
	}

	sq.results = append(sq.results, ui.TaskResult{Name: "bake", Status: ui.StatusSuccess, Duration: time.Since(start).Round(time.Millisecond).String()})

	return nil
}

// bakeTargets runs the bake with one task per target, updated from the raw
// json progress of docker.
func (sq *Squadron) bakeTargets(ctx context.Context, bakefile []byte, args []string) error {
	printer := ui.NewProgress()
	defer sq.collect(printer)

	var names []string

	tasks := map[string]*ui.Task{}
	tags := map[string][]string{}
	labels := map[string]string{}

	_ = sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			for _, name := range v.BakeNames() {
				target := bakeTargetName(key, k, name)
				names = append(names, target)
				tags[target] = v.Bakes[name].Tags
				labels[target] = fmt.Sprintf("%s/%s.%s", key, k, name)
				tasks[target] = printer.NewTask(fmt.Sprintf("🔥 | %s/%s.%s", key, k, name), v.Bakes[name].Tags...)
			}

			return nil
		})
	})

	progress := util.NewBakeProgress(names, tasks, func(target string) string {
		return imageSize(ctx, tags[target])
	})

	_, err := util.NewDockerCommand().Bake(bytes.NewReader(bakefile)).Args(args...).Args("--progress=rawjson").Stderr(progress).Run(ctx)
	progress.Finish(err)

	if err != nil {
		failed := progress.Failed()

		// without a failed target the bake definition itself is broken
		if len(failed) == 0 {
			return wrapSource(err, progress.Output(), string(bakefile)+"\n", util.HighlightHCL)
		}

		for i, target := range failed {
			failed[i] = labels[target]
		}

		return errors.Wrap(errors.Wrap(err, progress.Output()), "failed targets: "+strings.Join(failed, ", "))
	}

	return nil
}

func bakeTargetName(squadron, unit, name string) string {
	return strings.Join([]string{"squadron", squadron, unit, name}, "-")
}

// imageSize returns the formatted local size of the first tag, empty if the
// image is not in the local image store, e.g. when it was pushed directly.
func imageSize(ctx context.Context, tags []string) string {
	if len(tags) == 0 {
		return ""
	}

	size, err := util.ImageSize(ctx, tags[0])
	if err != nil {
		slog.Debug("failed to inspect image size", "image", tags[0], "error", err)
		return ""
	}

	return formatBytes(size)
}

// formatBytes formats a size with decimal units like docker does.
func formatBytes(size int64) string {
	const unit = 1000

	if size < unit {
		return fmt.Sprintf("%d B", size)
	}

	value, exp := float64(size)/unit, 0
	for ; value >= unit && exp < 3; exp++ {
		value /= unit
	}

	return fmt.Sprintf("%.1f %s", value, []string{"kB", "MB", "GB", "TB"}[exp])
}

func (sq *Squadron) collect(p *ui.Progress) {
	p.Stop()
	sq.results = append(sq.results, p.Results()...)
}

// tags returns all tags defined on the units of the current config
func (sq *Squadron) tags() config.Tags {
	var ret config.Tags

	for _, units := range sq.Config().Squadrons {
		for _, unit := range units {
			for _, tag := range unit.Tags {
				if !slices.Contains(ret, tag) {
					ret = append(ret, tag)
				}
			}
		}
	}

	return ret
}

func (sq *Squadron) getReleaseName(squadron, unit string, u *config.Unit) string {
	if u.Name != "" {
		return u.Name
	}

	return squadron + "-" + unit
}
