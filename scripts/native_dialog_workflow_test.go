package scripts

import (
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPureGoAlertPlatformSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		os, adapter string
		desktop     bool
	}{
		{"darwin", "darwin", true}, {"windows", "windows", true},
		// iOS satisfies Go's darwin tag but must keep its unsupported result.
		{"ios", "unsupported", false}, {"freebsd", "unsupported", false},
		{"linux", "", false}, {"android", "", false},
	} {
		t.Run(tc.os, func(t *testing.T) {
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = tc.os, "arm64", false
			for _, name := range []string{"desktop", "darwin", "windows", "unsupported"} {
				included, err := ctx.MatchFile("..", "robotgo_nocgo_alert_"+name+".go")
				if err != nil || included != (name == tc.adapter || (name == "desktop" && tc.desktop)) {
					t.Errorf("adapter %s: included=%t err=%v", name, included, err)
				}
			}
		})
	}
}

func TestNativeDialogsOnlyRunOnIsolatedCI(t *testing.T) {
	t.Parallel()
	workflow := readWorkflow(t, "../.github/workflows/go.yml")
	for _, job := range [][2]string{{"test", "nocgo"}, {"nocgo", "x11-backend-evidence"}} {
		section := macOSWorkflowSection(t, workflow, "  "+job[0]+":\n", "  "+job[1]+":\n")
		step := macOSWorkflowSection(t, section, "      - name: Verify Pure-Go native dialogs\n", "      - ")
		for _, guard := range []string{"runner.os == 'macOS'", "runner.environment == 'github-hosted'",
			"github.repository == 'marang/robotgo'", "startsWith(github.ref, 'refs/heads/ci/entire/')", "run: bash scripts/check-native-dialogs.sh"} {
			if !strings.Contains(step, guard) {
				t.Errorf("%s dialog gate omits %q", job[0], guard)
			}
		}
		if strings.Contains(step, "runner.os == 'Windows'") != (job[0] == "nocgo") {
			t.Errorf("%s: Windows dialogs belong only to the Pure-Go job", job[0])
		}
	}
}

func TestNativeDialogsRequireEachResponse(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture; real Windows CI exercises the native command")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not available for shell fixture")
	}
	// The command shims cannot discover a display or launch UI. Sourcing the
	// script in an if condition models shells that suppress errexit in compound
	// contexts, so every security guard must fail explicitly.
	const gitShim = `#!/bin/sh
if [ "$TEST_CASE" = git-error ]; then exit 41; fi
if [ "$TEST_CASE" = stale ]; then printf '%s\n' stale; else printf '%s\n' "$GITHUB_SHA"; fi
`
	const goShim = `#!/bin/sh
printf '%s\n' go >>"$TEST_TRACE"
if [ "$1" = env ]; then printf '%s\n' "$TEST_OS"; exit 0; fi
[ "$CGO_ENABLED" = 0 ] || exit 1
case "$TEST_OS:$*" in
  windows:*)
    [ "$ROBOTGO_REQUIRE_WINDOWS_ALERT_INTEGRATION" = 1 ] || exit 1
    suite=TestPureGoWindowsAlertRuntime
    cases=' /Accept /Cancel /TitlebarClose /CancelCleanup'
    ;;
  darwin:*' ./internal/darwinalert')
    suite=TestPureGoDarwinAlertOwnedNotificationCancel
    cases=''
    ;;
  darwin:*)
    [ "$ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION" = 1 ] || exit 1
    suite=TestPureGoDarwinAlertIntegration
    cases=' /SwiftNativeControl /Accept /Reject /CancelCleanup /Abort'
    ;;
esac
printf '{"Action":"pass","Test":"%s"}\n' "$suite"
for scenario in $cases; do
  action=pass
  if [ "$TEST_CASE" = skip ] && [ "$scenario" = /Accept ]; then action=skip; fi
  if [ "$TEST_CASE" = no-control ] && [ "$scenario" = /SwiftNativeControl ]; then action=skip; fi
  printf '{"Action":"%s","Test":"%s%s"}\n' "$action" "$suite" "$scenario"
done
[ "$TEST_CASE" != failure ]
`
	for _, osName := range []string{"darwin", "windows"} {
		conditions := []string{
			"complete", "skip", "failure", "runner", "repository", "sha", "ref", "git-error", "stale",
		}
		if osName == "darwin" {
			conditions = append(conditions, "no-control")
		}
		for _, condition := range conditions {
			t.Run(osName+"/"+condition, func(t *testing.T) {
				bin := t.TempDir()
				writeNativeDialogShim(t, filepath.Join(bin, "git"), gitShim)
				writeNativeDialogShim(t, filepath.Join(bin, "go"), goShim)
				trace := filepath.Join(bin, "go-called")
				sha := "1234567890123456789012345678901234567890"
				runner, repository, ref := "github-hosted", "marang/robotgo", "refs/heads/ci/entire/"+sha
				switch condition {
				case "runner":
					runner = "self-hosted"
				case "repository":
					repository = "foreign/repository"
				case "sha":
					sha = "not-a-sha"
				case "ref":
					ref = "refs/heads/main"
				}
				guardRejected := condition == "runner" || condition == "repository" || condition == "sha" ||
					condition == "ref" || condition == "git-error" || condition == "stale"
				command := "exec bash ./check-native-dialogs.sh"
				if guardRejected {
					command = "if . ./check-native-dialogs.sh; then exit 0; else exit $?; fi"
				}
				cmd := exec.Command("bash", "-c", command)
				cmd.Env = []string{
					"PATH=" + bin + ":" + os.Getenv("PATH"),
					"BASH_COMPAT=32",
					"RUNNER_ENVIRONMENT=" + runner,
					"GITHUB_REPOSITORY=" + repository,
					"GITHUB_SHA=" + sha,
					"GITHUB_REF=" + ref,
					"TEST_OS=" + osName,
					"TEST_CASE=" + condition,
					"TEST_TRACE=" + trace,
				}
				if out, err := cmd.CombinedOutput(); (err == nil) != (condition == "complete") {
					t.Fatalf("gate: %v: %s", err, out)
				}
				if _, err := os.Stat(trace); guardRejected && !os.IsNotExist(err) {
					t.Fatalf("rejected guard reached go/GUI path: %v", err)
				}
			})
		}
	}
}

func writeNativeDialogShim(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}
