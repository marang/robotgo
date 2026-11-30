package scripts

import (
	"go/build"
	"os/exec"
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
	// Neither fake command can discover a display or launch a UI. Drive the
	// real receipt parser with complete, skipped, and failed Go results.
	const fixture = `
export RUNNER_ENVIRONMENT=github-hosted GITHUB_REPOSITORY=marang/robotgo
export GITHUB_SHA=1234567890123456789012345678901234567890
export GITHUB_REF=refs/heads/ci/entire/$GITHUB_SHA
export TEST_OS=$1 TEST_CASE=$2
git() { if [[ $TEST_CASE == stale ]]; then echo stale; else echo "$GITHUB_SHA"; fi; }
go() {
  if [[ $1 == env ]]; then echo "$TEST_OS"; return; fi
  [[ $CGO_ENABLED == 0 ]] || return 1
  if [[ $TEST_OS == windows ]]; then
    [[ $ROBOTGO_REQUIRE_WINDOWS_ALERT_INTEGRATION == 1 ]] || return 1
    suite=TestPureGoWindowsAlertRuntime
    cases=("" /Accept /Cancel /TitlebarClose /CancelCleanup)
  elif [[ ${!#} == ./internal/darwinalert ]]; then
    suite=TestPureGoDarwinAlertOwnedNotificationCancel
    cases=("")
  else
    [[ $ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION == 1 ]] || return 1
    suite=TestPureGoDarwinAlertIntegration
    cases=("" /Accept /Reject /CancelCleanup /Abort)
  fi
  for scenario in "${cases[@]}"; do
    action=pass
    if [[ $TEST_CASE == skip && ( $scenario == /Accept ) ]]; then action=skip; fi
    printf '{"Action":"%s","Test":"%s%s"}\n' "$action" "$suite" "$scenario"
  done
  [[ $TEST_CASE != failure ]]
}
export -f git go
exec bash ./check-native-dialogs.sh
`
	for _, osName := range []string{"darwin", "windows"} {
		for _, condition := range []string{"complete", "skip", "failure", "stale"} {
			t.Run(osName+"/"+condition, func(t *testing.T) {
				cmd := exec.Command("bash", "-c", fixture, "fixture", osName, condition)
				if out, err := cmd.CombinedOutput(); (err == nil) != (condition == "complete") {
					t.Fatalf("gate: %v: %s", err, out)
				}
			})
		}
	}
}
