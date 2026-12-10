---
title: "squadron up"
---
# Squadron CLI Reference
## squadron up

installs the squadron or given units

```
squadron up [SQUADRON] [UNIT...] [flags]
```

### Examples

```
  squadron up storefinder frontend backend --namespace demo --build --push -- --dry-run
```

### Options

```
      --bake[=true|false]        bakes or rebakes units
      --bake-args stringArray    additional docker buildx bake args
      --build[=true|false]       builds or rebuilds units
      --build-args stringArray   additional docker buildx build args
  -h, --help[=true|false]        help for up
  -n, --namespace string         set the namespace name or template (default, squadron-{{.Squadron}}-{{.Unit}}) (default "default")
      --parallel int             run command in parallel (default 1)
      --push[=true|false]        pushes built squadron units to the registry
      --push-args stringArray    additional docker push args
      --tags strings             list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

