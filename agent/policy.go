package agent

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	maxAgentCapturePixels            = 16 * 1024 * 1024
	maxAgentQueries                  = 1_000_000
	maxAgentScrollEvents             = 100
	maxAgentScrollDistance           = 100_000
	maxAgentDragDistance             = 100_000
	maxAgentDragDurationMS           = 60_000
	maxAgentRelativeDistance         = 100_000
	maxAgentRelativeSteps            = 240
	maxAgentRelativeDurationMS       = 60_000
	maxAgentHoldMillis               = 60_000
	maxAgentConcurrentHolds          = 8
	maxAgentChordKeys                = 5
	maxAgentClickDwellMS             = 2_000
	maxAgentChordDwellMS             = 2_000
	maxAgentChordRepeat              = 50
	maxAgentChordRepeatIntervalMS    = 5_000
	maxAgentBatchSteps               = 64
	maxAgentBatchWaitMS              = 30_000
	maxAgentActionIntervalMS         = 60_000
	maxAgentActionTimeoutMS          = 300_000
	maxAgentUIQueryIntervalMS        = 60_000
	maxAgentSessionTimeoutMS         = 24 * 60 * 60 * 1000
	maxAgentWindowTitleRunes         = 1024
	maxAgentUIElements               = 10_000
	maxAgentUITreeDepth              = 64
	maxAgentUIStringBytes            = 1 << 20
	maxAgentUIActionValueBytes       = 1 << 20
	maxAgentUIActionTimeoutMS        = 300_000
	maxAgentUIVerificationAttempts   = 100
	maxAgentUIVerificationIntervalMS = 60_000
	maxAgentUIVerificationTimeoutMS  = 300_000
	maxAgentViewRegions              = 1024
	maxAgentViewEncodedBytes         = 16 << 20
	maxAgentViewDimension            = 8192
	maxAgentViewIntervalMS           = 60_000
	maxAgentViewTimeoutMS            = 300_000
	defaultMaxRetainedObservations   = 16
	maxAgentRetainedObservations     = 1024
	maxAgentAnalysisBoxes            = 10_000
	maxAgentAnalysisTextBytes        = 1 << 20
	maxAgentAnalysisLanguages        = 16
	maxAgentAnalysisLanguageBytes    = 64
	maxAgentAnalysisIntervalMS       = 60_000
	maxAgentAnalysisTimeoutMS        = 300_000
	maxAgentVerificationAttempts     = 100
	maxAgentVerificationIntervalMS   = 60_000
	maxAgentVerificationTimeoutMS    = 300_000
	maxAgentCapabilityLeases         = maxAgentQueries
	maxAgentCapabilityLeaseMillis    = maxAgentSessionTimeoutMS
	minAgentTraceEvents              = 3
	maxAgentTraceEvents              = 256
	minAgentTraceBytes               = 2 << 10
	maxAgentTraceBytes               = 1 << 20
	maxAgentTraceLifetimeMS          = maxAgentSessionTimeoutMS
	maxAgentRecorderEvents           = 1024
	minAgentRecorderBytes            = 2 << 10
	maxAgentRecorderBytes            = 2 << 20
	maxAgentRecorderLifetimeMS       = maxAgentSessionTimeoutMS
	maxAgentWaitAttempts             = 100
	maxAgentWaitIntervalMS           = 60_000
	maxAgentWaitTimeoutMS            = 300_000
	defaultAgentDamageRingSlots      = 3
	maxAgentDamageRingSlots          = 4
)

// WindowTarget is one immutable window allow-list entry. Numeric targets
// (Target > 0 with Kind "process" or "handle") require ExpectedTitle and match
// it using TitleMatch (defaulting to "exact"). App-identity targets (AppID set
// with Target == 0 and Kind "" or "app") match the active window's platform
// app_id / WM_CLASS and optionally verify ExpectedTitle using TitleMatch.
type WindowTarget struct {
	Target        int                  `json:"target,omitempty"`
	Kind          WindowTargetKind     `json:"kind,omitempty"`
	AppID         string               `json:"app_id,omitempty"`
	ExpectedTitle string               `json:"expected_title,omitempty"`
	TitleMatch    WindowTitleMatchMode `json:"title_match,omitempty"`
}

// Policy constrains every observation, query, and mutation performed by a Session.
// Empty allow lists deny access; callers must opt in explicitly.
type Policy struct {
	AllowedOperations              []Operation              `json:"allowed_operations"`
	ConfirmOperations              []Operation              `json:"confirm_operations,omitempty"`
	AllowedDisplayIDs              []int                    `json:"allowed_display_ids,omitempty"`
	AllowedMouseButtons            []MouseButton            `json:"allowed_mouse_buttons,omitempty"`
	AllowedKeys                    []string                 `json:"allowed_keys,omitempty"`
	AllowedModifiers               []KeyModifier            `json:"allowed_modifiers,omitempty"`
	AllowedWindows                 []WindowTarget           `json:"allowed_windows,omitempty"`
	AllowUnscopedFocus             bool                     `json:"allow_unscoped_focus,omitempty"`
	AllowedUIRoles                 []UIRole                 `json:"allowed_ui_roles,omitempty"`
	AllowedUIProperties            []UIProperty             `json:"allowed_ui_properties,omitempty"`
	AllowedUIActions               []UIAction               `json:"allowed_ui_actions,omitempty"`
	AllowedTargetModes             []TargetResolutionMode   `json:"allowed_target_modes,omitempty"`
	AllowedTargetEvidenceSources   []TargetEvidenceSource   `json:"allowed_target_evidence_sources,omitempty"`
	AllowedTargetEvidenceProviders []TargetEvidenceProvider `json:"allowed_target_evidence_providers,omitempty"`
	AllowedTargetEvidenceRegions   []CaptureRegion          `json:"allowed_target_evidence_regions,omitempty"`
	AllowedViewRegions             []CaptureRegion          `json:"allowed_view_regions,omitempty"`
	AllowedViewFormats             []ViewFormat             `json:"allowed_view_formats,omitempty"`
	ViewRedactionMasks             []CaptureRegion          `json:"view_redaction_masks,omitempty"`
	MaxActions                     uint64                   `json:"max_actions"`
	MaxTextRunes                   int                      `json:"max_text_runes"`
	AllowDoubleClick               bool                     `json:"allow_double_click,omitempty"`
	MaxScrollEvents                uint32                   `json:"max_scroll_events,omitempty"`
	MaxScrollDistance              uint64                   `json:"max_scroll_distance,omitempty"`
	MaxDragDistance                uint64                   `json:"max_drag_distance,omitempty"`
	MaxDragDurationMillis          int                      `json:"max_drag_duration_ms,omitempty"`
	MaxRelativeDistance            uint64                   `json:"max_relative_distance,omitempty"`
	MaxRelativeSteps               uint32                   `json:"max_relative_steps,omitempty"`
	MaxRelativeDurationMillis      int                      `json:"max_relative_duration_ms,omitempty"`
	MaxHoldMillis                  int                      `json:"max_hold_ms,omitempty"`
	MaxConcurrentHolds             uint32                   `json:"max_concurrent_holds,omitempty"`
	MaxChordKeys                   uint32                   `json:"max_chord_keys,omitempty"`
	MinActionIntervalMillis        int                      `json:"min_action_interval_ms,omitempty"`
	PaceActionInterval             bool                     `json:"pace_action_interval,omitempty"`
	MaxBatchSteps                  uint32                   `json:"max_batch_steps,omitempty"`
	ActionTimeoutMillis            int                      `json:"action_timeout_ms,omitempty"`
	MinUIQueryIntervalMillis       int                      `json:"min_ui_query_interval_ms,omitempty"`
	SessionTimeoutMillis           int                      `json:"session_timeout_ms,omitempty"`
	MaxObservations                uint64                   `json:"max_observations,omitempty"`
	MaxRetainedObservations        uint32                   `json:"max_retained_observations,omitempty"`
	MaxCapturePixels               uint64                   `json:"max_capture_pixels,omitempty"`
	MaxQueries                     uint64                   `json:"max_queries,omitempty"`
	MaxUIElements                  uint32                   `json:"max_ui_elements,omitempty"`
	MaxUITreeDepth                 uint32                   `json:"max_ui_tree_depth,omitempty"`
	MaxUIStringBytes               uint32                   `json:"max_ui_string_bytes,omitempty"`
	MaxUIActionValueBytes          uint32                   `json:"max_ui_action_value_bytes,omitempty"`
	UIActionTimeoutMillis          int                      `json:"ui_action_timeout_ms,omitempty"`
	UIVerificationAttempts         uint32                   `json:"ui_verification_attempts,omitempty"`
	UIVerificationIntervalMillis   int                      `json:"ui_verification_interval_ms,omitempty"`
	UIVerificationTimeoutMillis    int                      `json:"ui_verification_timeout_ms,omitempty"`
	RequireCapabilityLease         bool                     `json:"require_capability_lease,omitempty"`
	MaxCapabilityLeases            uint64                   `json:"max_capability_leases,omitempty"`
	MaxCapabilityLeaseMillis       int                      `json:"max_capability_lease_ms,omitempty"`
	AdaptiveTargetThreshold        uint32                   `json:"adaptive_target_threshold,omitempty"`
	MaxTargetEvidenceAgeMillis     int                      `json:"max_target_evidence_age_ms,omitempty"`
	MinTargetOCRConfidence         float64                  `json:"min_target_ocr_confidence,omitempty"`
	MinTargetVisualConfidence      float64                  `json:"min_target_visual_confidence,omitempty"`
	AllowedTraceTiers              []TracePrivacyTier       `json:"allowed_trace_tiers,omitempty"`
	MaxTraceEvents                 uint32                   `json:"max_trace_events,omitempty"`
	MaxTraceBytes                  uint64                   `json:"max_trace_bytes,omitempty"`
	TraceLifetimeMillis            int                      `json:"trace_lifetime_ms,omitempty"`
	AllowTraceExport               bool                     `json:"allow_trace_export,omitempty"`
	AllowRecorder                  bool                     `json:"allow_recorder,omitempty"`
	MaxRecorderEvents              uint32                   `json:"max_recorder_events,omitempty"`
	MaxRecorderBytes               uint64                   `json:"max_recorder_bytes,omitempty"`
	RecorderLifetimeMillis         int                      `json:"recorder_lifetime_ms,omitempty"`
	AllowFullDisplayView           bool                     `json:"allow_full_display_view,omitempty"`
	AllowPortalView                bool                     `json:"allow_portal_view,omitempty"`
	MaxViewSourcePixels            uint64                   `json:"max_view_source_pixels,omitempty"`
	MaxViewEncodedBytes            uint64                   `json:"max_view_encoded_bytes,omitempty"`
	MaxViewWidth                   int                      `json:"max_view_width,omitempty"`
	MaxViewHeight                  int                      `json:"max_view_height,omitempty"`
	MaxViews                       uint64                   `json:"max_views,omitempty"`
	MaxConcurrentViews             uint32                   `json:"max_concurrent_views,omitempty"`
	MinViewIntervalMillis          int                      `json:"min_view_interval_ms,omitempty"`
	ViewTimeoutMillis              int                      `json:"view_timeout_ms,omitempty"`
	EnableDamageRing               bool                     `json:"enable_damage_ring,omitempty"`
	DamageRingSlots                uint32                   `json:"damage_ring_slots,omitempty"`
	DamageRingDisplayID            int                      `json:"damage_ring_display_id,omitempty"`
	AllowedOCRLanguages            []string                 `json:"allowed_ocr_languages,omitempty"`
	AllowFullViewAnalysis          bool                     `json:"allow_full_view_analysis,omitempty"`
	MaxAnalysisPixels              uint64                   `json:"max_analysis_pixels,omitempty"`
	MaxOCRBoxes                    uint32                   `json:"max_ocr_boxes,omitempty"`
	MaxOCRTextBytes                uint32                   `json:"max_ocr_text_bytes,omitempty"`
	MaxVisualElements              uint32                   `json:"max_visual_elements,omitempty"`
	MaxAnalyses                    uint64                   `json:"max_analyses,omitempty"`
	MaxConcurrentAnalyses          uint32                   `json:"max_concurrent_analyses,omitempty"`
	MinAnalysisIntervalMillis      int                      `json:"min_analysis_interval_ms,omitempty"`
	AnalysisTimeoutMillis          int                      `json:"analysis_timeout_ms,omitempty"`
	WaitAttempts                   uint32                   `json:"wait_attempts,omitempty"`
	WaitIntervalMillis             int                      `json:"wait_interval_ms,omitempty"`
	WaitTimeoutMillis              int                      `json:"wait_timeout_ms,omitempty"`
	VerificationAttempts           uint32                   `json:"verification_attempts,omitempty"`
	VerificationIntervalMillis     int                      `json:"verification_interval_ms,omitempty"`
	VerificationTimeoutMillis      int                      `json:"verification_timeout_ms,omitempty"`
	allowOperation                 map[Operation]struct{}
	requireConfirmation            map[Operation]struct{}
	allowDisplay                   map[int]struct{}
	allowButton                    map[MouseButton]struct{}
	allowKey                       map[string]struct{}
	allowModifier                  map[KeyModifier]struct{}
	allowWindow                    map[windowTargetIdentity]WindowTarget
	allowAppWindow                 []WindowTarget
	allowUIRole                    map[UIRole]struct{}
	allowUIProperty                map[UIProperty]struct{}
	allowUIAction                  map[UIAction]struct{}
	allowTargetMode                map[TargetResolutionMode]struct{}
	allowTargetEvidenceSource      map[TargetEvidenceSource]struct{}
	allowTargetEvidenceProvider    map[TargetEvidenceProvider]struct{}
	allowTraceTier                 map[TracePrivacyTier]struct{}
	allowOCRLanguage               map[string]struct{}
	allowViewFormat                map[ViewFormat]struct{}
}

type windowTargetIdentity struct {
	target int
	kind   WindowTargetKind
}

// ValidatePolicy verifies every immutable session-policy bound without
// acquiring the process-exclusive session owner or touching a desktop
// backend. Callers that must complete an explicit local consent step before
// NewSession can use it to fail closed before presenting that prompt.
func ValidatePolicy(policy Policy) error {
	_, err := preparePolicy(policy)
	return err
}

func preparePolicy(input Policy) (Policy, error) {
	if input.MaxTextRunes < 0 {
		return Policy{}, fmt.Errorf("agent: max text runes must be non-negative")
	}
	if input.VerificationIntervalMillis < 0 {
		return Policy{}, fmt.Errorf("agent: verification interval must be non-negative")
	}
	if input.MaxQueries > maxAgentQueries {
		return Policy{}, fmt.Errorf("agent: max queries exceeds hard limit %d", maxAgentQueries)
	}
	if input.MaxUIElements > maxAgentUIElements {
		return Policy{}, fmt.Errorf("agent: max UI elements exceeds hard limit %d", maxAgentUIElements)
	}
	if input.MaxUITreeDepth > maxAgentUITreeDepth {
		return Policy{}, fmt.Errorf("agent: max UI tree depth exceeds hard limit %d", maxAgentUITreeDepth)
	}
	if input.MaxUIStringBytes > maxAgentUIStringBytes {
		return Policy{}, fmt.Errorf("agent: max UI string bytes exceeds hard limit %d", maxAgentUIStringBytes)
	}
	if input.MaxUIActionValueBytes > maxAgentUIActionValueBytes {
		return Policy{}, fmt.Errorf("agent: max UI action value bytes exceeds hard limit %d", maxAgentUIActionValueBytes)
	}
	if input.UIActionTimeoutMillis < 0 || input.UIActionTimeoutMillis > maxAgentUIActionTimeoutMS {
		return Policy{}, fmt.Errorf("agent: semantic action timeout must be between 0 and %dms", maxAgentUIActionTimeoutMS)
	}
	if input.ActionTimeoutMillis < 0 || input.ActionTimeoutMillis > maxAgentActionTimeoutMS {
		return Policy{}, fmt.Errorf("agent: action timeout must be between 0 and %dms", maxAgentActionTimeoutMS)
	}
	if input.MaxBatchSteps > maxAgentBatchSteps {
		return Policy{}, fmt.Errorf("agent: max batch steps exceeds hard limit %d", maxAgentBatchSteps)
	}
	if input.DamageRingSlots > maxAgentDamageRingSlots {
		return Policy{}, fmt.Errorf("agent: damage ring slots exceeds hard limit %d", maxAgentDamageRingSlots)
	}
	if input.DamageRingDisplayID < 0 {
		return Policy{}, fmt.Errorf("agent: damage ring display_id must be non-negative")
	}
	if input.UIVerificationAttempts > maxAgentUIVerificationAttempts {
		return Policy{}, fmt.Errorf("agent: UI verification attempts exceeds hard limit %d", maxAgentUIVerificationAttempts)
	}
	if input.UIVerificationIntervalMillis < 0 || input.UIVerificationIntervalMillis > maxAgentUIVerificationIntervalMS {
		return Policy{}, fmt.Errorf("agent: UI verification interval must be between 0 and %dms", maxAgentUIVerificationIntervalMS)
	}
	if input.UIVerificationTimeoutMillis < 0 || input.UIVerificationTimeoutMillis > maxAgentUIVerificationTimeoutMS {
		return Policy{}, fmt.Errorf("agent: UI verification timeout must be between 0 and %dms", maxAgentUIVerificationTimeoutMS)
	}
	if input.MaxCapabilityLeases > maxAgentCapabilityLeases {
		return Policy{}, fmt.Errorf("agent: max capability leases exceeds hard limit %d", maxAgentCapabilityLeases)
	}
	if input.MaxCapabilityLeaseMillis < 0 || input.MaxCapabilityLeaseMillis > maxAgentCapabilityLeaseMillis {
		return Policy{}, fmt.Errorf("agent: capability lease lifetime must be between 0 and %dms", maxAgentCapabilityLeaseMillis)
	}
	if input.AdaptiveTargetThreshold > 100 {
		return Policy{}, fmt.Errorf("agent: adaptive target threshold must be between 1 and 100")
	}
	if len(input.AllowedTargetEvidenceSources) > len(allTargetEvidenceSources) ||
		len(input.AllowedTargetEvidenceProviders) > maxTargetEvidenceClauses ||
		len(input.AllowedTargetEvidenceRegions) > maxAgentViewRegions {
		return Policy{}, fmt.Errorf("agent: target evidence policy exceeds hard source, provider, or region limits")
	}
	if input.MaxTargetEvidenceAgeMillis < 0 || input.MaxTargetEvidenceAgeMillis > maxAgentSessionTimeoutMS {
		return Policy{}, fmt.Errorf("agent: target evidence age must be between 0 and %dms", maxAgentSessionTimeoutMS)
	}
	if input.MaxTraceEvents > maxAgentTraceEvents {
		return Policy{}, fmt.Errorf("agent: max trace events exceeds hard limit %d", maxAgentTraceEvents)
	}
	if input.MaxTraceBytes > maxAgentTraceBytes {
		return Policy{}, fmt.Errorf("agent: max trace bytes exceeds hard limit %d", maxAgentTraceBytes)
	}
	if input.TraceLifetimeMillis < 0 || input.TraceLifetimeMillis > maxAgentTraceLifetimeMS {
		return Policy{}, fmt.Errorf("agent: trace lifetime must be between 0 and %dms", maxAgentTraceLifetimeMS)
	}
	if len(input.AllowedTraceTiers) > len(allTracePrivacyTiers) {
		return Policy{}, fmt.Errorf("agent: trace tier count exceeds hard limit %d", len(allTracePrivacyTiers))
	}
	if input.MaxRecorderEvents > maxAgentRecorderEvents {
		return Policy{}, fmt.Errorf("agent: max recorder events exceeds hard limit %d", maxAgentRecorderEvents)
	}
	if input.MaxRecorderBytes > maxAgentRecorderBytes {
		return Policy{}, fmt.Errorf("agent: max recorder bytes exceeds hard limit %d", maxAgentRecorderBytes)
	}
	if input.RecorderLifetimeMillis < 0 || input.RecorderLifetimeMillis > maxAgentRecorderLifetimeMS {
		return Policy{}, fmt.Errorf("agent: recorder lifetime must be between 0 and %dms", maxAgentRecorderLifetimeMS)
	}
	for name, confidence := range map[string]float64{
		"OCR": input.MinTargetOCRConfidence, "visual": input.MinTargetVisualConfidence,
	} {
		if confidence != 0 && (math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1) {
			return Policy{}, fmt.Errorf("agent: minimum target %s confidence must be between 0 and 1", name)
		}
	}
	if (input.UIVerificationAttempts == 0) != (input.UIVerificationTimeoutMillis == 0) {
		return Policy{}, fmt.Errorf("agent: UI verification attempts and timeout must both be zero or both be positive")
	}
	if len(input.AllowedViewRegions) > maxAgentViewRegions || len(input.ViewRedactionMasks) > maxAgentViewRegions {
		return Policy{}, fmt.Errorf("agent: view region or redaction mask count exceeds hard limit %d", maxAgentViewRegions)
	}
	if input.MaxViewSourcePixels > maxAgentCapturePixels {
		return Policy{}, fmt.Errorf("agent: max view source pixels exceeds hard limit %d", maxAgentCapturePixels)
	}
	if input.MaxViewEncodedBytes > maxAgentViewEncodedBytes {
		return Policy{}, fmt.Errorf("agent: max view encoded bytes exceeds hard limit %d", maxAgentViewEncodedBytes)
	}
	if input.MaxViewWidth < 0 || input.MaxViewWidth > maxAgentViewDimension ||
		input.MaxViewHeight < 0 || input.MaxViewHeight > maxAgentViewDimension {
		return Policy{}, fmt.Errorf("agent: max view dimensions must be between 0 and %d", maxAgentViewDimension)
	}
	if input.MaxConcurrentViews > 1 {
		return Policy{}, fmt.Errorf("agent: max concurrent views exceeds the process-safe limit 1")
	}
	if input.MaxViews > maxAgentQueries {
		return Policy{}, fmt.Errorf("agent: max views exceeds hard limit %d", maxAgentQueries)
	}
	if input.MinViewIntervalMillis < 0 || input.MinViewIntervalMillis > maxAgentViewIntervalMS {
		return Policy{}, fmt.Errorf("agent: minimum view interval must be between 0 and %dms", maxAgentViewIntervalMS)
	}
	if input.ViewTimeoutMillis < 0 || input.ViewTimeoutMillis > maxAgentViewTimeoutMS {
		return Policy{}, fmt.Errorf("agent: view timeout must be between 0 and %dms", maxAgentViewTimeoutMS)
	}
	if input.MaxRetainedObservations > maxAgentRetainedObservations {
		return Policy{}, fmt.Errorf("agent: max retained observations exceeds hard limit %d", maxAgentRetainedObservations)
	}
	if len(input.AllowedViewFormats) > len(allViewFormats) {
		return Policy{}, fmt.Errorf("agent: allowed view format count exceeds hard limit %d", len(allViewFormats))
	}
	if input.MaxAnalysisPixels > maxAgentCapturePixels {
		return Policy{}, fmt.Errorf("agent: max analysis pixels exceeds hard limit %d", maxAgentCapturePixels)
	}
	if input.MaxOCRBoxes > maxAgentAnalysisBoxes || input.MaxVisualElements > maxAgentAnalysisBoxes {
		return Policy{}, fmt.Errorf("agent: analysis result count exceeds hard limit %d", maxAgentAnalysisBoxes)
	}
	if input.MaxOCRTextBytes > maxAgentAnalysisTextBytes {
		return Policy{}, fmt.Errorf("agent: max OCR text bytes exceeds hard limit %d", maxAgentAnalysisTextBytes)
	}
	if len(input.AllowedOCRLanguages) > maxAgentAnalysisLanguages {
		return Policy{}, fmt.Errorf("agent: OCR language count exceeds hard limit %d", maxAgentAnalysisLanguages)
	}
	if input.MaxConcurrentAnalyses > 1 {
		return Policy{}, fmt.Errorf("agent: max concurrent analyses exceeds the process-safe limit 1")
	}
	if input.MaxAnalyses > maxAgentQueries {
		return Policy{}, fmt.Errorf("agent: max analyses exceeds hard limit %d", maxAgentQueries)
	}
	if input.MinAnalysisIntervalMillis < 0 || input.MinAnalysisIntervalMillis > maxAgentAnalysisIntervalMS {
		return Policy{}, fmt.Errorf("agent: minimum analysis interval must be between 0 and %dms", maxAgentAnalysisIntervalMS)
	}
	if input.AnalysisTimeoutMillis < 0 || input.AnalysisTimeoutMillis > maxAgentAnalysisTimeoutMS {
		return Policy{}, fmt.Errorf("agent: analysis timeout must be between 0 and %dms", maxAgentAnalysisTimeoutMS)
	}
	if input.MaxScrollEvents > maxAgentScrollEvents {
		return Policy{}, fmt.Errorf("agent: max scroll events exceeds hard limit %d", maxAgentScrollEvents)
	}
	if input.MaxScrollDistance > maxAgentScrollDistance {
		return Policy{}, fmt.Errorf("agent: max scroll distance exceeds hard limit %d", maxAgentScrollDistance)
	}
	if input.MaxDragDistance > maxAgentDragDistance {
		return Policy{}, fmt.Errorf("agent: max drag distance exceeds hard limit %d", maxAgentDragDistance)
	}
	if input.MaxDragDurationMillis < 0 || input.MaxDragDurationMillis > maxAgentDragDurationMS {
		return Policy{}, fmt.Errorf("agent: max drag duration must be between 0 and %dms", maxAgentDragDurationMS)
	}
	if input.MaxRelativeDistance > maxAgentRelativeDistance {
		return Policy{}, fmt.Errorf("agent: max relative distance exceeds hard limit %d", maxAgentRelativeDistance)
	}
	if input.MaxRelativeSteps > maxAgentRelativeSteps {
		return Policy{}, fmt.Errorf("agent: max relative steps exceeds hard limit %d", maxAgentRelativeSteps)
	}
	if input.MaxRelativeDurationMillis < 0 || input.MaxRelativeDurationMillis > maxAgentRelativeDurationMS {
		return Policy{}, fmt.Errorf("agent: max relative duration must be between 0 and %dms", maxAgentRelativeDurationMS)
	}
	if input.MaxHoldMillis < 0 || input.MaxHoldMillis > maxAgentHoldMillis {
		return Policy{}, fmt.Errorf("agent: max hold duration must be between 0 and %dms", maxAgentHoldMillis)
	}
	if input.MaxConcurrentHolds > maxAgentConcurrentHolds {
		return Policy{}, fmt.Errorf("agent: max concurrent holds exceeds hard limit %d", maxAgentConcurrentHolds)
	}
	if input.MaxChordKeys > maxAgentChordKeys {
		return Policy{}, fmt.Errorf("agent: max chord keys exceeds hard limit %d", maxAgentChordKeys)
	}
	if input.MinActionIntervalMillis < 0 || input.MinActionIntervalMillis > maxAgentActionIntervalMS {
		return Policy{}, fmt.Errorf("agent: minimum action interval must be between 0 and %dms", maxAgentActionIntervalMS)
	}
	if input.MinUIQueryIntervalMillis < 0 || input.MinUIQueryIntervalMillis > maxAgentUIQueryIntervalMS {
		return Policy{}, fmt.Errorf("agent: minimum UI query interval must be between 0 and %dms", maxAgentUIQueryIntervalMS)
	}
	if input.SessionTimeoutMillis < 0 || input.SessionTimeoutMillis > maxAgentSessionTimeoutMS {
		return Policy{}, fmt.Errorf("agent: session timeout must be between 0 and %dms", maxAgentSessionTimeoutMS)
	}
	if input.WaitAttempts > maxAgentWaitAttempts {
		return Policy{}, fmt.Errorf("agent: wait attempts exceeds hard limit %d", maxAgentWaitAttempts)
	}
	if input.WaitIntervalMillis < 0 || input.WaitIntervalMillis > maxAgentWaitIntervalMS {
		return Policy{}, fmt.Errorf("agent: wait interval must be between 0 and %dms", maxAgentWaitIntervalMS)
	}
	if input.WaitTimeoutMillis < 0 || input.WaitTimeoutMillis > maxAgentWaitTimeoutMS {
		return Policy{}, fmt.Errorf("agent: wait timeout must be between 0 and %dms", maxAgentWaitTimeoutMS)
	}
	if (input.WaitAttempts == 0) != (input.WaitTimeoutMillis == 0) {
		return Policy{}, fmt.Errorf("agent: wait attempts and timeout must both be zero or both be positive")
	}
	if input.MaxCapturePixels > maxAgentCapturePixels {
		return Policy{}, fmt.Errorf("agent: max capture pixels exceeds hard limit %d", maxAgentCapturePixels)
	}
	if input.VerificationAttempts > maxAgentVerificationAttempts {
		return Policy{}, fmt.Errorf("agent: verification attempts exceeds hard limit %d", maxAgentVerificationAttempts)
	}
	if input.VerificationIntervalMillis > maxAgentVerificationIntervalMS {
		return Policy{}, fmt.Errorf("agent: verification interval exceeds hard limit %dms", maxAgentVerificationIntervalMS)
	}
	if input.VerificationTimeoutMillis < 0 || input.VerificationTimeoutMillis > maxAgentVerificationTimeoutMS {
		return Policy{}, fmt.Errorf("agent: verification timeout must be between 0 and %dms", maxAgentVerificationTimeoutMS)
	}
	if (input.VerificationAttempts == 0) != (input.VerificationTimeoutMillis == 0) {
		return Policy{}, fmt.Errorf("agent: verification attempts and timeout must both be zero or both be positive")
	}
	prepared := Policy{
		AllowedOperations:              append([]Operation(nil), input.AllowedOperations...),
		ConfirmOperations:              append([]Operation(nil), input.ConfirmOperations...),
		AllowedDisplayIDs:              append([]int(nil), input.AllowedDisplayIDs...),
		AllowedMouseButtons:            append([]MouseButton(nil), input.AllowedMouseButtons...),
		AllowedKeys:                    append([]string(nil), input.AllowedKeys...),
		AllowedModifiers:               append([]KeyModifier(nil), input.AllowedModifiers...),
		AllowedWindows:                 append([]WindowTarget(nil), input.AllowedWindows...),
		AllowUnscopedFocus:             input.AllowUnscopedFocus,
		AllowedUIRoles:                 append([]UIRole(nil), input.AllowedUIRoles...),
		AllowedUIProperties:            append([]UIProperty(nil), input.AllowedUIProperties...),
		AllowedUIActions:               append([]UIAction(nil), input.AllowedUIActions...),
		AllowedTargetModes:             append([]TargetResolutionMode(nil), input.AllowedTargetModes...),
		AllowedTargetEvidenceSources:   append([]TargetEvidenceSource(nil), input.AllowedTargetEvidenceSources...),
		AllowedTargetEvidenceProviders: append([]TargetEvidenceProvider(nil), input.AllowedTargetEvidenceProviders...),
		AllowedTargetEvidenceRegions:   append([]CaptureRegion(nil), input.AllowedTargetEvidenceRegions...),
		AllowedViewRegions:             append([]CaptureRegion(nil), input.AllowedViewRegions...),
		AllowedViewFormats:             append([]ViewFormat(nil), input.AllowedViewFormats...),
		ViewRedactionMasks:             append([]CaptureRegion(nil), input.ViewRedactionMasks...),
		MaxActions:                     input.MaxActions, MaxTextRunes: input.MaxTextRunes,
		AllowDoubleClick:             input.AllowDoubleClick,
		MaxScrollEvents:              input.MaxScrollEvents,
		MaxScrollDistance:            input.MaxScrollDistance,
		MaxDragDistance:              input.MaxDragDistance,
		MaxDragDurationMillis:        input.MaxDragDurationMillis,
		MaxRelativeDistance:          input.MaxRelativeDistance,
		MaxRelativeSteps:             input.MaxRelativeSteps,
		MaxRelativeDurationMillis:    input.MaxRelativeDurationMillis,
		MaxHoldMillis:                input.MaxHoldMillis,
		MaxConcurrentHolds:           input.MaxConcurrentHolds,
		MaxChordKeys:                 input.MaxChordKeys,
		MinActionIntervalMillis:      input.MinActionIntervalMillis,
		PaceActionInterval:           input.PaceActionInterval,
		MaxBatchSteps:                input.MaxBatchSteps,
		ActionTimeoutMillis:          input.ActionTimeoutMillis,
		MinUIQueryIntervalMillis:     input.MinUIQueryIntervalMillis,
		SessionTimeoutMillis:         input.SessionTimeoutMillis,
		MaxObservations:              input.MaxObservations,
		MaxRetainedObservations:      input.MaxRetainedObservations,
		MaxCapturePixels:             input.MaxCapturePixels,
		MaxQueries:                   input.MaxQueries,
		MaxUIElements:                input.MaxUIElements,
		MaxUITreeDepth:               input.MaxUITreeDepth,
		MaxUIStringBytes:             input.MaxUIStringBytes,
		MaxUIActionValueBytes:        input.MaxUIActionValueBytes,
		UIActionTimeoutMillis:        input.UIActionTimeoutMillis,
		UIVerificationAttempts:       input.UIVerificationAttempts,
		UIVerificationIntervalMillis: input.UIVerificationIntervalMillis,
		UIVerificationTimeoutMillis:  input.UIVerificationTimeoutMillis,
		RequireCapabilityLease:       input.RequireCapabilityLease,
		MaxCapabilityLeases:          input.MaxCapabilityLeases,
		MaxCapabilityLeaseMillis:     input.MaxCapabilityLeaseMillis,
		AdaptiveTargetThreshold:      input.AdaptiveTargetThreshold,
		MaxTargetEvidenceAgeMillis:   input.MaxTargetEvidenceAgeMillis,
		MinTargetOCRConfidence:       input.MinTargetOCRConfidence,
		MinTargetVisualConfidence:    input.MinTargetVisualConfidence,
		AllowedTraceTiers:            append([]TracePrivacyTier(nil), input.AllowedTraceTiers...),
		MaxTraceEvents:               input.MaxTraceEvents,
		MaxTraceBytes:                input.MaxTraceBytes,
		TraceLifetimeMillis:          input.TraceLifetimeMillis,
		AllowTraceExport:             input.AllowTraceExport,
		AllowRecorder:                input.AllowRecorder,
		MaxRecorderEvents:            input.MaxRecorderEvents,
		MaxRecorderBytes:             input.MaxRecorderBytes,
		RecorderLifetimeMillis:       input.RecorderLifetimeMillis,
		AllowFullDisplayView:         input.AllowFullDisplayView,
		AllowPortalView:              input.AllowPortalView,
		MaxViewSourcePixels:          input.MaxViewSourcePixels,
		MaxViewEncodedBytes:          input.MaxViewEncodedBytes,
		MaxViewWidth:                 input.MaxViewWidth,
		MaxViewHeight:                input.MaxViewHeight,
		MaxViews:                     input.MaxViews,
		MaxConcurrentViews:           input.MaxConcurrentViews,
		MinViewIntervalMillis:        input.MinViewIntervalMillis,
		ViewTimeoutMillis:            input.ViewTimeoutMillis,
		EnableDamageRing:             input.EnableDamageRing,
		DamageRingSlots:              input.DamageRingSlots,
		DamageRingDisplayID:          input.DamageRingDisplayID,
		AllowedOCRLanguages:          append([]string(nil), input.AllowedOCRLanguages...),
		AllowFullViewAnalysis:        input.AllowFullViewAnalysis,
		MaxAnalysisPixels:            input.MaxAnalysisPixels,
		MaxOCRBoxes:                  input.MaxOCRBoxes,
		MaxOCRTextBytes:              input.MaxOCRTextBytes,
		MaxVisualElements:            input.MaxVisualElements,
		MaxAnalyses:                  input.MaxAnalyses,
		MaxConcurrentAnalyses:        input.MaxConcurrentAnalyses,
		MinAnalysisIntervalMillis:    input.MinAnalysisIntervalMillis,
		AnalysisTimeoutMillis:        input.AnalysisTimeoutMillis,
		WaitAttempts:                 input.WaitAttempts,
		WaitIntervalMillis:           input.WaitIntervalMillis,
		WaitTimeoutMillis:            input.WaitTimeoutMillis,
		VerificationAttempts:         input.VerificationAttempts,
		VerificationIntervalMillis:   input.VerificationIntervalMillis,
		VerificationTimeoutMillis:    input.VerificationTimeoutMillis,
		allowOperation:               make(map[Operation]struct{}),
		requireConfirmation:          make(map[Operation]struct{}),
		allowDisplay:                 make(map[int]struct{}),
		allowButton:                  make(map[MouseButton]struct{}),
		allowKey:                     make(map[string]struct{}),
		allowModifier:                make(map[KeyModifier]struct{}),
		allowWindow:                  make(map[windowTargetIdentity]WindowTarget),
		allowUIRole:                  make(map[UIRole]struct{}),
		allowUIProperty:              make(map[UIProperty]struct{}),
		allowUIAction:                make(map[UIAction]struct{}),
		allowTargetMode:              make(map[TargetResolutionMode]struct{}),
		allowTargetEvidenceSource:    make(map[TargetEvidenceSource]struct{}),
		allowTargetEvidenceProvider:  make(map[TargetEvidenceProvider]struct{}),
		allowTraceTier:               make(map[TracePrivacyTier]struct{}),
		allowOCRLanguage:             make(map[string]struct{}),
		allowViewFormat:              make(map[ViewFormat]struct{}),
	}
	if len(prepared.AllowedViewFormats) == 0 {
		prepared.allowViewFormat[ViewFormatPNG] = struct{}{}
	} else {
		for _, format := range prepared.AllowedViewFormats {
			if !validViewFormat(format) {
				return Policy{}, fmt.Errorf("agent: unsupported allowed view format %q", format)
			}
			if _, exists := prepared.allowViewFormat[format]; exists {
				return Policy{}, fmt.Errorf("agent: duplicate allowed view format %q", format)
			}
			prepared.allowViewFormat[format] = struct{}{}
		}
	}
	for _, operation := range prepared.AllowedOperations {
		if !knownOperation(operation) {
			return Policy{}, fmt.Errorf("agent: unknown allowed operation %q", operation)
		}
		prepared.allowOperation[operation] = struct{}{}
	}
	if prepared.MaxActions == 0 && allowsMutation(prepared.allowOperation) {
		return Policy{}, fmt.Errorf("agent: max actions must be positive when a mutation is allowed")
	}
	if _, allowed := prepared.allowOperation[OperationObserve]; allowed && prepared.MaxObservations == 0 {
		return Policy{}, fmt.Errorf("agent: max observations must be positive when desktop.observe is allowed")
	}
	for _, operation := range prepared.ConfirmOperations {
		if _, allowed := prepared.allowOperation[operation]; !allowed {
			return Policy{}, fmt.Errorf("agent: confirmation operation %q is not allowed", operation)
		}
		prepared.requireConfirmation[operation] = struct{}{}
	}
	for _, displayID := range prepared.AllowedDisplayIDs {
		if displayID < 0 {
			return Policy{}, fmt.Errorf("agent: allowed display IDs must be non-negative")
		}
		prepared.allowDisplay[displayID] = struct{}{}
	}
	for _, button := range prepared.AllowedMouseButtons {
		if !validMouseButton(button) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed mouse button %q", button)
		}
		if _, exists := prepared.allowButton[button]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed mouse button %q", button)
		}
		prepared.allowButton[button] = struct{}{}
	}
	for _, key := range prepared.AllowedKeys {
		if !validChordKey(key) {
			return Policy{}, fmt.Errorf("agent: unsupported or non-canonical allowed chord key %q", key)
		}
		if _, exists := prepared.allowKey[key]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed chord key %q", key)
		}
		prepared.allowKey[key] = struct{}{}
	}
	for _, modifier := range prepared.AllowedModifiers {
		if !validKeyModifier(modifier) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed key modifier %q", modifier)
		}
		if _, exists := prepared.allowModifier[modifier]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed key modifier %q", modifier)
		}
		prepared.allowModifier[modifier] = struct{}{}
	}
	if len(prepared.AllowedWindows) > maxAgentAllowedWindows {
		return Policy{}, fmt.Errorf("agent: allowed window count exceeds hard limit %d", maxAgentAllowedWindows)
	}
	seenAppWindows := make(map[appWindowTargetIdentity]struct{})
	for _, window := range prepared.AllowedWindows {
		if window.Target < 0 {
			return Policy{}, fmt.Errorf("agent: allowed window target must be non-negative")
		}
		if window.Target > 0 && window.AppID != "" {
			return Policy{}, fmt.Errorf("agent: allowed window cannot combine a numeric target with app_id")
		}
		if window.Target == 0 && window.AppID == "" {
			return Policy{}, fmt.Errorf("agent: allowed window requires either a positive target or app_id")
		}
		if window.AppID != "" {
			if window.Kind != "" && window.Kind != WindowTargetApp {
				return Policy{}, fmt.Errorf("agent: app-identity allowed window requires kind %q or empty", WindowTargetApp)
			}
			if !validWindowAppID(window.AppID) {
				return Policy{}, fmt.Errorf("agent: allowed window requires a bounded valid UTF-8 app_id without control characters or surrounding whitespace")
			}
			if window.ExpectedTitle == "" {
				if window.TitleMatch != "" {
					return Policy{}, fmt.Errorf("agent: allowed window title_match requires a non-empty expected_title")
				}
			} else {
				if !utf8.ValidString(window.ExpectedTitle) ||
					utf8.RuneCountInString(window.ExpectedTitle) > maxAgentWindowTitleRunes {
					return Policy{}, fmt.Errorf("agent: allowed window requires a bounded valid UTF-8 expected title")
				}
				if window.TitleMatch != "" && !validWindowTitleMatchMode(window.TitleMatch) {
					return Policy{}, fmt.Errorf("agent: unsupported allowed window title_match %q", window.TitleMatch)
				}
			}
			normalized := window
			normalized.Kind = WindowTargetApp
			normalized.TitleMatch = window.effectiveTitleMatch()
			identity := appWindowTargetIdentity{
				appID:         normalized.AppID,
				expectedTitle: normalized.ExpectedTitle,
				titleMatch:    normalized.TitleMatch,
			}
			if _, exists := seenAppWindows[identity]; exists {
				return Policy{}, fmt.Errorf("agent: duplicate allowed app window matcher for %q", normalized.AppID)
			}
			seenAppWindows[identity] = struct{}{}
			prepared.allowAppWindow = append(prepared.allowAppWindow, normalized)
			continue
		}
		if !validWindowTargetKind(window.Kind) {
			return Policy{}, fmt.Errorf("agent: allowed window requires a positive target and valid kind")
		}
		if window.ExpectedTitle == "" || !utf8.ValidString(window.ExpectedTitle) ||
			utf8.RuneCountInString(window.ExpectedTitle) > maxAgentWindowTitleRunes {
			return Policy{}, fmt.Errorf("agent: allowed window requires a bounded non-empty valid UTF-8 expected title")
		}
		if window.TitleMatch != "" && !validWindowTitleMatchMode(window.TitleMatch) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed window title_match %q", window.TitleMatch)
		}
		normalized := window
		normalized.TitleMatch = window.effectiveTitleMatch()
		identity := windowTargetIdentity{target: window.Target, kind: window.Kind}
		if _, exists := prepared.allowWindow[identity]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed window target %d (%s)", window.Target, window.Kind)
		}
		prepared.allowWindow[identity] = normalized
	}
	if prepared.AllowUnscopedFocus && len(prepared.allowAppWindow) > 0 {
		return Policy{}, fmt.Errorf("agent: allow_unscoped_focus cannot be combined with app-identity allowed windows")
	}
	for _, role := range prepared.AllowedUIRoles {
		if !validUIRole(role) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed UI role %q", role)
		}
		if _, exists := prepared.allowUIRole[role]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed UI role %q", role)
		}
		prepared.allowUIRole[role] = struct{}{}
	}
	for _, property := range prepared.AllowedUIProperties {
		if !validUIProperty(property) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed UI property %q", property)
		}
		if _, exists := prepared.allowUIProperty[property]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed UI property %q", property)
		}
		prepared.allowUIProperty[property] = struct{}{}
	}
	for _, action := range prepared.AllowedUIActions {
		if !validUIAction(action) {
			return Policy{}, fmt.Errorf("agent: unsupported allowed UI action %q", action)
		}
		if _, exists := prepared.allowUIAction[action]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed UI action %q", action)
		}
		prepared.allowUIAction[action] = struct{}{}
	}
	if len(prepared.AllowedTargetModes) == 0 {
		prepared.AllowedTargetModes = []TargetResolutionMode{TargetResolutionModeStrict}
	}
	for _, mode := range prepared.AllowedTargetModes {
		if !validTargetResolutionMode(mode) {
			return Policy{}, fmt.Errorf("agent: unknown semantic target mode %q", mode)
		}
		if _, exists := prepared.allowTargetMode[mode]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate semantic target mode %q", mode)
		}
		prepared.allowTargetMode[mode] = struct{}{}
	}
	if _, strict := prepared.allowTargetMode[TargetResolutionModeStrict]; !strict {
		return Policy{}, fmt.Errorf("agent: strict semantic target mode is required")
	}
	_, adaptive := prepared.allowTargetMode[TargetResolutionModeAdaptive]
	_, review := prepared.allowTargetMode[TargetResolutionModeReview]
	if prepared.RequireCapabilityLease || adaptive {
		if prepared.MaxCapabilityLeases == 0 || prepared.MaxCapabilityLeaseMillis == 0 {
			return Policy{}, fmt.Errorf("agent: capability workflows require bounded lease count and lifetime")
		}
	}
	if adaptive || review {
		if prepared.AdaptiveTargetThreshold == 0 {
			return Policy{}, fmt.Errorf("agent: adaptive and review modes require a positive target threshold")
		}
	}
	for _, source := range prepared.AllowedTargetEvidenceSources {
		if !validTargetEvidenceSource(source) {
			return Policy{}, fmt.Errorf("agent: unknown target evidence source %q", source)
		}
		if _, duplicate := prepared.allowTargetEvidenceSource[source]; duplicate {
			return Policy{}, fmt.Errorf("agent: duplicate target evidence source %q", source)
		}
		prepared.allowTargetEvidenceSource[source] = struct{}{}
	}
	for _, provider := range prepared.AllowedTargetEvidenceProviders {
		if !validTargetEvidenceProvider(provider) {
			return Policy{}, fmt.Errorf("agent: invalid target evidence provider")
		}
		if _, sourceAllowed := prepared.allowTargetEvidenceSource[provider.Source]; !sourceAllowed {
			return Policy{}, fmt.Errorf("agent: target evidence provider source is not allowed")
		}
		if _, duplicate := prepared.allowTargetEvidenceProvider[provider]; duplicate {
			return Policy{}, fmt.Errorf("agent: duplicate target evidence provider")
		}
		prepared.allowTargetEvidenceProvider[provider] = struct{}{}
	}
	for _, tier := range prepared.AllowedTraceTiers {
		if !validTracePrivacyTier(tier) {
			return Policy{}, fmt.Errorf("agent: unknown trace privacy tier %q", tier)
		}
		if _, duplicate := prepared.allowTraceTier[tier]; duplicate {
			return Policy{}, fmt.Errorf("agent: duplicate trace privacy tier %q", tier)
		}
		prepared.allowTraceTier[tier] = struct{}{}
	}
	if len(prepared.allowTraceTier) == 0 {
		if prepared.MaxTraceEvents != 0 || prepared.MaxTraceBytes != 0 ||
			prepared.TraceLifetimeMillis != 0 || prepared.AllowTraceExport {
			return Policy{}, fmt.Errorf("agent: trace bounds or export require an allowed trace tier")
		}
	} else {
		if prepared.MaxTraceEvents < minAgentTraceEvents || prepared.MaxTraceBytes < minAgentTraceBytes ||
			prepared.TraceLifetimeMillis == 0 || prepared.SessionTimeoutMillis == 0 ||
			prepared.TraceLifetimeMillis > prepared.SessionTimeoutMillis {
			return Policy{}, fmt.Errorf("agent: trace capture requires bounded events, bytes, lifetime, and session lifetime")
		}
		if _, allowed := prepared.allowOperation[OperationElementAct]; !allowed {
			return Policy{}, fmt.Errorf("agent: trace capture requires desktop.element-act")
		}
	}
	if !prepared.AllowRecorder {
		if prepared.MaxRecorderEvents != 0 || prepared.MaxRecorderBytes != 0 ||
			prepared.RecorderLifetimeMillis != 0 {
			return Policy{}, fmt.Errorf("agent: recorder bounds require explicit recorder permission")
		}
	} else {
		if prepared.MaxRecorderEvents == 0 || prepared.MaxRecorderBytes < minAgentRecorderBytes ||
			prepared.RecorderLifetimeMillis == 0 || prepared.SessionTimeoutMillis == 0 ||
			prepared.RecorderLifetimeMillis > prepared.SessionTimeoutMillis {
			return Policy{}, fmt.Errorf("agent: recorder requires bounded events, bytes, lifetime, and session lifetime")
		}
		for _, operation := range []Operation{OperationInspectUI, OperationResolveUI, OperationElementAct} {
			if _, allowed := prepared.allowOperation[operation]; !allowed {
				return Policy{}, fmt.Errorf("agent: recorder requires %s", operation)
			}
		}
	}
	for _, language := range prepared.AllowedOCRLanguages {
		if !validOCRLanguage(language) {
			return Policy{}, fmt.Errorf("agent: invalid allowed OCR language %q", language)
		}
		if _, exists := prepared.allowOCRLanguage[language]; exists {
			return Policy{}, fmt.Errorf("agent: duplicate allowed OCR language %q", language)
		}
		prepared.allowOCRLanguage[language] = struct{}{}
	}
	for _, region := range prepared.AllowedViewRegions {
		if err := validateCaptureRegion(region, maxAgentCapturePixels); err != nil {
			return Policy{}, fmt.Errorf("agent: invalid allowed view region: %w", err)
		}
		if _, allowed := prepared.allowDisplay[region.DisplayID]; !allowed {
			return Policy{}, fmt.Errorf("agent: allowed view region requires an allowed display ID")
		}
	}
	for _, region := range prepared.AllowedTargetEvidenceRegions {
		if err := validateCaptureRegion(region, maxAgentCapturePixels); err != nil {
			return Policy{}, fmt.Errorf("agent: invalid allowed target evidence region: %w", err)
		}
		if _, allowed := prepared.allowDisplay[region.DisplayID]; !allowed {
			return Policy{}, fmt.Errorf("agent: target evidence region requires an allowed display ID")
		}
		contained := false
		for _, viewRegion := range prepared.AllowedViewRegions {
			contained = contained || captureRegionContains(viewRegion, region)
		}
		if !contained {
			return Policy{}, fmt.Errorf("agent: target evidence region requires an enclosing allowed view region")
		}
	}
	for _, mask := range prepared.ViewRedactionMasks {
		if err := validateCaptureRegion(mask, maxAgentCapturePixels); err != nil {
			return Policy{}, fmt.Errorf("agent: invalid view redaction mask: %w", err)
		}
		if _, allowed := prepared.allowDisplay[mask.DisplayID]; !allowed {
			return Policy{}, fmt.Errorf("agent: view redaction mask requires an allowed display ID")
		}
	}
	if _, allowed := prepared.allowOperation[OperationClick]; allowed && len(prepared.allowButton) == 0 {
		return Policy{}, fmt.Errorf("agent: pointer.click requires allowed mouse buttons")
	}
	if _, allowed := prepared.allowOperation[OperationScroll]; allowed {
		if len(prepared.allowDisplay) == 0 || prepared.MaxScrollEvents == 0 ||
			prepared.MaxScrollDistance == 0 {
			return Policy{}, fmt.Errorf("agent: pointer.scroll requires allowed displays and bounded events and distance")
		}
	}
	if _, allowed := prepared.allowOperation[OperationDrag]; allowed {
		if len(prepared.allowDisplay) == 0 || len(prepared.allowButton) == 0 ||
			prepared.MaxDragDistance == 0 || prepared.MaxDragDurationMillis == 0 {
			return Policy{}, fmt.Errorf("agent: pointer.drag requires allowed displays and buttons plus bounded distance and duration")
		}
	}
	if _, allowed := prepared.allowOperation[OperationMoveRelative]; allowed {
		if prepared.MaxRelativeDistance == 0 || prepared.MaxRelativeSteps == 0 ||
			prepared.MaxRelativeDurationMillis == 0 || !policySupportsActiveFocusGate(prepared) {
			return Policy{}, fmt.Errorf("agent: pointer.move-relative requires bounded distance, steps, and duration plus either app-identity allowed windows or allow_unscoped_focus")
		}
	}
	if _, allowed := prepared.allowOperation[OperationKeyChord]; allowed {
		if len(prepared.allowKey) == 0 || prepared.MaxChordKeys == 0 || !policySupportsFocusGate(prepared) {
			return Policy{}, fmt.Errorf("agent: keyboard.chord requires allowed keys, a bounded chord length, and either allowed process/app windows or allow_unscoped_focus")
		}
	}
	if _, allowed := prepared.allowOperation[OperationHoldAcquire]; allowed {
		if prepared.MaxHoldMillis == 0 || prepared.MaxConcurrentHolds == 0 ||
			(len(prepared.allowButton) == 0 && len(prepared.allowModifier) == 0 && len(prepared.allowKey) == 0) ||
			!policySupportsActiveFocusGate(prepared) {
			return Policy{}, fmt.Errorf("agent: hold.acquire requires bounded hold duration and concurrency, at least one allowed mouse button/modifier/key, and either app-identity allowed windows or allow_unscoped_focus")
		}
	}
	if _, allowed := prepared.allowOperation[OperationActivate]; allowed && len(prepared.allowWindow) == 0 {
		return Policy{}, fmt.Errorf("agent: window.activate requires allowed window identities")
	}
	if _, allowed := prepared.allowOperation[OperationInspectUI]; allowed {
		if !hasExactNumericAllowedWindow(prepared) || len(prepared.allowUIRole) == 0 ||
			len(prepared.allowUIProperty) == 0 || prepared.MaxQueries == 0 ||
			prepared.MaxObservations == 0 || prepared.MaxUIElements == 0 ||
			prepared.MaxUITreeDepth == 0 || prepared.MaxUIStringBytes == 0 ||
			prepared.MinUIQueryIntervalMillis == 0 || prepared.SessionTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: desktop.inspect-ui requires allowed windows, roles, properties, and bounded query, observation, node, depth, string, rate, and lifetime limits")
		}
		if _, allowed := prepared.allowUIProperty[UIPropertyRole]; !allowed {
			return Policy{}, fmt.Errorf("agent: desktop.inspect-ui requires the role property")
		}
	}
	if _, allowed := prepared.allowOperation[OperationResolveUI]; allowed {
		if _, inspectAllowed := prepared.allowOperation[OperationInspectUI]; !inspectAllowed {
			return Policy{}, fmt.Errorf("agent: desktop.resolve-ui requires desktop.inspect-ui")
		}
		for _, property := range []UIProperty{
			UIPropertyRole, UIPropertyName, UIPropertyState, UIPropertyBounds, UIPropertyActions,
		} {
			if _, propertyAllowed := prepared.allowUIProperty[property]; !propertyAllowed {
				return Policy{}, fmt.Errorf("agent: desktop.resolve-ui requires the %s property", property)
			}
		}
	}
	if _, allowed := prepared.allowOperation[OperationElementAct]; allowed {
		if _, inspectAllowed := prepared.allowOperation[OperationInspectUI]; !inspectAllowed {
			return Policy{}, fmt.Errorf("agent: desktop.element-act requires desktop.inspect-ui")
		}
		if _, resolveAllowed := prepared.allowOperation[OperationResolveUI]; prepared.RequireCapabilityLease && !resolveAllowed {
			return Policy{}, fmt.Errorf("agent: lease-required desktop.element-act requires desktop.resolve-ui")
		}
		if len(prepared.allowUIAction) == 0 || prepared.MaxActions == 0 || prepared.UIActionTimeoutMillis == 0 ||
			prepared.MinActionIntervalMillis == 0 || prepared.SessionTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: desktop.element-act requires allowed semantic actions and bounded action count, rate, action duration, and lifetime")
		}
		if _, allowed := prepared.allowUIAction[UIActionSetValue]; allowed && prepared.MaxUIActionValueBytes == 0 {
			return Policy{}, fmt.Errorf("agent: semantic set-value requires a bounded value byte limit")
		}
		for _, property := range []UIProperty{UIPropertyName, UIPropertyState, UIPropertyBounds, UIPropertyActions} {
			if _, allowed := prepared.allowUIProperty[property]; !allowed {
				return Policy{}, fmt.Errorf("agent: desktop.element-act requires the %s property", property)
			}
		}
		if prepared.UIVerificationAttempts > 0 {
			minimumReads := minimumUIElementWorkflowReads(prepared.UIVerificationAttempts)
			if prepared.MaxQueries < minimumReads || prepared.MaxObservations < minimumReads {
				return Policy{}, fmt.Errorf("agent: semantic verification requires at least %d query and observation slots", minimumReads)
			}
		}
	} else if prepared.UIVerificationAttempts > 0 {
		return Policy{}, fmt.Errorf("agent: UI verification requires desktop.element-act")
	}
	if _, allowed := prepared.allowOperation[OperationView]; allowed {
		if len(prepared.allowDisplay) == 0 ||
			(len(prepared.AllowedViewRegions) == 0 && !prepared.AllowFullDisplayView) ||
			prepared.MaxViewSourcePixels == 0 || prepared.MaxViewEncodedBytes == 0 ||
			prepared.MaxViewWidth == 0 || prepared.MaxViewHeight == 0 ||
			prepared.MaxViews == 0 || prepared.MaxObservations == 0 ||
			prepared.MaxConcurrentViews != 1 || prepared.MinViewIntervalMillis == 0 ||
			prepared.ViewTimeoutMillis == 0 || prepared.SessionTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: desktop.view requires allowed displays and regions plus bounded source pixels, encoded bytes, dimensions, count, concurrency, rate, view duration, observation count, and session lifetime")
		}
	}
	_, ocrAllowed := prepared.allowOperation[OperationOCR]
	_, detectionAllowed := prepared.allowOperation[OperationDetectElements]
	_, judgeAllowed := prepared.allowOperation[OperationJudgeVisual]
	if ocrAllowed || detectionAllowed || judgeAllowed {
		if _, viewAllowed := prepared.allowOperation[OperationView]; !viewAllowed {
			return Policy{}, fmt.Errorf("agent: image analysis requires desktop.view")
		}
		if prepared.MaxAnalysisPixels == 0 || prepared.MaxAnalyses == 0 ||
			prepared.MaxConcurrentAnalyses != 1 || prepared.MinAnalysisIntervalMillis == 0 ||
			prepared.AnalysisTimeoutMillis == 0 || prepared.SessionTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: image analysis requires bounded pixels, count, concurrency, rate, duration, and session lifetime")
		}
	}
	if ocrAllowed && (len(prepared.allowOCRLanguage) == 0 || prepared.MaxOCRBoxes == 0 || prepared.MaxOCRTextBytes == 0) {
		return Policy{}, fmt.Errorf("agent: desktop.ocr requires allowed languages and bounded boxes and text bytes")
	}
	if detectionAllowed && prepared.MaxVisualElements == 0 {
		return Policy{}, fmt.Errorf("agent: desktop.detect-elements requires a bounded element count")
	}
	if len(prepared.allowTargetEvidenceSource) > 0 {
		if _, resolveAllowed := prepared.allowOperation[OperationResolveUI]; !resolveAllowed {
			return Policy{}, fmt.Errorf("agent: target evidence requires desktop.resolve-ui")
		}
		if _, viewAllowed := prepared.allowOperation[OperationView]; !viewAllowed ||
			len(prepared.AllowedTargetEvidenceRegions) == 0 ||
			prepared.MaxTargetEvidenceAgeMillis == 0 || len(prepared.allowTargetEvidenceProvider) == 0 ||
			(!adaptive && !review) {
			return Policy{}, fmt.Errorf("agent: target evidence requires image view, explicit regions/providers, bounded age, and adaptive or review mode")
		}
		for source := range prepared.allowTargetEvidenceSource {
			hasProvider := false
			for provider := range prepared.allowTargetEvidenceProvider {
				hasProvider = hasProvider || provider.Source == source
			}
			if !hasProvider {
				return Policy{}, fmt.Errorf("agent: target evidence source %q requires an allowed provider", source)
			}
			switch source {
			case TargetEvidenceSourceOCR:
				if !ocrAllowed || !validTargetEvidenceConfidence(prepared.MinTargetOCRConfidence) {
					return Policy{}, fmt.Errorf("agent: OCR target evidence requires desktop.ocr and a positive confidence threshold")
				}
			case TargetEvidenceSourceVisual:
				if (!detectionAllowed && !judgeAllowed) || !validTargetEvidenceConfidence(prepared.MinTargetVisualConfidence) {
					return Policy{}, fmt.Errorf("agent: visual target evidence requires desktop.detect-elements or desktop.judge-visual and a positive confidence threshold")
				}
			}
		}
	}
	if allowsExtendedMutation(prepared.allowOperation) {
		if prepared.MinActionIntervalMillis == 0 || prepared.SessionTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: extended mutations require bounded action interval and session timeout")
		}
	}
	_, findAllowed := prepared.allowOperation[OperationFindColor]
	_, waitColorAllowed := prepared.allowOperation[OperationWaitColor]
	_, waitChangeAllowed := prepared.allowOperation[OperationWaitChange]
	_, waitStableAllowed := prepared.allowOperation[OperationWaitStable]
	waitAllowed := waitColorAllowed || waitChangeAllowed || waitStableAllowed
	if (findAllowed || waitAllowed) && prepared.MaxQueries == 0 {
		return Policy{}, fmt.Errorf("agent: max queries must be positive when a visual query is allowed")
	}
	if prepared.EnableDamageRing {
		if prepared.DamageRingSlots == 0 {
			prepared.DamageRingSlots = defaultAgentDamageRingSlots
		} else if prepared.DamageRingSlots < 2 {
			return Policy{}, fmt.Errorf("agent: damage ring slots must be 0 (default) or between 2 and %d", maxAgentDamageRingSlots)
		}
		if _, allowed := prepared.allowDisplay[prepared.DamageRingDisplayID]; !allowed {
			return Policy{}, fmt.Errorf("agent: damage ring display_id must be allow-listed in allowed_display_ids")
		}
	}
	if findAllowed {
		if _, observeAllowed := prepared.allowOperation[OperationObserve]; !observeAllowed {
			return Policy{}, fmt.Errorf("agent: desktop.find-color requires desktop.observe")
		}
		if prepared.MaxCapturePixels == 0 || len(prepared.allowDisplay) == 0 {
			return Policy{}, fmt.Errorf("agent: desktop.find-color requires allowed bounded captures")
		}
	}
	if waitAllowed {
		if prepared.WaitAttempts == 0 || prepared.WaitTimeoutMillis == 0 {
			return Policy{}, fmt.Errorf("agent: visual wait operations require bounded wait attempts and timeout")
		}
		if prepared.MaxCapturePixels == 0 || len(prepared.allowDisplay) == 0 {
			return Policy{}, fmt.Errorf("agent: visual wait operations require allowed bounded captures")
		}
		if prepared.MaxObservations < uint64(prepared.WaitAttempts) {
			return Policy{}, fmt.Errorf("agent: visual wait operations require at least %d observations", prepared.WaitAttempts)
		}
	}
	if prepared.VerificationAttempts > 0 {
		_, observeAllowed := prepared.allowOperation[OperationObserve]
		_, viewAllowed := prepared.allowOperation[OperationView]
		if ((!observeAllowed || prepared.MaxCapturePixels == 0) &&
			(!viewAllowed || prepared.MaxViewSourcePixels == 0)) || len(prepared.allowDisplay) == 0 {
			return Policy{}, fmt.Errorf("agent: verification requires allowed bounded capture observations")
		}
		minimumObservations := uint64(prepared.VerificationAttempts) + 2
		if prepared.MaxObservations < minimumObservations {
			return Policy{}, fmt.Errorf("agent: verification requires at least %d observations", minimumObservations)
		}
	}
	return prepared, nil
}

func allowsMutation(operations map[Operation]struct{}) bool {
	for _, operation := range []Operation{
		OperationMove, OperationMoveRelative, OperationClick, OperationScroll, OperationDrag,
		OperationTypeText, OperationKeyChord, OperationHoldAcquire, OperationHoldRelease, OperationActivate,
		OperationElementAct,
	} {
		if _, allowed := operations[operation]; allowed {
			return true
		}
	}
	return false
}

func allowsExtendedMutation(operations map[Operation]struct{}) bool {
	for _, operation := range []Operation{
		OperationMoveRelative, OperationScroll, OperationDrag, OperationKeyChord,
		OperationHoldAcquire, OperationHoldRelease, OperationActivate,
		OperationElementAct,
	} {
		if _, allowed := operations[operation]; allowed {
			return true
		}
	}
	return false
}

func knownOperation(operation Operation) bool {
	switch operation {
	case OperationMove, OperationMoveRelative, OperationClick, OperationScroll, OperationDrag,
		OperationTypeText, OperationKeyChord, OperationHoldAcquire, OperationHoldRelease, OperationActivate,
		OperationObserve, OperationView, OperationOCR, OperationDetectElements, OperationJudgeVisual,
		OperationInspectUI, OperationResolveUI, OperationFindColor, OperationWaitColor,
		OperationWaitChange, OperationWaitStable:
		return true
	case OperationElementAct:
		return true
	default:
		return false
	}
}

func validOCRLanguage(language string) bool {
	if language == "" || len(language) > maxAgentAnalysisLanguageBytes {
		return false
	}
	for _, value := range language {
		if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' ||
			value >= '0' && value <= '9' || value == '_' || value == '-' {
			continue
		}
		return false
	}
	return true
}

func validMouseButton(button MouseButton) bool {
	switch button {
	case MouseButtonLeft, MouseButtonMiddle, MouseButtonRight:
		return true
	default:
		return false
	}
}

func validKeyModifier(modifier KeyModifier) bool {
	switch modifier {
	case KeyModifierAlt, KeyModifierControl, KeyModifierMeta, KeyModifierShift:
		return true
	default:
		return false
	}
}

func validChordKey(key string) bool {
	if len(key) == 1 {
		value := key[0]
		return value >= 'a' && value <= 'z' || value >= '0' && value <= '9' ||
			strings.ContainsRune("-=[]\\;',./`", rune(value))
	}
	switch key {
	case "backspace", "delete", "enter", "tab", "escape",
		"up", "down", "right", "left", "home", "end", "pageup",
		"pagedown", "space",
		"f1", "f2", "f3", "f4", "f5", "f6",
		"f7", "f8", "f9", "f10", "f11", "f12":
		return true
	default:
		return false
	}
}

func mandatoryConfirmation(operation Operation) bool {
	switch operation {
	case OperationMoveRelative, OperationDrag, OperationKeyChord, OperationHoldAcquire, OperationActivate:
		return true
	default:
		return false
	}
}

func validWindowTargetKind(kind WindowTargetKind) bool {
	switch kind {
	case WindowTargetProcess, WindowTargetHandle:
		return true
	default:
		return false
	}
}
