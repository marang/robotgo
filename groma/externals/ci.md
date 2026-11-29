---
type: C4 System
title: "Dagu CI on OVH"
description: "The native definition verifies the mirror commit and tree, runs Linux CGO and pure-Go coverage, X11 and Wayland tests, and waits for the matching hosted macOS and Windows result. GitHub run identity and allocation are checked separately from OVH Linux results."
status: stable
groma:
  id: ci
---

The native definition verifies the mirror commit and tree, runs Linux CGO and pure-Go coverage, X11 and Wayland tests, and waits for the matching hosted macOS and Windows result. GitHub run identity and allocation are checked separately from OVH Linux results.

[.dagu/pipeline.yaml](https://entire.com/et/marang/robotgo/files/.dagu/pipeline.yaml?ref=ac2f2e322cebde947c9d89d43e957175c97597c3)

## Relationships

| Source | Target | Description | Technology |
| --- | --- | --- | --- |
| [Dagu CI on OVH](ci.md) | [GitHub Actions](platforms.md) | Mirror the exact commit and tree for hosted tests | Git mirror and GitHub Actions |
| [Dagu CI on OVH](ci.md) | [Entire-Dagu](integration.md) | Expose the attempt, source evidence and test outcomes | Dagu API |
