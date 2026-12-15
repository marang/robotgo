package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"runtime"
	"sync"
	"time"

	robotgo "go.izoone.com/robotgo"
)

const (
	ViewSchemaVersion = "1"
	ViewMIMEType      = "image/png"
	ViewMIMETypeJPEG  = "image/jpeg"

	defaultViewJPEGQuality = 75
	minViewJPEGQuality     = 1
	maxViewJPEGQuality     = 100
)

// ViewFormat selects the encoded image format returned by desktop.view.
type ViewFormat string

const (
	ViewFormatPNG  ViewFormat = "png"
	ViewFormatJPEG ViewFormat = "jpeg"
)

var allViewFormats = []ViewFormat{
	ViewFormatPNG,
	ViewFormatJPEG,
}

func validViewFormat(format ViewFormat) bool {
	return format == ViewFormatPNG || format == ViewFormatJPEG
}

func normalizeViewFormat(format ViewFormat) ViewFormat {
	if format == "" {
		return ViewFormatPNG
	}
	return format
}

func viewMIMETypeForFormat(format ViewFormat) string {
	if normalizeViewFormat(format) == ViewFormatJPEG {
		return ViewMIMETypeJPEG
	}
	return ViewMIMEType
}

func (s *Session) acquireViewScaleScratch(width, height int) *image.RGBA {
	needed := width * height * 4
	if s.viewScaleScratch != nil && cap(s.viewScaleScratch.Pix) >= needed {
		s.viewScaleScratch.Pix = s.viewScaleScratch.Pix[:needed]
		s.viewScaleScratch.Stride = width * 4
		s.viewScaleScratch.Rect = image.Rect(0, 0, width, height)
		return s.viewScaleScratch
	}
	if s.viewScaleScratch != nil {
		clear(s.viewScaleScratch.Pix)
	}
	s.viewScaleScratch = image.NewRGBA(image.Rect(0, 0, width, height))
	return s.viewScaleScratch
}

func (s *Session) resetViewScratch() {
	if s.viewScaleScratch != nil {
		clear(s.viewScaleScratch.Pix)
		s.viewScaleScratch = nil
	}
}

var errViewEncodedLimit = errors.New("agent: encoded view exceeds policy limit")

// ViewRequest selects either one explicitly allow-listed region or one whole
// display that has a separate full-display policy grant. Exactly one selector
// must be present. Optional RequireHoldID binds the view to an active hold
// lease and fails closed if that lease has expired or been released.
type ViewRequest struct {
	Region                  *CaptureRegion `json:"region,omitempty"`
	FullDisplayID           *int           `json:"full_display_id,omitempty"`
	Confirmed               bool           `json:"confirmed,omitempty"`
	RequireHoldID           string         `json:"require_hold_id,omitempty"`
	Format                  ViewFormat     `json:"format,omitempty"`
	Quality                 int            `json:"quality,omitempty"`
	FastCompression         bool           `json:"fast_compression,omitempty"`
	MaxWidth                int            `json:"max_width,omitempty"`
	MaxHeight               int            `json:"max_height,omitempty"`
	IfChangedSince          string         `json:"if_changed_since,omitempty"`
	DiffThreshold           float64        `json:"diff_threshold,omitempty"`
	RetainObservation       *bool          `json:"retain_observation,omitempty"`
	RequireFreshAfterAction bool           `json:"require_fresh_after_action,omitempty"`
}

// ViewMetadata is the sanitized structured portion of an image observation.
// It deliberately excludes pixels, encoded bytes, and the private digest.
type ViewMetadata struct {
	SchemaVersion         string        `json:"schema_version"`
	ObservationID         string        `json:"observation_id"`
	CreatedAt             time.Time     `json:"created_at"`
	Region                CaptureRegion `json:"region"`
	Width                 int           `json:"width"`
	Height                int           `json:"height"`
	SourceWidth           int           `json:"source_width,omitempty"`
	SourceHeight          int           `json:"source_height,omitempty"`
	ScaleX                float64       `json:"scale_x,omitempty"`
	ScaleY                float64       `json:"scale_y,omitempty"`
	Backend               string        `json:"backend"`
	MIMEType              string        `json:"mime_type"`
	CaptureDurationMillis int64         `json:"capture_duration_ms"`
	Downscaled            bool          `json:"downscaled,omitempty"`
	Redacted              bool          `json:"redacted,omitempty"`
	Unchanged             bool          `json:"unchanged,omitempty"`
	MatchedObservationID  string        `json:"matched_observation_id,omitempty"`
}

// View owns one encoded, metadata-free image until TakePNG transfers that
// ownership to the caller. The retained observation capture remains separately
// session-owned until ReleaseObservation or Session.Close.
type View struct {
	Metadata ViewMetadata `json:"metadata"`

	mu     sync.Mutex
	data   []byte
	closed bool
	done   func(*View)
}

// NewImageView adopts one metadata-free PNG produced by a custom Session
// implementation. The caller relinquishes the byte slice on success. Normal
// RobotGo callers should use Session.View instead.
func NewImageView(metadata ViewMetadata, encodedPNG []byte) (*View, error) {
	if metadata.MIMEType != ViewMIMEType {
		return nil, errors.New("agent: invalid image view envelope")
	}
	return NewEncodedImageView(metadata, encodedPNG)
}

// NewEncodedImageView adopts one metadata-free PNG or JPEG produced by a
// custom Session implementation. The caller relinquishes the byte slice on
// success. Normal RobotGo callers should use Session.View instead.
func NewEncodedImageView(metadata ViewMetadata, encoded []byte) (*View, error) {
	if err := validateViewMetadataEnvelope(metadata, len(encoded)); err != nil {
		return nil, err
	}
	switch metadata.MIMEType {
	case ViewMIMEType:
		if err := validateMetadataFreeViewPNG(encoded); err != nil {
			return nil, errors.New("agent: image view PNG contains invalid or unsupported chunks")
		}
		configuration, err := png.DecodeConfig(bytes.NewReader(encoded))
		if err != nil || configuration.Width != metadata.Width || configuration.Height != metadata.Height {
			return nil, errors.New("agent: image view PNG does not match its metadata")
		}
		decoded, err := png.Decode(bytes.NewReader(encoded))
		if err != nil {
			return nil, errors.New("agent: image view PNG does not match its metadata")
		}
		defer wipeMutableImage(decoded)
		if decoded.Bounds().Dx() != metadata.Width || decoded.Bounds().Dy() != metadata.Height {
			return nil, errors.New("agent: image view PNG does not match its metadata")
		}
	case ViewMIMETypeJPEG:
		if err := validateMetadataFreeViewJPEG(encoded); err != nil {
			return nil, errors.New("agent: image view JPEG contains invalid or unsupported segments")
		}
		configuration, err := jpeg.DecodeConfig(bytes.NewReader(encoded))
		if err != nil || configuration.Width != metadata.Width || configuration.Height != metadata.Height {
			return nil, errors.New("agent: image view JPEG does not match its metadata")
		}
		decoded, err := jpeg.Decode(bytes.NewReader(encoded))
		if err != nil {
			return nil, errors.New("agent: image view JPEG does not match its metadata")
		}
		defer wipeMutableImage(decoded)
		if decoded.Bounds().Dx() != metadata.Width || decoded.Bounds().Dy() != metadata.Height {
			return nil, errors.New("agent: image view JPEG does not match its metadata")
		}
	default:
		return nil, errors.New("agent: unsupported image view MIME type")
	}
	return &View{Metadata: metadata, data: encoded}, nil
}

// newTrustedImageView constructs a View from bytes just produced by
// encodeViewImage inside Session.View, avoiding redundant full image decoding
// and chunk re-scanning while still enforcing all envelope bounds.
func newTrustedImageView(metadata ViewMetadata, encoded []byte) (*View, error) {
	if err := validateViewMetadataEnvelope(metadata, len(encoded)); err != nil {
		return nil, err
	}
	return &View{Metadata: metadata, data: encoded}, nil
}

func validateViewMetadataEnvelope(metadata ViewMetadata, encodedLen int) error {
	if metadata.SchemaVersion != ViewSchemaVersion ||
		!validObservationID(metadata.ObservationID) || metadata.Backend == "" ||
		len(metadata.Backend) > 128 || sanitizeUIText(metadata.Backend) != metadata.Backend ||
		(metadata.MIMEType != ViewMIMEType && metadata.MIMEType != ViewMIMETypeJPEG) ||
		metadata.Width <= 0 || metadata.Height <= 0 ||
		metadata.Width > maxAgentViewDimension || metadata.Height > maxAgentViewDimension ||
		metadata.Width > metadata.Region.Width || metadata.Height > metadata.Region.Height ||
		metadata.Downscaled != (metadata.Width != metadata.Region.Width || metadata.Height != metadata.Region.Height) ||
		metadata.CreatedAt.IsZero() || metadata.CaptureDurationMillis < 0 ||
		metadata.CaptureDurationMillis > maxAgentViewTimeoutMS ||
		encodedLen == 0 || encodedLen > maxAgentViewEncodedBytes {
		return errors.New("agent: invalid image view envelope")
	}
	if metadata.SourceWidth != 0 && metadata.SourceWidth != metadata.Region.Width {
		return errors.New("agent: invalid image view envelope")
	}
	if metadata.SourceHeight != 0 && metadata.SourceHeight != metadata.Region.Height {
		return errors.New("agent: invalid image view envelope")
	}
	if err := validateCaptureRegion(metadata.Region, maxAgentCapturePixels); err != nil {
		return errors.New("agent: invalid image view region")
	}
	return nil
}

func validateMetadataFreeViewJPEG(data []byte) error {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return errors.New("agent: invalid JPEG signature")
	}
	seenSOF, seenSOS := false, false
	offset := 2
	for offset < len(data) {
		if data[offset] != 0xFF {
			return errors.New("agent: invalid JPEG marker framing")
		}
		for offset < len(data) && data[offset] == 0xFF {
			offset++
		}
		if offset >= len(data) {
			return errors.New("agent: truncated JPEG marker")
		}
		marker := data[offset]
		offset++
		switch marker {
		case 0xD9: // EOI
			if !seenSOF || !seenSOS || offset != len(data) {
				return errors.New("agent: invalid JPEG end")
			}
			return nil
		case 0xC0, 0xC2, 0xC4, 0xDB, 0xDD: // SOF0, SOF2, DHT, DQT, DRI
			if marker == 0xC0 || marker == 0xC2 {
				seenSOF = true
			}
			if offset+2 > len(data) {
				return errors.New("agent: truncated JPEG segment")
			}
			segLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
			if segLen < 2 || offset+segLen > len(data) {
				return errors.New("agent: invalid JPEG segment length")
			}
			offset += segLen
		case 0xDA: // SOS followed by entropy-coded scan until EOI/next marker
			if !seenSOF || offset+2 > len(data) {
				return errors.New("agent: invalid JPEG scan header")
			}
			segLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
			if segLen < 2 || offset+segLen > len(data) {
				return errors.New("agent: invalid JPEG scan length")
			}
			offset += segLen
			seenSOS = true
			for offset < len(data) {
				if data[offset] != 0xFF {
					offset++
					continue
				}
				if offset+1 >= len(data) {
					return errors.New("agent: truncated JPEG entropy stream")
				}
				next := data[offset+1]
				if next == 0x00 || (next >= 0xD0 && next <= 0xD7) {
					offset += 2
					continue
				}
				if next == 0xFF {
					offset++
					continue
				}
				break
			}
		default:
			// Reject all APP0..APP15 (EXIF/XMP/ICC/JFIF) and COM segments.
			return errors.New("agent: JPEG ancillary metadata segments are not accepted")
		}
	}
	return errors.New("agent: missing JPEG end")
}

func validateMetadataFreeViewPNG(data []byte) error {
	const signature = "\x89PNG\r\n\x1a\n"
	if len(data) < len(signature) || string(data[:len(signature)]) != signature {
		return errors.New("agent: invalid PNG signature")
	}
	seenHeader, seenImage, seenEnd := false, false, false
	for offset := len(signature); offset < len(data); {
		if seenEnd || len(data)-offset < 12 {
			return errors.New("agent: invalid PNG chunk framing")
		}
		length := uint64(binary.BigEndian.Uint32(data[offset : offset+4]))
		remaining := uint64(len(data) - offset)
		if length+12 > remaining {
			return errors.New("agent: invalid PNG chunk length")
		}
		chunkEnd := offset + 12 + int(length)
		chunkType := data[offset+4 : offset+8]
		payload := data[offset+8 : offset+8+int(length)]
		checksum := crc32.NewIEEE()
		_, _ = checksum.Write(chunkType)
		_, _ = checksum.Write(payload)
		if checksum.Sum32() != binary.BigEndian.Uint32(data[chunkEnd-4:chunkEnd]) {
			return errors.New("agent: invalid PNG chunk checksum")
		}
		switch string(chunkType) {
		case "IHDR":
			if seenHeader || seenImage || length != 13 {
				return errors.New("agent: invalid PNG header")
			}
			if colorType := payload[9]; colorType != 0 && colorType != 2 && colorType != 4 && colorType != 6 {
				return errors.New("agent: indexed PNG views are not accepted")
			}
			seenHeader = true
		case "IDAT":
			if !seenHeader || seenEnd {
				return errors.New("agent: invalid PNG image data")
			}
			seenImage = true
		case "IEND":
			if !seenHeader || !seenImage || seenEnd || length != 0 || chunkEnd != len(data) {
				return errors.New("agent: invalid PNG end")
			}
			seenEnd = true
		default:
			return errors.New("agent: PNG ancillary chunks are not accepted")
		}
		offset = chunkEnd
	}
	if !seenEnd {
		return errors.New("agent: missing PNG end")
	}
	return nil
}

// TakePNG transfers the encoded PNG image to the caller exactly once. Callers
// that request non-PNG formats should use TakeBytes. The caller must clear the
// returned bytes after its transport or consumer is finished.
func (view *View) TakePNG() ([]byte, error) {
	if view == nil || view.Metadata.MIMEType != ViewMIMEType {
		return nil, ErrObservationClosed
	}
	return view.TakeBytes()
}

// TakeBytes transfers the encoded image (PNG or JPEG) to the caller exactly
// once. The caller must clear the returned bytes after its transport or
// consumer is finished.
func (view *View) TakeBytes() ([]byte, error) {
	if view == nil {
		return nil, ErrObservationClosed
	}
	view.mu.Lock()
	if view.closed || len(view.data) == 0 {
		view.mu.Unlock()
		return nil, ErrObservationClosed
	}
	data := view.data
	view.data = nil
	view.closed = true
	done := view.done
	view.done = nil
	view.mu.Unlock()
	if done != nil {
		done(view)
	}
	return data, nil
}

// Close zeroes encoded image bytes that have not been transferred.
func (view *View) Close() error {
	if view == nil {
		return nil
	}
	view.mu.Lock()
	clear(view.data)
	view.data = nil
	view.closed = true
	done := view.done
	view.done = nil
	view.mu.Unlock()
	if done != nil {
		done(view)
	}
	return nil
}

type viewCaptureDriver interface {
	CaptureView(context.Context, CaptureRegion, bool) (image.Image, string, error)
}

func (robotGoDriver) CaptureView(
	ctx context.Context,
	region CaptureRegion,
	allowPortal bool,
) (image.Image, string, error) {
	if runtime.GOOS == goOSLinux && robotgo.DetectDisplayServer() == robotgo.DisplayServerWayland {
		img, backend, err := captureWaylandAgentWithBackend(
			ctx,
			region,
			!allowPortal || os.Getenv(disablePortalEnv) != "",
			robotgo.CaptureImgNativeContext,
			robotgo.ScreenCastCaptureReady,
			robotgo.CaptureScreenCastDisplay,
		)
		return wrapOwnedCapture(img), backend, err
	}
	img, err := (robotGoDriver{}).Capture(ctx, region)
	return img, string(robotgo.LastBackend()), err
}

// View captures and encodes one policy-approved image entirely in memory.
// It never opens a portal consent prompt and consumes view and observation
// quota on an authorized attempt.
func (s *Session) View(ctx context.Context, request ViewRequest) (*View, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.acquire(ctx); err != nil {
		return nil, viewOperationError(err)
	}
	defer s.release()
	return s.viewWithActionGateHeld(ctx, request)
}

func (s *Session) viewWithActionGateHeld(ctx context.Context, request ViewRequest) (*View, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, viewOperationError(err)
	}
	if s.isInputTainted() {
		return nil, viewError(ErrorCleanupFailed, "pressed input cleanup failed; close the session before continuing", ErrInputCleanup)
	}
	if err := s.authorizeView(request); err != nil {
		return nil, err
	}
	if err := s.validateRequiredHold(request.RequireHoldID); err != nil {
		return nil, viewOperationError(err)
	}
	capability, ok := s.operationCapability(OperationView)
	if !ok || !capability.Available || capability.Backend == "" {
		code := capability.UnavailableCode
		if code == "" {
			code = ErrorUnsupported
		}
		return nil, viewError(code, "desktop image view is unavailable", robotgo.ErrNotSupported)
	}
	if !capability.PolicyAllowed {
		return nil, viewError(ErrorPolicyDenied, "agent policy denied the available image view backend", ErrPolicyDenied)
	}
	if s.usedViews >= s.policy.MaxViews || s.usedObservations >= s.policy.MaxObservations {
		return nil, viewError(ErrorPolicyDenied, "agent policy image view quota reached", ErrPolicyDenied)
	}
	if err := s.emitAudit(ctx, AuditEvent{Kind: AuditObservationStarted, Operation: OperationView}); err != nil {
		return nil, viewError(ErrorAuditDelivery, "audit sink rejected image view intent", err)
	}
	if err := s.beginView(); err != nil {
		return s.finishViewFailure(ctx, nil,
			viewError(ErrorPolicyDenied, "agent policy image view rate limit reached", err))
	}

	viewCtx, cancel := context.WithTimeout(ctx, time.Duration(s.policy.ViewTimeoutMillis)*time.Millisecond)
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()
	if err := s.viewExecutionError(viewCtx); err != nil {
		return s.finishViewFailure(ctx, nil, err)
	}
	region, resolvedBounds, err := s.resolveViewRegion(viewCtx, request)
	if err != nil {
		return s.finishViewFailure(ctx, nil, err)
	}
	started := s.now()
	frame, backend, err := s.captureViewFrameWithOptions(viewCtx, region, resolvedBounds, request.RequireFreshAfterAction)
	if err != nil {
		return s.finishViewFailure(ctx, nil, err)
	}
	retained := false
	defer func() {
		if !retained {
			_ = frame.buffer.close()
		}
	}()
	redacted, err := s.redactViewFrame(viewCtx, frame)
	if err != nil {
		return s.finishViewFailure(ctx, nil, viewOperationError(err))
	}
	format := normalizeViewFormat(request.Format)
	mimeType := viewMIMETypeForFormat(format)
	maxWidth, maxHeight := s.effectiveViewBounds(request)
	if request.IfChangedSince != "" {
		unchanged, diffErr := s.viewFrameUnchanged(viewCtx, request.IfChangedSince, request.DiffThreshold, frame, redacted)
		if diffErr != nil {
			return s.finishViewFailure(ctx, nil, viewOperationError(diffErr))
		}
		if unchanged {
			if err := s.viewExecutionError(viewCtx); err != nil {
				return s.finishViewFailure(ctx, nil, err)
			}
			if err := s.validateRequiredHold(request.RequireHoldID); err != nil {
				return s.finishViewFailure(ctx, nil, viewOperationError(err))
			}
			width, height := boundedViewDimensions(region.Width, region.Height, maxWidth, maxHeight)
			metadata := ViewMetadata{
				SchemaVersion: ViewSchemaVersion, ObservationID: request.IfChangedSince,
				CreatedAt: s.now().UTC(), Region: region, Width: width, Height: height,
				SourceWidth: region.Width, SourceHeight: region.Height,
				ScaleX:  float64(width) / float64(region.Width),
				ScaleY:  float64(height) / float64(region.Height),
				Backend: backend, MIMEType: mimeType,
				CaptureDurationMillis: max(int64(0), s.now().Sub(started).Milliseconds()),
				Downscaled:            width != region.Width || height != region.Height,
				Redacted:              redacted,
				Unchanged:             true,
				MatchedObservationID:  request.IfChangedSince,
			}
			if metadata.Backend == "" {
				metadata.Backend = capability.Backend
			}
			view := &View{Metadata: metadata, closed: true}
			if err := s.emitAudit(ctx, AuditEvent{
				Kind: AuditObservationFinished, Operation: OperationView,
				ObservationID: view.Metadata.ObservationID,
			}); err != nil {
				return view, viewError(ErrorAuditDelivery, "image view completed but audit delivery failed", err)
			}
			return view, nil
		}
	}
	encoded, width, height, downscaled, err := s.encodeViewImage(
		viewCtx,
		frame.buffer,
		maxWidth,
		maxHeight,
		s.policy.MaxViewEncodedBytes,
		format,
		request.Quality,
		request.FastCompression,
	)
	if err != nil {
		if errors.Is(err, errViewEncodedLimit) {
			return s.finishViewFailure(ctx, nil,
				viewError(ErrorPolicyDenied, "encoded image view exceeds the policy byte limit", ErrPolicyDenied))
		}
		return s.finishViewFailure(ctx, nil, viewOperationError(err))
	}
	metadata := ViewMetadata{
		SchemaVersion: ViewSchemaVersion, ObservationID: newObservationID(),
		CreatedAt: s.now().UTC(), Region: region, Width: width, Height: height,
		SourceWidth: region.Width, SourceHeight: region.Height,
		ScaleX:  float64(width) / float64(region.Width),
		ScaleY:  float64(height) / float64(region.Height),
		Backend: backend, MIMEType: mimeType,
		CaptureDurationMillis: max(int64(0), s.now().Sub(started).Milliseconds()),
		Downscaled:            downscaled, Redacted: redacted,
	}
	if metadata.Backend == "" {
		metadata.Backend = capability.Backend
	}
	view, err := newTrustedImageView(metadata, encoded)
	if err != nil {
		clear(encoded)
		return s.finishViewFailure(ctx, nil, viewOperationError(err))
	}
	if err := s.viewExecutionError(viewCtx); err != nil {
		_ = view.Close()
		return s.finishViewFailure(ctx, nil, err)
	}
	if err := s.validateRequiredHold(request.RequireHoldID); err != nil {
		_ = view.Close()
		return s.finishViewFailure(ctx, nil, viewOperationError(err))
	}
	if request.RetainObservation == nil || *request.RetainObservation {
		s.storeViewObservation(view.Metadata, frame, redacted)
		retained = true
	}
	s.trackView(view)
	if err := s.emitAudit(ctx, AuditEvent{
		Kind: AuditObservationFinished, Operation: OperationView,
		ObservationID: view.Metadata.ObservationID,
	}); err != nil {
		return view, viewError(ErrorAuditDelivery, "image view completed but audit delivery failed", err)
	}
	return view, nil
}

func (s *Session) authorizeView(request ViewRequest) error {
	if _, allowed := s.policy.allowOperation[OperationView]; !allowed {
		return viewError(ErrorPolicyDenied, "agent policy denied desktop image view", ErrPolicyDenied)
	}
	if _, required := s.policy.requireConfirmation[OperationView]; required && !request.Confirmed {
		return viewError(ErrorPolicyDenied, "agent policy requires image view confirmation", ErrPolicyDenied)
	}
	if (request.Region == nil) == (request.FullDisplayID == nil) {
		return viewError(ErrorInvalidInput, "image view requires exactly one region or full display selector", nil)
	}
	if request.RequireHoldID != "" && !validHoldID(request.RequireHoldID) {
		return viewError(ErrorInvalidInput, "image view require_hold_id must be a valid hold lease ID", nil)
	}
	format := normalizeViewFormat(request.Format)
	if !validViewFormat(format) {
		return viewError(ErrorInvalidInput, "unsupported image view format", nil)
	}
	if _, allowed := s.policy.allowViewFormat[format]; !allowed {
		return viewError(ErrorPolicyDenied, "agent policy denied the image view format", ErrPolicyDenied)
	}
	if request.Quality != 0 {
		if format != ViewFormatJPEG {
			return viewError(ErrorInvalidInput, "image view quality is supported only for jpeg format", nil)
		}
		if request.Quality < minViewJPEGQuality || request.Quality > maxViewJPEGQuality {
			return viewError(ErrorInvalidInput, "image view quality must be between 1 and 100", nil)
		}
	}
	if request.FastCompression && format != ViewFormatPNG {
		return viewError(ErrorInvalidInput, "image view fast_compression is supported only for png format", nil)
	}
	if request.MaxWidth < 0 || request.MaxHeight < 0 {
		return viewError(ErrorInvalidInput, "image view dimensions must be non-negative", nil)
	}
	if request.MaxWidth > s.policy.MaxViewWidth || request.MaxHeight > s.policy.MaxViewHeight {
		return viewError(ErrorPolicyDenied, "image view dimensions exceed policy limits", ErrPolicyDenied)
	}
	if request.IfChangedSince != "" && !validObservationID(request.IfChangedSince) {
		return viewError(ErrorInvalidInput, "image view if_changed_since must be a valid observation ID", nil)
	}
	if request.DiffThreshold != 0 {
		if request.IfChangedSince == "" {
			return viewError(ErrorInvalidInput, "image view diff_threshold requires if_changed_since", nil)
		}
		if math.IsNaN(request.DiffThreshold) || math.IsInf(request.DiffThreshold, 0) ||
			request.DiffThreshold < 0 || request.DiffThreshold > 1 {
			return viewError(ErrorInvalidInput, "image view diff_threshold must be between 0 and 1", nil)
		}
	}
	if request.FullDisplayID != nil {
		if *request.FullDisplayID < 0 {
			return viewError(ErrorInvalidInput, "full display ID must be non-negative", nil)
		}
		if !s.policy.AllowFullDisplayView {
			return viewError(ErrorPolicyDenied, "agent policy denied full-display image view", ErrPolicyDenied)
		}
		if _, allowed := s.policy.allowDisplay[*request.FullDisplayID]; !allowed {
			return viewError(ErrorPolicyDenied, "agent policy denied the image view display", ErrPolicyDenied)
		}
		return nil
	}
	if err := validateCaptureRegion(*request.Region, s.policy.MaxViewSourcePixels); err != nil {
		return viewError(ErrorInvalidInput, "invalid image view region", err)
	}
	if _, allowed := s.policy.allowDisplay[request.Region.DisplayID]; !allowed {
		return viewError(ErrorPolicyDenied, "agent policy denied the image view display", ErrPolicyDenied)
	}
	for _, allowed := range s.policy.AllowedViewRegions {
		if captureRegionContains(allowed, *request.Region) {
			return nil
		}
	}
	return viewError(ErrorPolicyDenied, "agent policy denied the image view region", ErrPolicyDenied)
}

func (s *Session) beginView() error {
	now := s.now()
	if !s.lastView.IsZero() {
		elapsed := now.Sub(s.lastView)
		minimum := time.Duration(s.policy.MinViewIntervalMillis) * time.Millisecond
		if elapsed < 0 || elapsed < minimum {
			return ErrPolicyDenied
		}
	}
	s.usedViews++
	s.lastView = now
	return nil
}

func (s *Session) resolveViewRegion(ctx context.Context, request ViewRequest) (CaptureRegion, *displayBounds, error) {
	if request.Region != nil {
		return *request.Region, nil, nil
	}
	bounds, err := s.driverDisplayBounds(ctx, *request.FullDisplayID)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return CaptureRegion{}, nil, viewContextError(ctx)
		}
		code, message := classifyBackendError(err)
		return CaptureRegion{}, nil, viewError(code, message, err)
	}
	region := CaptureRegion{
		X: bounds.x, Y: bounds.y, Width: bounds.width, Height: bounds.height,
		DisplayID: *request.FullDisplayID,
	}
	if err := validateCaptureRegion(region, s.policy.MaxViewSourcePixels); err != nil {
		return CaptureRegion{}, nil, viewError(ErrorPolicyDenied, "full display exceeds the image view source-pixel limit", ErrPolicyDenied)
	}
	return region, &bounds, nil
}

func (s *Session) captureViewFrame(ctx context.Context, region CaptureRegion, knownBounds *displayBounds) (*capturedFrame, string, error) {
	return s.captureViewFrameDirect(ctx, region, knownBounds)
}

func (s *Session) captureViewFrameWithOptions(
	ctx context.Context,
	region CaptureRegion,
	knownBounds *displayBounds,
	requireFreshAfterAction bool,
) (*capturedFrame, string, error) {
	if ring := s.ensureDamageRing(ctx, region.DisplayID); ring != nil {
		var after time.Time
		if requireFreshAfterAction {
			after = s.lastActionCompleted
			if after.IsZero() {
				after = s.lastAction
			}
		}
		if img, _, _, ringBackend, ok := ring.latestSnapshot(region, after); ok {
			ringBounds := ring.bounds
			frame, err := s.captureWithResolvedBounds(
				ctx,
				region,
				s.policy.MaxViewSourcePixels,
				true,
				func(context.Context, CaptureRegion) (image.Image, error) {
					return wrapOwnedCapture(img), nil
				},
				&ringBounds,
			)
			if err != nil {
				return nil, "", viewOperationError(err)
			}
			return frame, ringBackend, nil
		}
	}
	return s.captureViewFrameDirect(ctx, region, knownBounds)
}

func (s *Session) captureViewFrameDirect(ctx context.Context, region CaptureRegion, knownBounds *displayBounds) (*capturedFrame, string, error) {
	backend := ""
	capture := s.driver.Capture
	if driver, ok := s.driver.(viewCaptureDriver); ok {
		capture = func(ctx context.Context, region CaptureRegion) (image.Image, error) {
			var img image.Image
			var err error
			img, backend, err = driver.CaptureView(ctx, region, s.policy.AllowPortalView)
			return img, err
		}
	}
	frame, err := s.captureWithResolvedBounds(ctx, region, s.policy.MaxViewSourcePixels, true, capture, knownBounds)
	if err != nil {
		return nil, "", viewOperationError(err)
	}
	return frame, backend, nil
}

func (s *Session) recaptureLineage(ctx context.Context, record observationRecord) (*capturedFrame, error) {
	if record.source != OperationView {
		return s.capture(ctx, record.region, true)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	viewCtx, cancel := context.WithTimeout(ctx, time.Duration(s.policy.ViewTimeoutMillis)*time.Millisecond)
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()
	if err := s.viewExecutionError(viewCtx); err != nil {
		return nil, err
	}
	frame, _, err := s.captureViewFrame(viewCtx, record.region, nil)
	if err != nil {
		return nil, err
	}
	if _, err := s.redactViewFrame(viewCtx, frame); err != nil {
		_ = frame.buffer.close()
		return nil, viewOperationError(err)
	}
	return frame, nil
}

func (s *Session) redactViewFrame(ctx context.Context, frame *capturedFrame) (bool, error) {
	if frame == nil || frame.buffer == nil || !frame.buffer.acquireUse() {
		return false, viewError(ErrorBackendFailure, "image view capture is unavailable", ErrObservationClosed)
	}
	defer frame.buffer.releaseUse()
	redacted := false
	for _, mask := range s.policy.ViewRedactionMasks {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		intersection, ok := intersectCaptureRegions(frame.metadata.Region, mask)
		if !ok {
			continue
		}
		redacted = true
		rect := image.Rect(
			intersection.X-frame.metadata.Region.X,
			intersection.Y-frame.metadata.Region.Y,
			intersection.X-frame.metadata.Region.X+intersection.Width,
			intersection.Y-frame.metadata.Region.Y+intersection.Height,
		)
		if err := fillRGBA(ctx, frame.buffer.pixels, rect, color.RGBA{A: 255}); err != nil {
			return false, err
		}
	}
	if redacted {
		digest := sha256.Sum256(frame.buffer.pixels.Pix)
		frame.metadata.SHA256 = hex.EncodeToString(digest[:])
	}
	return redacted, nil
}

func captureRegionContains(outer, inner CaptureRegion) bool {
	return outer.DisplayID == inner.DisplayID &&
		containsSpan(inner.X, inner.Width, outer.X, outer.Width) &&
		containsSpan(inner.Y, inner.Height, outer.Y, outer.Height)
}

func intersectCaptureRegions(left, right CaptureRegion) (CaptureRegion, bool) {
	if left.DisplayID != right.DisplayID {
		return CaptureRegion{}, false
	}
	x1, y1 := max(left.X, right.X), max(left.Y, right.Y)
	x2 := min(left.X+left.Width, right.X+right.Width)
	y2 := min(left.Y+left.Height, right.Y+right.Height)
	if x2 <= x1 || y2 <= y1 {
		return CaptureRegion{}, false
	}
	return CaptureRegion{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1, DisplayID: left.DisplayID}, true
}

func fillRGBA(ctx context.Context, target *image.RGBA, rect image.Rectangle, value color.RGBA) error {
	rect = rect.Intersect(target.Bounds())
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		if y&63 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for x := rect.Min.X; x < rect.Max.X; x++ {
			target.SetRGBA(x, y, value)
		}
	}
	return nil
}

func (s *Session) effectiveViewBounds(request ViewRequest) (int, int) {
	maxWidth := s.policy.MaxViewWidth
	if request.MaxWidth > 0 && request.MaxWidth < maxWidth {
		maxWidth = request.MaxWidth
	}
	maxHeight := s.policy.MaxViewHeight
	if request.MaxHeight > 0 && request.MaxHeight < maxHeight {
		maxHeight = request.MaxHeight
	}
	return maxWidth, maxHeight
}

func (s *Session) viewFrameUnchanged(
	ctx context.Context,
	previousID string,
	threshold float64,
	frame *capturedFrame,
	redacted bool,
) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	prev, ok := s.observation(previousID)
	if !ok || !prev.hasCapture || prev.region != frame.metadata.Region || prev.redacted != redacted {
		return false, nil
	}
	if prev.digest == frame.metadata.SHA256 {
		return true, nil
	}
	if threshold <= 0 {
		return false, nil
	}
	return captureBuffersWithinDiffThreshold(ctx, prev.capture, frame.buffer, threshold)
}

func captureBuffersWithinDiffThreshold(
	ctx context.Context,
	previous, current *captureBuffer,
	threshold float64,
) (bool, error) {
	if previous == nil || current == nil || !previous.acquireUse() {
		return false, nil
	}
	defer previous.releaseUse()
	if !current.acquireUse() {
		return false, ErrObservationClosed
	}
	defer current.releaseUse()
	prevImg := previous.pixels
	currImg := current.pixels
	if prevImg == nil || currImg == nil || prevImg.Bounds() != currImg.Bounds() {
		return false, nil
	}
	width, height := currImg.Bounds().Dx(), currImg.Bounds().Dy()
	if width <= 0 || height <= 0 {
		return false, nil
	}
	maxDiff := uint64(math.Floor(threshold * float64(uint64(width)*uint64(height)*3*255)))
	var totalDiff uint64
	for y := 0; y < height; y++ {
		if y&63 == 0 {
			if err := ctx.Err(); err != nil {
				return false, err
			}
		}
		prevRow := prevImg.Pix[y*prevImg.Stride : y*prevImg.Stride+width*4]
		currRow := currImg.Pix[y*currImg.Stride : y*currImg.Stride+width*4]
		for x := 0; x < len(currRow); x += 4 {
			totalDiff += absDiffU8(prevRow[x], currRow[x]) +
				absDiffU8(prevRow[x+1], currRow[x+1]) +
				absDiffU8(prevRow[x+2], currRow[x+2])
		}
		if totalDiff > maxDiff {
			return false, nil
		}
	}
	return totalDiff <= maxDiff, nil
}

func absDiffU8(a, b uint8) uint64 {
	if a >= b {
		return uint64(a - b)
	}
	return uint64(b - a)
}

func (s *Session) encodeViewImage(
	ctx context.Context,
	source *captureBuffer,
	maxWidth, maxHeight int,
	maxBytes uint64,
	format ViewFormat,
	quality int,
	fastCompression bool,
) ([]byte, int, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, false, err
	}
	if source == nil || !source.acquireUse() {
		return nil, 0, 0, false, ErrObservationClosed
	}
	defer source.releaseUse()
	srcWidth, srcHeight := source.pixels.Bounds().Dx(), source.pixels.Bounds().Dy()
	width, height := boundedViewDimensions(srcWidth, srcHeight, maxWidth, maxHeight)
	if width <= 0 || height <= 0 {
		return nil, 0, 0, false, errors.New("agent: invalid bounded view dimensions")
	}
	downscaled := width != srcWidth || height != srcHeight
	target := source.pixels
	if downscaled {
		scratch := s.acquireViewScaleScratch(width, height)
		defer clear(scratch.Pix)
		if err := scaleAreaRGBA(ctx, scratch, source.pixels); err != nil {
			return nil, 0, 0, false, err
		}
		target = scratch
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, false, err
	}
	buffer := &boundedViewBuffer{ctx: ctx, maximum: maxBytes}
	var encodeErr error
	if normalizeViewFormat(format) == ViewFormatJPEG {
		if quality == 0 {
			quality = defaultViewJPEGQuality
		}
		encodeErr = jpeg.Encode(buffer, target, &jpeg.Options{Quality: quality})
	} else {
		level := png.DefaultCompression
		if fastCompression {
			level = png.BestSpeed
		}
		encoder := png.Encoder{
			CompressionLevel: level,
		}
		encodeErr = encoder.Encode(buffer, target)
	}
	if encodeErr != nil {
		buffer.close()
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, 0, 0, false, contextErr
		}
		if errors.Is(encodeErr, errViewEncodedLimit) {
			return nil, 0, 0, false, errViewEncodedLimit
		}
		return nil, 0, 0, false, errors.New("agent: encode image view")
	}
	if err := ctx.Err(); err != nil {
		buffer.close()
		return nil, 0, 0, false, err
	}
	return buffer.take(), width, height, downscaled, nil
}

func boundedViewDimensions(width, height, maxWidth, maxHeight int) (int, int) {
	if width <= 0 || height <= 0 || maxWidth <= 0 || maxHeight <= 0 {
		return 0, 0
	}
	resultWidth, resultHeight := width, height
	if resultWidth > maxWidth {
		resultHeight = max(1, int(uint64(resultHeight)*uint64(maxWidth)/uint64(resultWidth)))
		resultWidth = maxWidth
	}
	if resultHeight > maxHeight {
		resultWidth = max(1, int(uint64(resultWidth)*uint64(maxHeight)/uint64(resultHeight)))
		resultHeight = maxHeight
	}
	return resultWidth, resultHeight
}

// scaleAreaRGBA downscales source into destination using box/area averaging
// directly on Pix slices with zero inner-loop divisions.
func scaleAreaRGBA(ctx context.Context, destination, source *image.RGBA) error {
	srcBounds := source.Bounds()
	dstBounds := destination.Bounds()
	srcW, srcH := srcBounds.Dx(), srcBounds.Dy()
	dstW, dstH := dstBounds.Dx(), dstBounds.Dy()
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 {
		return nil
	}
	// Fast path: exact 2x box downscale (e.g. 1920x1080 -> 960x540).
	if srcW == dstW*2 && srcH == dstH*2 {
		for y := 0; y < dstH; y++ {
			if y&63 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			sy := y * 2
			row0 := source.Pix[sy*source.Stride : sy*source.Stride+srcW*4]
			row1 := source.Pix[(sy+1)*source.Stride : (sy+1)*source.Stride+srcW*4]
			dstRow := destination.Pix[y*destination.Stride : y*destination.Stride+dstW*4]
			for x := 0; x < dstW; x++ {
				si := x * 8
				di := x * 4
				dstRow[di] = uint8((uint32(row0[si]) + uint32(row0[si+4]) + uint32(row1[si]) + uint32(row1[si+4]) + 2) >> 2)
				dstRow[di+1] = uint8((uint32(row0[si+1]) + uint32(row0[si+5]) + uint32(row1[si+1]) + uint32(row1[si+5]) + 2) >> 2)
				dstRow[di+2] = uint8((uint32(row0[si+2]) + uint32(row0[si+6]) + uint32(row1[si+2]) + uint32(row1[si+6]) + 2) >> 2)
				dstRow[di+3] = uint8((uint32(row0[si+3]) + uint32(row0[si+7]) + uint32(row1[si+3]) + uint32(row1[si+7]) + 2) >> 2)
			}
		}
		return nil
	}
	// General box/area downscale with precomputed horizontal spans.
	xStart := make([]int, dstW)
	xEnd := make([]int, dstW)
	for x := 0; x < dstW; x++ {
		x0 := x * srcW / dstW
		x1 := (x + 1) * srcW / dstW
		if x1 <= x0 {
			x1 = min(srcW, x0+1)
		}
		xStart[x] = x0
		xEnd[x] = x1
	}
	for y := 0; y < dstH; y++ {
		if y&63 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		y0 := y * srcH / dstH
		y1 := (y + 1) * srcH / dstH
		if y1 <= y0 {
			y1 = min(srcH, y0+1)
		}
		dstRow := destination.Pix[y*destination.Stride : y*destination.Stride+dstW*4]
		for x := 0; x < dstW; x++ {
			x0, x1 := xStart[x], xEnd[x]
			var r, g, b, a, count uint32
			for sy := y0; sy < y1; sy++ {
				rowOff := sy * source.Stride
				for sx := x0; sx < x1; sx++ {
					off := rowOff + sx*4
					r += uint32(source.Pix[off])
					g += uint32(source.Pix[off+1])
					b += uint32(source.Pix[off+2])
					a += uint32(source.Pix[off+3])
					count++
				}
			}
			half := count >> 1
			di := x * 4
			dstRow[di] = uint8((r + half) / count)
			dstRow[di+1] = uint8((g + half) / count)
			dstRow[di+2] = uint8((b + half) / count)
			dstRow[di+3] = uint8((a + half) / count)
		}
	}
	return nil
}

type boundedViewBuffer struct {
	ctx     context.Context
	data    []byte
	maximum uint64
}

func (buffer *boundedViewBuffer) Write(value []byte) (int, error) {
	if err := buffer.ctx.Err(); err != nil {
		return 0, err
	}
	if uint64(len(buffer.data)) > buffer.maximum ||
		uint64(len(value)) > buffer.maximum-uint64(len(buffer.data)) {
		return 0, errViewEncodedLimit
	}
	buffer.data = append(buffer.data, value...)
	return len(value), nil
}

func (buffer *boundedViewBuffer) take() []byte {
	data := buffer.data
	buffer.data = nil
	return data
}

func (buffer *boundedViewBuffer) close() {
	clear(buffer.data)
	buffer.data = nil
}

var _ io.Writer = (*boundedViewBuffer)(nil)

func (s *Session) storeViewObservation(metadata ViewMetadata, frame *capturedFrame, redacted bool) {
	s.storeObservationRecord(metadata.ObservationID, observationRecord{
		capture: frame.buffer, region: frame.metadata.Region,
		digest: frame.metadata.SHA256, hasCapture: true, source: OperationView, redacted: redacted,
		createdAt: metadata.CreatedAt, viewDownscaled: metadata.Downscaled,
		targetEvidence: make(map[string]retainedTargetEvidence),
	})
}

func (s *Session) trackView(view *View) {
	if view == nil {
		return
	}
	id := view.Metadata.ObservationID
	view.mu.Lock()
	view.done = func(completed *View) {
		s.viewMu.Lock()
		if s.views[id] == completed {
			delete(s.views, id)
		}
		s.viewMu.Unlock()
	}
	view.mu.Unlock()
	s.viewMu.Lock()
	s.views[id] = view
	s.viewMu.Unlock()
}

func (s *Session) releaseView(id string) {
	s.viewMu.Lock()
	view := s.views[id]
	delete(s.views, id)
	s.viewMu.Unlock()
	_ = view.Close()
}

func (s *Session) closeViews() {
	s.viewMu.Lock()
	views := make([]*View, 0, len(s.views))
	for _, view := range s.views {
		views = append(views, view)
	}
	clear(s.views)
	s.viewMu.Unlock()
	for _, view := range views {
		_ = view.Close()
	}
}

func (s *Session) operationCapability(operation Operation) (OperationCapability, bool) {
	for _, capability := range s.catalog.Operations {
		if capability.Operation == operation {
			return capability, true
		}
	}
	return OperationCapability{}, false
}

func (s *Session) viewExecutionError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return viewContextError(ctx)
	}
	if err := s.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return viewError(ErrorTimedOut, "agent session lifetime expired", context.DeadlineExceeded)
		}
		return viewError(ErrorSessionClosed, "agent session is closed", ErrSessionClosed)
	}
	return nil
}

func (s *Session) finishViewFailure(ctx context.Context, view *View, operationErr error) (*View, error) {
	auditCtx := ctx
	cancel := func() {}
	if ctx.Err() != nil {
		auditCtx, cancel = context.WithTimeout(context.Background(), uiCompletionAuditTimeout)
	}
	defer cancel()
	if auditErr := s.emitAudit(auditCtx, AuditEvent{
		Kind: AuditObservationFinished, Operation: OperationView,
		ErrorCode: classifyUIInspectionError(operationErr),
	}); auditErr != nil {
		return view, viewError(ErrorAuditDelivery, "image view failed and audit delivery failed", errors.Join(operationErr, auditErr))
	}
	return view, operationErr
}

func viewError(code ErrorCode, message string, cause error) *ActionError {
	return newActionError(code, OperationView, message, cause)
}

func viewOperationError(err error) error {
	var actionErr *ActionError
	if errors.As(err, &actionErr) {
		return &ActionError{Code: actionErr.Code, Operation: OperationView, Message: actionErr.Message, cause: err}
	}
	code, message := classifyBackendError(err)
	return viewError(code, message, err)
}

func viewContextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return viewError(ErrorTimedOut, "image view deadline exceeded", ctx.Err())
	}
	return viewError(ErrorCanceled, "image view canceled", ctx.Err())
}
