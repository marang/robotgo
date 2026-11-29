---
type: C4 Component
title: "Wayland output client"
description: "Enumerates compositor outputs and collects geometry."
status: stable
groma:
  id: outputs
  parent: runtime
  code:
    - scanner: native-source
      file: internal/waylandoutput/client_linux.go
    - scanner: native-source
      file: internal/waylandoutput/geometry_linux.go
---

Enumerates compositor outputs and collects geometry.

[internal/waylandoutput/client_linux.go](https://entire.com/et/marang/robotgo/files/internal/waylandoutput/client_linux.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [internal/waylandoutput/geometry_linux.go](https://entire.com/et/marang/robotgo/files/internal/waylandoutput/geometry_linux.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3)

## Relationships

| Source | Target | Description | Technology |
| --- | --- | --- | --- |
| [Wayland output client](outputs.md) | [Desktop backend](../../../../../externals/desktop.md) | Request output information | Wayland client protocol |
