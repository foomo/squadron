package squadron

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/foomo/squadron/internal/config"
	"github.com/foomo/squadron/internal/git"
	"github.com/foomo/squadron/internal/ui"
	"github.com/foomo/squadron/internal/util"
	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

const (
	fluxInterval        = "10m"
	fluxLabelSquadron   = "squadron.foomo.org/squadron"
	fluxLabelUnit       = "squadron.foomo.org/unit"
	fluxHelmChartLayer  = "application/vnd.cncf.helm.chart.content.v1.tar+gzip"
	fluxKindOCIRepo     = "OCIRepository"
	fluxKindHelmRepo    = "HelmRepository"
	fluxCRDsSkip        = "Skip"
	fluxHelmArgSkipCRDs = "--skip-crds"
	fluxSetArg          = "--set"
)

type (
	fluxMeta struct {
		Name      string            `yaml:"name"`
		Namespace string            `yaml:"namespace"`
		Labels    map[string]string `yaml:"labels,omitempty"`
	}
	fluxObject struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Metadata   fluxMeta `yaml:"metadata"`
		Spec       any      `yaml:"spec"`
	}
	fluxHelmRepositorySpec struct {
		Interval string `yaml:"interval"`
		URL      string `yaml:"url"`
	}
	fluxOCIRepositorySpec struct {
		Interval      string               `yaml:"interval"`
		URL           string               `yaml:"url"`
		Ref           fluxOCIRef           `yaml:"ref"`
		LayerSelector fluxOCILayerSelector `yaml:"layerSelector"`
	}
	fluxOCIRef struct {
		SemVer string `yaml:"semver"`
	}
	fluxOCILayerSelector struct {
		MediaType string `yaml:"mediaType"`
		Operation string `yaml:"operation"`
	}
	fluxRef struct {
		Kind string `yaml:"kind,omitempty"`
		Name string `yaml:"name"`
	}
	fluxChartSpec struct {
		Chart     string  `yaml:"chart"`
		Version   string  `yaml:"version,omitempty"`
		SourceRef fluxRef `yaml:"sourceRef"`
		Interval  string  `yaml:"interval"`
	}
	fluxChart struct {
		Spec fluxChartSpec `yaml:"spec"`
	}
	fluxInstall struct {
		CreateNamespace bool   `yaml:"createNamespace"`
		DisableWait     bool   `yaml:"disableWait"`
		CRDs            string `yaml:"crds,omitempty"`
	}
	fluxUpgrade struct {
		DisableWait bool `yaml:"disableWait"`
	}
	fluxHelmReleaseSpec struct {
		Interval         string         `yaml:"interval"`
		ReleaseName      string         `yaml:"releaseName"`
		TargetNamespace  string         `yaml:"targetNamespace"`
		StorageNamespace string         `yaml:"storageNamespace"`
		Install          fluxInstall    `yaml:"install"`
		Upgrade          fluxUpgrade    `yaml:"upgrade"`
		DependsOn        []fluxRef      `yaml:"dependsOn,omitempty"`
		Chart            *fluxChart     `yaml:"chart,omitempty"`
		ChartRef         *fluxRef       `yaml:"chartRef,omitempty"`
		Values           map[string]any `yaml:"values,omitempty"`
	}
)

var fluxNameInvalidChars = regexp.MustCompile(`[^a-z0-9]+`)

// Flux renders the selected units as Flux HelmRelease objects plus their chart sources.
// Release name and namespaces match what Up installs, so Flux adopts existing releases.
// An empty fluxNamespace falls back to flux.namespace, then to flux-system.
func (sq *Squadron) Flux(ctx context.Context, fluxNamespace string, helmArgs []string) (string, error) {
	fluxNamespace = sq.fluxNamespace(fluxNamespace)

	sets, err := parseFluxSets(helmArgs)
	if err != nil {
		return "", err
	}

	type one struct {
		squadron string
		unit     string
		item     *config.Unit
	}

	var all []one

	if err := sq.Config().Squadrons.Iterate(ctx, func(ctx context.Context, key string, value config.Map[*config.Unit]) error {
		return value.Iterate(ctx, func(ctx context.Context, k string, v *config.Unit) error {
			all = append(all, one{squadron: key, unit: k, item: v})
			return nil
		})
	}); err != nil {
		return "", err
	}

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].item.Priority > all[j].item.Priority
	})

	var (
		repos    = map[string]string{} // name => url
		names    = map[string]string{} // release name => unit id
		objects  []fluxObject
		group    []string // release names of the current priority group
		previous []string // release names of the next higher priority group
	)

	for i, a := range all {
		id := a.squadron + "/" + a.unit
		u := a.item

		if i > 0 && u.Priority != all[i-1].item.Priority {
			previous, group = group, nil
		}

		if u.Kustomize != "" {
			return "", errors.Errorf("%s: kustomize is unsupported for flux", id)
		}

		name := sq.getReleaseName(a.squadron, a.unit, u)
		if other, ok := names[name]; ok {
			return "", errors.Errorf("%s: release name %s already used by %s; flux objects share one namespace", id, name, other)
		}

		names[name] = id
		group = append(group, name)

		namespace, err := sq.Namespace(ctx, a.squadron, a.unit, u)
		if err != nil {
			return "", errors.Wrapf(err, "%s: failed to render namespace", id)
		}

		spec := fluxHelmReleaseSpec{
			Interval:         fluxInterval,
			ReleaseName:      name,
			TargetNamespace:  namespace,
			StorageNamespace: namespace,
			// up runs helm without --wait; match it so dependsOn means installed, not ready
			Install: fluxInstall{CreateNamespace: true, DisableWait: true},
			Upgrade: fluxUpgrade{DisableWait: true},
		}

		for _, arg := range u.HelmArgs {
			if arg != fluxHelmArgSkipCRDs {
				return "", errors.Errorf("%s: helm arg %q is unsupported for flux", id, arg)
			}

			// upgrade.crds already defaults to Skip in flux
			spec.Install.CRDs = fluxCRDsSkip
		}

		for _, dep := range previous {
			spec.DependsOn = append(spec.DependsOn, fluxRef{Name: dep})
		}

		// values: roundtrip for a deep copy, so the shared global map is never mutated
		valueBytes, err := u.ValuesYAML(sq.c.Global)
		if err != nil {
			return "", errors.Wrapf(err, "%s: failed to marshal values", id)
		}

		values := map[string]any{}
		if err := yaml.Unmarshal(valueBytes, &values); err != nil {
			return "", errors.Wrapf(err, "%s: failed to unmarshal values", id)
		}

		unitSets := append([][2]string{
			{"global.foomo.squadron.name", a.squadron},
			{"global.foomo.squadron.unit", a.unit},
		}, sets...)
		for _, set := range unitSets {
			if err := setFluxValue(values, set[0], set[1]); err != nil {
				return "", errors.Wrapf(err, "%s: failed to set value %s", id, set[0])
			}
		}

		spec.Values = values

		labels := map[string]string{fluxLabelSquadron: a.squadron, fluxLabelUnit: a.unit}

		switch chart := u.Chart; {
		case strings.HasPrefix(chart.Repository, "http://"), strings.HasPrefix(chart.Repository, "https://"):
			repoName, err := fluxRepositoryName(chart.Repository)
			if err != nil {
				return "", errors.Wrapf(err, "%s: invalid chart repository", id)
			}

			if existing, ok := repos[repoName]; ok && existing != chart.Repository {
				return "", errors.Errorf("%s: chart repositories %s and %s map to the same name %s", id, existing, chart.Repository, repoName)
			}

			repos[repoName] = chart.Repository
			spec.Chart = &fluxChart{Spec: fluxChartSpec{
				Chart:     chart.Name,
				Version:   chart.Version,
				SourceRef: fluxRef{Kind: fluxKindHelmRepo, Name: repoName},
				Interval:  fluxInterval,
			}}
		case chart.Repository == "" && strings.HasPrefix(chart.Name, "oci://"):
			// semver, not tag: like helm, an empty version means the highest version, and ranges work
			version := chart.Version
			if version == "" {
				version = "*"
			}

			ociSpec := fluxOCIRepositorySpec{
				Interval:      fluxInterval,
				URL:           chart.Name,
				Ref:           fluxOCIRef{SemVer: version},
				LayerSelector: fluxOCILayerSelector{MediaType: fluxHelmChartLayer, Operation: "copy"},
			}

			objects = append(objects, fluxObject{
				APIVersion: "source.toolkit.fluxcd.io/v1",
				Kind:       fluxKindOCIRepo,
				Metadata:   fluxMeta{Name: name, Namespace: fluxNamespace, Labels: labels},
				Spec:       ociSpec,
			})
			spec.ChartRef = &fluxRef{Kind: fluxKindOCIRepo, Name: name}
		default:
			return "", errors.Errorf("%s: chart (name: %q, repository: %q) is unsupported for flux", id, chart.Name, chart.Repository)
		}

		var releaseSpec any = spec

		if u.Flux != nil {
			specBytes, err := yaml.Marshal(spec)
			if err != nil {
				return "", errors.Wrapf(err, "%s: failed to marshal spec", id)
			}

			specMap := map[string]any{}
			if err := yaml.Unmarshal(specBytes, &specMap); err != nil {
				return "", errors.Wrapf(err, "%s: failed to unmarshal spec", id)
			}

			mergeFluxSpec(specMap, u.Flux)
			releaseSpec = specMap
		}

		objects = append(objects, fluxObject{
			APIVersion: "helm.toolkit.fluxcd.io/v2",
			Kind:       "HelmRelease",
			Metadata:   fluxMeta{Name: name, Namespace: fluxNamespace, Labels: labels},
			Spec:       releaseSpec,
		})
	}

	// helm repositories first, sorted by name
	repoNames := make([]string, 0, len(repos))
	for repoName := range repos {
		repoNames = append(repoNames, repoName)
	}

	sort.Strings(repoNames)

	sources := make([]fluxObject, 0, len(repoNames))
	for _, repoName := range repoNames {
		sources = append(sources, fluxObject{
			APIVersion: "source.toolkit.fluxcd.io/v1",
			Kind:       fluxKindHelmRepo,
			Metadata:   fluxMeta{Name: repoName, Namespace: fluxNamespace},
			Spec:       fluxHelmRepositorySpec{Interval: fluxInterval, URL: repos[repoName]},
		})
	}

	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)

	for _, o := range append(sources, objects...) {
		if err := enc.Encode(o); err != nil {
			return "", err
		}
	}

	if err := enc.Close(); err != nil {
		return "", err
	}

	return buf.String(), nil
}

// PushFlux pushes the rendered flux objects as OCI artifact to every ref in flux.tags, using the flux CLI.
// Source and revision come from the git repository, when there is one. Arguments from flux.pushArgs come
// first, then pushArgs; each entry is split on spaces like docker push args.
func (sq *Squadron) PushFlux(ctx context.Context, out string, pushArgs []string) error {
	if sq.c.Flux == nil || len(sq.c.Flux.Tags) == 0 {
		return errors.New("missing flux.tags in config")
	}

	dir, err := os.MkdirTemp("", "squadron-flux-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	if err := os.WriteFile(path.Join(dir, "flux.yaml"), []byte(out), 0600); err != nil {
		return err
	}

	var gitArgs []string

	if info, err := git.GetInfo(ctx); err != nil {
		slog.Debug("failed to read git info for flux artifact", "error", err)
	} else {
		gitArgs = []string{"--source", info.URL, "--revision", info.Ref + "@sha1:" + info.Commit}
	}

	var extraArgs []string
	for _, arg := range append(slices.Clone(sq.c.Flux.PushArgs), pushArgs...) {
		extraArgs = append(extraArgs, strings.Split(arg, " ")...)
	}

	for _, tag := range sq.c.Flux.Tags {
		if err := ui.Step("📦 | pushing flux artifact "+tag, func() error {
			cmd := util.NewCommand("flux").Args("push", "artifact", tag, "--path", dir).Args(gitArgs...).Args(extraArgs...)
			if out, err := cmd.Run(ctx); err != nil {
				return errors.Wrap(err, out)
			}

			return nil
		}); err != nil {
			return err
		}
	}

	return nil
}

// ReconcileFlux makes Flux fetch the pushed artifact and apply it now. flux-operator names the source and
// Kustomization of a FluxInstance sync after the FluxInstance namespace, which is the namespace the objects
// are rendered into. Needs access to the cluster of the current kube context.
func (sq *Squadron) ReconcileFlux(ctx context.Context, fluxNamespace string) error {
	fluxNamespace = sq.fluxNamespace(fluxNamespace)

	return ui.Step("🔄 | reconciling flux kustomization "+fluxNamespace, func() error {
		cmd := util.NewCommand("flux").Args("reconcile", "kustomization", fluxNamespace, "--with-source", "--namespace", fluxNamespace)
		if out, err := cmd.Run(ctx); err != nil {
			return errors.Wrap(err, out)
		}

		return nil
	})
}

// fluxNamespace resolves the flux namespace: the given value, else flux.namespace, else flux-system.
func (sq *Squadron) fluxNamespace(namespace string) string {
	if namespace == "" && sq.c.Flux != nil {
		namespace = sq.c.Flux.Namespace
	}

	if namespace == "" {
		namespace = "flux-system"
	}

	return namespace
}

// mergeFluxSpec deep merges src into dst. Unlike mergo, src values always win, false and empty included.
func mergeFluxSpec(dst, src map[string]any) {
	for k, v := range src {
		if srcMap, ok := v.(map[string]any); ok {
			if dstMap, ok := dst[k].(map[string]any); ok {
				mergeFluxSpec(dstMap, srcMap)
				continue
			}
		}

		dst[k] = v
	}
}

// parseFluxSets accepts only `--set k=v` and `--set=k=v` pairs.
func parseFluxSets(args []string) ([][2]string, error) {
	var ret [][2]string

	for i := 0; i < len(args); i++ {
		var kv string

		switch arg := args[i]; {
		case arg == fluxSetArg && i+1 < len(args):
			i++
			kv = args[i]
		case strings.HasPrefix(arg, fluxSetArg+"="):
			kv = strings.TrimPrefix(arg, fluxSetArg+"=")
		default:
			return nil, errors.Errorf("unsupported passthrough arg for flux: %s", arg)
		}

		key, value, ok := strings.Cut(kv, "=")
		if !ok || key == "" {
			return nil, errors.Errorf("invalid --set value, expected key=value: %s", kv)
		}

		// no helm strvals: reject syntax it would parse differently (lists, multiple pairs, escapes)
		if strings.Contains(key, "[") || strings.ContainsAny(value, `,\`) {
			return nil, errors.Errorf("unsupported --set syntax for flux, use one plain key=value per --set: %s", kv)
		}

		ret = append(ret, [2]string{key, value})
	}

	return ret, nil
}

// setFluxValue sets a string value at a dotted key path, creating maps as needed.
func setFluxValue(values map[string]any, key, value string) error {
	parts := strings.Split(key, ".")
	m := values

	for _, part := range parts[:len(parts)-1] {
		switch next := m[part].(type) {
		case map[string]any:
			m = next
		case nil:
			child := map[string]any{}
			m[part] = child
			m = child
		default:
			return errors.Errorf("key %s is not a map", part)
		}
	}

	m[parts[len(parts)-1]] = value

	return nil
}

// fluxRepositoryName derives a DNS-1123 name from a repository URL.
func fluxRepositoryName(repository string) (string, error) {
	u, err := url.Parse(repository)
	if err != nil {
		return "", err
	}

	name := strings.Trim(fluxNameInvalidChars.ReplaceAllString(strings.ToLower(u.Host+u.Path), "-"), "-")
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}

	if name == "" {
		return "", errors.Errorf("empty name for %s", repository)
	}

	return name, nil
}
