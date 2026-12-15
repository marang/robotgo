package agent

import (
	"context"
	"fmt"
	"image/jpeg"
	"math"
	"sort"
	"strings"
	"sync/atomic"

	robotgo "go.izoone.com/robotgo"
)

const (
	// VisualJudgmentSchemaVersion identifies the structured visual-judgment
	// response contract.
	VisualJudgmentSchemaVersion = "1"

	maxVisualJudgmentQuestions        = 16
	maxVisualJudgmentQuestionIDBytes  = 64
	maxVisualJudgmentInstructionBytes = 1024
	maxVisualJudgmentCriteriaEntries  = 16
	maxVisualJudgmentCriterionBytes   = 512
	defaultVisualJudgmentJPEGQuality  = 80
	defaultBoxPresenceThreshold       = 0.5
)

var judgmentSerial atomic.Uint64

func newJudgmentID() string {
	return fmt.Sprintf("judgment-%d", judgmentSerial.Add(1))
}

// VisualJudgmentKind selects one typed System One visual primitive.
type VisualJudgmentKind string

const (
	VisualJudgmentKindNoul   VisualJudgmentKind = "noul"
	VisualJudgmentKindChoice VisualJudgmentKind = "choice"
	VisualJudgmentKindBox    VisualJudgmentKind = "box"
)

// VisualJudgmentQuestion asks one focused, typed question about the observed
// desktop region. Multiple independent questions are evaluated together in a
// single batched provider request.
type VisualJudgmentQuestion struct {
	Kind                   VisualJudgmentKind `json:"kind"`
	Instructions           string             `json:"instructions"`
	Criteria               map[string]string  `json:"criteria,omitempty"`
	MinConfidence          float64            `json:"min_confidence,omitempty"`
	PresenceQuestionID     string             `json:"presence_question_id,omitempty"`
	MinPresenceProbability float64            `json:"min_presence_probability,omitempty"`
}

// VisualJudgmentBox reports a normalized [0, 1] bounding box and its projected
// logical display CaptureRegion.
type VisualJudgmentBox struct {
	Top    float64       `json:"top"`
	Bottom float64       `json:"bottom"`
	Left   float64       `json:"left"`
	Right  float64       `json:"right"`
	Region CaptureRegion `json:"region"`
}

// VisualJudgmentAnswer is one typed, sanitized answer from the visual
// judgment provider. Answers are untrusted visual evidence and never grant
// raw coordinate mutation authority by themselves.
type VisualJudgmentAnswer struct {
	Kind          VisualJudgmentKind `json:"kind"`
	Probability   float64            `json:"probability,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Confidence    float64            `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Box           *VisualJudgmentBox `json:"box,omitempty"`
	Found         bool               `json:"found,omitempty"`
	Passed        bool               `json:"passed"`
}

// VisualJudgmentRequest evaluates 1..16 typed visual questions against one
// retained desktop.view observation (or an explicit subregion inside it).
type VisualJudgmentRequest struct {
	ObservationID string                            `json:"observation_id"`
	Region        *CaptureRegion                    `json:"region,omitempty"`
	Questions     map[string]VisualJudgmentQuestion `json:"questions"`
	Confirmed     bool                              `json:"confirmed,omitempty"`
}

// VisualJudgmentResult is the privacy-reduced output of desktop.judge-visual.
type VisualJudgmentResult struct {
	SchemaVersion  string                          `json:"schema_version"`
	JudgmentID     string                          `json:"judgment_id"`
	ObservationID  string                          `json:"observation_id"`
	Region         CaptureRegion                   `json:"region"`
	Provider       string                          `json:"provider"`
	Model          string                          `json:"model"`
	DurationMillis int64                           `json:"duration_ms"`
	Answers        map[string]VisualJudgmentAnswer `json:"answers"`
	AllPassed      bool                            `json:"all_passed"`
	Untrusted      bool                            `json:"untrusted"`
	EvidenceID     string                          `json:"evidence_id,omitempty"`
}

// BatchVisualGuard evaluates typed visual questions inside a compound batch by
// capturing a fresh view of Region (or FullDisplayID) and aborting fail-fast
// if AllPassed is false.
type BatchVisualGuard struct {
	Region        *CaptureRegion                    `json:"region,omitempty"`
	FullDisplayID *int                              `json:"full_display_id,omitempty"`
	Questions     map[string]VisualJudgmentQuestion `json:"questions"`
	Confirmed     bool                              `json:"confirmed,omitempty"`
}

// VisualJudgmentProviderAnswer is the raw typed answer returned by a
// VisualJudgmentProvider implementation before coordinate projection and
// threshold evaluation.
type VisualJudgmentProviderAnswer struct {
	Kind          VisualJudgmentKind
	Probability   float64
	Choice        string
	Confidence    float64
	Probabilities map[string]float64
	Top           float64
	Bottom        float64
	Left          float64
	Right         float64
}

// VisualJudgmentProviderResponse is returned by a VisualJudgmentProvider.
type VisualJudgmentProviderResponse struct {
	Model   string
	Answers map[string]VisualJudgmentProviderAnswer
}

// VisualJudgmentProvider is the zero-default-network seam for opt-in System
// One visual judgment backends (such as TypeSafe Jev). Core package agent
// never performs network I/O unless a caller explicitly injects a provider in
// Config.VisualJudgmentProvider.
type VisualJudgmentProvider interface {
	Name() string
	Model() string
	JudgeVisual(
		ctx context.Context,
		imageJPEG []byte,
		width, height int,
		questions map[string]VisualJudgmentQuestion,
	) (VisualJudgmentProviderResponse, error)
}

func validVisualJudgmentQuestionID(id string) bool {
	if len(id) == 0 || len(id) > maxVisualJudgmentQuestionIDBytes {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validateVisualJudgmentQuestions(questions map[string]VisualJudgmentQuestion) error {
	if len(questions) == 0 || len(questions) > maxVisualJudgmentQuestions {
		return fmt.Errorf("visual judgment requires between 1 and %d questions", maxVisualJudgmentQuestions)
	}
	for id, q := range questions {
		if !validVisualJudgmentQuestionID(id) {
			return fmt.Errorf("invalid visual judgment question id %q", id)
		}
		if strings.TrimSpace(q.Instructions) == "" || len(q.Instructions) > maxVisualJudgmentInstructionBytes {
			return fmt.Errorf("question %q instructions must be 1..%d bytes", id, maxVisualJudgmentInstructionBytes)
		}
		if math.IsNaN(q.MinConfidence) || math.IsInf(q.MinConfidence, 0) || q.MinConfidence < 0 || q.MinConfidence > 1 {
			return fmt.Errorf("question %q min_confidence must be in [0, 1]", id)
		}
		if math.IsNaN(q.MinPresenceProbability) || math.IsInf(q.MinPresenceProbability, 0) ||
			q.MinPresenceProbability < 0 || q.MinPresenceProbability > 1 {
			return fmt.Errorf("question %q min_presence_probability must be in [0, 1]", id)
		}
		switch q.Kind {
		case VisualJudgmentKindNoul:
			if q.PresenceQuestionID != "" {
				return fmt.Errorf("question %q presence_question_id is only valid for box questions", id)
			}
			if len(q.Criteria) > 2 {
				return fmt.Errorf("noul question %q accepts at most 2 criteria keys (true/false)", id)
			}
			for k, v := range q.Criteria {
				if (k != "true" && k != "false") || len(v) == 0 || len(v) > maxVisualJudgmentCriterionBytes {
					return fmt.Errorf("noul question %q has invalid criterion %q", id, k)
				}
			}
		case VisualJudgmentKindChoice:
			if q.PresenceQuestionID != "" {
				return fmt.Errorf("question %q presence_question_id is only valid for box questions", id)
			}
			if len(q.Criteria) < 2 || len(q.Criteria) > maxVisualJudgmentCriteriaEntries {
				return fmt.Errorf("choice question %q requires 2..%d criteria options", id, maxVisualJudgmentCriteriaEntries)
			}
			for k, v := range q.Criteria {
				if !validVisualJudgmentQuestionID(k) || strings.TrimSpace(v) == "" || len(v) > maxVisualJudgmentCriterionBytes {
					return fmt.Errorf("choice question %q has invalid criterion %q", id, k)
				}
			}
		case VisualJudgmentKindBox:
			if len(q.Criteria) > 0 {
				return fmt.Errorf("box question %q does not accept criteria", id)
			}
			if q.PresenceQuestionID != "" {
				sibling, ok := questions[q.PresenceQuestionID]
				if !ok || sibling.Kind != VisualJudgmentKindNoul {
					return fmt.Errorf("box question %q presence_question_id %q must reference a noul question in the same request", id, q.PresenceQuestionID)
				}
			}
		default:
			return fmt.Errorf("question %q has unsupported kind %q", id, q.Kind)
		}
	}
	return nil
}

// JudgeVisual evaluates 1..16 typed visual questions (noul, choice, box) against
// a retained desktop.view observation using the session's explicitly injected
// VisualJudgmentProvider. Found Box answers are projected to logical display
// coordinates and recorded as bounded TargetEvidenceSourceVisual evidence.
func (s *Session) JudgeVisual(ctx context.Context, request VisualJudgmentRequest) (VisualJudgmentResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := VisualJudgmentResult{
		SchemaVersion: VisualJudgmentSchemaVersion,
		JudgmentID:    newJudgmentID(),
		ObservationID: request.ObservationID,
		Untrusted:     true,
	}
	if !validObservationID(request.ObservationID) {
		return result, analysisError(OperationJudgeVisual, ErrorInvalidInput, "visual judgment requires a valid RobotGo observation ID", nil)
	}
	if err := validateVisualJudgmentQuestions(request.Questions); err != nil {
		return result, analysisError(OperationJudgeVisual, ErrorInvalidInput, err.Error(), nil)
	}
	if err := s.enterDetachedRead(ctx); err != nil {
		return result, analysisOperationError(OperationJudgeVisual, err)
	}
	defer s.readWG.Done()
	return s.judgeVisualCore(ctx, request, result)
}

func (s *Session) judgeVisualCore(ctx context.Context, request VisualJudgmentRequest, result VisualJudgmentResult) (VisualJudgmentResult, error) {
	if err := s.ensureOpen(); err != nil {
		return result, analysisOperationError(OperationJudgeVisual, err)
	}
	if s.isInputTainted() {
		return result, analysisError(OperationJudgeVisual, ErrorCleanupFailed, "pressed input cleanup failed; close the session before continuing", ErrInputCleanup)
	}
	if _, allowed := s.policy.allowOperation[OperationJudgeVisual]; !allowed {
		return result, analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy denied desktop.judge-visual", ErrPolicyDenied)
	}
	if _, required := s.policy.requireConfirmation[OperationJudgeVisual]; required && !request.Confirmed {
		return result, analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy requires desktop.judge-visual confirmation", ErrPolicyDenied)
	}
	if s.visualJudgment == nil {
		return result, analysisError(OperationJudgeVisual, ErrorUnsupported, "no visual judgment provider is configured", robotgo.ErrNotSupported)
	}

	record, ok := s.observation(request.ObservationID)
	if !ok || !record.hasCapture || record.source != OperationView || record.capture == nil || !record.capture.usable() {
		return result, analysisError(OperationJudgeVisual, ErrorStaleTarget, "visual judgment requires a live desktop.view observation", ErrStaleTarget)
	}
	targetRegion := record.region
	if request.Region != nil {
		targetRegion = *request.Region
		if err := validateCaptureRegion(targetRegion, s.policy.MaxAnalysisPixels); err != nil {
			return result, analysisError(OperationJudgeVisual, ErrorInvalidInput, "invalid visual judgment region", err)
		}
		if !captureRegionContains(record.region, targetRegion) {
			return result, analysisError(OperationJudgeVisual, ErrorPolicyDenied, "visual judgment region must lie within the observation", ErrPolicyDenied)
		}
	} else if err := validateCaptureRegion(targetRegion, s.policy.MaxAnalysisPixels); err != nil {
		return result, analysisError(OperationJudgeVisual, ErrorPolicyDenied, "observation exceeds max analysis pixels", ErrPolicyDenied)
	}
	if targetRegion == record.region && !s.policy.AllowFullViewAnalysis {
		return result, analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy denied full-view visual judgment", ErrPolicyDenied)
	}
	result.Region = targetRegion
	result.Provider = s.visualJudgment.Name()
	result.Model = s.visualJudgment.Model()

	started := s.now()
	analysisCtx, cancel, releaseSlot, err := s.beginAnalysis(ctx, OperationJudgeVisual, request.ObservationID)
	if err != nil {
		return result, err
	}
	defer releaseSlot()
	defer cancel()

	img, redacted, err := s.analysisImage(analysisCtx, OperationJudgeVisual, request.ObservationID, targetRegion)
	if err != nil {
		return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
	}
	defer wipeMutableImage(img)

	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	maxBytes := s.policy.MaxViewEncodedBytes
	if maxBytes == 0 || maxBytes > maxAgentViewEncodedBytes {
		maxBytes = maxAgentViewEncodedBytes
	}
	buf := &boundedViewBuffer{ctx: analysisCtx, maximum: maxBytes}
	defer buf.close()
	if err := jpeg.Encode(buf, img, &jpeg.Options{Quality: defaultVisualJudgmentJPEGQuality}); err != nil {
		return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, analysisOperationError(OperationJudgeVisual, err))
	}
	jpegBytes := buf.take()
	defer clear(jpegBytes)

	providerResp, err := s.visualJudgment.JudgeVisual(analysisCtx, jpegBytes, width, height, request.Questions)
	if err != nil {
		return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, analysisOperationError(OperationJudgeVisual, err))
	}
	if providerResp.Model != "" {
		result.Model = sanitizeUIText(providerResp.Model)
	}

	answers := make(map[string]VisualJudgmentAnswer, len(request.Questions))
	// First pass: evaluate noul and choice answers so box presence guards can
	// consult sibling noul probabilities deterministically.
	orderedIDs := make([]string, 0, len(request.Questions))
	for id := range request.Questions {
		orderedIDs = append(orderedIDs, id)
	}
	sort.Strings(orderedIDs)

	for _, id := range orderedIDs {
		q := request.Questions[id]
		if q.Kind == VisualJudgmentKindBox {
			continue
		}
		raw, exists := providerResp.Answers[id]
		if !exists {
			err := analysisError(OperationJudgeVisual, ErrorBackendFailure, fmt.Sprintf("visual judgment provider omitted answer %q", id), nil)
			return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
		}
		if raw.Kind != "" && raw.Kind != q.Kind {
			err := analysisError(OperationJudgeVisual, ErrorBackendFailure, fmt.Sprintf("visual judgment provider returned mismatched answer kind for %q", id), nil)
			return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
		}
		switch q.Kind {
		case VisualJudgmentKindNoul:
			prob := clampUnit(raw.Probability)
			threshold := q.MinConfidence
			if threshold == 0 {
				threshold = 0.5
			}
			answers[id] = VisualJudgmentAnswer{
				Kind:        VisualJudgmentKindNoul,
				Probability: prob,
				Confidence:  prob,
				Passed:      prob >= threshold,
			}
		case VisualJudgmentKindChoice:
			if _, validChoice := q.Criteria[raw.Choice]; !validChoice {
				label := sanitizeUIText(raw.Choice)
				if len(label) > 64 {
					label = label[:64]
				}
				err := analysisError(OperationJudgeVisual, ErrorBackendFailure, fmt.Sprintf("visual judgment provider returned unknown choice %q for %q", label, id), nil)
				return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
			}
			conf := clampUnit(raw.Confidence)
			probs := make(map[string]float64, len(q.Criteria))
			for k := range q.Criteria {
				if v, ok := raw.Probabilities[k]; ok {
					probs[k] = clampUnit(v)
				}
			}
			answers[id] = VisualJudgmentAnswer{
				Kind:          VisualJudgmentKindChoice,
				Choice:        raw.Choice,
				Confidence:    conf,
				Probabilities: probs,
				Passed:        conf >= q.MinConfidence,
			}
		}
	}

	// Second pass: evaluate box answers and collect bounded visual target evidence.
	var evidenceItems []retainedTargetEvidenceItem
	for _, id := range orderedIDs {
		q := request.Questions[id]
		if q.Kind != VisualJudgmentKindBox {
			continue
		}
		raw, exists := providerResp.Answers[id]
		if !exists {
			err := analysisError(OperationJudgeVisual, ErrorBackendFailure, fmt.Sprintf("visual judgment provider omitted box answer %q", id), nil)
			return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
		}
		if raw.Kind != "" && raw.Kind != VisualJudgmentKindBox {
			err := analysisError(OperationJudgeVisual, ErrorBackendFailure, fmt.Sprintf("visual judgment provider returned mismatched box answer kind for %q", id), nil)
			return result, s.finishAnalysisFailure(ctx, OperationJudgeVisual, request.ObservationID, err)
		}
		present := true
		if q.PresenceQuestionID != "" {
			threshold := q.MinPresenceProbability
			if threshold == 0 {
				threshold = defaultBoxPresenceThreshold
			}
			present = answers[q.PresenceQuestionID].Probability >= threshold
		}
		conf := clampUnit(raw.Confidence)
		ans := VisualJudgmentAnswer{
			Kind:       VisualJudgmentKindBox,
			Confidence: conf,
			Found:      false,
			Passed:     false,
		}
		if present {
			box, valid := projectNormalizedBox(targetRegion, raw.Top, raw.Bottom, raw.Left, raw.Right)
			if valid {
				ans.Box = &box
				ans.Found = true
				ans.Passed = conf >= q.MinConfidence
				if ans.Passed {
					evidenceItems = append(evidenceItems, retainedTargetEvidenceItem{
						bounds:     box.Region,
						confidence: conf,
						kind:       "visual-region",
					})
				}
			}
		}
		answers[id] = ans
	}

	allPassed := true
	for _, ans := range answers {
		if !ans.Passed {
			allPassed = false
			break
		}
	}
	result.Answers = answers
	result.AllPassed = allPassed
	result.DurationMillis = max(int64(0), s.now().Sub(started).Milliseconds())

	if len(evidenceItems) > 0 {
		evidence := retainedTargetEvidence{
			source:    TargetEvidenceSourceVisual,
			region:    targetRegion,
			backend:   result.Provider,
			model:     result.Model,
			createdAt: s.now().UTC(),
			sanitized: redacted,
			items:     evidenceItems,
		}
		if evidenceID, storeErr := s.publishTargetEvidence(request.ObservationID, evidence); storeErr == nil {
			result.EvidenceID = evidenceID
		}
	}

	if err := s.emitAudit(ctx, AuditEvent{
		Kind:          AuditObservationFinished,
		Operation:     OperationJudgeVisual,
		ObservationID: request.ObservationID,
	}); err != nil {
		if result.EvidenceID != "" {
			s.removeTargetEvidence(request.ObservationID, result.EvidenceID)
			result.EvidenceID = ""
		}
		return result, analysisError(OperationJudgeVisual, ErrorAuditDelivery, "visual judgment completed but audit delivery failed", err)
	}
	return result, nil
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func projectNormalizedBox(region CaptureRegion, top, bottom, left, right float64) (VisualJudgmentBox, bool) {
	t := clampUnit(top)
	b := clampUnit(bottom)
	l := clampUnit(left)
	r := clampUnit(right)
	if r <= l || b <= t {
		return VisualJudgmentBox{}, false
	}
	x1 := region.X + int(math.Round(l*float64(region.Width)))
	y1 := region.Y + int(math.Round(t*float64(region.Height)))
	x2 := region.X + int(math.Round(r*float64(region.Width)))
	y2 := region.Y + int(math.Round(b*float64(region.Height)))
	if x2 <= x1 {
		x2 = min(region.X+region.Width, x1+1)
	}
	if y2 <= y1 {
		y2 = min(region.Y+region.Height, y1+1)
	}
	if x2 <= x1 || y2 <= y1 {
		return VisualJudgmentBox{}, false
	}
	return VisualJudgmentBox{
		Top:    t,
		Bottom: b,
		Left:   l,
		Right:  r,
		Region: CaptureRegion{
			X:         x1,
			Y:         y1,
			Width:     x2 - x1,
			Height:    y2 - y1,
			DisplayID: region.DisplayID,
		},
	}, true
}
