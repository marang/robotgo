//go:build cgo

package robotgo

import (
	"context"
	"image"
	"runtime"
)

// CaptureScreen capture the screen and return a bitmap (C struct).
// Use `defer robotgo.FreeBitmap(bitmap)` to free the bitmap.
//
// robotgo.CaptureScreen(x, y, w, h int)
func CaptureScreen(args ...int) (CBitmap, error) {
	return captureScreen(true, args...)
}

// CaptureGo capture the screen and return a Go bitmap.
func CaptureGo(args ...int) (Bitmap, error) {
	bit, err := CaptureScreen(args...)
	if err != nil {
		return Bitmap{}, err
	}
	defer FreeBitmap(bit)

	return ownedBitmapFromC(bit)
}

// CaptureImg captures the screen and returns any capture or conversion error.
func CaptureImg(args ...int) (image.Image, error) {
	return captureImg(true, captureScreen, FreeBitmap, args...)
}

// CaptureImgNative captures through the session's native backend without
// opening or reusing a desktop portal. On Wayland this attempts compositor
// screencopy only; callers may choose an already-authorized portal fallback
// explicitly after inspecting the returned error.
func CaptureImgNative(args ...int) (image.Image, error) {
	return captureImg(false, captureScreen, FreeBitmap, args...)
}

func captureImg(allowPortal bool, capture func(bool, ...int) (CBitmap, error), release func(CBitmap), args ...int) (image.Image, error) {
	fallback := platformCaptureImgFallback
	if !allowPortal {
		fallback = platformCaptureImgNativeFallback
	}
	if img, handled, err := fallback(args...); handled {
		return img, err
	}
	bit, err := capture(allowPortal, args...)
	if err != nil {
		return nil, err
	}
	defer release(bit)
	return captureImageFromBitmap(bit)
}

// CaptureImgNativeContext captures through the native backend while honoring
// a context deadline for native Wayland screencopy dispatch. It never opens or
// reuses a desktop portal.
func CaptureImgNativeContext(ctx context.Context, args ...int) (image.Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runtime.GOOS != "linux" || selectedDisplayServer() != DisplayServerWayland {
		return CaptureImgNative(args...)
	}
	return captureImgWaylandContext(ctx, captureScreenWaylandNativeContext, FreeBitmap, args...)
}

func captureImgWaylandContext(ctx context.Context, capture func(context.Context, ...int) (CBitmap, error), release func(CBitmap), args ...int) (image.Image, error) {
	bit, err := capture(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer release(bit)
	img, err := captureImageFromBitmap(bit)
	// Cancellation still takes precedence and discards any converted pixels.
	img, contextErr := finishNativeContextCapture(ctx, img)
	if contextErr != nil {
		return nil, contextErr
	}
	return img, err
}

func captureImageFromBitmap(bit CBitmap) (image.Image, error) {
	img, err := ToRGBAE(bit)
	if err != nil {
		return nil, err
	}
	return img, nil
}
