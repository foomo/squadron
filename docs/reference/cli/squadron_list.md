---
title: "squadron list"
---
# Squadron CLI Reference
## squadron list

list squadron units

```
squadron list [SQUADRON] [flags]
```

### Examples

```
  squadron list storefinder
```

### Options

```
  -h, --help[=true|false]            help for list
      --output string                write the output to the given path
      --tags strings                 list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
      --with-bakes[=true|false]      include bakes
      --with-builds[=true|false]     include builds
      --with-charts[=true|false]     include charts
      --with-priority[=true|false]   include priority
      --with-tags[=true|false]       include tags
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

