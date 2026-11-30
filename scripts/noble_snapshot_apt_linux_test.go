package scripts

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Run with a local Noble image, GnuPG, rootless bubblewrap and Podman:
// CGO_ENABLED=0 ROBOTGO_REQUIRE_NOBLE_APT_FIXTURE=1 go test -count=1 -run '^TestOfflineNobleSnapshotAPT$' ./scripts
// The static Go test executable is also the two private HTTP origins inside
// the network-less container. There is no host HTTP listener or package install.
const (
	aptFixtureImage = "ubuntu:24.04"
	aptGuestFlag    = "ROBOTGO_INSIDE_NOBLE_APT_FIXTURE"
	aptFixtureDir   = "/fixture"
	aptPool         = "pool/main/r/robotgo-apt-fixture/"
)

var aptFixtureNames = [...]string{"robotgo-apt-fixture-dep", "robotgo-apt-fixture"}
var aptFixtureCases = [...]string{"mirror-bytes", "snapshot-fallback", "local-deb", "missing", "wrong-hash", "truncated", "bad-signature", "bad-index", "missing-index", "interrupted"}

func aptFixtureFilename(name string) string { return name + "_1.0_all.deb" }

func TestOfflineNobleSnapshotAPT(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_NOBLE_APT_FIXTURE") != "1" {
		t.Skip("opt-in rootless offline Noble APT fixture")
	}
	if os.Geteuid() == 0 {
		t.Fatal("run with rootless Podman as an ordinary user")
	}
	// Let ordinary host cancellation unwind the foreground Podman job.
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	hostCommand := func(program string, input []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, program, args...)
		if program == "podman" {
			// Forward cancellation to the foreground container. Parent-death delivery
			// is attached to the spawning Linux thread; keep it until Wait returns.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 4 * time.Second
		}
		cmd.Stdin = bytes.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", program, err, stderr.Bytes(), out)
		}
		return out
	}
	if strings.TrimSpace(string(hostCommand("podman", nil, "--remote=false", "info", "--format", "{{.Host.Security.Rootless}}"))) != "true" {
		t.Fatal("Podman must use rootless storage and execution")
	}
	// No home, credential, real desktop, source tree or runtime socket is mounted.
	container := func(caps []string, args ...string) []string {
		cidfile := filepath.Join(t.TempDir(), "cid")
		t.Cleanup(func() {
			id, err := os.ReadFile(cidfile)
			if os.IsNotExist(err) {
				return
			} // Normal --rm also removes its cidfile.
			cid := strings.TrimSpace(string(id))
			if _, bad := hex.DecodeString(cid); err != nil || len(cid) != 64 || bad != nil {
				t.Errorf("invalid owned container ID: %v", err)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(ctx, "podman", "--remote=false", "rm", "--force", "--ignore", "--time=2", cid).CombinedOutput(); err != nil {
				t.Errorf("remove fixture container: %v: %s", err, out)
			}
		})
		// Bound even a hard-killed test/Podman client independently via conmon.
		opts := []string{"--remote=false", "run", "--rm", "--cidfile", cidfile, "--pull=never", "--network=none", "--http-proxy=false", "--init", "--timeout=90", "--stop-timeout=2", "--pids-limit=128", "--memory=384m", "--memory-swap=384m", "--cpus=1", "--security-opt=no-new-privileges", "--cap-drop=ALL"}
		for _, cap := range caps {
			opts = append(opts, "--cap-add="+cap)
		}
		return append(opts, args...)
	}
	public := t.TempDir()
	if err := os.Chmod(public, 0755); err != nil { // _apt needs the PUBLIC key, never the private signing home.
		t.Fatal(err)
	}
	writePublic := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(public, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	var index strings.Builder
	const localPackage = "robotgo-apt-fixture-local"
	for _, name := range append(aptFixtureNames[:], localPackage) {
		control := "Package: " + name + "\nVersion: 1.0\nArchitecture: all\nMaintainer: RobotGo <test@example.invalid>\nDescription: synthetic offline fixture\n"
		if name != aptFixtureNames[0] {
			control += "Depends: robotgo-apt-fixture-dep (= 1.0)\n"
		}
		// The non-compressed zero bytes allow an interrupted HTTP response to
		// leave an observable .deb partial. No maintainer scripts or user data.
		cmd := container(nil, "-i", aptFixtureImage, "sh", "-ec", `mkdir -p /tmp/pkg/DEBIAN; cat > /tmp/pkg/DEBIAN/control; truncate -s 128K /tmp/pkg/example; dpkg-deb -Znone --build /tmp/pkg /tmp/out.deb >/dev/null; cat /tmp/out.deb`)
		deb := hostCommand("podman", []byte(control), cmd...)
		filename := aptFixtureFilename(name)
		writePublic(filename, deb)
		if name == localPackage {
			continue
		} // Stand-in for the separately SHA256-verified kernel .deb, absent from every index.
		fmt.Fprintf(&index, "%sFilename: %s%s\nSize: %d\nSHA256: %x\n\n", control, aptPool, filename, len(deb), sha256.Sum256(deb))
	}
	packages := []byte(index.String())
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	if _, err := z.Write(packages); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	writePublic("Packages", packages)
	writePublic("Packages.gz", gz.Bytes())
	var release strings.Builder
	fmt.Fprintf(&release, "Origin: RobotGo fixture\nLabel: RobotGo fixture\nSuite: noble\nCodename: noble\nDate: %s\nArchitectures: %s\nComponents: main\nSHA256:\n", time.Now().UTC().Format(time.RFC1123Z), runtime.GOARCH)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"Packages", packages}, {"Packages.gz", gz.Bytes()}} {
		fmt.Fprintf(&release, " %x %d main/binary-%s/%s\n", sha256.Sum256(entry.data), len(entry.data), runtime.GOARCH, entry.name)
	}
	key, signed := signNobleFixture(t, ctx, release.String())
	writePublic("key.asc", key)
	writePublic("InRelease", signed)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper, err := filepath.Abs("../infrastructure/portal-runner/guest/snapshot-apt.sh")
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(helper); err != nil || !info.Mode().IsRegular() {
		t.Fatal("expected a regular production helper in this checkout")
	}
	// Only APT needs to switch to _apt and manage its files; KILL lets the
	// interruption case stop its own process group across the two container UIDs.
	args := container([]string{"CHOWN", "DAC_OVERRIDE", "SETGID", "SETUID", "KILL"}, "-v", public+":"+aptFixtureDir+":ro", "-v", self+":/fixture-runner:ro", "-v", helper+":/snapshot-apt.sh:ro", "-e", aptGuestFlag+"=1", aptFixtureImage, "/fixture-runner", "-test.v", "-test.run=^TestNobleAPTContainerOnly$", "-test.timeout=75s")
	out := hostCommand("podman", nil, args...)
	for _, name := range aptFixtureCases {
		if !bytes.Contains(out, []byte("--- PASS: TestNobleAPTContainerOnly/"+name+" (")) {
			t.Fatalf("missing live APT case %s: %s", name, out)
		}
	}
	t.Log(string(out))
}

// The signing home (including keys, revocation file and agent socket) lives
// only in this mount namespace. Its PID namespace dies with its parent even
// on SIGKILL. Stdin is the synthetic Release; stdout is public material only.
func nobleSignerArgs(t *testing.T, ctx context.Context) []string {
	t.Helper()
	const script = `g() { /usr/bin/gpg --no-options --batch --no-tty --pinentry-mode loopback --passphrase '' "$@"; }
g --quick-generate-key 'RobotGo APT fixture <test@example.invalid>' rsa2048 sign 0 </dev/null
g --armor --export </dev/null
g --output - --clearsign`
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv", "--cap-drop", "ALL",
		"--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LC_ALL", "C", "--setenv", "GNUPGHOME", "/private/keys",
		"--size", "16777216", "--tmpfs", "/private", "--perms", "0700", "--dir", "/private/keys", "--dir", "/tmp", "--dir", "/run", "--proc", "/proc", "--dev", "/dev"}
	// Resolve dependencies of these trusted OS programs only. Mount individual
	// ELF files, not /usr or a whole host library/config/credential directory.
	programs := []string{"/bin/sh", "/usr/bin/gpg", "/usr/bin/gpg-agent", "/usr/bin/gpgconf"}
	ldd := exec.CommandContext(ctx, "/usr/bin/ldd", programs...)
	ldd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := ldd.Output()
	if err != nil {
		t.Fatalf("resolve system signing libraries: %v", err)
	}
	libs, dirs := map[string]bool{}, map[string]bool{}
	for _, path := range strings.Fields(string(out)) {
		if filepath.IsAbs(path) && strings.Contains(filepath.Base(path), ".so") {
			libs[path] = true // Includes both ELF interpreter paths if ldd reports an alias.
			dirs[filepath.Dir(path)] = true
		}
	}
	for _, path := range append(programs, slices.Sorted(maps.Keys(libs))...) {
		args = append(args, "--ro-bind", path, path)
	}
	return append(args, "--setenv", "LD_LIBRARY_PATH", strings.Join(slices.Sorted(maps.Keys(dirs)), ":"), "--chdir", "/private", "--", "/bin/sh", "-ec", script)
}

func signNobleFixture(t *testing.T, parent context.Context, release string) ([]byte, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", nobleSignerArgs(t, ctx)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.Stdin = strings.NewReader(release)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	runtime.LockOSThread() // bubblewrap's parent-death signal is tied to the spawning thread
	defer runtime.UnlockOSThread()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("isolated fixture signing: %v: %s", err, diagnostics.Bytes())
	}
	const marker = "-----BEGIN PGP SIGNED MESSAGE-----"
	key, signature, ok := bytes.Cut(out, []byte(marker))
	if !ok || !bytes.HasPrefix(key, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n")) || !bytes.HasSuffix(bytes.TrimSpace(key), []byte("-----END PGP PUBLIC KEY BLOCK-----")) {
		t.Fatal("missing public signing output")
	}
	return key, append([]byte(marker), signature...)
}

// This entry point is a child of TestOfflineNobleSnapshotAPT, never a host test.
func TestNobleAPTContainerOnly(t *testing.T) {
	if os.Getenv(aptGuestFlag) != "1" {
		t.Skip("only inside the fixture container")
	}
	if _, err := os.Stat("/run/.containerenv"); err != nil || os.Geteuid() != 0 {
		t.Fatal("missing disposable Podman root")
	}
	if out, err := exec.Command("apt-get", "--version").Output(); err != nil || !bytes.HasPrefix(out, []byte("apt 2.8.3 (")) {
		t.Fatalf("expected Noble APT 2.8.3: %v, %s", err, out)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(aptFixtureDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	archives := map[string][]byte{}
	for _, name := range aptFixtureNames {
		filename := aptFixtureFilename(name)
		deb := read(filename)
		archives["/"+aptPool+filename] = deb
		// Preseed default archives with genuinely valid bytes. They MUST NOT make
		// a run pass when both configured origins fail. This is container-only.
		if err := os.WriteFile(filepath.Join("/var/cache/apt/archives", filename), deb, 0644); err != nil {
			t.Fatal(err)
		}
	}
	const dist = "/dists/noble/"
	metadata := map[string][]byte{dist + "InRelease": read("InRelease")}
	for _, name := range []string{"Packages", "Packages.gz"} {
		metadata[dist+"main/binary-"+runtime.GOARCH+"/"+name] = read(name)
	}
	for _, mode := range aptFixtureCases {
		t.Run(mode, func(t *testing.T) {
			var mirrorBytes, snapshotBytes, releaseRequests, signedIndex atomic.Int32
			unblock := make(chan struct{})
			defer close(unblock)
			server := func(mirror bool) *httptest.Server {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					p := r.URL.Path
					if b, ok := metadata[p]; ok && !mirror {
						if p == dist+"InRelease" {
							releaseRequests.Add(1)
						}
						if mode == "missing-index" {
							http.NotFound(w, r)
							return
						}
						if strings.HasPrefix(p, dist+"main/") {
							signedIndex.Add(1)
							if mode == "bad-index" {
								b = bytes.Clone(b)
								b[len(b)-1] ^= 1
							}
						}
						if p == dist+"InRelease" && mode == "bad-signature" {
							b = bytes.Replace(b, []byte("Label: RobotGo"), []byte("Label: BadGuy"), 1)
						}
						_, _ = w.Write(b)
						return
					}
					b, allowed := archives[p]
					if !allowed {
						if mirror || !strings.HasPrefix(p, dist) {
							t.Errorf("unexpected request: mirror=%t path=%q", mirror, p)
						}
						http.NotFound(w, r)
						return
					}
					if mirror {
						mirrorBytes.Add(1)
					} else {
						snapshotBytes.Add(1)
					}
					switch {
					case mode == "interrupted" && mirror:
						w.Header().Set("Content-Length", fmt.Sprint(len(b)))
						_, _ = w.Write(b[:len(b)/2])
						w.(http.Flusher).Flush()
						select {
						case <-r.Context().Done():
						case <-unblock:
						}
						return
					case mode == "wrong-hash":
						b = bytes.Clone(b)
						b[len(b)-1] ^= 1
					case mode == "truncated":
						b = b[:len(b)/2]
					case (mode == "mirror-bytes" || mode == "local-deb") && mirror, mode == "snapshot-fallback" && !mirror:
					default:
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(b)
				}))
				t.Cleanup(s.Close)
				return s
			}
			snapshot, mirror := server(false), server(true)
			const transaction = `set -euo pipefail
source /snapshot-apt.sh
download_selected() {
  echo 'selected by verified metadata'
  local target=robotgo-apt-fixture
  local -a expected=(robotgo-apt-fixture-dep)
  if [[ $1 == local-deb ]]; then target=/fixture/robotgo-apt-fixture-local_1.0_all.deb; else expected+=(robotgo-apt-fixture); fi
  snapshot_apt_get --download-only -y --no-install-recommends install "$target" || return $?
  echo 'APT accepted archive bytes'
  local -a files=("$snapshot_apt_dir"/archives/*.deb)
  [[ ${#files[@]} == ${#expected[@]} ]] || return 1
  local name
  for name in "${expected[@]}"; do
    cmp "$snapshot_apt_dir/archives/${name}_1.0_all.deb" "/fixture/${name}_1.0_all.deb" || return 1
  done
  echo 'verified selected packages'
}
with_snapshot_apt "$1" "$2" /fixture/key.asc noble main download_selected "$3"`
			cmd := exec.CommandContext(t.Context(), "bash", "-c", transaction, "fixture", snapshot.URL, mirror.URL, mode)
			var out []byte
			var err error
			if mode == "interrupted" {
				out, err = interruptPartialAPT(t, cmd)
			} else {
				out, err = cmd.CombinedOutput()
			}
			ok := mode == "mirror-bytes" || mode == "snapshot-fallback" || mode == "local-deb"
			if (err == nil) != ok || bytes.Contains(out, []byte("APT accepted archive bytes")) != ok || bytes.Contains(out, []byte("verified selected packages")) != ok {
				t.Fatalf("transaction success=%v want=%v: %s", err == nil, ok, out)
			}
			if releaseRequests.Load() == 0 || (mode == "bad-index" && signedIndex.Load() == 0) {
				t.Fatal("expected metadata fetch was never exercised")
			}
			if mode == "bad-signature" || mode == "bad-index" || mode == "missing-index" {
				if bytes.Contains(out, []byte("selected by verified metadata")) || mirrorBytes.Load() != 0 || snapshotBytes.Load() != 0 {
					t.Fatalf("untrusted metadata reached package selection: %s", out)
				}
			} else if signedIndex.Load() == 0 || mirrorBytes.Load() == 0 || ((mode == "mirror-bytes" || mode == "local-deb") && snapshotBytes.Load() != 0) || ((mode == "snapshot-fallback" || mode == "missing") && snapshotBytes.Load() == 0) {
				t.Fatalf("wrong origins: signed index=%d mirror packages=%d snapshot packages=%d: %s", signedIndex.Load(), mirrorBytes.Load(), snapshotBytes.Load(), out)
			}
			if leftovers, err := filepath.Glob("/var/tmp/robotgo-snapshot-apt.*"); err != nil || len(leftovers) != 0 {
				t.Fatalf("transaction state not cleaned: %q %v", leftovers, err)
			}
		})
	}
	for _, name := range append(aptFixtureNames[:], "robotgo-apt-fixture-local") {
		out, err := exec.Command("dpkg-query", "-W", "-f=${Status}", name).CombinedOutput()
		if absent, ok := err.(*exec.ExitError); !ok || absent.ExitCode() != 1 || !bytes.Contains(out, []byte("no packages found")) {
			t.Fatalf("expected no installed fixture package %s: %s (%v)", name, out, err)
		}
	}
}

// Signal just the fixture's own foreground process group. Confirm there was a
// nonempty on-disk partial before interruption, not a coincidental early exit.
func interruptPartialAPT(t *testing.T, cmd *exec.Cmd) ([]byte, error) {
	t.Helper()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := -cmd.Process.Pid
	deadline := time.Now().Add(8 * time.Second)
	observed := false
	for !observed && time.Now().Before(deadline) {
		partials, _ := filepath.Glob("/var/tmp/robotgo-snapshot-apt.*/archives/partial/*.deb")
		for _, f := range partials {
			if st, err := os.Stat(f); err == nil && st.Size() > 0 {
				observed = true
				break
			}
		}
		if !observed {
			time.Sleep(20 * time.Millisecond)
		}
	}
	signalErr := syscall.Kill(group, syscall.SIGTERM)
	err := cmd.Wait() // includes the combined-output pipe closing after helper/trap exit
	if !observed || signalErr != nil || err == nil {
		t.Fatalf("failed to interrupt a live partial: seen=%t signal=%v exit=%v: %s", observed, signalErr, err, log.Bytes())
	}
	return log.Bytes(), err
}
