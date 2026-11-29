---
type: Groma Project
title: "RobotGo"
description: "Provides a Go API for desktop input, display capture and window management across supported platform backends."
groma:
  profile: architecture
---

Provides a Go API for desktop input, display capture and window management across supported platform backends.

## How it works

A Go application calls RobotGo to obtain display information. On a supported Wayland session its output client reads compositor-advertised state and resolves the display geometry.

[README.md](https://entire.com/et/marang/robotgo/files/README.md?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [internal/waylandoutput/client_linux.go](https://entire.com/et/marang/robotgo/files/internal/waylandoutput/client_linux.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [internal/waylandoutput/geometry_linux.go](https://entire.com/et/marang/robotgo/files/internal/waylandoutput/geometry_linux.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3)

## Verification

The native definition verifies the mirror commit and tree, runs Linux CGO and pure-Go coverage, X11 and Wayland tests, and waits for the matching hosted macOS and Windows result. GitHub run identity and allocation are checked separately from OVH Linux results.

[.dagu/pipeline.yaml](https://entire.com/et/marang/robotgo/files/.dagu/pipeline.yaml?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [scripts/ci.sh](https://entire.com/et/marang/robotgo/files/scripts/ci.sh?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [internal/compositorevidence/evidence.go](https://entire.com/et/marang/robotgo/files/internal/compositorevidence/evidence.go?ref=ac2f2e322cebde947c9d89d43e957175c97597c3) · [.github/workflows/go.yml](https://entire.com/et/marang/robotgo/files/.github/workflows/go.yml?ref=ac2f2e322cebde947c9d89d43e957175c97597c3)

## Hosted platform evidence

The ordinary mirror workflow records hosted macOS and Windows jobs against the source revision. The fork also has separately dispatched Linux ScreenCast and RemoteDesktop workflows and a scheduled dependency check. Compare each run’s event and attempt when reviewing external evidence. [Platform run](https://github.com/marang/robotgo/actions/runs/46237929639) · [ScreenCast run](https://github.com/marang/robotgo/actions/runs/46237972839) · [RemoteDesktop run](https://github.com/marang/robotgo/actions/runs/46237974213)

## Source revision

Checked against [main in native Entire](https://entire.com/et/marang/robotgo) at `ac2f2e322cebde947c9d89d43e957175c97597c3` on 29 November 2026. [Repository maps](https://automation.izoone.com/system/repos/)
