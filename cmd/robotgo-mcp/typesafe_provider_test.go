package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.izoone.com/robotgo/agent"
)

func TestTypeSafeVisualProviderHermeticMultipartContract(t *testing.T) {
	var (
		gotAuth       string
		gotDangerHdr  string
		gotReqJSON    typeSafeRequest
		gotFrameBytes []byte
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotDangerHdr = r.Header.Get(typeSafeImagesHeader)
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "expected multipart", http.StatusBadRequest)
			return
		}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(part)
			switch part.FormName() {
			case "request":
				_ = json.Unmarshal(data, &gotReqJSON)
			case "frame":
				gotFrameBytes = data
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model": "jev-1.14.0",
			"answers": {
				"has_btn": {"type": "noul", "noul": 0.97},
				"mode": {"type": "choice", "choice": "menu", "confidence": 0.91, "probabilities": {"menu": 0.91, "play": 0.09}},
				"btn_box": {"type": "box", "box": {"top": 0.1, "bottom": 0.3, "left": 0.2, "right": 0.6}, "confidence": 0.88}
			}
		}`))
	}))
	defer ts.Close()

	t.Setenv("TEST_TYPESAFE_KEY", "ts-secret-key-123456")
	policy := agent.Policy{
		AllowedOperations: []agent.Operation{agent.OperationView, agent.OperationJudgeVisual},
	}

	// Must fail closed on non-loopback plaintext http:// endpoint.
	if _, _, err := newVisualProvider(visualProviderOptions{
		provider:       visualProviderTypeSafe,
		typeSafeKeyEnv: "TEST_TYPESAFE_KEY",
		typeSafeURL:    "http://api.typesafe.ai/v1/systemone",
	}, policy, true); err == nil {
		t.Fatal("expected plaintext http:// non-loopback endpoint to fail")
	}

	// Must fail closed without -allow-image-content.
	if _, _, err := newVisualProvider(visualProviderOptions{
		provider:       visualProviderTypeSafe,
		typeSafeKeyEnv: "TEST_TYPESAFE_KEY",
		typeSafeURL:    ts.URL,
	}, policy, false); err == nil {
		t.Fatal("expected -visual-provider=typesafe without -allow-image-content to fail")
	}

	provider, cleanup, err := newVisualProvider(visualProviderOptions{
		provider:       visualProviderTypeSafe,
		typeSafeKeyEnv: "TEST_TYPESAFE_KEY",
		typeSafeURL:    ts.URL,
		typeSafeModel:  "jev-latest",
	}, policy, true)
	if err != nil {
		t.Fatalf("newVisualProvider failed: %v", err)
	}
	defer cleanup()

	fakeJPEG := []byte{0xFF, 0xD8, 0x01, 0x02, 0xFF, 0xD9}
	resp, err := provider.JudgeVisual(context.Background(), fakeJPEG, 64, 64, map[string]agent.VisualJudgmentQuestion{
		"has_btn": {Kind: agent.VisualJudgmentKindNoul, Instructions: "Is the start button visible?"},
		"mode":    {Kind: agent.VisualJudgmentKindChoice, Instructions: "Which mode?", Criteria: map[string]string{"menu": "Menu", "play": "Gameplay"}},
		"btn_box": {Kind: agent.VisualJudgmentKindBox, Instructions: "Start button"},
	})
	if err != nil {
		t.Fatalf("JudgeVisual failed: %v", err)
	}
	if gotAuth != "Bearer ts-secret-key-123456" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotDangerHdr != "true" {
		t.Fatalf("TypeSafe-Danger-Zone-Images = %q, want true", gotDangerHdr)
	}
	if gotReqJSON.Model != "jev-latest" || gotReqJSON.State["frame"] != "frame-image" || gotReqJSON.Assets["frame-image"].Part != "frame" {
		t.Fatalf("unexpected request JSON: %+v", gotReqJSON)
	}
	if string(gotFrameBytes) != string(fakeJPEG) {
		t.Fatalf("frame bytes mismatch")
	}
	if resp.Model != "jev-1.14.0" || resp.Answers["has_btn"].Probability != 0.97 ||
		resp.Answers["mode"].Choice != "menu" || resp.Answers["btn_box"].Right != 0.6 {
		t.Fatalf("unexpected parsed response: %+v", resp)
	}

	// Calling Close() must zero API key and reject further calls.
	cleanup()
	if _, err := provider.JudgeVisual(context.Background(), fakeJPEG, 64, 64, nil); err == nil {
		t.Fatal("expected closed provider to reject calls")
	}
}
