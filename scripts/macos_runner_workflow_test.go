package scripts

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestMacOSWorkflowKeepsARM64CoverageOnOneRunner(t *testing.T) {
	t.Parallel()
	workflow := readWorkflow(t, "../.github/workflows/go.yml")
	native := macOSWorkflowSection(t, workflow, "  test:\n", "  nocgo:\n")
	for _, required := range []string{
		"name: test (${{ matrix.os }})",
		`os: ${{ fromJSON(!inputs.release-validation && startsWith(github.ref, 'refs/heads/ci/entire/') && '["macOS-latest", "windows-latest"]' || '["ubuntu-latest", "macOS-latest", "windows-latest"]') }}`,
		"runner: ${{ startsWith(github.ref, 'refs/heads/ci/entire/') && 'macos-26' || 'macos-15' }}",
		"runs-on: ${{ matrix.runner || matrix.os }}",
		"run: go build -v .",
		"run: go test -count=1 -v ./...",
		"go run ./internal/cmd/apicompat -variant darwin-cgo",
	} {
		if !strings.Contains(native, required) {
			t.Errorf("native ARM64 job omits %q", required)
		}
	}
	for _, step := range []struct {
		name     string
		required []string
	}{
		{
			name: "Verify native macOS ARM64 runner",
			required: []string{
				`test "$(uname -m)" = arm64`,
				`test "$(go env GOARCH)" = arm64`,
				`test "$(go env CGO_ENABLED)" = 1`,
			},
		},
		{
			name: "Test Pure-Go macOS ARM64 build",
			required: []string{
				`CGO_ENABLED: "0"`,
				"run: go test -count=1 -v ./...",
			},
		},
		{
			name: "Test Pure-Go macOS ARM64 input preflight",
			required: []string{
				`CGO_ENABLED: "0"`,
				`-run "^TestPureGoDarwinInputRuntime$"`,
				"-count=1 -timeout=30s -v .",
			},
		},
	} {
		block := macOSWorkflowSection(t, native,
			"      - name: "+step.name+"\n", "      - ")
		if !strings.Contains(block, "if: runner.os == 'macOS'") {
			t.Errorf("%s must execute on the native macOS lane", step.name)
		}
		for _, required := range step.required {
			if !strings.Contains(block, required) {
				t.Errorf("%s omits %q", step.name, required)
			}
		}
	}
	if strings.Contains(native, "continue-on-error:") {
		t.Fatal("native and Pure-Go ARM64 failures must block the protected job")
	}
}

func TestMacOSPureGoWorkflowUsesIntelWithoutRenamingProtectedChecks(t *testing.T) {
	t.Parallel()
	workflow := readWorkflow(t, "../.github/workflows/go.yml")
	pureGo := macOSWorkflowSection(t, workflow, "  nocgo:\n", "  x11-backend-evidence:\n")
	for _, required := range []string{
		"name: nocgo (${{ matrix.os }})",
		"runs-on: ${{ matrix.runner || matrix.os }}",
		`os: ${{ fromJSON(!inputs.release-validation && startsWith(github.ref, 'refs/heads/ci/entire/') && '["macOS-latest", "windows-latest"]' || '["ubuntu-latest", "macOS-latest", "windows-latest"]') }}`,
		"- os: macOS-latest\n            runner: macos-26-intel",
		"name: Test Pure-Go build",
		`CGO_ENABLED: "0"`,
		"run: go test -count=1 -v ./...",
		"name: Test Pure-Go macOS input preflight",
		`-run "^TestPureGoDarwinInputRuntime$"`,
		"name: Test Pure-Go Windows input desktop",
		"name: Test Pure-Go Windows window and paste desktop",
		"name: Test Pure-Go X11 input with Xvfb",
	} {
		if !strings.Contains(pureGo, required) {
			t.Errorf("Pure-Go runner allocation omits %q", required)
		}
	}
	if strings.Contains(pureGo, "continue-on-error:") {
		t.Fatal("Pure-Go failures must remain blocking")
	}
	quartz := macOSWorkflowSection(t, pureGo, "      - name: Test Quartz key construction on Intel\n", "      - ")
	for _, required := range []string{
		"if: runner.os == 'macOS'", `CGO_ENABLED: "1"`,
		"-run '^TestNativeDarwinKeyEvents$/^CoreGraphics$'", `.Action == "pass" and .Test == "TestNativeDarwinKeyEvents/CoreGraphics"`,
		"'PASS: TestNativeDarwinKeyEvents/CoreGraphics'",
	} {
		if !strings.Contains(quartz, required) {
			t.Errorf("Intel CGO create-only fixture omits %q", required)
		}
	}
	intel := macOSWorkflowSection(t, pureGo,
		"      - name: Verify Pure-Go macOS Intel runner\n", "      - ")
	for _, required := range []string{
		"if: runner.os == 'macOS'",
		`test "$(uname -m)" = x86_64`,
		`test "$(go env GOARCH)" = amd64`,
	} {
		if !strings.Contains(intel, required) {
			t.Errorf("Pure-Go Intel host verification omits %q", required)
		}
	}
}

func TestMacOSOwnedWindowEvidenceOnBothHostedArchitectures(t *testing.T) {
	t.Parallel()
	workflow := readWorkflow(t, "../.github/workflows/go.yml")
	for _, job := range [][2]string{{"test", "nocgo"}, {"nocgo", "x11-backend-evidence"}} {
		section := macOSWorkflowSection(t, workflow, "  "+job[0]+":\n", "  "+job[1]+":\n")
		step := macOSWorkflowSection(t, section, "      - name: Verify macOS owned-window lifecycle\n", "      - ")
		for _, required := range []string{
			"if: ${{ !cancelled() && (success() || steps.macos_capture.outcome == 'failure') && runner.os == 'macOS' && runner.environment == 'github-hosted' && github.repository == 'marang/robotgo' && startsWith(github.ref, 'refs/heads/ci/entire/') }}",
			"run: bash scripts/run-macos-window-evidence.sh",
		} {
			if !strings.Contains(step, required) {
				t.Errorf("%s owned-window step omits %q", job[0], required)
			}
		}
		capture := strings.Index(section, "Verify macOS synthetic capture pixels")
		window := strings.Index(section, "Verify macOS owned-window lifecycle")
		if capture < 0 || capture > window {
			t.Errorf("%s must capture the synthetic pixels before running the window lifecycle", job[0])
		}
	}
}

func macOSWorkflowSection(t *testing.T, text, start, end string) string {
	t.Helper()
	first := strings.Index(text, start)
	if first < 0 {
		t.Fatalf("workflow section %q is missing", start)
	}
	rest := text[first+len(start):]
	last := strings.Index(rest, end)
	if last < 0 {
		t.Fatalf("workflow section %q has no boundary %q", start, end)
	}
	return rest[:last]
}

func TestMacOSMediaConstructionRequiresAnActualRoundTrip(t *testing.T) {
	t.Parallel()
	workflow := readWorkflow(t, "../.github/workflows/go.yml")
	for _, job := range [][2]string{{"test", "nocgo"}, {"nocgo", "x11-backend-evidence"}} {
		section := macOSWorkflowSection(t, workflow, "  "+job[0]+":\n", "  "+job[1]+":\n")
		step := macOSWorkflowSection(t, section, "      - name: Verify Pure-Go macOS media event construction\n", "      - ")
		if !strings.Contains(step, "if: runner.os == 'macOS'") || !strings.Contains(step, "run: bash scripts/check-macos-media-construction.sh") {
			t.Fatalf("%s is missing the native media construction check", job[0])
		}
	}
	if runtime.GOOS == "windows" {
		return // Go runs the shell fixture on Unix; both lane definitions are checked everywhere.
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed for the shell fixture")
	}
	const fixture = `
uname() { echo Darwin; }
go() {
  [[ $CGO_ENABLED == 0 && $ROBOTGO_REQUIRE_DARWIN_MEDIA_CONSTRUCTION == 1 ]] || return 2
  printf '%s\n' "$TEST_EVENTS"
  return "$TEST_EXIT"
}
export -f uname go
export TEST_EVENTS="$1" TEST_EXIT="$2"
exec bash ./check-macos-media-construction.sh
`
	const pass = `{"Action":"pass","Test":"TestDarwinMediaEventConstruction/AppKitRoundTrip"}`
	for _, tc := range []struct {
		name, events, exit string
		wantPass           bool
	}{
		{"round-trip", pass, "0", true},
		{"suite-only", `{"Action":"pass","Test":"TestDarwinMediaEventConstruction"}`, "0", false},
		{"skipped", strings.Replace(pass, "pass", "skip", 1), "0", false},
		{"failed-command", pass, "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", fixture, "fixture", tc.events, tc.exit)
			if out, err := cmd.CombinedOutput(); (err == nil) != tc.wantPass {
				t.Fatalf("qualification: %v: %s", err, out)
			}
		})
	}
}
