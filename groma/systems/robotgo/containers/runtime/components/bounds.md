---
type: C4 Component
title: "Pure-Go Wayland display bounds"
description: "Requests a bounded output snapshot and computes individual or aggregate bounds."
status: stable
groma:
  id: bounds
  parent: runtime
  code:
    - scanner: native-source
      file: wayland_output_linux_nocgo.go
---

Requests a bounded output snapshot and computes individual or aggregate bounds.

[wayland_output_linux_nocgo.go](https://entire.com/et/marang/robotgo/files/wayland_output_linux_nocgo.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3)

## Relationships

| Source | Target | Description | Technology |
| --- | --- | --- | --- |
| [wayland_output_linux_nocgo.go](../../../../../../wayland_output_linux_nocgo.go) | [internal/waylandoutput/client_linux.go](../../../../../../internal/waylandoutput/client_linux.go) | Enumerate available Wayland outputs | Go |
