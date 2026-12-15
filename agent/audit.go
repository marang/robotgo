package agent

import (
	"context"
	"time"
)

// AuditSchemaVersion identifies the payload-free audit event contract.
const AuditSchemaVersion = "6"

// UIConditionPhase identifies which bounded semantic verification phase
// produced a terminal audit event.
type UIConditionPhase string

const (
	UIConditionPhaseNotRequested UIConditionPhase = "not-requested"
	UIConditionPhasePrecheck     UIConditionPhase = "precheck"
	UIConditionPhaseFinalGate    UIConditionPhase = "final-gate"
	UIConditionPhasePostDispatch UIConditionPhase = "post-dispatch"
)

// AuditKind identifies a sanitized session lifecycle event.
type AuditKind string

const (
	AuditObservationStarted   AuditKind = "observation.started"
	AuditObservationFinished  AuditKind = "observation.finished"
	AuditActionStarted        AuditKind = "action.started"
	AuditActionFinished       AuditKind = "action.finished"
	AuditVerificationFinished AuditKind = "verification.finished"
	AuditConditionStarted     AuditKind = "condition.started"
	AuditConditionFinished    AuditKind = "condition.finished"
	AuditResolutionStarted    AuditKind = "resolution.started"
	AuditResolutionFinished   AuditKind = "resolution.finished"
)

// AuditEvent deliberately contains no request payload, coordinates, text,
// pixels, capture digest, backend error detail, or restore token.
type AuditEvent struct {
	SchemaVersion             string                   `json:"schema_version"`
	Sequence                  uint64                   `json:"sequence"`
	Kind                      AuditKind                `json:"kind"`
	Timestamp                 time.Time                `json:"timestamp"`
	Operation                 Operation                `json:"operation,omitempty"`
	ActionID                  string                   `json:"action_id,omitempty"`
	ObservationID             string                   `json:"observation_id,omitempty"`
	PreconditionObservationID string                   `json:"precondition_observation_id,omitempty"`
	PostObservationID         string                   `json:"post_observation_id,omitempty"`
	ActionStatus              ActionStatus             `json:"action_status,omitempty"`
	VerificationStatus        VerificationStatus       `json:"verification_status,omitempty"`
	VerificationAttempts      uint32                   `json:"verification_attempts,omitempty"`
	ConditionID               string                   `json:"condition_id,omitempty"`
	ConditionStatus           ConditionStatus          `json:"condition_status,omitempty"`
	ConditionAttempts         uint32                   `json:"condition_attempts,omitempty"`
	ActionProofStatus         ActionProofStatus        `json:"action_proof_status,omitempty"`
	ActionExecutionStatus     ActionExecutionStatus    `json:"action_execution_status,omitempty"`
	UIConditionKind           UIElementConditionKind   `json:"ui_condition_kind,omitempty"`
	UIConditionPhase          UIConditionPhase         `json:"ui_condition_phase,omitempty"`
	UIPrecheckAttempts        uint32                   `json:"ui_precheck_attempts,omitempty"`
	UIFinalGateChecked        bool                     `json:"ui_final_gate_checked,omitempty"`
	UIPostconditionAttempts   uint32                   `json:"ui_postcondition_attempts,omitempty"`
	TargetResolutionStrategy  TargetResolutionStrategy `json:"target_resolution_strategy,omitempty"`
	TargetResolutionMode      TargetResolutionMode     `json:"target_resolution_mode,omitempty"`
	TargetAdaptiveScore       uint32                   `json:"target_adaptive_score,omitempty"`
	TargetAdaptiveThreshold   uint32                   `json:"target_adaptive_threshold,omitempty"`
	CapabilityLeaseIssued     bool                     `json:"capability_lease_issued,omitempty"`
	CapabilityLeasePresented  bool                     `json:"capability_lease_presented,omitempty"`
	CapabilityLeaseStatus     CapabilityLeaseStatus    `json:"capability_lease_status,omitempty"`
	TargetMatchedBy           []TargetEvidence         `json:"target_matched_by,omitempty"`
	TargetChanged             []TargetEvidence         `json:"target_changed,omitempty"`
	TargetCandidateCount      uint32                   `json:"target_candidate_count,omitempty"`
	TargetRejectedCount       uint32                   `json:"target_rejected_count,omitempty"`
	TargetAmbiguous           bool                     `json:"target_ambiguous,omitempty"`
	TargetEvidenceSources     []TargetEvidenceSource   `json:"target_evidence_sources,omitempty"`
	TargetEvidenceAgeMillis   int64                    `json:"target_evidence_age_ms,omitempty"`
	ErrorCode                 ErrorCode                `json:"error_code,omitempty"`
}

// AuditSink receives synchronous, payload-free events. Implementations should
// honor ctx and return promptly; an intent-event error prevents desktop I/O.
// A completion-event error is returned alongside the completed result so a
// caller never needs to guess whether a desktop mutation occurred. A sink must
// not call back into the Session that invoked it.
type AuditSink interface {
	Record(ctx context.Context, event AuditEvent) error
}

func (s *Session) emitAudit(ctx context.Context, event AuditEvent) error {
	if s.auditSink == nil {
		return nil
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	s.auditSequence++
	event.SchemaVersion = AuditSchemaVersion
	event.Sequence = s.auditSequence
	event.Timestamp = time.Now().UTC()
	return s.auditSink.Record(ctx, event)
}
