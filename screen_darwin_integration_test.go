//go:build darwin && darwinintegration

package robotgo

import (
	"bufio"
	"context"
	"encoding/json"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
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
	granted, supported, err := darwinScreenCapturePreflight()
	if err != nil || !supported || !granted {
		t.Fatalf("Screen Recording preflight supported=%t granted=%t: %v", supported, granted, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/xcrun", "swift", "testdata/darwin_capture_fixture.swift")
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
	t.Logf("verified four synthetic screen quadrants on darwin/%s", runtime.GOARCH)
}

func readDarwinFixtureReply(t *testing.T, reader *bufio.Scanner, ctx context.Context) string {
	t.Helper()
	if !reader.Scan() {
		t.Fatalf("synthetic window did not respond: pipe=%v context=%v", reader.Err(), ctx.Err())
	}
	reply := reader.Text()
	if reason, unsafe := strings.CutPrefix(reply, "unsafe:"); unsafe {
		switch reason {
		case "hidden", "windowList", "missingWindow", "invalidBounds", "outsideDisplay", "occluded", "moved":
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
		name  string
		x, y  int
		red   bool
		green bool
		blue  bool
	}{
		{"top left red", 1, 1, true, false, false},
		{"top right green", 3, 1, false, true, false},
		{"bottom left blue", 1, 3, false, false, true},
		{"bottom right yellow", 3, 3, true, true, false},
	} {
		red, green, blue, alpha := img.At(bounds.Min.X+bounds.Dx()*patch.x/4, bounds.Min.Y+bounds.Dy()*patch.y/4).RGBA()
		matches := func(value uint32, high bool) bool {
			if high {
				return value >= 0xc000
			}
			return value <= 0x4000
		}
		if alpha < 0xf000 || !matches(red, patch.red) || !matches(green, patch.green) || !matches(blue, patch.blue) {
			t.Errorf("synthetic %s patch has unexpected color or opacity", patch.name)
		}
	}
}
