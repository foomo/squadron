---
title: "squadron schema"
---
# Squadron CLI Reference
## squadron schema

generate squadron json schema

```
squadron schema [SQUADRON] [flags]
```

### Examples

```
  squadron schema
```

### Options

```
      --base-schema string   Base schema to use (default "https://raw.githubusercontent.com/foomo/squadron/refs/heads/main/squadron.schema.json")
  -h, --help[=true|false]    help for schema
      --output string        write the output to the given path
      --raw[=true|false]     print raw output without highlighting
      --tags strings         list of tags to include (any match) or exclude with a '-' prefix (can specify multiple or separate values with commas: tag1,tag2,-tag3)
```

### Options inherited from parent commands

```
  -d, --debug[=true|false]   show all output
  -f, --file strings         specify alternative squadron files (default [squadron.yaml])
      --format string        output format: text or json (default: json when run by a coding agent, otherwise text)
```

### SEE ALSO

* [squadron](/reference/cli/squadron.html)	 - Docker compose for kubernetes

