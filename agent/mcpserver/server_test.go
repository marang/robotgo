package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

type fakeSession struct {
	mu sync.Mutex

	catalog        agent.OperationCatalog
	observation    *agent.Observation
	observeFunc    func(context.Context, agent.ObserveRequest) (*agent.Observation, error)
	findFunc       func(context.Context, agent.FindColorRequest) (agent.FindColorResult, error)
	waitFunc       func(context.Context, agent.WaitColorRequest) (agent.WaitColorResult, error)
	releaseFunc    func(string) error
	inspectFunc    func(context.Context, agent.InspectUIRequest) (agent.UIObservation, error)
	resolveFunc    func(context.Context, agent.ResolveUIRequest) (agent.TargetResolutionResult, error)
	planFlowFunc   func(context.Context, agent.VerifiedFlowPlanRequest) (agent.VerifiedFlowPlanReport, error)
	elementActFunc func(context.Context, agent.ElementActionRequest) (agent.ActionResult, error)
	viewFunc       func(context.Context, agent.ViewRequest) (*agent.View, error)
	ocrFunc        func(context.Context, agent.OCRRequest) (agent.OCRResult, error)
	detectFunc     func(context.Context, agent.VisualElementsRequest) (agent.VisualElementsResult, error)
	dryRunFunc     func(context.Context, agent.ActionRequest) (agent.ActionResult, error)
	executeFunc    func(context.Context, agent.ActionRequest) (agent.ActionResult, error)
	closeFunc      func() error

	dryRuns     int
	executes    int
	finds       int
	waits       int
	releases    int
	inspects    int
	resolves    int
	flowPlans   int
	elementActs int
	views       int
	ocrs        int
	detects     int
	closes      int
}

// imageOnlySession verifies that observation cleanup is not coupled to the
// optional visual-condition or accessibility extensions.
type imageOnlySession struct {
	viewFunc    func(context.Context, agent.ViewRequest) (*agent.View, error)
	releasedIDs []string
}

func (*imageOnlySession) Catalog() agent.OperationCatalog { return agent.OperationCatalog{} }
func (*imageOnlySession) Observe(context.Context, agent.ObserveRequest) (*agent.Observation, error) {
	return nil, errors.New("unused")
}
func (*imageOnlySession) DryRun(context.Context, agent.ActionRequest) (agent.ActionResult, error) {
	return agent.ActionResult{}, errors.New("unused")
}
func (*imageOnlySession) Execute(context.Context, agent.ActionRequest) (agent.ActionResult, error) {
	return agent.ActionResult{}, errors.New("unused")
}
func (*imageOnlySession) Close() error { return nil }
func (session *imageOnlySession) View(ctx context.Context, request agent.ViewRequest) (*agent.View, error) {
	return session.viewFunc(ctx, request)
}
func (session *imageOnlySession) ReleaseObservation(id string) error {
	session.releasedIDs = append(session.releasedIDs, id)
	return nil
}

func (f *fakeSession) Catalog() agent.OperationCatalog { return f.catalog }

func (f *fakeSession) Observe(ctx context.Context, request agent.ObserveRequest) (*agent.Observation, error) {
	if f.observeFunc != nil {
		return f.observeFunc(ctx, request)
	}
	return f.observation, nil
}

func (f *fakeSession) FindColor(ctx context.Context, request agent.FindColorRequest) (agent.FindColorResult, error) {
	f.mu.Lock()
	f.finds++
	f.mu.Unlock()
	if f.findFunc != nil {
		return f.findFunc(ctx, request)
	}
	return agent.FindColorResult{}, errors.New("unused")
}

func (f *fakeSession) WaitColor(ctx context.Context, request agent.WaitColorRequest) (agent.WaitColorResult, error) {
	f.mu.Lock()
	f.waits++
	f.mu.Unlock()
	if f.waitFunc != nil {
		return f.waitFunc(ctx, request)
	}
	return agent.WaitColorResult{}, errors.New("unused")
}

func (f *fakeSession) ReleaseObservation(id string) error {
	f.mu.Lock()
	f.releases++
	f.mu.Unlock()
	if f.releaseFunc != nil {
		return f.releaseFunc(id)
	}
	return nil
}

func (f *fakeSession) InspectUI(ctx context.Context, request agent.InspectUIRequest) (agent.UIObservation, error) {
	f.mu.Lock()
	f.inspects++
	f.mu.Unlock()
	if f.inspectFunc != nil {
		return f.inspectFunc(ctx, request)
	}
	return agent.UIObservation{}, errors.New("unused")
}

func (f *fakeSession) ResolveUITarget(ctx context.Context, request agent.ResolveUIRequest) (agent.TargetResolutionResult, error) {
	f.mu.Lock()
	f.resolves++
	f.mu.Unlock()
	if f.resolveFunc != nil {
		return f.resolveFunc(ctx, request)
	}
	return agent.TargetResolutionResult{}, errors.New("unused")
}

func (f *fakeSession) PlanVerifiedFlow(ctx context.Context, request agent.VerifiedFlowPlanRequest) (agent.VerifiedFlowPlanReport, error) {
	f.mu.Lock()
	f.flowPlans++
	f.mu.Unlock()
	if f.planFlowFunc != nil {
		return f.planFlowFunc(ctx, request)
	}
	return agent.VerifiedFlowPlanReport{}, errors.New("unused")
}

func (f *fakeSession) ActUIElement(ctx context.Context, request agent.ElementActionRequest) (agent.ActionResult, error) {
	f.mu.Lock()
	f.elementActs++
	f.mu.Unlock()
	if f.elementActFunc != nil {
		return f.elementActFunc(ctx, request)
	}
	return agent.ActionResult{}, errors.New("unused")
}

func (f *fakeSession) View(ctx context.Context, request agent.ViewRequest) (*agent.View, error) {
	f.mu.Lock()
	f.views++
	f.mu.Unlock()
	if f.viewFunc != nil {
		return f.viewFunc(ctx, request)
	}
	return nil, errors.New("unused")
}

func (f *fakeSession) OCR(ctx context.Context, request agent.OCRRequest) (agent.OCRResult, error) {
	f.mu.Lock()
	f.ocrs++
	f.mu.Unlock()
	if f.ocrFunc != nil {
		return f.ocrFunc(ctx, request)
	}
	return agent.OCRResult{}, errors.New("unused")
}

func (f *fakeSession) DetectVisualElements(ctx context.Context, request agent.VisualElementsRequest) (agent.VisualElementsResult, error) {
	f.mu.Lock()
	f.detects++
	f.mu.Unlock()
	if f.detectFunc != nil {
		return f.detectFunc(ctx, request)
	}
	return agent.VisualElementsResult{}, errors.New("unused")
}

func (f *fakeSession) DryRun(ctx context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
	f.mu.Lock()
	f.dryRuns++
	f.mu.Unlock()
	if f.dryRunFunc != nil {
		return f.dryRunFunc(ctx, request)
	}
	return agent.ActionResult{ActionID: "planned-1", Operation: request.Operation, Status: agent.ActionPlanned}, nil
}

func (f *fakeSession) Execute(ctx context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
	f.mu.Lock()
	f.executes++
	f.mu.Unlock()
	if f.executeFunc != nil {
		return f.executeFunc(ctx, request)
	}
	return agent.ActionResult{ActionID: "executed-1", Operation: request.Operation, Status: agent.ActionSucceeded}, nil
}

func (f *fakeSession) Close() error {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
	if f.closeFunc != nil {
		return f.closeFunc()
	}
	return nil
}

func (f *fakeSession) counts() (dryRuns, executes, closes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dryRuns, f.executes, f.closes
}

func (f *fakeSession) conditionCounts() (finds, waits, releases int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.finds, f.waits, f.releases
}

type protocolClient struct {
	clientSession *mcp.ClientSession
	serverSession *mcp.ServerSession
}

func connectProtocol(t *testing.T, server *Server) *protocolClient {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.protocol.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "robotgo-test", Version: "1"}, nil)
	clientSession, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() {
		_ = clientSession.Close()
		_ = serverSession.Close()
		_ = server.Close()
	})
	return &protocolClient{clientSession: clientSession, serverSession: serverSession}
}

func newProtocolServer(t *testing.T, session Session) *Server {
	t.Helper()
	server, err := New(session)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return server
}

func newImageProtocolServer(t *testing.T, session Session) *Server {
	t.Helper()
	server, err := NewWithOptions(session, Options{AllowImageContent: true})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	return server
}

func callTool(t *testing.T, client *protocolClient, name string, arguments any) *mcp.CallToolResult {
	t.Helper()
	result, err := client.clientSession.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return result
}

func decodeOutput[T any](t *testing.T, result *mcp.CallToolResult) T {
	t.Helper()
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured output: %v", err)
	}
	var output T
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatalf("decode structured output: %v", err)
	}
	return output
}

func serializedResult(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	return string(data)
}

func TestProtocolInitializesAndListsFocusedTools(t *testing.T) {
	fake := &fakeSession{catalog: agent.OperationCatalog{SchemaVersion: agent.CatalogSchemaVersion}}
	server := newProtocolServer(t, fake)
	client := connectProtocol(t, server)

	result, err := client.clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("tool %q has incomplete schemas", tool.Name)
		}
		if tool.Name == ToolAct {
			schema, marshalErr := json.Marshal(tool.InputSchema)
			if marshalErr != nil {
				t.Fatalf("marshal act schema: %v", marshalErr)
			}
			for _, field := range []string{
				"scroll", "drag", "key_chord", "activate",
				"target_x", "duration_ms", "modifiers", "target_pid", "kind",
			} {
				if !strings.Contains(string(schema), `"`+field+`"`) {
					t.Errorf("robotgo_act schema omitted %q: %s", field, schema)
				}
			}
		}
		if tool.Name == ToolCapabilities {
			schema, marshalErr := json.Marshal(tool.OutputSchema)
			if marshalErr != nil {
				t.Fatalf("marshal capabilities schema: %v", marshalErr)
			}
			for _, field := range []string{
				"focus_scope_modes", "window_title_match_modes", "unscoped_focus_allowed",
			} {
				if !strings.Contains(string(schema), `"`+field+`"`) {
					t.Errorf("robotgo_capabilities schema omitted %q: %s", field, schema)
				}
			}
		}
		if tool.Name == ToolElementAct {
			schema, marshalErr := json.Marshal(tool.InputSchema)
			if marshalErr != nil {
				t.Fatalf("marshal element-act schema: %v", marshalErr)
			}
			for _, field := range []string{"capability_lease_id", "postcondition", "kind", "state"} {
				if !strings.Contains(string(schema), `"`+field+`"`) {
					t.Errorf("robotgo_element_act schema omitted %q: %s", field, schema)
				}
			}
		}
		if tool.Name == ToolResolveUI {
			schema, marshalErr := json.Marshal(tool.InputSchema)
			if marshalErr != nil {
				t.Fatalf("marshal resolve-ui schema: %v", marshalErr)
			}
			for _, field := range []string{"schema_version", "window", "required_states", "required_actions", "ancestors", "mode", "lease", "action_value_sha256"} {
				if !strings.Contains(string(schema), `"`+field+`"`) {
					t.Errorf("robotgo_resolve_ui schema omitted %q: %s", field, schema)
				}
			}
		}
		if tool.Name == ToolPlanFlow {
			schema, marshalErr := json.Marshal(tool.InputSchema)
			if marshalErr != nil {
				t.Fatalf("marshal plan-flow schema: %v", marshalErr)
			}
			for _, field := range []string{"catalog_version", "target_spec_version", "capability_lease_version", "action_proof_version", "trace_version", "steps", "postcondition", "capability_lease_duration_ms"} {
				if !strings.Contains(string(schema), `"`+field+`"`) {
					t.Errorf("robotgo_plan_flow schema omitted %q: %s", field, schema)
				}
			}
		}
		switch tool.Name {
		case ToolFind, ToolWait, ToolInspectUI, ToolPlanFlow, ToolView, ToolOCR, ToolDetectElements:
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("tool %q is not marked read-only", tool.Name)
			}
		case ToolReleaseObservation:
			if tool.Annotations == nil || !tool.Annotations.IdempotentHint ||
				tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Errorf("release annotations = %+v", tool.Annotations)
			}
		}
	}
	slices.Sort(names)
	want := []string{
		ToolAct, ToolCapabilities, ToolClose, ToolElementAct, ToolFind, ToolInspectUI, ToolPlanFlow, ToolResolveUI, ToolObserve,
		ToolReleaseObservation, ToolWait,
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
}

func TestImageViewToolRequiresAdapterStartupGrant(t *testing.T) {
	fake := &fakeSession{}
	for name, server := range map[string]*Server{
		"default": newProtocolServer(t, fake),
		"enabled": newImageProtocolServer(t, fake),
	} {
		t.Run(name, func(t *testing.T) {
			client := connectProtocol(t, server)
			result, err := client.clientSession.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			found := map[string]bool{}
			for _, tool := range result.Tools {
				if tool.Name == ToolView || tool.Name == ToolOCR || tool.Name == ToolDetectElements {
					found[tool.Name] = true
					if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
						t.Fatalf("sensitive image tool annotations = %+v", tool.Annotations)
					}
				}
			}
			for _, toolName := range []string{ToolView, ToolOCR, ToolDetectElements} {
				if found[toolName] != (name == "enabled") {
					t.Fatalf("tool %s visible = %v", toolName, found[toolName])
				}
			}
		})
	}
}

func TestImageAnalysisToolsReturnOnlyBoundedStructuredResults(t *testing.T) {
	metadata := agent.AnalysisMetadata{
		SchemaVersion: agent.AnalysisSchemaVersion, ObservationID: "observation-81",
		Region:  agent.CaptureRegion{X: 10, Y: 20, Width: 20, Height: 10, DisplayID: 0},
		Backend: "fixture-memory", Model: "fixture-v1", Untrusted: true,
	}
	fake := &fakeSession{
		ocrFunc: func(_ context.Context, request agent.OCRRequest) (agent.OCRResult, error) {
			if request.ObservationID != metadata.ObservationID || len(request.Languages) != 1 || request.Languages[0] != "eng" {
				return agent.OCRResult{}, errors.New("unexpected request")
			}
			return agent.OCRResult{Metadata: metadata, Boxes: []agent.OCRTextBox{{
				Text: "Export", Bounds: agent.CaptureRegion{X: 12, Y: 22, Width: 8, Height: 4, DisplayID: 0}, Confidence: 0.98,
			}}}, nil
		},
		detectFunc: func(_ context.Context, request agent.VisualElementsRequest) (agent.VisualElementsResult, error) {
			if request.ObservationID != metadata.ObservationID {
				return agent.VisualElementsResult{}, errors.New("unexpected request")
			}
			return agent.VisualElementsResult{Metadata: metadata, Elements: []agent.VisualElementProposal{{
				Kind: "visual-region", Bounds: agent.CaptureRegion{X: 11, Y: 21, Width: 10, Height: 6, DisplayID: 0}, Confidence: 0.91,
			}}}, nil
		},
	}
	client := connectProtocol(t, newImageProtocolServer(t, fake))
	ocrResult := callTool(t, client, ToolOCR, agent.OCRRequest{
		ObservationID: metadata.ObservationID, Region: metadata.Region, Languages: []string{"eng"},
	})
	if ocrResult.IsError {
		t.Fatalf("OCR MCP result = %s", serializedResult(t, ocrResult))
	}
	ocrOutput := decodeOutput[OCROutput](t, ocrResult)
	if ocrOutput.Result == nil || len(ocrOutput.Result.Boxes) != 1 || ocrOutput.Result.Boxes[0].Text != "Export" ||
		!ocrOutput.Result.Metadata.Untrusted || ocrOutput.Error != nil {
		t.Fatalf("OCR MCP output = %+v", ocrOutput)
	}
	detectResult := callTool(t, client, ToolDetectElements, agent.VisualElementsRequest{
		ObservationID: metadata.ObservationID, Region: metadata.Region,
	})
	if detectResult.IsError {
		t.Fatalf("visual MCP result = %s", serializedResult(t, detectResult))
	}
	detectOutput := decodeOutput[VisualElementsOutput](t, detectResult)
	if detectOutput.Result == nil || len(detectOutput.Result.Elements) != 1 ||
		detectOutput.Result.Elements[0].Kind != "visual-region" || detectOutput.Error != nil {
		t.Fatalf("visual MCP output = %+v", detectOutput)
	}
}

func TestImageAnalysisBackendErrorsAreSanitized(t *testing.T) {
	fake := &fakeSession{ocrFunc: func(context.Context, agent.OCRRequest) (agent.OCRResult, error) {
		return agent.OCRResult{}, errors.New("secret OCR diagnostic and /tmp/private.png")
	}}
	client := connectProtocol(t, newImageProtocolServer(t, fake))
	result := callTool(t, client, ToolOCR, agent.OCRRequest{
		ObservationID: "observation-82", Region: agent.CaptureRegion{Width: 1, Height: 1}, Languages: []string{"eng"},
	})
	serialized := serializedResult(t, result)
	if !result.IsError || strings.Contains(serialized, "secret OCR") || strings.Contains(serialized, "private.png") {
		t.Fatalf("analysis error leaked backend detail: %s", serialized)
	}
}

func TestImageOnlySessionExposesViewAndIndependentReleaseTool(t *testing.T) {
	metadata := agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion, ObservationID: "observation-93",
		CreatedAt: time.Unix(499, 0).UTC(),
		Region:    agent.CaptureRegion{Width: 1, Height: 1, DisplayID: 0},
		Width:     1, Height: 1, Backend: "fixture-capture", MIMEType: agent.ViewMIMEType,
	}
	session := &imageOnlySession{viewFunc: func(context.Context, agent.ViewRequest) (*agent.View, error) {
		return agent.NewImageView(metadata, testPNG(t, 1, 1))
	}}
	client := connectProtocol(t, newImageProtocolServer(t, session))
	listed, err := client.clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := []string{ToolAct, ToolCapabilities, ToolClose, ToolObserve, ToolReleaseObservation, ToolView}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("image-only tools = %v, want %v", names, want)
	}
	viewResult := callTool(t, client, ToolView, agent.ViewRequest{Region: &metadata.Region})
	if viewResult.IsError {
		t.Fatalf("image-only view failed: %s", serializedResult(t, viewResult))
	}
	releaseResult := callTool(t, client, ToolReleaseObservation, ReleaseObservationInput{
		ObservationID: metadata.ObservationID,
	})
	if releaseResult.IsError || !slices.Equal(session.releasedIDs, []string{metadata.ObservationID}) {
		t.Fatalf("image-only release = %s, calls=%v", serializedResult(t, releaseResult), session.releasedIDs)
	}
}

func TestOfficialMCPClientReceivesImageContentWithoutStructuredDuplication(t *testing.T) {
	pngData := testPNG(t, 2, 1)
	expectedPNG := append([]byte(nil), pngData...)
	serverOwned := pngData
	metadata := agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion, ObservationID: "observation-91",
		CreatedAt: time.Unix(500, 0).UTC(),
		Region:    agent.CaptureRegion{X: 10, Y: 20, Width: 2, Height: 1, DisplayID: 0},
		Width:     2, Height: 1, Backend: "fixture-capture", MIMEType: agent.ViewMIMEType,
		CaptureDurationMillis: 3,
	}
	fake := &fakeSession{viewFunc: func(_ context.Context, request agent.ViewRequest) (*agent.View, error) {
		if request.Region == nil || request.Region.X != 10 || !request.Confirmed {
			return nil, errors.New("unexpected view request")
		}
		return agent.NewImageView(metadata, serverOwned)
	}}
	client := connectProtocol(t, newImageProtocolServer(t, fake))
	result := callTool(t, client, ToolView, agent.ViewRequest{
		Region: &metadata.Region, Confirmed: true,
	})
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("view result = %s", serializedResult(t, result))
	}
	imageContent, ok := result.Content[0].(*mcp.ImageContent)
	if !ok || imageContent.MIMEType != agent.ViewMIMEType || !bytes.Equal(imageContent.Data, expectedPNG) {
		t.Fatalf("image content = %#v", result.Content[0])
	}
	output := decodeOutput[ViewOutput](t, result)
	if output.View == nil || output.View.ObservationID != metadata.ObservationID || output.Error != nil {
		t.Fatalf("view output = %+v", output)
	}
	structured, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(structured, pngData) || strings.Contains(string(structured), `"data"`) {
		t.Fatalf("structured output duplicated image bytes: %s", structured)
	}
	deadline := time.Now().Add(time.Second)
	for !allZero(serverOwned) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !allZero(serverOwned) {
		t.Fatal("server-owned encoded image was not zeroed after MCP serialization")
	}
	if _, _, releases := fake.conditionCounts(); releases != 0 {
		t.Fatalf("successful view unexpectedly released lineage: %d", releases)
	}
	release := callTool(t, client, ToolReleaseObservation, ReleaseObservationInput{ObservationID: metadata.ObservationID})
	if release.IsError {
		t.Fatalf("release view lineage = %s", serializedResult(t, release))
	}
	if _, _, releases := fake.conditionCounts(); releases != 1 {
		t.Fatalf("view lineage release calls = %d", releases)
	}
}

func TestImageViewFailureZeroesPayloadAndReleasesCompletedLineage(t *testing.T) {
	data := testPNG(t, 1, 1)
	metadata := agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion, ObservationID: "observation-92",
		CreatedAt: time.Unix(501, 0).UTC(),
		Region:    agent.CaptureRegion{Width: 1, Height: 1, DisplayID: 0},
		Width:     1, Height: 1, Backend: "fixture-capture", MIMEType: agent.ViewMIMEType,
	}
	fake := &fakeSession{viewFunc: func(context.Context, agent.ViewRequest) (*agent.View, error) {
		view, err := agent.NewImageView(metadata, data)
		if err != nil {
			return nil, err
		}
		return view, &agent.ActionError{
			Code: agent.ErrorAuditDelivery, Operation: agent.OperationView,
			Message: "image view completed but audit delivery failed",
		}
	}}
	client := connectProtocol(t, newImageProtocolServer(t, fake))
	result := callTool(t, client, ToolView, agent.ViewRequest{
		Region: &metadata.Region,
	})
	output := decodeOutput[ViewOutput](t, result)
	if !result.IsError || output.View != nil || output.Error == nil ||
		output.Error.Code != agent.ErrorAuditDelivery {
		t.Fatalf("failed view output = %+v", output)
	}
	if !allZero(data) {
		t.Fatal("failed view retained encoded image bytes")
	}
	if _, _, releases := fake.conditionCounts(); releases != 1 {
		t.Fatalf("failed completed view releases = %d", releases)
	}
}

func TestServerCloseClearsImageContentBeforeSerialization(t *testing.T) {
	server := newImageProtocolServer(t, &fakeSession{})
	data := testPNG(t, 1, 1)
	content := server.newClearingImageContent(data, agent.ViewMIMEType)
	if content == nil || allZero(data) {
		t.Fatal("pending image content was not retained for serialization")
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if !allZero(data) {
		t.Fatal("server close retained image content that was never serialized")
	}
	lateData := testPNG(t, 1, 1)
	server.newClearingImageContent(lateData, agent.ViewMIMEType)
	if !allZero(lateData) {
		t.Fatal("closed server accepted new pending image content")
	}
}

func TestServerClosePreventsImageTransferAfterPendingRegistration(t *testing.T) {
	server := newImageProtocolServer(t, &fakeSession{})
	content := server.newClearingImageContent(nil, agent.ViewMIMEType)
	data := testPNG(t, 1, 1)
	view, err := agent.NewImageView(agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion, ObservationID: "observation-93",
		CreatedAt: time.Unix(502, 0).UTC(),
		Region:    agent.CaptureRegion{Width: 1, Height: 1, DisplayID: 0},
		Width:     1, Height: 1, Backend: "fixture-capture", MIMEType: agent.ViewMIMEType,
	}, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := content.take(view); !errors.Is(err, agent.ErrObservationClosed) {
		t.Fatalf("content transfer after close error = %v", err)
	}
	if err := view.Close(); err != nil {
		t.Fatal(err)
	}
	if !allZero(data) {
		t.Fatal("server close race retained image bytes in the untransferred view")
	}
}

func TestServerCloseWaitsForAtomicImageTransfer(t *testing.T) {
	server := newImageProtocolServer(t, &fakeSession{})
	content := server.newClearingImageContent(nil, agent.ViewMIMEType)
	data := testPNG(t, 1, 1)
	view, err := agent.NewImageView(agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion, ObservationID: "observation-94",
		CreatedAt: time.Unix(503, 0).UTC(),
		Region:    agent.CaptureRegion{Width: 1, Height: 1, DisplayID: 0},
		Width:     1, Height: 1, Backend: "fixture-capture", MIMEType: agent.ViewMIMEType,
	}, data)
	if err != nil {
		t.Fatal(err)
	}
	transferred := make(chan struct{})
	resume := make(chan struct{})
	takeDone := make(chan error, 1)
	go func() {
		takeDone <- content.takeWith(func() ([]byte, error) {
			encoded, takeErr := view.TakePNG()
			close(transferred)
			<-resume
			return encoded, takeErr
		})
	}()
	<-transferred

	closeDone := make(chan error, 1)
	go func() { closeDone <- server.Close() }()
	select {
	case err := <-closeDone:
		t.Fatalf("server close returned before image handoff completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(resume)
	if err := <-takeDone; err != nil {
		t.Fatal(err)
	}
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	if !allZero(data) {
		t.Fatal("server close retained bytes after waiting for atomic image handoff")
	}
}

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(20 + x), G: uint8(40 + y), B: 60, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	clear(img.Pix)
	return buffer.Bytes()
}

func allZero(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

func TestInspectUIReturnsOnlyPrivacyReducedSemanticContract(t *testing.T) {
	fake := &fakeSession{inspectFunc: func(_ context.Context, request agent.InspectUIRequest) (agent.UIObservation, error) {
		if request.Target != 42 || request.Kind != agent.WindowTargetProcess {
			return agent.UIObservation{}, errors.New("unexpected target")
		}
		return agent.UIObservation{
			SchemaVersion: agent.UISchemaVersion,
			ObservationID: "observation-9",
			CreatedAt:     time.Unix(200, 0).UTC(),
			Backend:       "fake-accessibility",
			Elements: []agent.UIElement{{
				ElementID: "observation-9-element-1", Role: agent.UIRoleButton,
				Name: "Save", Actions: []agent.UIAction{agent.UIActionPress},
			}},
		}, nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolInspectUI, agent.InspectUIRequest{
		Target: 42, Kind: agent.WindowTargetProcess,
	})
	if result.IsError {
		t.Fatalf("inspect UI returned tool error: %s", serializedResult(t, result))
	}
	output := decodeOutput[InspectUIOutput](t, result)
	if output.Observation == nil || len(output.Observation.Elements) != 1 ||
		output.Observation.Elements[0].Name != "Save" {
		t.Fatalf("inspect UI output = %+v", output)
	}
	serialized := serializedResult(t, result)
	for _, forbidden := range []string{"native_handle", "object_path", "password_value", "raw_error"} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("inspect UI leaked %q: %s", forbidden, serialized)
		}
	}
}

func TestResolveUIReturnsMutationReadySelectionWithoutPrivateEvidencePayload(t *testing.T) {
	fake := &fakeSession{resolveFunc: func(_ context.Context, request agent.ResolveUIRequest) (agent.TargetResolutionResult, error) {
		if request.ObservationID != "observation-9" || request.Target.SchemaVersion != agent.TargetSpecSchemaVersion ||
			request.Target.Name != "Save" || request.Target.Window.ExpectedTitle != "private-window-title" {
			return agent.TargetResolutionResult{}, errors.New("unexpected resolver request")
		}
		expected := agent.UIElementExpectation{
			Role: agent.UIRoleButton, Name: "Save", States: []agent.UIState{agent.UIStateEnabled},
			Bounds:  &agent.UIBounds{X: 1, Y: 2, Width: 3, Height: 4},
			Actions: []agent.UIAction{agent.UIActionPress},
		}
		return agent.TargetResolutionResult{
			SchemaVersion: agent.TargetResolutionSchemaVersion,
			ObservationID: "observation-9", Strategy: agent.TargetResolutionExactSemantic,
			MatchedBy: []agent.TargetEvidence{
				agent.TargetEvidenceWindowIdentity, agent.TargetEvidenceRole, agent.TargetEvidenceName,
			},
			CandidateCount: 1, RejectedCandidateCount: 2,
			ElementID: "observation-9-element-2", Expected: &expected,
		}, nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolResolveUI, agent.ResolveUIRequest{
		ObservationID: "observation-9",
		Target: agent.TargetSpec{
			SchemaVersion: agent.TargetSpecSchemaVersion,
			Window: agent.TargetWindowSpec{
				Target: 42, Kind: agent.WindowTargetProcess, ExpectedTitle: "private-window-title",
			},
			Role: agent.UIRoleButton, Name: "Save",
		},
	})
	output := decodeOutput[ResolveUIOutput](t, result)
	serialized := serializedResult(t, result)
	structured, marshalErr := json.Marshal(output)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if result.IsError || output.Result == nil || output.Result.Expected == nil ||
		output.Result.Expected.Name != "Save" || output.Result.ElementID != "observation-9-element-2" ||
		strings.Contains(serialized, "private-window-title") || strings.Count(string(structured), "Save") != 1 {
		t.Fatalf("resolve UI output = %+v, %s", output, serialized)
	}
}

func TestPlanFlowReturnsOnlyAdvisoryPrivacyReducedReport(t *testing.T) {
	const privateName = "private-planner-target-sentinel"
	fake := &fakeSession{planFlowFunc: func(_ context.Context, request agent.VerifiedFlowPlanRequest) (agent.VerifiedFlowPlanReport, error) {
		if len(request.Steps) != 1 || request.Steps[0].Target.Name != privateName {
			return agent.VerifiedFlowPlanReport{}, errors.New("unexpected planner request")
		}
		return agent.VerifiedFlowPlanReport{
			SchemaVersion: agent.VerifiedFlowPlanSchemaVersion, CatalogVersion: agent.CatalogSchemaVersion,
			Status: agent.FlowFeasible, AdvisoryOnly: true,
			Steps: []agent.FlowPlanStepReport{{Sequence: 1, Status: agent.FlowFeasible, CandidateCount: 1}},
		}, nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolPlanFlow, agent.VerifiedFlowPlanRequest{
		SchemaVersion: agent.VerifiedFlowPlanSchemaVersion, CatalogVersion: agent.CatalogSchemaVersion,
		TargetSpecVersion: agent.TargetSpecSchemaVersion, CapabilityLeaseVersion: agent.CapabilityLeaseSchemaVersion,
		ActionProofVersion: agent.ActionProofSchemaVersion, TraceVersion: agent.RobotGoTraceSchemaVersion,
		Steps: []agent.VerifiedFlowPlanStep{{
			Target: agent.TargetSpec{
				SchemaVersion: agent.TargetSpecSchemaVersion,
				Window:        agent.TargetWindowSpec{Target: 42, Kind: agent.WindowTargetProcess, ExpectedTitle: "private-window-title"},
				Role:          agent.UIRoleButton, Name: privateName, RequiredActions: []agent.UIAction{agent.UIActionPress},
			},
			Action: agent.UIActionPress,
		}},
	})
	output := decodeOutput[PlanFlowOutput](t, result)
	serialized := serializedResult(t, result)
	if result.IsError || output.Plan == nil || !output.Plan.AdvisoryOnly || output.Plan.Status != agent.FlowFeasible ||
		strings.Contains(serialized, privateName) || strings.Contains(serialized, "private-window-title") {
		t.Fatalf("plan flow output = %+v, %s", output, serialized)
	}
	fake.mu.Lock()
	flowPlans := fake.flowPlans
	fake.mu.Unlock()
	if flowPlans != 1 || fake.resolves != 0 || fake.elementActs != 0 || fake.inspects != 0 {
		t.Fatalf("planner calls=%d resolve=%d act=%d inspect=%d", flowPlans, fake.resolves, fake.elementActs, fake.inspects)
	}
}

func TestPlanFlowMalformedArgumentsDoNotEchoPrivateValues(t *testing.T) {
	const privateValue = "private-planner-payload-sentinel"
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolPlanFlow, map[string]any{
		"schema_version":           agent.VerifiedFlowPlanSchemaVersion,
		"catalog_version":          agent.CatalogSchemaVersion,
		"target_spec_version":      agent.TargetSpecSchemaVersion,
		"capability_lease_version": agent.CapabilityLeaseSchemaVersion,
		"action_proof_version":     agent.ActionProofSchemaVersion,
		"trace_version":            agent.RobotGoTraceSchemaVersion,
		"steps":                    privateValue,
	})
	if !result.IsError || strings.Contains(serializedResult(t, result), privateValue) {
		t.Fatalf("malformed planner result leaked input: %s", serializedResult(t, result))
	}
	output := decodeOutput[PlanFlowOutput](t, result)
	if output.Error == nil || output.Error.Code != agent.ErrorInvalidInput {
		t.Fatalf("malformed planner error = %+v", output.Error)
	}
	fake.mu.Lock()
	flowPlans := fake.flowPlans
	fake.mu.Unlock()
	if flowPlans != 0 {
		t.Fatalf("malformed planner request reached session %d times", flowPlans)
	}
}

func TestResolveUITransportsOpaqueVisualEvidenceWithoutDesktopPayload(t *testing.T) {
	const privateTitle = "private visual fixture title"
	fake := &fakeSession{resolveFunc: func(_ context.Context, request agent.ResolveUIRequest) (agent.TargetResolutionResult, error) {
		if len(request.Target.Evidence) != 1 || request.Target.Evidence[0].EvidenceID != "target-evidence-7" ||
			request.Target.Evidence[0].Source != agent.TargetEvidenceSourceVisual {
			return agent.TargetResolutionResult{}, errors.New("unexpected visual evidence request")
		}
		return agent.TargetResolutionResult{
			SchemaVersion: agent.TargetResolutionSchemaVersion,
			ObservationID: "observation-9", Strategy: agent.TargetResolutionVisualEvidence,
			Mode: agent.TargetResolutionModeReview,
			MatchedBy: []agent.TargetEvidence{
				agent.TargetEvidenceWindowIdentity, agent.TargetEvidenceRole,
				agent.TargetEvidenceImageObservation, agent.TargetEvidenceVisualItem,
			},
			CandidateCount: 1, AdaptiveScore: 90, AdaptiveThreshold: 90,
			EvidenceSources: []agent.TargetEvidenceSource{agent.TargetEvidenceSourceVisual},
			EvidenceProviders: []agent.TargetEvidenceProvider{{
				Source:  agent.TargetEvidenceSourceVisual,
				Backend: agent.VisualAnalysisBackend, Model: agent.VisualAnalysisModel,
			}},
			EvidenceAgeMillis: 12,
			Patch: &agent.TargetPatchProposal{
				SchemaVersion: agent.TargetPatchProposalSchemaVersion,
				Changed:       []agent.TargetEvidence{agent.TargetEvidenceName},
				Score:         90, Threshold: 90, Executable: false,
			},
		}, nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolResolveUI, agent.ResolveUIRequest{
		ObservationID: "observation-9", Mode: agent.TargetResolutionModeReview,
		Target: agent.TargetSpec{
			SchemaVersion: agent.TargetSpecSchemaVersion,
			Window:        agent.TargetWindowSpec{Target: 42, Kind: agent.WindowTargetProcess, ExpectedTitle: privateTitle},
			Role:          agent.UIRoleButton, Name: "former target name",
			Evidence: []agent.TargetEvidenceClause{{
				SchemaVersion: agent.TargetEvidenceClauseSchemaVersion,
				ObservationID: "observation-8", EvidenceID: "target-evidence-7",
				Source: agent.TargetEvidenceSourceVisual, ItemIndex: 0,
			}},
		},
	})
	output := decodeOutput[ResolveUIOutput](t, result)
	serialized := serializedResult(t, result)
	if result.IsError || output.Result == nil || output.Result.Patch == nil ||
		output.Result.Strategy != agent.TargetResolutionVisualEvidence ||
		len(output.Result.EvidenceProviders) != 1 ||
		strings.Contains(serialized, privateTitle) || strings.Contains(serialized, "former target name") {
		t.Fatalf("visual evidence MCP output=%+v %s", output, serialized)
	}
}

func TestResolveUIAmbiguityReturnsCountsWithoutCandidateIDs(t *testing.T) {
	fake := &fakeSession{resolveFunc: func(_ context.Context, _ agent.ResolveUIRequest) (agent.TargetResolutionResult, error) {
		result := agent.TargetResolutionResult{
			SchemaVersion: agent.TargetResolutionSchemaVersion,
			ObservationID: "observation-9", Strategy: agent.TargetResolutionExactSemantic,
			MatchedBy: []agent.TargetEvidence{
				agent.TargetEvidenceWindowIdentity, agent.TargetEvidenceRole, agent.TargetEvidenceName,
			},
			CandidateCount: 2, RejectedCandidateCount: 3, Ambiguous: true,
		}
		return result, &agent.ActionError{
			Code: agent.ErrorAmbiguousTarget, Operation: agent.OperationResolveUI,
			Message: "semantic target is ambiguous",
		}
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolResolveUI, agent.ResolveUIRequest{})
	output := decodeOutput[ResolveUIOutput](t, result)
	serialized := serializedResult(t, result)
	if !result.IsError || output.Result == nil || output.Error == nil ||
		output.Error.Code != agent.ErrorAmbiguousTarget || !output.Result.Ambiguous ||
		output.Result.CandidateCount != 2 || output.Result.ElementID != "" || output.Result.Expected != nil ||
		strings.Contains(serialized, "element_id") || strings.Contains(serialized, "expected") {
		t.Fatalf("ambiguous resolve UI output = %+v, %s", output, serialized)
	}
}

func TestElementActReturnsResultWithoutEchoingSensitiveValue(t *testing.T) {
	fake := &fakeSession{elementActFunc: func(_ context.Context, request agent.ElementActionRequest) (agent.ActionResult, error) {
		if request.ObservationID != "observation-9" || request.ElementID != "observation-9-element-1" ||
			request.Action != agent.UIActionSetValue || request.Value != "private-value" ||
			request.Postcondition == nil ||
			request.Postcondition.Kind != agent.UIElementConditionValueEqualsActionValue ||
			request.Trace == nil || request.Trace.SchemaVersion != agent.TraceRequestSchemaVersion ||
			request.Trace.Tier != agent.TracePrivacySemanticRedacted {
			return agent.ActionResult{}, errors.New("unexpected semantic request")
		}
		return agent.ActionResult{
			ActionID: "action-7", Operation: agent.OperationElementAct,
			Status: agent.ActionSucceeded, Backend: "fake-accessibility",
			Proof: &agent.ActionProof{
				SchemaVersion: agent.ActionProofSchemaVersion,
				TransactionID: "action-7", Status: agent.ActionProofVerified,
				Resolution: &agent.ActionResolutionProof{
					Strategy:       agent.ActionResolutionRetainedReference,
					CandidateCount: 1, Exact: true,
				},
				Authorization: &agent.ActionAuthorizationProof{
					PolicyAllowed: true, ConfirmationRequired: true, Confirmed: true,
				},
				Execution: agent.ActionExecutionProof{
					Backend: "fake-accessibility", Action: agent.UIActionSetValue,
					Status: agent.ActionExecutionDispatched,
				},
				Verification: &agent.ActionVerificationProof{
					ConditionKind: agent.UIElementConditionValueEqualsActionValue,
					Status:        agent.ActionVerificationMatched, PrecheckAttempts: 1,
					FinalGateChecked: true, PostconditionAttempts: 1,
				},
				Cleanup: agent.ActionCleanupProof{TransientResourcesReleased: true},
			},
			Trace: &agent.RobotGoTrace{
				SchemaVersion: agent.RobotGoTraceSchemaVersion, TransactionID: "action-7",
				Tier: agent.TracePrivacySemanticRedacted, Redacted: true, CleanupComplete: true,
				ExportStatus: agent.TraceExportNotRequested,
				Events: []agent.TraceEvent{{
					Sequence: 1, Kind: agent.TraceTransactionFinished, Code: agent.TraceCodeVerified,
					TransactionID: "action-7", Operation: agent.OperationElementAct,
					ActionStatus: agent.ActionSucceeded, ActionProofStatus: agent.ActionProofVerified,
				}},
			},
		}, nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolElementAct, agent.ElementActionRequest{
		ObservationID: "observation-9", ElementID: "observation-9-element-1",
		Action: agent.UIActionSetValue, Value: "private-value", Confirmed: true,
		Expected: agent.UIElementExpectation{
			Role: agent.UIRoleTextBox, States: []agent.UIState{agent.UIStateEnabled},
			Bounds:  &agent.UIBounds{X: 1, Y: 2, Width: 3, Height: 4},
			Actions: []agent.UIAction{agent.UIActionFocus, agent.UIActionSetValue},
		},
		Postcondition: &agent.UIElementCondition{
			Kind: agent.UIElementConditionValueEqualsActionValue,
		},
		Trace: &agent.TraceRequest{
			SchemaVersion: agent.TraceRequestSchemaVersion, Tier: agent.TracePrivacySemanticRedacted,
		},
	})
	output := decodeOutput[ElementActOutput](t, result)
	serialized := serializedResult(t, result)
	if result.IsError || output.Result == nil || output.Result.Status != agent.ActionSucceeded ||
		output.Result.Proof == nil || output.Result.Proof.Status != agent.ActionProofVerified ||
		output.Result.Proof.TransactionID != output.Result.ActionID ||
		output.Result.Trace == nil || output.Result.Trace.TransactionID != output.Result.ActionID ||
		output.Result.Trace.Tier != agent.TracePrivacySemanticRedacted ||
		strings.Contains(serialized, "private-value") {
		t.Fatalf("semantic action output = %+v, %s", output, serialized)
	}
}

func TestInspectUIErrorReleasesCompletedObservationBeforeOmittingIt(t *testing.T) {
	fake := &fakeSession{inspectFunc: func(context.Context, agent.InspectUIRequest) (agent.UIObservation, error) {
		return agent.UIObservation{ObservationID: "observation-9"}, &agent.ActionError{
			Code: agent.ErrorAuditDelivery, Operation: agent.OperationInspectUI,
			Message: "UI inspection completed but audit delivery failed",
		}
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolInspectUI, agent.InspectUIRequest{
		Target: 42, Kind: agent.WindowTargetProcess,
	})
	if !result.IsError {
		t.Fatal("failed UI inspection returned success")
	}
	output := decodeOutput[InspectUIOutput](t, result)
	if output.Observation != nil || output.Error == nil || output.Error.Code != agent.ErrorAuditDelivery {
		t.Fatalf("failed inspection output = %+v", output)
	}
	_, _, releases := fake.conditionCounts()
	if releases != 1 {
		t.Fatalf("completed failed observation releases = %d", releases)
	}
}

func TestInspectUIReleaseFailureReportsCleanupFailure(t *testing.T) {
	fake := &fakeSession{
		inspectFunc: func(context.Context, agent.InspectUIRequest) (agent.UIObservation, error) {
			return agent.UIObservation{ObservationID: "observation-9"}, errors.New("private inspect failure")
		},
		releaseFunc: func(string) error { return errors.New("private release failure") },
	}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolInspectUI, agent.InspectUIRequest{
		Target: 42, Kind: agent.WindowTargetProcess,
	})
	output := decodeOutput[InspectUIOutput](t, result)
	if !result.IsError || output.Observation != nil || output.Error == nil ||
		output.Error.Code != agent.ErrorCleanupFailed {
		t.Fatalf("failed inspection cleanup output = %+v", output)
	}
	serialized := serializedResult(t, result)
	if strings.Contains(serialized, "private inspect") || strings.Contains(serialized, "private release") {
		t.Fatalf("failed inspection cleanup leaked details: %s", serialized)
	}
}

func TestActProjectsExtendedTypedActionWithoutChangingDryRunDefault(t *testing.T) {
	var received agent.ActionRequest
	fake := &fakeSession{
		dryRunFunc: func(_ context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
			received = request
			return agent.ActionResult{
				ActionID: "planned-drag", Operation: request.Operation,
				Status: agent.ActionPlanned,
			}, nil
		},
	}
	client := connectProtocol(t, newProtocolServer(t, fake))
	request := agent.ActionRequest{
		Operation: agent.OperationDrag,
		Confirmed: true,
		Drag: &agent.DragAction{
			StartX: 1, StartY: 2, EndX: 3, EndY: 4,
			DisplayID: 0, Button: agent.MouseButtonLeft, DurationMillis: 50,
		},
	}
	result := callTool(t, client, ToolAct, ActInput{Request: request})
	if result.IsError {
		t.Fatalf("extended dry-run returned error: %s", serializedResult(t, result))
	}
	output := decodeOutput[ActOutput](t, result)
	if output.Result == nil || output.Result.Status != agent.ActionPlanned {
		t.Fatalf("extended dry-run output = %+v", output)
	}
	if received.Drag == nil || *received.Drag != *request.Drag {
		t.Fatalf("projected request = %+v", received)
	}
	dryRuns, executes, _ := fake.counts()
	if dryRuns != 1 || executes != 0 {
		t.Fatalf("dry runs = %d, executes = %d", dryRuns, executes)
	}
}

func TestCloseProjectsInputCleanupFailureWithoutBackendDetails(t *testing.T) {
	const privateDetail = "private-release-backend-detail"
	fake := &fakeSession{closeFunc: func() error {
		return errors.Join(agent.ErrInputCleanup, errors.New(privateDetail))
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	result := callTool(t, client, ToolClose, map[string]any{})
	if !result.IsError {
		t.Fatal("cleanup failure unexpectedly succeeded")
	}
	output := decodeOutput[CloseOutput](t, result)
	if output.Error == nil || output.Error.Code != agent.ErrorCleanupFailed {
		t.Fatalf("cleanup output = %+v", output)
	}
	if strings.Contains(serializedResult(t, result), privateDetail) {
		t.Fatal("cleanup output leaked backend detail")
	}
}

func TestCloseCanRetryInputCleanupBeforeReleasingAdapter(t *testing.T) {
	attempts := 0
	fake := &fakeSession{closeFunc: func() error {
		attempts++
		if attempts == 1 {
			return agent.ErrInputCleanup
		}
		return nil
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))
	first := callTool(t, client, ToolClose, map[string]any{})
	if !first.IsError {
		t.Fatal("first cleanup attempt unexpectedly succeeded")
	}
	second := callTool(t, client, ToolClose, map[string]any{})
	if second.IsError {
		t.Fatalf("cleanup retry failed: %s", serializedResult(t, second))
	}
	if output := decodeOutput[CloseOutput](t, second); !output.Closed {
		t.Fatalf("cleanup retry output = %+v", output)
	}
	if attempts != 2 {
		t.Fatalf("close attempts = %d", attempts)
	}
}

func TestCapabilitiesReturnsCatalog(t *testing.T) {
	fake := &fakeSession{catalog: agent.OperationCatalog{
		SchemaVersion: agent.CatalogSchemaVersion,
		Operations:    []agent.OperationCapability{{Operation: agent.OperationObserve, Available: true}},
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolCapabilities, map[string]any{})
	if result.IsError {
		t.Fatalf("capabilities returned tool error: %s", serializedResult(t, result))
	}
	output := decodeOutput[CapabilitiesOutput](t, result)
	if output.Catalog.SchemaVersion != agent.CatalogSchemaVersion || len(output.Catalog.Operations) != 1 {
		t.Fatalf("unexpected catalog: %+v", output.Catalog)
	}
}

func TestSafeToolErrorPrioritizesInputCleanupOverCancellation(t *testing.T) {
	toolErr := safeToolError(errors.Join(
		&agent.ActionError{
			Code: agent.ErrorCanceled, Message: "canceled action",
		},
		agent.ErrInputCleanup,
	))
	if toolErr == nil || toolErr.Code != agent.ErrorCleanupFailed ||
		toolErr.Message != "RobotGo could not release operation-owned resources; do not retry the action" {
		t.Fatalf("joined cleanup error = %+v", toolErr)
	}
}

func TestObserveReturnsPrivacyReducedMetadata(t *testing.T) {
	const secretDigest = "secret-capture-digest"
	fake := &fakeSession{observation: &agent.Observation{
		SchemaVersion: agent.ObservationSchemaVersion,
		ObservationID: "observation-7",
		CreatedAt:     time.Unix(100, 0).UTC(),
		Diagnostics: agent.RuntimeDiagnostics{
			GOOS: "linux", GOARCH: "amd64", Implementation: "cgo", DisplayServer: "wayland",
		},
		Capture: &agent.CaptureMetadata{
			Region: agent.CaptureRegion{X: 1, Y: 2, Width: 3, Height: 4, DisplayID: 0},
			SHA256: secretDigest,
			Width:  3,
			Height: 4,
		},
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolObserve, map[string]any{})
	if result.IsError {
		t.Fatalf("observe returned tool error: %s", serializedResult(t, result))
	}
	output := decodeOutput[ObserveOutput](t, result)
	if output.Observation == nil || output.Observation.Capture == nil {
		t.Fatalf("missing observation metadata: %+v", output)
	}
	if output.Observation.Capture.Width != 3 || output.Observation.Capture.Height != 4 {
		t.Fatalf("capture dimensions = %+v", output.Observation.Capture)
	}
	serialized := serializedResult(t, result)
	for _, forbidden := range []string{secretDigest, "sha256", "pixels", "image"} {
		if strings.Contains(strings.ToLower(serialized), strings.ToLower(forbidden)) {
			t.Fatalf("observe result leaked forbidden value %q: %s", forbidden, serialized)
		}
	}
}

func TestActDefaultsToDryRunAndRequiresExplicitExecute(t *testing.T) {
	const typedSecret = "do-not-echo-this-text"
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))
	request := agent.ActionRequest{
		Operation: agent.OperationTypeText,
		TypeText:  &agent.TypeTextAction{Text: typedSecret},
	}

	dryResult := callTool(t, client, ToolAct, ActInput{Request: request})
	if dryResult.IsError {
		t.Fatalf("default act returned error: %s", serializedResult(t, dryResult))
	}
	if strings.Contains(serializedResult(t, dryResult), typedSecret) {
		t.Fatal("typed text was copied into dry-run output")
	}
	dryOutput := decodeOutput[ActOutput](t, dryResult)
	if dryOutput.Result == nil || dryOutput.Result.Status != agent.ActionPlanned {
		t.Fatalf("dry-run result = %+v", dryOutput)
	}

	executeResult := callTool(t, client, ToolAct, ActInput{Mode: ActModeExecute, Request: request})
	if executeResult.IsError {
		t.Fatalf("execute returned error: %s", serializedResult(t, executeResult))
	}
	if strings.Contains(serializedResult(t, executeResult), typedSecret) {
		t.Fatal("typed text was copied into execute output")
	}
	dryRuns, executes, _ := fake.counts()
	if dryRuns != 1 || executes != 1 {
		t.Fatalf("dry runs = %d, executes = %d", dryRuns, executes)
	}
}

func TestActRejectsUnknownModeWithoutCallingSession(t *testing.T) {
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolAct, ActInput{Mode: "surprise"})
	if !result.IsError {
		t.Fatal("unknown mode unexpectedly succeeded")
	}
	output := decodeOutput[ActOutput](t, result)
	if output.Error == nil || output.Error.Code != agent.ErrorInvalidInput {
		t.Fatalf("unexpected error: %+v", output.Error)
	}
	dryRuns, executes, _ := fake.counts()
	if dryRuns != 0 || executes != 0 {
		t.Fatalf("unknown mode reached session: dry=%d execute=%d", dryRuns, executes)
	}
}

func TestProtocolSchemaRejectsUnknownInputWithoutEchoingValue(t *testing.T) {
	const privateValue = "private-value-that-must-not-be-echoed"
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolAct, map[string]any{
		"request": map[string]any{
			"operation": "pointer.click",
			"click":     map[string]any{"button": "left"},
			"unknown":   privateValue,
		},
	})
	if !result.IsError {
		t.Fatal("unknown input field unexpectedly succeeded")
	}
	if strings.Contains(serializedResult(t, result), privateValue) {
		t.Fatal("invalid input value was echoed in schema error")
	}
	dryRuns, executes, _ := fake.counts()
	if dryRuns != 0 || executes != 0 {
		t.Fatalf("schema-invalid input reached session: dry=%d execute=%d", dryRuns, executes)
	}
}

func TestBackendErrorsAreSanitized(t *testing.T) {
	const privateBackendError = "private backend path and payload"
	fake := &fakeSession{observeFunc: func(context.Context, agent.ObserveRequest) (*agent.Observation, error) {
		return nil, errors.New(privateBackendError)
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolObserve, map[string]any{})
	if !result.IsError {
		t.Fatal("backend failure unexpectedly succeeded")
	}
	if strings.Contains(serializedResult(t, result), privateBackendError) {
		t.Fatal("raw backend error crossed MCP boundary")
	}
	output := decodeOutput[ObserveOutput](t, result)
	if output.Error == nil || output.Error.Code != agent.ErrorBackendFailure || output.Error.Message != errorMessageFailed {
		t.Fatalf("unexpected safe error: %+v", output.Error)
	}
}

func TestNilObservationFailsWithSanitizedError(t *testing.T) {
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))

	result := callTool(t, client, ToolObserve, map[string]any{})
	if !result.IsError {
		t.Fatal("nil observation unexpectedly succeeded")
	}
	output := decodeOutput[ObserveOutput](t, result)
	if output.Error == nil || output.Error.Code != agent.ErrorBackendFailure || output.Error.Message != errorMessageFailed {
		t.Fatalf("unexpected safe error: %+v", output.Error)
	}
}

func TestCanceledToolCallCancelsSessionOperation(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	fake := &fakeSession{observeFunc: func(ctx context.Context, _ agent.ObserveRequest) (*agent.Observation, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}}
	client := connectProtocol(t, newProtocolServer(t, fake))

	ctx, cancel := context.WithCancel(t.Context())
	resultDone := make(chan error, 1)
	go func() {
		_, err := client.clientSession.CallTool(ctx, &mcp.CallToolParams{Name: ToolObserve, Arguments: map[string]any{}})
		resultDone <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("observe did not start")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not reach session operation")
	}
	select {
	case err := <-resultDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("CallTool error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled CallTool did not return")
	}
}

func TestCloseIsIdempotentAndLaterCallsFailClosed(t *testing.T) {
	fake := &fakeSession{}
	client := connectProtocol(t, newProtocolServer(t, fake))

	for range 2 {
		result := callTool(t, client, ToolClose, map[string]any{})
		if result.IsError {
			t.Fatalf("close returned error: %s", serializedResult(t, result))
		}
		if output := decodeOutput[CloseOutput](t, result); !output.Closed {
			t.Fatalf("close output = %+v", output)
		}
	}

	for _, tool := range []string{ToolCapabilities, ToolObserve, ToolInspectUI, ToolResolveUI, ToolPlanFlow, ToolElementAct, ToolFind, ToolWait, ToolReleaseObservation, ToolAct} {
		arguments := any(map[string]any{})
		switch tool {
		case ToolInspectUI:
			arguments = agent.InspectUIRequest{Target: 1, Kind: agent.WindowTargetProcess}
		case ToolResolveUI:
			arguments = agent.ResolveUIRequest{ObservationID: "observation-1"}
		case ToolPlanFlow:
			arguments = agent.VerifiedFlowPlanRequest{SchemaVersion: agent.VerifiedFlowPlanSchemaVersion}
		case ToolElementAct:
			arguments = agent.ElementActionRequest{ObservationID: "observation-1", ElementID: "observation-1-element-1"}
		case ToolFind:
			arguments = agent.FindColorRequest{ObservationID: "observation-1"}
		case ToolWait:
			arguments = agent.WaitColorRequest{Region: agent.CaptureRegion{Width: 1, Height: 1}}
		case ToolReleaseObservation:
			arguments = ReleaseObservationInput{ObservationID: "observation-1"}
		case ToolAct:
			arguments = ActInput{}
		}
		result := callTool(t, client, tool, arguments)
		if !result.IsError {
			t.Fatalf("%s unexpectedly succeeded after close", tool)
		}
		serialized := serializedResult(t, result)
		if !strings.Contains(serialized, string(agent.ErrorSessionClosed)) || !strings.Contains(serialized, errorMessageClosed) {
			t.Fatalf("%s returned unstable close error: %s", tool, serialized)
		}
	}
	_, _, closes := fake.counts()
	if closes != 1 {
		t.Fatalf("session Close calls = %d, want 1", closes)
	}
}

func TestCloseInterruptsConcurrentOperationAndRejectsNewCalls(t *testing.T) {
	started := make(chan struct{})
	closed := make(chan struct{})
	var closeOnce sync.Once
	fake := &fakeSession{
		dryRunFunc: func(context.Context, agent.ActionRequest) (agent.ActionResult, error) {
			close(started)
			<-closed
			return agent.ActionResult{}, agent.ErrSessionClosed
		},
		closeFunc: func() error {
			closeOnce.Do(func() { close(closed) })
			return nil
		},
	}
	client := connectProtocol(t, newProtocolServer(t, fake))

	actionDone := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, _ := client.clientSession.CallTool(t.Context(), &mcp.CallToolParams{
			Name: ToolAct, Arguments: ActInput{Request: agent.ActionRequest{Operation: agent.OperationClick}},
		})
		actionDone <- result
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("action did not start")
	}

	closeResult := callTool(t, client, ToolClose, map[string]any{})
	if closeResult.IsError {
		t.Fatalf("close failed: %s", serializedResult(t, closeResult))
	}
	select {
	case result := <-actionDone:
		if result == nil || !result.IsError {
			t.Fatalf("concurrent action result = %+v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not release concurrent action")
	}

	result := callTool(t, client, ToolCapabilities, map[string]any{})
	if !result.IsError {
		t.Fatal("new call started after close")
	}
}

func TestRunClosesSessionOnCancellation(t *testing.T) {
	fake := &fakeSession{}
	server := newProtocolServer(t, fake)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(t.Context())
	runDone := make(chan error, 1)
	go func() { runDone <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "robotgo-test", Version: "1"}, nil)
	clientSession, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	cancel()
	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
	_, _, closes := fake.counts()
	if closes != 1 {
		t.Fatalf("session Close calls = %d, want 1", closes)
	}
}

func TestRunClosesSessionWhenTransportIsNil(t *testing.T) {
	fake := &fakeSession{}
	server := newProtocolServer(t, fake)
	if err := server.Run(t.Context(), nil); err == nil {
		t.Fatal("Run with nil transport unexpectedly succeeded")
	}
	_, _, closes := fake.counts()
	if closes != 1 {
		t.Fatalf("session Close calls = %d, want 1", closes)
	}
}

func TestRunClosesSessionWhenContextIsNilAndCannotRunTwice(t *testing.T) {
	fake := &fakeSession{}
	server := newProtocolServer(t, fake)
	serverTransport, _ := mcp.NewInMemoryTransports()
	if err := server.Run(nil, serverTransport); err == nil { //nolint:staticcheck // Verify that the exported boundary fails safely.
		t.Fatal("Run with nil context unexpectedly succeeded")
	}
	_, _, closes := fake.counts()
	if closes != 1 {
		t.Fatalf("session Close calls = %d, want 1", closes)
	}
	if err := server.Run(t.Context(), serverTransport); err == nil || !strings.Contains(err.Error(), "already run") {
		t.Fatalf("second Run error = %v", err)
	}
	_, _, closes = fake.counts()
	if closes != 1 {
		t.Fatalf("second Run changed Close calls to %d", closes)
	}
}

func TestNewRejectsNilSession(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("New(nil) unexpectedly succeeded")
	}
	var typedNil *fakeSession
	if _, err := New(typedNil); err == nil {
		t.Fatal("New(typed nil) unexpectedly succeeded")
	}
}

func TestActAcceptsKeyChordWithoutTargetPIDOverMCP(t *testing.T) {
	var received agent.ActionRequest
	fake := &fakeSession{
		catalog: agent.OperationCatalog{
			SchemaVersion: agent.CatalogSchemaVersion,
			Operations: []agent.OperationCapability{{
				Operation:             agent.OperationKeyChord,
				Available:             true,
				PolicyAllowed:         true,
				FocusScopeModes:       []agent.FocusScopeMode{agent.FocusScopeAppID},
				WindowTitleMatchModes: []agent.WindowTitleMatchMode{agent.WindowTitleMatchExact, agent.WindowTitleMatchPrefix, agent.WindowTitleMatchContains},
			}},
		},
		executeFunc: func(_ context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
			received = request
			return agent.ActionResult{
				ActionID: "action-1", Operation: request.Operation, Status: agent.ActionSucceeded,
			}, nil
		},
	}
	client := connectProtocol(t, newProtocolServer(t, fake))

	capResult := callTool(t, client, ToolCapabilities, map[string]any{})
	capOutput := decodeOutput[CapabilitiesOutput](t, capResult)
	if capResult.IsError || capOutput.Catalog.SchemaVersion != agent.CatalogSchemaVersion ||
		len(capOutput.Catalog.Operations) != 1 ||
		len(capOutput.Catalog.Operations[0].FocusScopeModes) != 1 ||
		capOutput.Catalog.Operations[0].FocusScopeModes[0] != agent.FocusScopeAppID {
		t.Fatalf("capabilities output = %+v", capOutput)
	}

	actResult := callTool(t, client, ToolAct, map[string]any{
		"mode": "execute",
		"request": map[string]any{
			"operation": "keyboard.chord",
			"confirmed": true,
			"key_chord": map[string]any{
				"key":       "c",
				"modifiers": []string{"control"},
			},
		},
	})
	actOutput := decodeOutput[ActOutput](t, actResult)
	if actResult.IsError || actOutput.Result == nil || actOutput.Result.Status != agent.ActionSucceeded {
		t.Fatalf("untargeted key_chord MCP result = %+v (raw=%s)", actOutput, serializedResult(t, actResult))
	}
	if received.KeyChord == nil || received.KeyChord.Key != "c" || received.KeyChord.TargetPID != 0 {
		t.Fatalf("received key_chord request = %+v", received)
	}
}

func TestActAcceptsMoveRelativeOverMCP(t *testing.T) {
	var received agent.ActionRequest
	fake := &fakeSession{
		catalog: agent.OperationCatalog{
			SchemaVersion: agent.CatalogSchemaVersion,
			Operations: []agent.OperationCapability{{
				Operation:            agent.OperationMoveRelative,
				Available:            true,
				PolicyAllowed:        true,
				Risk:                 agent.RiskElevatedMutation,
				ConfirmationRequired: true,
				Cancellation:         agent.CancellationCooperative,
				FocusScopeModes:      []agent.FocusScopeMode{agent.FocusScopeAppID},
				UnscopedFocusAllowed: false,
			}},
		},
		executeFunc: func(_ context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
			received = request
			return agent.ActionResult{
				ActionID: "action-rel-1", Operation: request.Operation, Status: agent.ActionSucceeded,
			}, nil
		},
	}
	client := connectProtocol(t, newProtocolServer(t, fake))

	capResult := callTool(t, client, ToolCapabilities, map[string]any{})
	capOutput := decodeOutput[CapabilitiesOutput](t, capResult)
	if capResult.IsError || capOutput.Catalog.SchemaVersion != agent.CatalogSchemaVersion ||
		len(capOutput.Catalog.Operations) != 1 ||
		capOutput.Catalog.Operations[0].Operation != agent.OperationMoveRelative ||
		capOutput.Catalog.Operations[0].Risk != agent.RiskElevatedMutation {
		t.Fatalf("capabilities output = %+v", capOutput)
	}

	actResult := callTool(t, client, ToolAct, map[string]any{
		"mode": "execute",
		"request": map[string]any{
			"operation": "pointer.move-relative",
			"confirmed": true,
			"move_relative": map[string]any{
				"dx":            48,
				"dy":            -24,
				"steps":         6,
				"duration_ms":   120,
				"target_app_id": "blender",
			},
		},
	})
	actOutput := decodeOutput[ActOutput](t, actResult)
	if actResult.IsError || actOutput.Result == nil || actOutput.Result.Status != agent.ActionSucceeded {
		t.Fatalf("move-relative MCP result = %+v (raw=%s)", actOutput, serializedResult(t, actResult))
	}
	if received.MoveRelative == nil || received.MoveRelative.DX != 48 ||
		received.MoveRelative.DY != -24 || received.MoveRelative.Steps != 6 ||
		received.MoveRelative.DurationMillis != 120 ||
		received.MoveRelative.TargetAppID != "blender" {
		t.Fatalf("received move_relative request = %+v", received)
	}
}

func TestHoldLeaseAcquireFollowUpReleaseAndDisconnectCleanupOverMCP(t *testing.T) {
	const holdID = "hold-0123456789abcdef0123456789abcdef"
	var (
		receivedAcquire agent.ActionRequest
		receivedMoveRel agent.ActionRequest
		receivedView    agent.ViewRequest
		receivedRelease agent.ActionRequest
		expiresAt       = time.Now().UTC().Add(10 * time.Second).Truncate(time.Millisecond)
	)
	fake := &fakeSession{
		catalog: agent.OperationCatalog{
			SchemaVersion: agent.CatalogSchemaVersion,
			Operations: []agent.OperationCapability{
				{
					Operation:            agent.OperationHoldAcquire,
					Available:            true,
					PolicyAllowed:        true,
					Risk:                 agent.RiskElevatedMutation,
					ConfirmationRequired: true,
					HoldTargetKinds:      []agent.HoldTargetKind{agent.HoldTargetMouseButton, agent.HoldTargetModifier, agent.HoldTargetKey},
					MaxHoldMillis:        15_000,
					MaxConcurrentHolds:   3,
					FocusScopeModes:      []agent.FocusScopeMode{agent.FocusScopeUnscoped},
					UnscopedFocusAllowed: true,
				},
				{
					Operation:     agent.OperationHoldRelease,
					Available:     true,
					PolicyAllowed: true,
					Risk:          agent.RiskReversibleMutation,
				},
			},
		},
		executeFunc: func(_ context.Context, request agent.ActionRequest) (agent.ActionResult, error) {
			switch request.Operation {
			case agent.OperationHoldAcquire:
				receivedAcquire = request
				return agent.ActionResult{
					ActionID: "action-hold-1", Operation: request.Operation, Status: agent.ActionSucceeded,
					Hold: &agent.HoldLease{HoldID: holdID, ExpiresAt: expiresAt},
				}, nil
			case agent.OperationMoveRelative:
				receivedMoveRel = request
				return agent.ActionResult{
					ActionID: "action-rel-1", Operation: request.Operation, Status: agent.ActionSucceeded,
				}, nil
			case agent.OperationHoldRelease:
				receivedRelease = request
				return agent.ActionResult{
					ActionID: "action-hold-2", Operation: request.Operation, Status: agent.ActionSucceeded,
				}, nil
			default:
				return agent.ActionResult{}, errors.New("unexpected operation")
			}
		},
		viewFunc: func(_ context.Context, request agent.ViewRequest) (*agent.View, error) {
			receivedView = request
			return agent.NewImageView(agent.ViewMetadata{
				SchemaVersion: agent.ViewSchemaVersion,
				ObservationID: "observation-9001",
				CreatedAt:     time.Now().UTC(),
				Region:        agent.CaptureRegion{X: 0, Y: 0, Width: 1, Height: 1, DisplayID: 0},
				Width:         1,
				Height:        1,
				Backend:       "fake-view",
				MIMEType:      agent.ViewMIMEType,
			}, testPNG(t, 1, 1))
		},
	}

	server, err := NewWithOptions(fake, Options{AllowImageContent: true})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- server.Run(t.Context(), serverTransport)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, nil)
	clientSession, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client Connect: %v", err)
	}
	session := &protocolClient{clientSession: clientSession}

	// 1. Capabilities report hold.acquire and hold.release metadata.
	capRes := callTool(t, session, ToolCapabilities, map[string]any{})
	capOut := decodeOutput[CapabilitiesOutput](t, capRes)
	if capRes.IsError || capOut.Catalog.SchemaVersion != agent.CatalogSchemaVersion ||
		len(capOut.Catalog.Operations) != 2 || capOut.Catalog.Operations[0].MaxHoldMillis != 15_000 {
		t.Fatalf("capabilities output = %+v", capOut)
	}

	// 2. Acquire mouse-button hold with atomic start point.
	acqRes := callTool(t, session, ToolAct, map[string]any{
		"mode": "execute",
		"request": map[string]any{
			"operation": "hold.acquire",
			"confirmed": true,
			"hold_acquire": map[string]any{
				"kind":        "mouse-button",
				"button":      "center",
				"duration_ms": 5000,
				"start_x":     100,
				"start_y":     200,
				"display_id":  0,
			},
		},
	})
	acqOut := decodeOutput[ActOutput](t, acqRes)
	if acqRes.IsError || acqOut.Result == nil || acqOut.Result.Hold == nil || acqOut.Result.Hold.HoldID != holdID {
		t.Fatalf("hold.acquire MCP result = %+v (raw=%s)", acqOut, serializedResult(t, acqRes))
	}
	if receivedAcquire.HoldAcquire == nil || receivedAcquire.HoldAcquire.StartX == nil || *receivedAcquire.HoldAcquire.StartX != 100 {
		t.Fatalf("received hold.acquire = %+v", receivedAcquire)
	}

	// 3. Follow-up pointer.move-relative bound via require_hold_id.
	relRes := callTool(t, session, ToolAct, map[string]any{
		"mode": "execute",
		"request": map[string]any{
			"operation": "pointer.move-relative",
			"confirmed": true,
			"move_relative": map[string]any{
				"dx":              32,
				"dy":              -16,
				"steps":           4,
				"require_hold_id": holdID,
			},
		},
	})
	relOut := decodeOutput[ActOutput](t, relRes)
	if relRes.IsError || relOut.Result == nil || relOut.Result.Status != agent.ActionSucceeded {
		t.Fatalf("move-relative with require_hold_id MCP result = %+v", relOut)
	}
	if receivedMoveRel.MoveRelative == nil || receivedMoveRel.MoveRelative.RequireHoldID != holdID {
		t.Fatalf("received move_relative = %+v", receivedMoveRel)
	}

	// 4. Follow-up desktop.view bound via require_hold_id.
	viewRes := callTool(t, session, ToolView, map[string]any{
		"full_display_id": 0,
		"require_hold_id": holdID,
	})
	viewOut := decodeOutput[ViewOutput](t, viewRes)
	if viewRes.IsError || viewOut.View == nil {
		t.Fatalf("view with require_hold_id MCP result = %+v", viewOut)
	}
	if receivedView.RequireHoldID != holdID {
		t.Fatalf("received view = %+v", receivedView)
	}

	// 5. Explicit hold.release.
	releaseRes := callTool(t, session, ToolAct, map[string]any{
		"mode": "execute",
		"request": map[string]any{
			"operation": "hold.release",
			"hold_release": map[string]any{
				"hold_id": holdID,
			},
		},
	})
	releaseOut := decodeOutput[ActOutput](t, releaseRes)
	if releaseRes.IsError || releaseOut.Result == nil || releaseOut.Result.Status != agent.ActionSucceeded {
		t.Fatalf("hold.release MCP result = %+v", releaseOut)
	}
	if receivedRelease.HoldRelease == nil || receivedRelease.HoldRelease.HoldID != holdID {
		t.Fatalf("received hold.release = %+v", receivedRelease)
	}

	// 6. Disconnecting MCP client closes the underlying session (which releases all holds).
	if err := clientSession.Close(); err != nil {
		t.Fatalf("client Close: %v", err)
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatalf("server.Run after client disconnect: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit on client disconnect")
	}
	_, _, closes := fake.counts()
	if closes != 1 {
		t.Fatalf("session Close calls on MCP disconnect = %d, want 1", closes)
	}
}

func TestMCPViewJPEGUnchangedAndPendingImageAbortCleanup(t *testing.T) {
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, image.NewRGBA(image.Rect(0, 0, 2, 2)), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	expectedJPEG := append([]byte(nil), jpegBuf.Bytes()...)

	callCount := 0
	fake := &fakeSession{
		catalog: agent.OperationCatalog{SchemaVersion: agent.CatalogSchemaVersion},
		viewFunc: func(_ context.Context, request agent.ViewRequest) (*agent.View, error) {
			callCount++
			if request.IfChangedSince != "" {
				return &agent.View{
					Metadata: agent.ViewMetadata{
						SchemaVersion:        agent.ViewSchemaVersion,
						ObservationID:        request.IfChangedSince,
						CreatedAt:            time.Unix(10, 0).UTC(),
						Region:               agent.CaptureRegion{Width: 2, Height: 2, DisplayID: 0},
						Width:                2,
						Height:               2,
						SourceWidth:          2,
						SourceHeight:         2,
						ScaleX:               1,
						ScaleY:               1,
						Backend:              "fixture-capture",
						MIMEType:             agent.ViewMIMETypeJPEG,
						Unchanged:            true,
						MatchedObservationID: request.IfChangedSince,
					},
				}, nil
			}
			encoded := append([]byte(nil), expectedJPEG...)
			return agent.NewEncodedImageView(agent.ViewMetadata{
				SchemaVersion: agent.ViewSchemaVersion,
				ObservationID: "observation-601",
				CreatedAt:     time.Unix(10, 0).UTC(),
				Region:        agent.CaptureRegion{Width: 2, Height: 2, DisplayID: 0},
				Width:         2,
				Height:        2,
				SourceWidth:   2,
				SourceHeight:  2,
				ScaleX:        1,
				ScaleY:        1,
				Backend:       "fixture-capture",
				MIMEType:      agent.ViewMIMETypeJPEG,
			}, encoded)
		},
	}

	server, err := NewWithOptions(fake, Options{AllowImageContent: true})
	if err != nil {
		t.Fatal(err)
	}
	clientSession := connectProtocol(t, server)

	// 1. JPEG view delivers image/jpeg MCP ImageContent and zeroes pending image.
	res := callTool(t, clientSession, ToolView, map[string]any{
		"region":  map[string]any{"x": 0, "y": 0, "width": 2, "height": 2, "display_id": 0},
		"format":  "jpeg",
		"quality": 80,
	})
	out := decodeOutput[ViewOutput](t, res)
	if res.IsError || out.View == nil || out.View.MIMEType != agent.ViewMIMETypeJPEG {
		t.Fatalf("JPEG MCP view = %+v (isError=%v)", out, res.IsError)
	}
	if len(res.Content) != 1 {
		t.Fatalf("JPEG MCP content count = %d, want 1", len(res.Content))
	}
	imgContent, ok := res.Content[0].(*mcp.ImageContent)
	if !ok || imgContent.MIMEType != agent.ViewMIMETypeJPEG || !bytes.Equal(imgContent.Data, expectedJPEG) {
		t.Fatalf("JPEG MCP ImageContent mismatch: ok=%v mime=%q len=%d", ok, imgContent.MIMEType, len(imgContent.Data))
	}

	// 2. Unchanged view transfers zero ImageContent blocks.
	unchangedRes := callTool(t, clientSession, ToolView, map[string]any{
		"region":           map[string]any{"x": 0, "y": 0, "width": 2, "height": 2, "display_id": 0},
		"format":           "jpeg",
		"if_changed_since": "observation-601",
	})
	unchangedOut := decodeOutput[ViewOutput](t, unchangedRes)
	if unchangedRes.IsError || unchangedOut.View == nil || !unchangedOut.View.Unchanged ||
		unchangedOut.View.MatchedObservationID != "observation-601" {
		t.Fatalf("unchanged MCP view = %+v (isError=%v)", unchangedOut, unchangedRes.IsError)
	}
	for _, item := range unchangedRes.Content {
		if _, isImg := item.(*mcp.ImageContent); isImg {
			t.Fatal("unchanged view unexpectedly transferred ImageContent bytes")
		}
	}

	// 3. Aborted receiving middleware clears pending images deterministically.
	secret := []byte("sensitive-png-bytes")
	mw := server.clearAbortedPendingImagesMiddleware(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		c := server.newClearingImageContent(secret, agent.ViewMIMEType)
		if tracker, ok := ctx.Value(pendingImageTrackerKey{}).(*pendingImageTracker); ok {
			tracker.add(c)
		}
		return nil, errors.New("simulated schema validation failure")
	})
	if _, err := mw(context.Background(), "tools/call", nil); err == nil {
		t.Fatal("expected simulated middleware error")
	}
	for i, b := range secret {
		if b != 0 {
			t.Fatalf("aborted pending image byte %d = %d, want 0", i, b)
		}
	}
	server.pendingImageMu.Lock()
	remaining := len(server.pendingImages)
	server.pendingImageMu.Unlock()
	if remaining != 0 {
		t.Fatalf("pendingImages after aborted call = %d, want 0", remaining)
	}
}
