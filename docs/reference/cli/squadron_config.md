---
title: "squadron config"
---
# Squadron CLI Reference
## squadron config

generate and view the squadron config

```
squadron config [SQUADRON] [UNIT...] [flags]
```

### Examples

```
  squadron config storefinder frontend backend
```

### Options

```
  -h, --help[=true|false]        help for config
      --no-render[=true|false]   don't render the config template
      --output string            write the output to the given path
      --raw[=true|false]         print raw output without highlighting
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

