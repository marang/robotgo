---
type: Groma Flow
title: "Inspect a desktop display"
description: "A Go application calls RobotGo to obtain display information. On a supported Wayland session its output client reads compositor-advertised state and resolves the display geometry."
groma:
  id: inspect-a-desktop-display
---

A Go application calls RobotGo to obtain display information. On a supported Wayland session its output client reads compositor-advertised state and resolves the display geometry.

## Steps

| From | To | Action |
| --- | --- | --- |
| [Go developer](../actors/user.md) | [Pure-Go Wayland display bounds](../systems/robotgo/containers/runtime/components/bounds.md) | Call the display API from a Go application |
| [Pure-Go Wayland display bounds](../systems/robotgo/containers/runtime/components/bounds.md) | [Wayland output client](../systems/robotgo/containers/runtime/components/outputs.md) | Enumerate available Wayland outputs |
| [Wayland output client](../systems/robotgo/containers/runtime/components/outputs.md) | [Desktop backend](../externals/desktop.md) | Request output information |
| [Desktop backend](../externals/desktop.md) | [RobotGo in the client process](../systems/robotgo/containers/runtime/container.md) | Return the available output geometry |
