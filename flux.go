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
		Interval      string                `yaml:"interval"`
		URL           string                `yaml:"url"`
		Ref           fluxOCIRef            `yaml:"ref"`
		LayerSelector *fluxOCILayerSelector `yaml:"layerSelector,omitempty"`
	}
	fluxOCIRef struct {
		Tag    string `yaml:"tag,omitempty"`
		SemVer string `yaml:"semver,omitempty"`
	}
	fluxKustomizationSpec struct {
		Interval  string    `yaml:"interval"`
		Path      string    `yaml:"path"`
		Prune     bool      `yaml:"prune"`
		Wait      bool      `yaml:"wait"`
		SourceRef fluxRef   `yaml:"sourceRef"`
		DependsOn []fluxRef `yaml:"dependsOn,omitempty"`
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

// FluxUnit is the rendered Flux artifact of one unit.
type FluxUnit struct {
	Squadron string
	Unit     string
	// Name is the release name; it also names the unit's OCIRepository and Kustomization in the umbrella.
	Name     string
	Priority int
	// Tags are the flux.tags rendered for the unit.
	Tags []string
	YAML string
}

// Flux renders each selected unit as its own artifact: a HelmRelease, plus an OCIRepository for an OCI chart.
// Release name and namespaces match what Up installs, so Flux adopts existing releases.
// An empty fluxNamespace falls back to flux.namespace, then to flux-system.
func (sq *Squadron) Flux(ctx context.Context, fluxNamespace string, helmArgs []string) ([]FluxUnit, error) {
	units, _, err := sq.fluxUnits(ctx, sq.fluxNamespace(fluxNamespace), helmArgs)

	return units, err
}

// FluxUmbrella renders the objects that pull in the unit artifacts: the shared HelmRepositories, plus an
// OCIRepository and a Kustomization per unit. Kustomizations depend on the next higher priority group, and
// wait for it, like up installs priority groups one after the other. Units it leaves out are pruned.
func (sq *Squadron) FluxUmbrella(ctx context.Context, fluxNamespace string) (string, error) {
	fluxNamespace = sq.fluxNamespace(fluxNamespace)

	units, repos, err := sq.fluxUnits(ctx, fluxNamespace, nil)
	if err != nil {
		return "", err
	}

	objects := repos

	var (
		group    []fluxRef // kustomizations of the current priority group
		previous []fluxRef // kustomizations of the next higher priority group
	)

	for i, u := range units {
		id := u.Squadron + "/" + u.Unit

		if i > 0 && u.Priority != units[i-1].Priority {
			previous, group = group, nil
		}

		group = append(group, fluxRef{Name: u.Name})

		if len(u.Tags) == 0 {
			return "", errors.New("missing flux.tags in config")
		}

		repository, tag, err := splitFluxTag(u.Tags[0])
		if err != nil {
			return "", errors.Wrap(err, id)
		}

		labels := map[string]string{fluxLabelSquadron: u.Squadron, fluxLabelUnit: u.Unit}
		meta := fluxMeta{Name: u.Name, Namespace: fluxNamespace, Labels: labels}

		objects = append(objects,
			fluxObject{
				APIVersion: "source.toolkit.fluxcd.io/v1",
				Kind:       fluxKindOCIRepo,
				Metadata:   meta,
				Spec:       fluxOCIRepositorySpec{Interval: fluxInterval, URL: repository, Ref: fluxOCIRef{Tag: tag}},
			},
			fluxObject{
				APIVersion: "kustomize.toolkit.fluxcd.io/v1",
				Kind:       "Kustomization",
				Metadata:   meta,
				Spec: fluxKustomizationSpec{
					Interval:  fluxInterval,
					Path:      "./",
					Prune:     true,
					Wait:      true,
					SourceRef: fluxRef{Kind: fluxKindOCIRepo, Name: u.Name},
					DependsOn: slices.Clone(previous),
				},
			},
		)
	}

	return encodeFluxObjects(objects)
}

// fluxUnits renders the unit artifacts, sorted by priority, and the HelmRepositories they reference.
func (sq *Squadron) fluxUnits(ctx context.Context, fluxNamespace string, helmArgs []string) ([]FluxUnit, []fluxObject, error) {
	sets, err := parseFluxSets(helmArgs)
	if err != nil {
		return nil, nil, err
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
		return nil, nil, err
	}

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].item.Priority > all[j].item.Priority
	})

	var (
		repos = map[string]string{} // name => url
		names = map[string]string{} // release name => unit id
		refs  = map[string]string{} // artifact ref => unit id
		units []FluxUnit
	)

	for _, a := range all {
		id := a.squadron + "/" + a.unit
		u := a.item

		if u.Kustomize != "" {
			return nil, nil, errors.Errorf("%s: kustomize is unsupported for flux", id)
		}

		name := sq.getReleaseName(a.squadron, a.unit, u)
		if other, ok := names[name]; ok {
			return nil, nil, errors.Errorf("%s: release name %s already used by %s; flux objects share one namespace", id, name, other)
		}

		names[name] = id

		var tags []string

		if sq.c.Flux != nil {
			for _, tag := range sq.c.Flux.Tags {
				ref, err := util.RenderTemplateString(tag, map[string]any{"Squadron": a.squadron, "Unit": a.unit})
				if err != nil {
					return nil, nil, errors.Wrapf(err, "%s: failed to render flux tag %s", id, tag)
				}

				if other, ok := refs[ref]; ok {
					return nil, nil, errors.Errorf("%s: flux tag %s already used by %s; use {{ .Squadron }} and {{ .Unit }} in flux.tags", id, ref, other)
				}

				refs[ref] = id
				tags = append(tags, ref)
			}
		}

		namespace, err := sq.Namespace(ctx, a.squadron, a.unit, u)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s: failed to render namespace", id)
		}

		spec := fluxHelmReleaseSpec{
			Interval:         fluxInterval,
			ReleaseName:      name,
			TargetNamespace:  namespace,
			StorageNamespace: namespace,
			// up runs helm without --wait; match it so the umbrella's dependsOn means installed, not ready
			Install: fluxInstall{CreateNamespace: true, DisableWait: true},
			Upgrade: fluxUpgrade{DisableWait: true},
		}

		for _, arg := range u.HelmArgs {
			if arg != fluxHelmArgSkipCRDs {
				return nil, nil, errors.Errorf("%s: helm arg %q is unsupported for flux", id, arg)
			}

			// upgrade.crds already defaults to Skip in flux
			spec.Install.CRDs = fluxCRDsSkip
		}

		// values: roundtrip for a deep copy, so the shared global map is never mutated
		valueBytes, err := u.ValuesYAML(sq.c.Global)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s: failed to marshal values", id)
		}

		values := map[string]any{}
		if err := yaml.Unmarshal(valueBytes, &values); err != nil {
			return nil, nil, errors.Wrapf(err, "%s: failed to unmarshal values", id)
		}

		unitSets := append([][2]string{
			{"global.foomo.squadron.name", a.squadron},
			{"global.foomo.squadron.unit", a.unit},
		}, sets...)
		for _, set := range unitSets {
			if err := setFluxValue(values, set[0], set[1]); err != nil {
				return nil, nil, errors.Wrapf(err, "%s: failed to set value %s", id, set[0])
			}
		}

		spec.Values = values

		labels := map[string]string{fluxLabelSquadron: a.squadron, fluxLabelUnit: a.unit}

		var objects []fluxObject

		switch chart := u.Chart; {
		case strings.HasPrefix(chart.Repository, "http://"), strings.HasPrefix(chart.Repository, "https://"):
			repoName, err := fluxRepositoryName(chart.Repository)
			if err != nil {
				return nil, nil, errors.Wrapf(err, "%s: invalid chart repository", id)
			}

			if existing, ok := repos[repoName]; ok && existing != chart.Repository {
				return nil, nil, errors.Errorf("%s: chart repositories %s and %s map to the same name %s", id, existing, chart.Repository, repoName)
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

			// the plain release name belongs to the umbrella's OCIRepository of the unit artifact
			chartName := name + "-chart"

			objects = append(objects, fluxObject{
				APIVersion: "source.toolkit.fluxcd.io/v1",
				Kind:       fluxKindOCIRepo,
				Metadata:   fluxMeta{Name: chartName, Namespace: fluxNamespace, Labels: labels},
				Spec: fluxOCIRepositorySpec{
					Interval:      fluxInterval,
					URL:           chart.Name,
					Ref:           fluxOCIRef{SemVer: version},
					LayerSelector: &fluxOCILayerSelector{MediaType: fluxHelmChartLayer, Operation: "copy"},
				},
			})
			spec.ChartRef = &fluxRef{Kind: fluxKindOCIRepo, Name: chartName}
		default:
			return nil, nil, errors.Errorf("%s: chart (name: %q, repository: %q) is unsupported for flux", id, chart.Name, chart.Repository)
		}

		var releaseSpec any = spec

		if u.Flux != nil {
			specBytes, err := yaml.Marshal(spec)
			if err != nil {
				return nil, nil, errors.Wrapf(err, "%s: failed to marshal spec", id)
			}

			specMap := map[string]any{}
			if err := yaml.Unmarshal(specBytes, &specMap); err != nil {
				return nil, nil, errors.Wrapf(err, "%s: failed to unmarshal spec", id)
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

		out, err := encodeFluxObjects(objects)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s: failed to encode flux objects", id)
		}

		units = append(units, FluxUnit{
			Squadron: a.squadron,
			Unit:     a.unit,
			Name:     name,
			Priority: u.Priority,
			Tags:     tags,
			YAML:     out,
		})
	}

	// helm repositories, sorted by name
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

	return units, sources, nil
}

// PushFlux pushes each unit artifact to its rendered flux.tags, using the flux CLI.
func (sq *Squadron) PushFlux(ctx context.Context, units []FluxUnit, pushArgs []string) error {
	if sq.c.Flux == nil || len(sq.c.Flux.Tags) == 0 {
		return errors.New("missing flux.tags in config")
	}

	for _, u := range units {
		if err := sq.pushFluxArtifact(ctx, u.YAML, u.Tags, pushArgs); err != nil {
			return errors.Wrap(err, u.Squadron+"/"+u.Unit)
		}
	}

	return nil
}

// PushFluxUmbrella pushes the umbrella artifact to every ref in flux.umbrella.tags, using the flux CLI.
func (sq *Squadron) PushFluxUmbrella(ctx context.Context, out string, pushArgs []string) error {
	if sq.c.Flux == nil || sq.c.Flux.Umbrella == nil || len(sq.c.Flux.Umbrella.Tags) == 0 {
		return errors.New("missing flux.umbrella.tags in config")
	}

	return sq.pushFluxArtifact(ctx, out, sq.c.Flux.Umbrella.Tags, pushArgs)
}

// ReconcileFlux makes Flux fetch the pushed unit artifacts and apply them now, through the umbrella's
// Kustomization of each unit. Needs access to the cluster of the current kube context.
func (sq *Squadron) ReconcileFlux(ctx context.Context, fluxNamespace string, units []FluxUnit) error {
	fluxNamespace = sq.fluxNamespace(fluxNamespace)

	for _, u := range units {
		if err := reconcileFluxKustomization(ctx, u.Name, fluxNamespace); err != nil {
			return err
		}
	}

	return nil
}

// ReconcileFluxUmbrella makes Flux fetch the pushed umbrella and apply it now. flux-operator names the source
// and Kustomization of a FluxInstance sync after the FluxInstance namespace, which is the namespace the objects
// are rendered into. Needs access to the cluster of the current kube context.
func (sq *Squadron) ReconcileFluxUmbrella(ctx context.Context, fluxNamespace string) error {
	fluxNamespace = sq.fluxNamespace(fluxNamespace)

	return reconcileFluxKustomization(ctx, fluxNamespace, fluxNamespace)
}

// pushFluxArtifact pushes out as OCI artifact to every tag. Source and revision come from the git repository,
// when there is one. Arguments from flux.pushArgs come first, then pushArgs; each entry is split on spaces like
// docker push args.
func (sq *Squadron) pushFluxArtifact(ctx context.Context, out string, tags, pushArgs []string) error {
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

	for _, tag := range tags {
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

func reconcileFluxKustomization(ctx context.Context, name, namespace string) error {
	return ui.Step("🔄 | reconciling flux kustomization "+name, func() error {
		cmd := util.NewCommand("flux").Args("reconcile", "kustomization", name, "--with-source", "--namespace", namespace)
		if out, err := cmd.Run(ctx); err != nil {
			return errors.Wrap(err, out)
		}

		return nil
	})
}

// encodeFluxObjects renders objects as one multi document yaml.
func encodeFluxObjects(objects []fluxObject) (string, error) {
	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)

	for _, o := range objects {
		if err := enc.Encode(o); err != nil {
			return "", err
		}
	}

	if err := enc.Close(); err != nil {
		return "", err
	}

	return buf.String(), nil
}

// splitFluxTag splits an artifact ref (oci://registry/repository:tag) into repository url and tag.
func splitFluxTag(ref string) (string, string, error) {
	i := strings.LastIndex(ref, ":")
	if i <= strings.LastIndex(ref, "/") {
		return "", "", errors.Errorf("flux tag %s has no tag", ref)
	}

	return ref[:i], ref[i+1:], nil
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
