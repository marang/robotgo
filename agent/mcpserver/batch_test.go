package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

type fakeBatchInterruptSession struct {
	fakeSession
	lastDryRun   *agent.BatchRequest
	lastExecute  *agent.BatchRequest
	batchResult  agent.BatchResult
	batchView    *agent.View
	batchErr     error
	interruptRes agent.InterruptResult
	interruptErr error
	interrupted  int
}

func (f *fakeBatchInterruptSession) DryRunBatch(_ context.Context, req agent.BatchRequest) (agent.BatchResult, error) {
	copyReq := req
	f.lastDryRun = &copyReq
	return f.batchResult, f.batchErr
}

func (f *fakeBatchInterruptSession) ExecuteBatch(_ context.Context, req agent.BatchRequest) (agent.BatchResult, *agent.View, error) {
	copyReq := req
	f.lastExecute = &copyReq
	return f.batchResult, f.batchView, f.batchErr
}

func (f *fakeBatchInterruptSession) Interrupt() (agent.InterruptResult, error) {
	f.interrupted++
	return f.interruptRes, f.interruptErr
}

func TestMCPBatchAndInterruptTools(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 100, G: 120, B: 140, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	// Strip JFIF APP0 for metadata-free JPEG envelope validation.
	raw := jpgBuf.Bytes()
	var clean []byte
	clean = append(clean, raw[0], raw[1])
	for off := 2; off < len(raw); {
		if raw[off] != 0xFF {
			break
		}
		marker := raw[off+1]
		if marker == 0xD9 {
			clean = append(clean, 0xFF, 0xD9)
			break
		}
		if marker == 0xDA {
			clean = append(clean, raw[off:]...)
			break
		}
		segLen := int(raw[off+2])<<8 | int(raw[off+3])
		if marker >= 0xE0 && marker <= 0xEF {
			off += 2 + segLen
			continue
		}
		clean = append(clean, raw[off:off+2+segLen]...)
		off += 2 + segLen
	}
	meta := agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion,
		ObservationID: "observation-1",
		CreatedAt:     time.Now().UTC(),
		Region:        agent.CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 8, Height: 8},
		Width:         8,
		Height:        8,
		Backend:       "wayland-screencopy",
		MIMEType:      agent.ViewMIMETypeJPEG,
	}
	view, err := agent.NewEncodedImageView(meta, clean)
	if err != nil {
		t.Fatalf("NewEncodedImageView: %v", err)
	}

	sess := &fakeBatchInterruptSession{
		batchResult: agent.BatchResult{
			BatchID: "batch-1",
			Status:  agent.ActionSucceeded,
			Steps:   []agent.BatchStepResult{{Index: 0, WaitMillis: 10}},
			View:    &meta,
		},
		batchView:    view,
		interruptRes: agent.InterruptResult{Interrupted: true, ReleasedHolds: 2},
	}

	server, err := NewWithOptions(sess, Options{AllowImageContent: true})
	if err != nil {
		t.Fatal(err)
	}
	client := connectProtocol(t, server)

	// 1. robotgo_batch execute with trailing JPEG view returns ImageContent.
	disp := 0
	callRes, err := client.clientSession.CallTool(t.Context(), &mcp.CallToolParams{
		Name: ToolBatch,
		Arguments: map[string]any{
			"mode": "execute",
			"request": map[string]any{
				"steps":         []map[string]any{{"wait_ms": 10}},
				"trailing_view": map[string]any{"full_display_id": disp, "format": "jpeg"},
			},
		},
	})
	if err != nil || callRes.IsError {
		t.Fatalf("robotgo_batch = %+v, %v", callRes, err)
	}
	if len(callRes.Content) != 2 {
		t.Fatalf("robotgo_batch content count = %d, want 2 (text + image)", len(callRes.Content))
	}
	imgContent, ok := callRes.Content[1].(*mcp.ImageContent)
	if !ok || imgContent.MIMEType != agent.ViewMIMETypeJPEG || len(imgContent.Data) == 0 {
		t.Fatalf("trailing image content = %#v", callRes.Content[1])
	}

	// 2. robotgo_interrupt calls Interrupt() and returns structured output.
	intRes, err := client.clientSession.CallTool(t.Context(), &mcp.CallToolParams{
		Name: ToolInterrupt,
	})
	if err != nil || intRes.IsError {
		t.Fatalf("robotgo_interrupt = %+v, %v", intRes, err)
	}
	if sess.interrupted != 1 {
		t.Fatalf("Interrupt() calls = %d, want 1", sess.interrupted)
	}
	var out InterruptOutput
	rawOut, _ := json.Marshal(intRes.StructuredContent)
	if err := json.Unmarshal(rawOut, &out); err != nil || out.Result == nil || !out.Result.Interrupted || out.Result.ReleasedHolds != 2 {
		t.Fatalf("interrupt structured output = %+v (%s), err=%v", out, string(rawOut), err)
	}
}

func TestMCPBatchTrailingViewDeniedWhenImageContentDisabled(t *testing.T) {
	sess := &fakeBatchInterruptSession{}
	server, err := NewWithOptions(sess, Options{AllowImageContent: false})
	if err != nil {
		t.Fatal(err)
	}
	client := connectProtocol(t, server)

	res, err := client.clientSession.CallTool(t.Context(), &mcp.CallToolParams{
		Name: ToolBatch,
		Arguments: map[string]any{
			"mode": "execute",
			"request": map[string]any{
				"steps":         []map[string]any{{"wait_ms": 10}},
				"trailing_view": map[string]any{"full_display_id": 0},
			},
		},
	})
	if err != nil {
		t.Fatalf("CallTool transport err = %v", err)
	}
	if !res.IsError || sess.lastExecute != nil {
		t.Fatalf("expected denied trailing_view without executing batch: res=%+v executed=%v", res, sess.lastExecute)
	}
}
