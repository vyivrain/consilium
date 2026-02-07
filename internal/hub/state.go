package hub

import (
	"sync"
	"time"

	"consilium/internal/protocol"

	"github.com/google/uuid"
)

// DeliberationStatus represents the current status of a deliberation
type DeliberationStatus int

const (
	StatusIdle DeliberationStatus = iota
	StatusWaitingWorkers
	StatusCollecting
	StatusAnalyzing
	StatusVerifying
	StatusSynthesizing
	StatusComplete
)

// DeliberationConfig holds configuration for a deliberation
type DeliberationConfig struct {
	AgreementThreshold float64
	MaxCycles          int
	MaxTokens          int
	EnableVerification bool
	CycleTimeout       time.Duration
}

// DeliberationState holds the state of an active deliberation
type DeliberationState struct {
	ID                   string
	SubmittingClientID   string
	Prompt               string
	Config               DeliberationConfig
	Status               DeliberationStatus
	CurrentCycle         int
	ParticipatingWorkers []string
	PreviousResponses    []protocol.CycleResult
	currentResponses     map[string]protocol.CycleResult // keyed by worker ID
	responseMu           sync.RWMutex

	// Results
	Agreed            bool
	FinalCycle        int
	WeightedAgreement float64
	SimpleAgreement   float64
	Verification      *protocol.VerificationResult
	IsVerification    bool
	SynthesizedAnswer string // Final synthesized answer from best model

	StartedAt time.Time
}

// NewDeliberationState creates a new deliberation state
func NewDeliberationState(clientID string, prompt string, cfg DeliberationConfig, workers []*Worker) *DeliberationState {
	workerIDs := make([]string, len(workers))
	for i, w := range workers {
		workerIDs[i] = w.ID
	}

	return &DeliberationState{
		ID:                   "delib-" + uuid.New().String()[:8],
		SubmittingClientID:   clientID,
		Prompt:               prompt,
		Config:               cfg,
		Status:               StatusCollecting,
		CurrentCycle:         1,
		ParticipatingWorkers: workerIDs,
		PreviousResponses:    nil,
		currentResponses:     make(map[string]protocol.CycleResult),
		StartedAt:            time.Now(),
	}
}

// AddResponse adds a worker response for the current cycle
func (ds *DeliberationState) AddResponse(workerID string, result protocol.CycleResult) {
	ds.responseMu.Lock()
	defer ds.responseMu.Unlock()
	ds.currentResponses[workerID] = result
}

// GetCurrentResponses returns all responses for the current cycle
func (ds *DeliberationState) GetCurrentResponses() []protocol.CycleResult {
	ds.responseMu.RLock()
	defer ds.responseMu.RUnlock()

	responses := make([]protocol.CycleResult, 0, len(ds.currentResponses))
	for _, r := range ds.currentResponses {
		responses = append(responses, r)
	}
	return responses
}

// ResponseCount returns the number of responses received
func (ds *DeliberationState) ResponseCount() int {
	ds.responseMu.RLock()
	defer ds.responseMu.RUnlock()
	return len(ds.currentResponses)
}

// ClearCurrentResponses clears responses for a new cycle
func (ds *DeliberationState) ClearCurrentResponses() {
	ds.responseMu.Lock()
	defer ds.responseMu.Unlock()
	ds.currentResponses = make(map[string]protocol.CycleResult)
}

// HasAllResponses checks if all participating workers have responded
func (ds *DeliberationState) HasAllResponses() bool {
	ds.responseMu.RLock()
	defer ds.responseMu.RUnlock()
	return len(ds.currentResponses) >= len(ds.ParticipatingWorkers)
}
