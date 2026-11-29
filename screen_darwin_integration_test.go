//go:build darwin && darwinintegration

package robotgo

import (
	"bufio"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type darwinCaptureRegion struct {
	X, Y, Width, Height int
	Scale               float64
}

func TestDarwinCaptureSyntheticWindow(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_DARWIN_CAPTURE_INTEGRATION") != "1" {
		t.Skip("requires an isolated macOS GUI runner with Screen Recording granted")
	}
	fixture := os.Getenv("ROBOTGO_DARWIN_CAPTURE_FIXTURE")
	if !filepath.IsAbs(fixture) {
		t.Fatal("run the synthetic capture fixture through scripts/run-macos-capture-evidence.sh")
	}
	granted, supported, err := darwinScreenCapturePreflight()
	if err != nil || !supported || !granted {
		t.Fatalf("Screen Recording preflight supported=%t granted=%t: %v", supported, granted, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fixture)
	cmd.WaitDelay = time.Second
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		t.Fatalf("start synthetic AppKit fixture: %v", err)
	}
	defer func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("stop synthetic AppKit fixture: %v", err)
		}
	}()
	reader := bufio.NewScanner(output)
	var region darwinCaptureRegion
	if json.Unmarshal([]byte(readDarwinFixtureReply(t, reader, ctx)), &region) != nil ||
		region.Width != 224 || region.Height != 160 ||
		region.Scale < 1 || region.Scale > 4 || math.IsNaN(region.Scale) {
		t.Fatal("synthetic capture region is invalid")
	}

	checkDarwinFixtureVisibility(t, input, reader, ctx)
	t.Log("synthetic window exclusively covers the requested region")
	img, err := CaptureImgNative(region.X, region.Y, region.Width, region.Height)
	defer wipeCaptureImage(img)
	if err != nil || img == nil {
		t.Fatalf("CaptureImgNative of the synthetic window: image=%t error=%v", img != nil, err)
	}
	checkDarwinFixtureVisibility(t, input, reader, ctx)
	checkDarwinCapturePattern(t, img, region)
	if !t.Failed() {
		t.Logf("verified four synthetic screen quadrants on darwin/%s", runtime.GOARCH)
	}
}

func readDarwinFixtureReply(t *testing.T, reader *bufio.Scanner, ctx context.Context) string {
	t.Helper()
	if !reader.Scan() {
		t.Fatalf("synthetic window did not respond: pipe=%v context=%v", reader.Err(), ctx.Err())
	}
	reply := reader.Text()
	if reason, unsafe := strings.CutPrefix(reply, "unsafe:"); unsafe {
		switch reason {
		case "hidden", "windowList", "missingWindow", "invalidBounds", "outsideDisplay", "foregroundBounds", "occluded", "screenCovered", "moved":
			t.Fatalf("synthetic window is unsafe to capture: %s", reason)
		default:
			t.Fatal("synthetic window is unsafe to capture")
		}
	}
	return reply
}

func checkDarwinFixtureVisibility(t *testing.T, input io.Writer, reader *bufio.Scanner, ctx context.Context) {
	t.Helper()
	if _, err := io.WriteString(input, "check\n"); err != nil {
		t.Fatalf("check synthetic window visibility: %v", err)
	}
	if readDarwinFixtureReply(t, reader, ctx) != "ready" {
		t.Fatal("synthetic window did not confirm its capture region")
	}
}

func checkDarwinCapturePattern(t *testing.T, img image.Image, region darwinCaptureRegion) {
	t.Helper()
	bounds := img.Bounds()
	logical := image.Pt(region.Width, region.Height)
	physical := image.Pt(int(math.Round(float64(region.Width)*region.Scale)),
		int(math.Round(float64(region.Height)*region.Scale)))
	if bounds.Size() != logical && bounds.Size() != physical {
		t.Fatalf("capture dimensions = %v, want %v logical or %v backing pixels", bounds.Size(), logical, physical)
	}
	for _, patch := range []struct {
		name, want string
		x, y       int
	}{
		{"top left", "red", 1, 1},
		{"top right", "green", 3, 1},
		{"bottom left", "blue", 1, 3},
		{"bottom right", "yellow", 3, 3},
	} {
		pixel := img.At(bounds.Min.X+bounds.Dx()*patch.x/4, bounds.Min.Y+bounds.Dy()*patch.y/4)
		if actual := darwinFixtureColor(pixel); actual != patch.want {
			t.Errorf("synthetic %s patch = %s, want %s", patch.name, actual, patch.want)
		}
	}
}

func darwinFixtureColor(pixel color.Color) string {
	red, green, blue, alpha := pixel.RGBA()
	if alpha < 0xf000 {
		return "transparent"
	}
	// Classify known fixture colors instead of reporting pixel values.
	mask := 0
	for index, channel := range [3]uint32{red, green, blue} {
		if channel >= 0xc000 {
			mask |= 1 << index
		} else if channel > 0x4000 {
			return "other"
		}
	}
	return [8]string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"}[mask]
}
