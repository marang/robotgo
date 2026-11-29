---
type: Groma Flow
title: "Verify Linux and hosted platforms"
description: "The native definition verifies the mirror commit and tree, runs Linux CGO and pure-Go coverage, X11 and Wayland tests, and waits for the matching hosted macOS and Windows result. GitHub run identity and allocation are checked separately from OVH Linux results."
groma:
  id: verify-linux-and-hosted-platforms
---

The native definition verifies the mirror commit and tree, runs Linux CGO and pure-Go coverage, X11 and Wayland tests, and waits for the matching hosted macOS and Windows result. GitHub run identity and allocation are checked separately from OVH Linux results.

## Steps

| From | To | Action |
| --- | --- | --- |
| [Entire](../externals/entire.md) | [Entire-Dagu](../externals/integration.md) | Deliver the signed branch or main event |
| [Entire-Dagu](../externals/integration.md) | [Dagu CI on OVH](../externals/ci.md) | Request the fixed workflow for the exact commit |
| [Dagu CI on OVH](../externals/ci.md) | [GitHub Actions](../externals/platforms.md) | Mirror the exact commit and tree for hosted tests |
| [GitHub Actions](../externals/platforms.md) | [Dagu CI on OVH](../externals/ci.md) | Supply the matching platform run and attempt |
| [Dagu CI on OVH](../externals/ci.md) | [Entire-Dagu](../externals/integration.md) | Expose the attempt, source evidence and test outcomes |
| [Entire-Dagu](../externals/integration.md) | [Entire](../externals/entire.md) | Publish the verified branch check |
