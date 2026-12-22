---
title: Configure
description: Configure the tool.
---

## Options

Set the options. The [agent's options](/agent/2.55/options/) are documented apart.

### Advanced settings

TODO: write this section.

##### Too deep

Text.

## 

--8<-- "snippets/shared.md"
--8<-- "snippets/missing.md"

The TODO in the upstream tracker covers the rest.

## Send data to Lumen Cloud

```yaml
exporters:
  lumenhttp:
    endpoint: https://cloud.lumen.example
  # lumenhttp/backup:
  #   endpoint: https://backup.lumen.example
service:
  pipelines:
    traces:
      exporters: [lumenhttp]
```

Older releases call the exporter `lumenhttp`.
