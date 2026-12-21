---
title: "squadron emit"
---
# Squadron CLI Reference
## squadron emit

render units as resources for a GitOps tool (emitter: flux, flux-umbrella) and optionally build and push

```
squadron emit [SQUADRON] [UNIT...] [flags]
```

### Examples

```
  squadron emit --emitter flux storefinder frontend backend --namespace demo -- --set global.foomo.squadron.fleet=demo
  squadron emit --emitter flux storefinder frontend --namespace demo --build --push --emitter-push-args --insecure-registry --emitter-flux-reconcile
  squadron emit --emitter flux-umbrella --namespace demo --push --emitter-flux-reconcile
```

### Options

```
      --bake[=true|false]                     bakes or rebakes units
      --bake-args stringArray                 additional docker buildx bake args
      --build[=true|false]                    builds or rebuilds units
      --build-args stringArray                additional docker buildx build args
      --emitter string                        emitter to render the units for: flux (one artifact per unit) or flux-umbrella (the objects that pull in the unit artifacts)
      --emitter-flux-reconcile[=true|false]   after the push, reconcile with source: flux the umbrella Kustomization of each unit, flux-umbrella the flux-operator sync Kustomization (named after --emitter-namespace); needs cluster access
      --emitter-namespace string              namespace of the emitted objects (default: flux.namespace from the config, else flux-system)
      --emitter-push-args stringArray         additional emitter push args, after flux.pushArgs (flux push artifact, e.g. --insecure-registry)
  -h, --help[=true|false]                     help for emit
  -n, --namespace string                      set the namespace name or template (default, squadron-{{.Squadron}}-{{.Unit}}) (default "default")
      --output string                         write the output to the given path
      --parallel int                          run command in parallel (default 1)
      --push[=true|false]                     pushes built squadron units to the registry
      --push-args stringArray                 additional docker push args
      --raw[=true|false]                      print raw output without highlighting
      --tags strings                          list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

