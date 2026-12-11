---
title: "squadron diff"
---
# Squadron CLI Reference
## squadron diff

shows the diff between the installed and local chart

```
squadron diff [SQUADRON] [UNIT...] [flags]
```

### Examples

```
  squadron diff storefinder frontend backend --namespace demo
```

### Options

```
      --full[=true|false]   show the full manifests instead of only the changed lines
  -h, --help[=true|false]   help for diff
  -n, --namespace string    set the namespace name or template (default, squadron-{{.Squadron}}-{{.Unit}}) (default "default")
      --parallel int        run command in parallel (default 1)
      --raw[=true|false]    print raw output without highlighting
      --tags strings        list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

