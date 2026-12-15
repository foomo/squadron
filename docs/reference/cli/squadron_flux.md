---
title: "squadron flux"
---
# Squadron CLI Reference
## squadron flux

render units as Flux HelmRelease, HelmRepository and OCIRepository objects

```
squadron flux [SQUADRON] [UNIT...] [flags]
```

### Examples

```
  squadron flux storefinder frontend backend --namespace demo --flux-namespace flux-system -- --set global.foomo.squadron.fleet=demo
  squadron flux --namespace demo --push oci://registry.example.com/flux/demo:latest
```

### Options

```
      --flux-namespace string   namespace of the emitted Flux objects (default "flux-system")
  -h, --help[=true|false]       help for flux
  -n, --namespace string        set the namespace name or template (default, squadron-{{.Squadron}}-{{.Unit}}) (default "default")
      --output string           write the output to the given path
      --push string             push the output as OCI artifact with the flux CLI (oci://registry/repository:tag)
      --raw[=true|false]        print raw output without highlighting
      --tags strings            list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

