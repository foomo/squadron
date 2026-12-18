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
installed. Per unit it emits a `HelmRelease` with the same release name,
target namespace and storage namespace that `up` uses, plus its chart source:

- `chart.repository: https://…` → one shared `HelmRepository` per URL.
- `chart.name: oci://…` (no repository) → one `OCIRepository` per unit,
  selecting `chart.version` as a semver range (`*` when empty).

Values include `global` and `global.foomo.squadron.{name,unit}`; pass extra
values with `-- --set key=value` (one plain pair per `--set`, no lists, commas
or escapes). Units depend on every unit of the next higher `priority` via
`dependsOn`. Like `up`, releases do not wait for resources to become ready
(`disableWait`), so `dependsOn` means "installed". All objects go into
one namespace (`--emitter-namespace`, else `flux.namespace`, else `flux-system`),
so release names must be unique across all selected units.

Override the generated spec per unit with the `flux` field (see
[configuration](./configuration.md#unit-flux)).

Like `up`, `emit` builds images with `--bake` and `--build`. With `--push` it
pushes the units' images first (`--push-args` go to `docker push`), then the
rendered objects as an OCI artifact to every ref in `flux.tags` (see
[configuration](./configuration.md#flux-artifact)). The artifact push runs
`flux push artifact`, so the [Flux CLI](https://fluxcd.io/flux/cmd/) must be
installed; pass extra args to it with `--emitter-push-args`. Source and
revision come from the git repository. The objects are rendered before any
build or push, so a config error stops the run early.

Add `--emitter-flux-reconcile` to make Flux apply the new artifact at once
instead of at its next sync interval. It runs `flux reconcile kustomization
<namespace> --with-source -n <namespace>` with the emitter namespace: flux-operator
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
