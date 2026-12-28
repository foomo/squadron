---
title: Core Concepts
---

# Core Concepts

## Squadrons and units

A `squadron.yaml` describes one or more **squadrons**, and each squadron
contains one or more **units**:

```yaml
squadron:
  <squadron>:      # a named group, e.g. "storefinder"
    <unit>:        # a deployable service, e.g. "backend"
      chart: ...
      builds: ...
      values: ...
```

A **unit** is the core building block. It maps to a single Helm release and,
optionally, the Docker image(s) that release runs. A **squadron** is just a
named group of units you want to manage together.

## What a unit contains

| Field       | Purpose                                                                 |
| ----------- | ----------------------------------------------------------------------- |
| `chart`     | The Helm chart to deploy (inline path, or `name`/`version`/`repository`). |
| `values`    | Helm values passed to the chart.                                        |
| `builds`    | Docker images to build with `docker build`.                             |
| `bakes`     | Docker images to build with `docker buildx bake`.                       |
| `tags`      | Labels used to filter which units a command acts on (`--tags`).         |
| `priority`  | Install ordering — higher priority is applied first.                    |
| `name`      | Override the Helm release name (defaults to the unit name).             |
| `namespace` | Override the target namespace.                                          |
| `extends`   | Merge values from an external file.                                     |
| `kustomize` | Path to Kustomize resources to include.                                 |

See [Configuration](/guide/configuration) for the full field reference.

## Builds vs. bakes

Both produce the container images your charts run; they differ in the engine:

- **`builds`** invoke `docker build` directly — one image per build entry, with
  the familiar build options (`context`, `dockerfile`, `buildArg`, `platform`,
  `target`, `secret`, `cacheFrom`/`cacheTo`, …).
- **`bakes`** generate a `docker buildx bake` HCL file and build through Buildx,
  which is better for building many targets together, advanced caching, and
  multi-platform output. Bake targets can `inherit` from one another.

Use `builds` for straightforward single-image units; reach for `bakes` when you
want Buildx orchestration across multiple targets.

## The lifecycle

When you run a command, Squadron processes your configuration in stages:

1. **Merge** — multiple `-f` config files are conflated into one (later files
   override earlier ones).
2. **Filter** — narrow to the requested squadron, units, or `--tags` (multiple
   tags are ORed; a `-` prefix excludes).
3. **Render** — execute Go templates in the configuration values.
4. **Build / Bake** — build and (optionally) push images.
5. **Deploy** — run the Helm operation (`up`, `diff`, `down`, `rollback`, …).

The build and deploy stages run concurrently across units where possible, and
`priority` controls install ordering.

## Flux output

`squadron emit --emitter flux` renders the selected units as [Flux](https://fluxcd.io) objects
instead of running Helm, so Flux can take over the releases `squadron up`
installed. Each unit becomes its own artifact. It holds a `HelmRelease` with the
same release name, target namespace and storage namespace that `up` uses, plus
the chart source when the chart is an OCI chart:

- `chart.repository: https://…` → a `HelmRepository` per URL, shared by all
  units, so it goes into the umbrella (see below).
- `chart.name: oci://…` (no repository) → an `OCIRepository` named
  `<release>-chart` in the unit artifact, selecting `chart.version` as a semver
  range (`*` when empty).

Values include `global` and `global.foomo.squadron.{name,unit}`; pass extra
values with `-- --set key=value` (one plain pair per `--set`, no lists, commas
or escapes). Like `up`, releases do not wait for resources to become ready
(`disableWait`). All objects go into one namespace (`--emitter-namespace`, else
`flux.namespace`, else `flux-system`), so release names must be unique across
all units.

Override the generated spec per unit with the `flux` field (see
[configuration](./configuration.md#unit-flux)).

### Umbrella

`squadron emit --emitter flux-umbrella` renders the objects that pull in the
unit artifacts: the shared `HelmRepository` objects, plus an `OCIRepository`
and a `Kustomization` per unit. The `OCIRepository` points at the unit's first
ref in `flux.tags`. A `Kustomization` depends on every unit of the next higher
`priority` and waits for it, so `priority` orders the installs like in `up`.
The umbrella prunes every unit it does not list, so render it without a unit
filter.

Because each unit has its own artifact, a filtered emit updates only those
units:

1. Bootstrap once: `squadron emit --emitter flux-umbrella --push`, and point the
   FluxInstance `sync` at the umbrella ref in `flux.umbrella.tags`.
2. Deploy: `squadron emit --emitter flux --build --push [SQUADRON] [UNIT...]`
   pushes only the artifacts of those units.
3. Push the umbrella again when units or chart repositories change.

### Push and reconcile

Like `up`, `emit --emitter flux` builds images with `--bake` and `--build`. With
`--push` it pushes the units' images first (`--push-args` go to `docker push`),
then each unit artifact to its refs from `flux.tags` (see
[configuration](./configuration.md#flux-artifact)). `--emitter flux-umbrella`
builds nothing (`--bake` and `--build` fail) and pushes the umbrella to
`flux.umbrella.tags`. The artifact push runs `flux push artifact`, so the
[Flux CLI](https://fluxcd.io/flux/cmd/) must be installed; pass extra args to it
with `--emitter-push-args`. Source and revision come from the git repository.
The objects are rendered before any build or push, so a config error stops the
run early.

Add `--emitter-flux-reconcile` to make Flux apply the new artifacts at once
instead of at their next sync interval. With `flux` it runs `flux reconcile
kustomization <release> --with-source -n <namespace>` for each unit's umbrella
Kustomization. With `flux-umbrella` it reconciles `<namespace>`: flux-operator
names the source and Kustomization of a FluxInstance `sync` after the
FluxInstance namespace (unless `spec.sync.name` is set). This needs access to
the cluster of the current kube context; in CI without cluster credentials, use
a Flux webhook `Receiver` instead.

Not supported (the command fails): `file://` charts, `kustomize`, and any
`helmArgs` other than `--skip-crds` (mapped to `crds: Skip`). Rendered secrets
end up in plain text in the output.

## Templating

Configuration values are rendered as Go templates **before** they reach Helm.
Squadron uses `<% %>` delimiters (so they don't clash with Helm's `{{ }}`) and
includes the full [Sprig](https://masterminds.github.io/sprig/) function set
plus Squadron-specific helpers:

| Helper            | Description                                              |
| ----------------- | -------------------------------------------------------- |
| `env "NAME"`      | Read an environment variable (errors if missing).        |
| `envDefault`      | Read an environment variable with a fallback.            |
| `file`            | Read and render a file from disk.                        |
| `git`             | Read git metadata (e.g. commit, branch).                 |
| `op` / `opDoc`    | Fetch secrets / documents from 1Password.                |
| `kubeseal`        | Encrypt a value with Sealed Secrets.                     |
| `quote`/`quoteAll`| Quote a value / all values in a list.                    |
| `toYaml`/`fromYaml`, `toJson`/`fromJson`, `toToml`/`fromToml` | Convert between formats. |

Within templates you can also reference the rendered configuration itself —
for example `.Squadron.<squadron>.<unit>.builds.<name>.tag` — to keep values in
sync with builds, as the [Quick Start](/guide/quickstart) shows.

::: warning Deprecated helpers
`indent`, `base64`, and `defaultIndex` still work but are deprecated; prefer the
Sprig equivalents.
:::
