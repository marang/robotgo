//go:build cgo

package robotgo

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
	"time"
)

func TestCGOCaptureImageBitmapConversion(t *testing.T) {
	// Select the native conversion rather than the portable X11 fallback. The
	// injected grabbers below return C-owned synthetic pixels without a display.
	t.Setenv("WAYLAND_DISPLAY", "robotgo-unit-test")
	paths := []struct {
		name string
		run  func(*testing.T, func() (CBitmap, error), func(CBitmap)) (image.Image, error)
	}{
		{name: "CaptureImg", run: func(t *testing.T, grab func() (CBitmap, error), release func(CBitmap)) (image.Image, error) {
			return captureImg(true, func(allowPortal bool, _ ...int) (CBitmap, error) {
				if !allowPortal {
					t.Error("CaptureImg did not allow the portal backend")
				}
				return grab()
			}, release)
		}},
		{name: "CaptureImgNative", run: func(t *testing.T, grab func() (CBitmap, error), release func(CBitmap)) (image.Image, error) {
			return captureImg(false, func(allowPortal bool, _ ...int) (CBitmap, error) {
				if allowPortal {
					t.Error("CaptureImgNative allowed the portal backend")
				}
				return grab()
			}, release)
		}},
		{name: "CaptureImgNativeContext", run: func(t *testing.T, grab func() (CBitmap, error), release func(CBitmap)) (image.Image, error) {
			return captureImgWaylandContext(t.Context(), func(context.Context, ...int) (CBitmap, error) {
				return grab()
			}, release)
		}},
	}
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			t.Run("preserves backend error", func(t *testing.T) {
				backendErr := errors.New("synthetic capture failed")
				img, err := path.run(t, func() (CBitmap, error) { return nil, backendErr }, func(CBitmap) {
					t.Error("a failed capture did not return a bitmap to release")
				})
				if img != nil || err != backendErr {
					t.Fatalf("failed capture = (%T, %v), want nil image and exact backend error", img, err)
				}
			})
			t.Run("rejects malformed bitmap", func(t *testing.T) {
				bit, release := syntheticCGOCaptureBitmap(t)
				bit.bytewidth = 3
				_, wantErr := ToRGBAE(bit)
				if wantErr == nil || ToImage(bit) != nil {
					t.Fatal("the malformed C bitmap must fail conversion and preserve ToImage's nil result")
				}
				img, err := path.run(t, func() (CBitmap, error) { return bit, nil }, release)
				if img != nil || err == nil || err.Error() != wantErr.Error() {
					t.Fatalf("malformed capture = (%T, %v), want nil image and %q", img, err, wantErr)
				}
			})
			t.Run("copies valid bitmap", func(t *testing.T) {
				bit, release := syntheticCGOCaptureBitmap(t)
				img, err := path.run(t, func() (CBitmap, error) { return bit, nil }, release)
				if err != nil || img == nil {
					t.Fatalf("valid capture = (%T, %v), want image and no error", img, err)
				}
				if img.Bounds() != image.Rect(0, 0, 1, 1) || img.At(0, 0) != (color.RGBA{R: 30, G: 20, B: 10, A: 255}) {
					t.Fatalf("capture returned unexpected bounds or pixels: %v %v", img.Bounds(), img.At(0, 0))
				}
			})
		})
	}
}

func TestCGOContextCaptureCancelsAfterGettingBitmap(t *testing.T) {
	for _, malformed := range []bool{false, true} {
		name := "valid bitmap"
		if malformed {
			name = "malformed bitmap"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			bit, release := syntheticCGOCaptureBitmap(t)
			if malformed {
				bit.bytewidth = 3
			}
			img, err := captureImgWaylandContext(ctx, func(gotCtx context.Context, _ ...int) (CBitmap, error) {
				if gotCtx != ctx {
					t.Error("capture backend did not receive the caller's context")
				}
				cancel()
				return bit, nil
			}, release)
			if img != nil || err != context.Canceled {
				t.Fatalf("canceled capture = (%T, %v), want nil image and context.Canceled", img, err)
			}
		})
	}
}

func TestCGOContextCaptureRejectsExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	img, err := CaptureImgNativeContext(ctx)
	if img != nil || err != context.DeadlineExceeded {
		t.Fatalf("expired capture = (%T, %v), want nil image and context.DeadlineExceeded", img, err)
	}
}

func syntheticCGOCaptureBitmap(t *testing.T) (CBitmap, func(CBitmap)) {
	t.Helper()
	bitmap, err := NewBitmap([]byte{10, 20, 30, 255}, 1, 1, 4, 32, 4)
	if err != nil {
		t.Fatal(err)
	}
	bit, err := ToCBitmapE(bitmap)
	if bit == nil || err != nil {
		t.Fatalf("allocate synthetic C bitmap: %v", err)
	}
	released := 0
	t.Cleanup(func() {
		if released == 0 {
			FreeBitmap(bit)
		}
		if released != 1 {
			t.Errorf("synthetic C bitmap released %d times, want once", released)
		}
	})
	return bit, func(candidate CBitmap) {
		if candidate != bit {
			t.Fatal("released a different C bitmap")
		}
		released++
		if released == 1 {
			FreeBitmap(candidate)
		}
	}
}
