# GitHub-Hosted Hyprland Runner

This directory defines RobotGo's isolated Hyprland window and pointer evidence
image. The `Hyprland E2E` workflow runs it only on a fresh GitHub-hosted Ubuntu
runner.

The host loads Linux `vkms`, verifies that exactly one DRM card is backed by
that virtual driver, and passes only that card into the pinned Arch Linux
container. The runtime has no network, `/dev/input`, render node, host display
socket, writable source tree, checkout credentials, or physical GPU device.
Its only writable host mount is a dedicated, ephemeral transfer directory; the
container never receives the runner's complete temporary directory or GitHub
Actions command files. The host revalidates transferred evidence before it
publishes the summary or uploads artifacts.
The evidence supervisor owns a private seat manager. Hyprland owns one virtual
1280x720 output, a self-created `wev` window and a synthetic pointer.
These native, portal-free cells deliberately have no session bus.

The runtime proves:

- active title and PID lookup through Hyprland;
- exact active-window bounds at `(120,80) 480x320`;
- independently observed logical pointer coordinates at two fixture positions
  from fresh CGO and Pure-Go consumers (separate `hyprland-location` artifact);
- legacy/error-returning bounds parity;
- explicit unsupported contracts for portable handles, client bounds, and
  PID-targeted geometry;
- AddressSanitizer/LeakSanitizer execution;
- deterministic fixture, compositor, seat-manager, socket, log, and temporary
  directory cleanup on success and failure.

Only sanitized `evidence.json`, `test.log`, and `summary.md` files are retained.
The induced-failure job proves that private compositor logs and runtime state
are removed before the real cell runs.

Do not run the workflow wrapper against a developer's DRM device. Local work
should use the hermetic contract and compile gates documented in
[`TEST.md`](../../TEST.md); real execution belongs on the disposable hosted
`vkms` runner.
