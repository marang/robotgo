//go:build ocr && cgo

package agent

/*
#cgo pkg-config: tesseract lept
#include <stdlib.h>
#include <string.h>
#include <tesseract/capi.h>
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"unsafe"
)

const (
	ocrBackendAvailable = true
	ocrBackendName      = OCRAnalysisBackend
	ocrModelName        = OCRAnalysisModel
)

type tesseractMemoryAnalyzer struct {
	mu      sync.Mutex
	handles map[string]*C.TessBaseAPI
	closed  bool
}

func defaultOCRAnalyzer() ocrAnalyzer {
	return &tesseractMemoryAnalyzer{
		handles: make(map[string]*C.TessBaseAPI),
	}
}

func (a *tesseractMemoryAnalyzer) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	a.closed = true
	for key, api := range a.handles {
		if api != nil {
			C.TessBaseAPIEnd(api)
			C.TessBaseAPIDelete(api)
		}
		delete(a.handles, key)
	}
}

func (a *tesseractMemoryAnalyzer) handleLocked(langKey string) (*C.TessBaseAPI, error) {
	if a.closed {
		return nil, ErrSessionClosed
	}
	if api, ok := a.handles[langKey]; ok && api != nil {
		return api, nil
	}
	api := C.TessBaseAPICreate()
	if api == nil {
		return nil, fmt.Errorf("initialize in-memory OCR backend")
	}
	language := C.CString(langKey)
	status := C.TessBaseAPIInit3(api, nil, language)
	C.free(unsafe.Pointer(language))
	if status != 0 {
		C.TessBaseAPIEnd(api)
		C.TessBaseAPIDelete(api)
		return nil, fmt.Errorf("initialize in-memory OCR language model")
	}
	a.handles[langKey] = api
	return api, nil
}

func (a *tesseractMemoryAnalyzer) Analyze(ctx context.Context, source *image.RGBA, languages []string) ([]rawOCRBox, error) {
	defer wipeMutableImage(source)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if source == nil || source.Bounds().Min != (image.Point{}) ||
		source.Bounds().Dx() <= 0 || source.Bounds().Dy() <= 0 {
		return nil, errors.New("invalid in-memory OCR source image")
	}
	width := source.Bounds().Dx()
	height := source.Bounds().Dy()
	if source.Stride < width*4 || len(source.Pix) < (height-1)*source.Stride+width*4 {
		return nil, errors.New("invalid in-memory OCR source stride or buffer length")
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	// Preserve caller language order since Tesseract treats the first language
	// as primary.
	langKey := strings.Join(languages, "+")
	api, err := a.handleLocked(langKey)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Pass raw RGBA bytes directly to Tesseract without PNG encode/decode.
	C.TessBaseAPISetImage(
		api,
		(*C.uchar)(unsafe.Pointer(&source.Pix[0])),
		C.int(width),
		C.int(height),
		4,
		C.int(source.Stride),
	)
	wipeMutableImage(source)
	defer C.TessBaseAPIClear(api)

	if status := C.TessBaseAPIRecognize(api, nil); status != 0 {
		return nil, fmt.Errorf("run in-memory OCR recognition")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	iterator := C.TessBaseAPIGetIterator(api)
	if iterator == nil {
		return []rawOCRBox{}, nil
	}
	defer C.TessResultIteratorDelete(iterator)
	result := make([]rawOCRBox, 0, 64)
	for {
		if err := ctx.Err(); err != nil {
			clearRawOCRBoxes(result)
			return nil, err
		}
		word := C.TessResultIteratorGetUTF8Text(iterator, C.RIL_WORD)
		if word != nil {
			origLen := C.strlen(word)
			copyLen := origLen
			wordTruncated := copyLen > C.size_t(maxAgentAnalysisTextBytes)
			if wordTruncated {
				copyLen = C.size_t(maxAgentAnalysisTextBytes)
			}
			text := C.GoBytes(unsafe.Pointer(word), C.int(copyLen))
			if origLen > 0 {
				clear(unsafe.Slice((*byte)(unsafe.Pointer(word)), origLen))
			}
			C.TessDeleteText(word)
			var x1, y1, x2, y2 C.int
			if C.TessPageIteratorBoundingBox(
				(*C.TessPageIterator)(unsafe.Pointer(iterator)), C.RIL_WORD,
				&x1, &y1, &x2, &y2,
			) != 0 {
				if len(result) < maxAgentAnalysisBoxes {
					result = append(result, rawOCRBox{
						text: text, bounds: image.Rect(int(x1), int(y1), int(x2), int(y2)),
						confidence: float64(C.TessResultIteratorConfidence(iterator, C.RIL_WORD)) / 100,
						truncated:  wordTruncated,
					})
				} else {
					clear(text)
					if len(result) > 0 {
						result[len(result)-1].truncated = true
					}
				}
			} else {
				clear(text)
			}
		}
		if C.TessResultIteratorNext(iterator, C.RIL_WORD) == 0 {
			break
		}
	}
	return result, nil
}
