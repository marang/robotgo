package agent

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
	"time"
)

func TestViewJPEGEncodingAndAreaDownscaling(t *testing.T) {
	// Default policy (empty AllowedViewFormats) permits PNG only and denies JPEG.
	defaultPol := viewPolicy()
	defaultPol.MaxViewWidth = 4
	defaultPol.MaxViewHeight = 4
	defaultPol.AllowedViewRegions = []CaptureRegion{{Width: 4, Height: 4, DisplayID: 0}}
	defaultDriver := &fakeDriver{captureImages: []image.Image{syntheticCapture(4, 4, 20)}}
	defaultSession := newTestSession(t, defaultPol, defaultDriver)
	if _, err := defaultSession.View(context.Background(), ViewRequest{
		Region: &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		Format: ViewFormatJPEG,
	}); !hasErrorCode(err, ErrorPolicyDenied) {
		t.Fatalf("JPEG without AllowedViewFormats = %v, want policy-denied", err)
	}
	if err := defaultSession.Close(); err != nil {
		t.Fatal(err)
	}

	// Build a 4x4 checkerboard (0 and 200) so exact 2x2 area averaging yields 100.
	checker := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			v := uint8(0)
			if (x+y)%2 == 1 {
				v = 200
			}
			checker.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}

	policy := viewPolicy()
	policy.AllowedViewFormats = []ViewFormat{ViewFormatPNG, ViewFormatJPEG}
	policy.AllowedViewRegions = []CaptureRegion{{Width: 4, Height: 4, DisplayID: 0}}
	policy.MaxViewSourcePixels = 16
	policy.MaxViewWidth = 4
	policy.MaxViewHeight = 4
	policy.MaxViewEncodedBytes = 64 << 10
	policy.MaxViews = 6
	policy.MaxObservations = 6
	policy.MinViewIntervalMillis = 1

	driver := &fakeDriver{captureImages: []image.Image{
		cloneRGBA(checker),
		cloneRGBA(checker),
	}}
	session := newTestSession(t, policy, driver)
	now := time.Unix(100, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}

	// 1. Area-downscaled 2x2 JPEG view via per-request MaxWidth/MaxHeight.
	view, err := session.View(context.Background(), ViewRequest{
		Region:    &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		Format:    ViewFormatJPEG,
		Quality:   95,
		MaxWidth:  2,
		MaxHeight: 2,
	})
	if err != nil {
		t.Fatalf("JPEG view: %v", err)
	}
	if view.Metadata.MIMEType != ViewMIMETypeJPEG ||
		view.Metadata.Width != 2 || view.Metadata.Height != 2 ||
		view.Metadata.SourceWidth != 4 || view.Metadata.SourceHeight != 4 ||
		!view.Metadata.Downscaled ||
		math.Abs(view.Metadata.ScaleX-0.5) > 1e-6 || math.Abs(view.Metadata.ScaleY-0.5) > 1e-6 {
		t.Fatalf("unexpected JPEG metadata = %+v", view.Metadata)
	}
	if _, err := view.TakePNG(); !errorsIs(err, ErrObservationClosed) {
		t.Fatalf("TakePNG on JPEG view = %v, want ErrObservationClosed", err)
	}
	jpegBytes, err := view.TakeBytes()
	if err != nil {
		t.Fatalf("TakeBytes on JPEG view: %v", err)
	}
	defer clear(jpegBytes)
	if err := validateMetadataFreeViewJPEG(jpegBytes); err != nil {
		t.Fatalf("JPEG view contained disallowed segments: %v", err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		t.Fatalf("decode JPEG view: %v", err)
	}
	if decoded.Bounds().Dx() != 2 || decoded.Bounds().Dy() != 2 {
		t.Fatalf("decoded JPEG bounds = %v, want 2x2", decoded.Bounds())
	}
	// Area averaging of 0/200 checkerboard should yield ~100 (whereas nearest-neighbor yields 0 or 200).
	r, _, _, _ := decoded.At(0, 0).RGBA()
	r8 := r >> 8
	if r8 < 80 || r8 > 120 {
		t.Fatalf("2x2 area-downscaled luma = %d, want ~100 (not nearest-neighbor 0/200)", r8)
	}
	// Verify viewScaleScratch was zeroed immediately after encoding.
	if session.viewScaleScratch != nil && !allZeroBytes(session.viewScaleScratch.Pix) {
		t.Fatal("viewScaleScratch retained sensitive pixels after encoding")
	}

	// 2. FastCompression PNG view.
	pngView, err := session.View(context.Background(), ViewRequest{
		Region:          &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		Format:          ViewFormatPNG,
		FastCompression: true,
	})
	if err != nil {
		t.Fatalf("fast PNG view: %v", err)
	}
	pngBytes, err := pngView.TakePNG()
	if err != nil {
		t.Fatalf("TakePNG on fast PNG view: %v", err)
	}
	defer clear(pngBytes)
	if err := validateMetadataFreeViewPNG(pngBytes); err != nil {
		t.Fatalf("fast PNG validation failed: %v", err)
	}

	// 3. Invalid request combinations fail closed before capture.
	if _, err := session.View(context.Background(), ViewRequest{
		Region:  &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		Format:  ViewFormatPNG,
		Quality: 80,
	}); !hasErrorCode(err, ErrorInvalidInput) {
		t.Fatalf("PNG with quality = %v, want invalid-input", err)
	}
	if _, err := session.View(context.Background(), ViewRequest{
		Region:          &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		Format:          ViewFormatJPEG,
		FastCompression: true,
	}); !hasErrorCode(err, ErrorInvalidInput) {
		t.Fatalf("JPEG with fast_compression = %v, want invalid-input", err)
	}
	if _, err := session.View(context.Background(), ViewRequest{
		Region:   &CaptureRegion{Width: 4, Height: 4, DisplayID: 0},
		MaxWidth: 5,
	}); !hasErrorCode(err, ErrorPolicyDenied) {
		t.Fatalf("MaxWidth > policy = %v, want policy-denied", err)
	}
}

func TestNewEncodedImageViewRejectsJPEGMetadataWithoutMutatingInput(t *testing.T) {
	img := syntheticCapture(2, 2, 42)
	var clean bytes.Buffer
	if err := jpeg.Encode(&clean, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	metadata := ViewMetadata{
		SchemaVersion: ViewSchemaVersion, ObservationID: "observation-501",
		CreatedAt: time.Unix(10, 0).UTC(),
		Region:    CaptureRegion{Width: 2, Height: 2, DisplayID: 0},
		Width:     2, Height: 2, Backend: "custom", MIMEType: ViewMIMETypeJPEG,
	}
	validCopy := append([]byte(nil), clean.Bytes()...)
	view, err := NewEncodedImageView(metadata, validCopy)
	if err != nil || view == nil {
		t.Fatalf("NewEncodedImageView(clean JPEG) = (%v, %v)", view, err)
	}
	_ = view.Close()

	// Inject a COM (0xFF 0xFE) comment segment right after SOI (0xFF 0xD8).
	comment := []byte{0xFF, 0xFE, 0x00, 0x06, 'E', 'X', 'I', 'F'}
	withComment := make([]byte, 0, len(clean.Bytes())+len(comment))
	withComment = append(withComment, clean.Bytes()[:2]...)
	withComment = append(withComment, comment...)
	withComment = append(withComment, clean.Bytes()[2:]...)
	snapshot := append([]byte(nil), withComment...)
	if rejected, err := NewEncodedImageView(metadata, withComment); err == nil || rejected != nil {
		t.Fatal("NewEncodedImageView accepted JPEG with COM metadata segment")
	}
	if !bytes.Equal(withComment, snapshot) {
		t.Fatal("failed NewEncodedImageView mutated caller-owned JPEG bytes")
	}
}

func TestViewIfChangedSinceExactAndThreshold(t *testing.T) {
	policy := viewPolicy()
	policy.AllowedViewFormats = []ViewFormat{ViewFormatPNG, ViewFormatJPEG}
	policy.MaxViews = 8
	policy.MaxObservations = 8
	policy.MinViewIntervalMillis = 1
	policy.MaxViewWidth = 4
	policy.MaxViewHeight = 2

	base := syntheticCapture(4, 2, 50)
	tinyChange := cloneRGBA(base)
	tinyChange.SetRGBA(0, 0, color.RGBA{R: base.RGBAAt(0, 0).R + 5, G: base.RGBAAt(0, 0).G, B: base.RGBAAt(0, 0).B, A: 255})
	bigChange := syntheticCapture(4, 2, 220)

	driver := &fakeDriver{captureImages: []image.Image{
		cloneRGBA(base),       // 1. initial view
		cloneRGBA(base),       // 2. exact match -> unchanged
		cloneRGBA(tinyChange), // 3. tiny change with threshold=0 -> changed
		cloneRGBA(tinyChange), // 4. tiny change vs base with threshold=0.05 -> unchanged
		cloneRGBA(bigChange),  // 5. big change vs base with threshold=0.05 -> changed
	}}
	session := newTestSession(t, policy, driver)
	now := time.Unix(200, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}
	region := CaptureRegion{Width: 4, Height: 2, DisplayID: 0}

	first, err := session.View(context.Background(), ViewRequest{Region: &region, Format: ViewFormatJPEG})
	if err != nil {
		t.Fatalf("first view: %v", err)
	}
	firstBytes, err := first.TakeBytes()
	if err != nil {
		t.Fatal(err)
	}
	clear(firstBytes)

	// 2. Exact match skips encoding.
	second, err := session.View(context.Background(), ViewRequest{
		Region:         &region,
		Format:         ViewFormatJPEG,
		IfChangedSince: first.Metadata.ObservationID,
	})
	if err != nil {
		t.Fatalf("exact unchanged view: %v", err)
	}
	if !second.Metadata.Unchanged || second.Metadata.MatchedObservationID != first.Metadata.ObservationID ||
		second.Metadata.ObservationID != first.Metadata.ObservationID {
		t.Fatalf("second metadata = %+v, want unchanged match against %s", second.Metadata, first.Metadata.ObservationID)
	}
	if _, err := second.TakeBytes(); !errorsIs(err, ErrObservationClosed) {
		t.Fatalf("TakeBytes on unchanged view = %v, want ErrObservationClosed", err)
	}

	// 3. Tiny change with threshold=0 re-encodes.
	third, err := session.View(context.Background(), ViewRequest{
		Region:         &region,
		Format:         ViewFormatJPEG,
		IfChangedSince: first.Metadata.ObservationID,
	})
	if err != nil {
		t.Fatalf("tiny change threshold=0: %v", err)
	}
	if third.Metadata.Unchanged {
		t.Fatal("expected tiny change with threshold=0 to re-encode")
	}
	_ = third.Close()

	// 4. Tiny change within threshold=0.05 skips encoding.
	fourth, err := session.View(context.Background(), ViewRequest{
		Region:         &region,
		Format:         ViewFormatJPEG,
		IfChangedSince: first.Metadata.ObservationID,
		DiffThreshold:  0.05,
	})
	if err != nil {
		t.Fatalf("tiny change threshold=0.05: %v", err)
	}
	if !fourth.Metadata.Unchanged || fourth.Metadata.MatchedObservationID != first.Metadata.ObservationID {
		t.Fatalf("fourth metadata = %+v, want unchanged within threshold", fourth.Metadata)
	}

	// 5. Large change exceeds threshold=0.05 and re-encodes.
	fifth, err := session.View(context.Background(), ViewRequest{
		Region:         &region,
		Format:         ViewFormatJPEG,
		IfChangedSince: first.Metadata.ObservationID,
		DiffThreshold:  0.05,
	})
	if err != nil {
		t.Fatalf("big change threshold=0.05: %v", err)
	}
	if fifth.Metadata.Unchanged {
		t.Fatal("expected big change to exceed threshold and re-encode")
	}
	_ = fifth.Close()
}

func TestViewBoundedLRURetentionAndRetainFalseZeroing(t *testing.T) {
	policy := viewPolicy()
	policy.MaxViews = 6
	policy.MaxObservations = 6
	policy.MaxRetainedObservations = 2
	policy.MinViewIntervalMillis = 1

	driver := &fakeDriver{captureImages: []image.Image{
		syntheticCapture(4, 2, 11),
		syntheticCapture(4, 2, 22),
		syntheticCapture(4, 2, 33),
		syntheticCapture(4, 2, 44),
	}}
	session := newTestSession(t, policy, driver)
	now := time.Unix(300, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}
	region := CaptureRegion{Width: 4, Height: 2, DisplayID: 0}

	v1, err := session.View(context.Background(), ViewRequest{Region: &region})
	if err != nil {
		t.Fatal(err)
	}
	rec1, ok := session.observation(v1.Metadata.ObservationID)
	if !ok || rec1.capture == nil {
		t.Fatal("first observation not retained")
	}
	pix1 := rec1.capture.pixels.Pix

	v2, err := session.View(context.Background(), ViewRequest{Region: &region})
	if err != nil {
		t.Fatal(err)
	}
	v3, err := session.View(context.Background(), ViewRequest{Region: &region})
	if err != nil {
		t.Fatal(err)
	}

	// Cap is 2, so v1 must have been evicted and its pixel buffer zeroed.
	if _, stillPresent := session.observation(v1.Metadata.ObservationID); stillPresent {
		t.Fatal("oldest observation was not evicted by max_retained_observations=2")
	}
	if !allZeroBytes(pix1) {
		t.Fatal("evicted observation pixel buffer was not zeroed")
	}
	if _, ok := session.observation(v2.Metadata.ObservationID); !ok {
		t.Fatal("second observation unexpectedly evicted")
	}
	if _, ok := session.observation(v3.Metadata.ObservationID); !ok {
		t.Fatal("third observation unexpectedly evicted")
	}

	// RetainObservation=false must not add to session.observations.
	retainFalse := false
	v4, err := session.View(context.Background(), ViewRequest{
		Region:            &region,
		RetainObservation: &retainFalse,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, retained := session.observation(v4.Metadata.ObservationID); retained {
		t.Fatal("view with retain_observation=false was stored in session.observations")
	}
	data4, err := v4.TakeBytes()
	if err != nil {
		t.Fatal(err)
	}
	clear(data4)
	_ = v2.Close()
	_ = v3.Close()
}

func TestOwnedRGBAAdoptionAvoidsCopyAndWipesOnRelease(t *testing.T) {
	raw := syntheticCapture(4, 2, 77)
	origPtr := &raw.Pix[0]
	frame, adopted, err := newCaptureObservationWithOwnership(
		CaptureRegion{Width: 4, Height: 2, DisplayID: 0},
		ownedRGBA{RGBA: raw},
		16,
	)
	if err != nil {
		t.Fatalf("newCaptureObservationWithOwnership: %v", err)
	}
	if !adopted {
		t.Fatal("expected ownedRGBA to be adopted without copying")
	}
	if &frame.buffer.pixels.Pix[0] != origPtr {
		t.Fatal("adopted buffer does not share backing pixel slice")
	}
	if err := frame.buffer.close(); err != nil {
		t.Fatal(err)
	}
	if !allZeroBytes(raw.Pix) {
		t.Fatal("closing adopted buffer did not zero pixels")
	}
}

func errorsIs(err, target error) bool {
	return err != nil && (err == target || bytes.Contains([]byte(err.Error()), []byte(target.Error())))
}

func syntheticGradient1080p() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 0; y < 1080; y++ {
		off := y * img.Stride
		for x := 0; x < 1920; x++ {
			i := off + x*4
			img.Pix[i] = uint8((x + y) & 0xff)
			img.Pix[i+1] = uint8((x*3 + y) & 0xff)
			img.Pix[i+2] = uint8((x + y*5) & 0xff)
			img.Pix[i+3] = 255
		}
	}
	return img
}

func benchmarkViewSession(b *testing.B, format ViewFormat, fastPNG bool, maxW, maxH int, ifChanged bool) {
	b.Helper()
	source := syntheticGradient1080p()
	policy := viewPolicy()
	policy.AllowedViewFormats = []ViewFormat{ViewFormatPNG, ViewFormatJPEG}
	policy.AllowedViewRegions = []CaptureRegion{{Width: 1920, Height: 1080, DisplayID: 0}}
	policy.MaxViewSourcePixels = 1920 * 1080
	policy.MaxViewWidth = 1920
	policy.MaxViewHeight = 1080
	policy.MaxViewEncodedBytes = 16 << 20
	policy.MaxViews = 1_000_000
	policy.MaxObservations = 1_000_000
	policy.MaxRetainedObservations = 4
	policy.MinViewIntervalMillis = 1

	prepared, err := preparePolicy(policy)
	if err != nil {
		b.Fatal(err)
	}
	driver := &benchViewDriver{template: source}
	session, err := newSession(prepared, driver, availableCapabilities())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = session.Close() })
	now := time.Unix(1000, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}
	region := CaptureRegion{Width: 1920, Height: 1080, DisplayID: 0}
	retainFalse := false
	req := ViewRequest{
		Region:          &region,
		Format:          format,
		Quality:         0,
		FastCompression: fastPNG,
		MaxWidth:        maxW,
		MaxHeight:       maxH,
	}
	if format == ViewFormatJPEG {
		req.Quality = 70
	}
	if ifChanged {
		driver.next = cloneRGBA(source)
		seed, err := session.View(context.Background(), req)
		if err != nil {
			b.Fatal(err)
		}
		_ = seed.Close()
		req.IfChangedSince = seed.Metadata.ObservationID
	} else {
		req.RetainObservation = &retainFalse
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		driver.next = cloneRGBA(source)
		b.StartTimer()
		view, err := session.View(context.Background(), req)
		if err != nil {
			b.Fatal(err)
		}
		if !view.Metadata.Unchanged {
			data, err := view.TakeBytes()
			if err != nil {
				b.Fatal(err)
			}
			clear(data)
		}
	}
}

type benchViewDriver struct {
	fakeDriver
	template *image.RGBA
	next     *image.RGBA
}

func (d *benchViewDriver) DisplayBounds(int) (displayBounds, error) {
	return displayBounds{width: 1920, height: 1080}, nil
}

func (d *benchViewDriver) Capture(_ context.Context, _ CaptureRegion) (image.Image, error) {
	img := d.next
	d.next = nil
	return ownedRGBA{RGBA: img}, nil
}

func (d *benchViewDriver) CaptureView(_ context.Context, _ CaptureRegion, _ bool) (image.Image, string, error) {
	img := d.next
	d.next = nil
	return ownedRGBA{RGBA: img}, "bench-screencopy", nil
}

func BenchmarkSessionView1080pPNGDefault(b *testing.B) {
	benchmarkViewSession(b, ViewFormatPNG, false, 1920, 1080, false)
}

func BenchmarkSessionView1080pPNGFast(b *testing.B) {
	benchmarkViewSession(b, ViewFormatPNG, true, 1920, 1080, false)
}

func BenchmarkSessionView1080pTo540pJPEG(b *testing.B) {
	benchmarkViewSession(b, ViewFormatJPEG, false, 960, 540, false)
}

func BenchmarkSessionView1080pIfChangedSince(b *testing.B) {
	benchmarkViewSession(b, ViewFormatJPEG, false, 960, 540, true)
}
