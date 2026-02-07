package hub

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"consilium/internal/deliberation"
	"consilium/internal/protocol"
)

// Config holds hub configuration
type Config struct {
	Addr               string
	MinWorkers         int
	CycleTimeout       time.Duration
	AgreementThreshold float64
	MaxCycles          int
	EnableVerification bool
}

// DefaultConfig returns default hub configuration
func DefaultConfig() Config {
	return Config{
		Addr:               ":9000",
		MinWorkers:         2,
		CycleTimeout:       5 * time.Minute,
		AgreementThreshold: 0.85,
		MaxCycles:          10,
		EnableVerification: false,
	}
}

// Hub is the central orchestrator for the deliberation system
type Hub struct {
	config  Config
	server  *Server
	workers *WorkerManager
	clients *ClientManager

	// Active deliberation state
	deliberation   *DeliberationState
	deliberationMu sync.RWMutex

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New creates a new Hub with the given configuration
func New(cfg Config) *Hub {
	ctx, cancel := context.WithCancel(context.Background())

	h := &Hub{
		config:  cfg,
		workers: NewWorkerManager(),
		clients: NewClientManager(),
		ctx:     ctx,
		cancel:  cancel,
	}

	h.server = NewServer(cfg.Addr, h)

	return h
}

// Start starts the hub
func (h *Hub) Start() error {
	log.Printf("Starting hub on %s", h.config.Addr)
	return h.server.Start()
}

// Stop gracefully stops the hub
func (h *Hub) Stop() error {
	log.Println("Stopping hub...")
	h.cancel()

	// Close all worker connections
	h.workers.CloseAll()

	// Close all client connections
	h.clients.CloseAll()

	// Stop the server
	if err := h.server.Stop(); err != nil {
		return fmt.Errorf("failed to stop server: %w", err)
	}

	h.wg.Wait()
	log.Println("Hub stopped")
	return nil
}

// HandleWorkerRegister handles a worker registration request
func (h *Hub) HandleWorkerRegister(conn *Connection, msg protocol.WorkerRegisterMsg) error {
	worker, err := h.workers.Register(conn, msg.ModelName, msg.WorkerID)
	if err != nil {
		return conn.SendError(err.Error())
	}

	log.Printf("Worker registered: %s (model: %s)", worker.ID, worker.ModelName)

	// Notify all clients about new worker
	h.BroadcastToClients(protocol.AckMsg{
		Type:    protocol.MsgTypeAck,
		Message: fmt.Sprintf("Worker %s (%s) joined", worker.ID, worker.ModelName),
	})

	return conn.Send(protocol.AckMsg{
		Type:       protocol.MsgTypeAck,
		WorkerID:   worker.ID,
		Registered: true,
		Success:    true,
		Message:    "registered",
	})
}

// HandleClientRegister handles a client registration request
func (h *Hub) HandleClientRegister(conn *Connection, msg protocol.ClientRegisterMsg) error {
	client, err := h.clients.Register(conn, msg.ClientID)
	if err != nil {
		return conn.SendError(err.Error())
	}

	log.Printf("Client registered: %s", client.ID)

	// Send list of available workers
	workers := h.workers.GetAvailable()
	models := make([]string, 0, len(workers))
	for _, w := range workers {
		models = append(models, w.ModelName)
	}

	return conn.Send(protocol.AckMsg{
		Type:       protocol.MsgTypeAck,
		ClientID:   client.ID,
		Registered: true,
		Success:    true,
		Message:    fmt.Sprintf("registered, available models: %v", models),
	})
}

// HandleSubmitPrompt handles a prompt submission from a client
func (h *Hub) HandleSubmitPrompt(conn *Connection, msg protocol.SubmitPromptMsg) error {
	h.deliberationMu.Lock()

	// Check if there's already an active deliberation
	if h.deliberation != nil && h.deliberation.Status != StatusComplete {
		h.deliberationMu.Unlock()
		return conn.SendError("deliberation already in progress")
	}

	// Check minimum workers
	workers := h.workers.GetAvailable()
	if len(workers) < h.config.MinWorkers {
		h.deliberationMu.Unlock()
		return conn.SendError(fmt.Sprintf("need at least %d workers, have %d", h.config.MinWorkers, len(workers)))
	}

	// Get client ID
	client := h.clients.GetByConnection(conn)
	if client == nil {
		h.deliberationMu.Unlock()
		return conn.SendError("client not registered")
	}

	// Create deliberation config
	cfg := DeliberationConfig{
		AgreementThreshold: h.config.AgreementThreshold,
		MaxCycles:          h.config.MaxCycles,
		MaxTokens:          msg.MaxTokens,
		EnableVerification: msg.EnableVerification,
		CycleTimeout:       h.config.CycleTimeout,
	}

	// Override with client-provided values if specified
	if msg.AgreementThreshold > 0 {
		cfg.AgreementThreshold = msg.AgreementThreshold
	}
	if msg.MaxCycles > 0 {
		cfg.MaxCycles = msg.MaxCycles
	}

	// Create new deliberation
	h.deliberation = NewDeliberationState(client.ID, msg.Prompt, cfg, workers)
	h.deliberationMu.Unlock()

	log.Printf("Starting deliberation %s for client %s", h.deliberation.ID, client.ID)

	// Notify all clients
	models := make([]string, 0, len(workers))
	for _, w := range workers {
		models = append(models, w.ModelName)
	}

	h.BroadcastToClients(protocol.DeliberationStartMsg{
		Type:           protocol.MsgTypeDeliberationStart,
		DeliberationID: h.deliberation.ID,
		Models:         models,
		Config: struct {
			AgreementThreshold float64 `json:"agreement_threshold"`
			MaxCycles          int     `json:"max_cycles"`
			EnableVerification bool    `json:"enable_verification"`
		}{
			AgreementThreshold: cfg.AgreementThreshold,
			MaxCycles:          cfg.MaxCycles,
			EnableVerification: cfg.EnableVerification,
		},
	})

	// Start deliberation in background
	h.wg.Add(1)
	go h.runDeliberation()

	return nil
}

// HandleWorkerResponseChunk handles a response chunk from a worker
func (h *Hub) HandleWorkerResponseChunk(conn *Connection, msg protocol.ResponseChunkMsg) error {
	h.deliberationMu.RLock()
	delib := h.deliberation
	h.deliberationMu.RUnlock()

	if delib == nil || delib.ID != msg.DeliberationID {
		return nil // Ignore stale responses
	}

	// Worker chunks are internal - not forwarded to clients
	// Clients only receive the final consensus response
	return nil
}

// HandleWorkerResponseComplete handles a completed response from a worker
func (h *Hub) HandleWorkerResponseComplete(conn *Connection, msg protocol.ResponseCompleteMsg) error {
	h.deliberationMu.Lock()
	defer h.deliberationMu.Unlock()

	if h.deliberation == nil || h.deliberation.ID != msg.DeliberationID {
		return nil // Ignore stale responses
	}

	// Parse and store response
	var result protocol.CycleResult
	if h.deliberation.IsVerification {
		result = deliberation.BuildVerificationCycleResult(msg.ModelName, msg.FullResponse)
	} else {
		result = deliberation.BuildCycleResult(msg.ModelName, msg.FullResponse)
	}

	h.deliberation.AddResponse(msg.WorkerID, result)

	// Worker completions are internal - not forwarded to clients
	// Clients only receive the final consensus response
	return nil
}

// HandleWorkerResponseError handles an error from a worker
func (h *Hub) HandleWorkerResponseError(conn *Connection, msg protocol.ResponseErrorMsg) error {
	h.deliberationMu.Lock()
	defer h.deliberationMu.Unlock()

	if h.deliberation == nil || h.deliberation.ID != msg.DeliberationID {
		return nil // Ignore stale responses
	}

	// Store error result
	worker := h.workers.GetByID(msg.WorkerID)
	modelName := "unknown"
	if worker != nil {
		modelName = worker.ModelName
	}

	result := deliberation.BuildErrorCycleResult(modelName, fmt.Errorf("%s", msg.Error))
	h.deliberation.AddResponse(msg.WorkerID, result)

	return nil
}

// BroadcastToClients sends a message to all registered clients
func (h *Hub) BroadcastToClients(msg interface{}) {
	h.clients.Broadcast(msg)
}

// BroadcastToWorkers sends a message to all registered workers
func (h *Hub) BroadcastToWorkers(msg interface{}) {
	h.workers.Broadcast(msg)
}

// runDeliberation runs the deliberation process
func (h *Hub) runDeliberation() {
	defer h.wg.Done()

	for cycle := 1; cycle <= h.deliberation.Config.MaxCycles; cycle++ {
		select {
		case <-h.ctx.Done():
			return
		default:
		}

		h.runCycle(cycle, false)

		// Check consensus
		h.deliberationMu.RLock()
		responses := h.deliberation.GetCurrentResponses()
		h.deliberationMu.RUnlock()

		weighted, simple := deliberation.CalculateAgreement(responses)

		log.Printf("Cycle %d: %.1f%% weighted agreement (%.1f%% simple)", cycle, weighted, simple)

		consensusReached := weighted >= h.deliberation.Config.AgreementThreshold*100

		// Notify clients of cycle end
		h.BroadcastToClients(protocol.CycleEndMsg{
			Type:              protocol.MsgTypeCycleEnd,
			DeliberationID:    h.deliberation.ID,
			CycleNum:          cycle,
			WeightedAgreement: weighted,
			SimpleAgreement:   simple,
			ConsensusReached:  consensusReached,
		})

		if consensusReached {
			h.deliberationMu.Lock()
			h.deliberation.FinalCycle = cycle
			h.deliberation.Agreed = true
			h.deliberation.WeightedAgreement = weighted
			h.deliberation.SimpleAgreement = simple
			h.deliberation.PreviousResponses = responses // Store final responses!

			// Run verification if enabled
			if h.deliberation.Config.EnableVerification {
				h.deliberationMu.Unlock()
				h.runVerification()
				h.deliberationMu.Lock()
			}
			h.deliberationMu.Unlock()

			// Synthesize final answer using best model
			h.runSynthesis()

			h.deliberationMu.Lock()
			h.deliberation.Status = StatusComplete
			h.deliberationMu.Unlock()

			h.sendFinalResult()
			return
		}

		// Prepare for next cycle
		h.deliberationMu.Lock()
		h.deliberation.PreviousResponses = responses
		h.deliberation.CurrentCycle = cycle + 1
		h.deliberation.ClearCurrentResponses()
		h.deliberationMu.Unlock()
	}

	// No consensus reached
	h.deliberationMu.Lock()
	h.deliberation.FinalCycle = h.deliberation.Config.MaxCycles
	h.deliberation.Agreed = false
	responses := h.deliberation.GetCurrentResponses()
	weighted, simple := deliberation.CalculateAgreement(responses)
	h.deliberation.WeightedAgreement = weighted
	h.deliberation.SimpleAgreement = simple
	h.deliberation.PreviousResponses = responses // Store final responses!
	h.deliberationMu.Unlock()

	// Still synthesize final answer even without consensus
	h.runSynthesis()

	h.deliberationMu.Lock()
	h.deliberation.Status = StatusComplete
	h.deliberationMu.Unlock()

	h.sendFinalResult()
}

// runCycle runs a single deliberation cycle
func (h *Hub) runCycle(cycle int, isVerification bool) {
	h.deliberationMu.Lock()
	h.deliberation.CurrentCycle = cycle
	h.deliberation.IsVerification = isVerification
	h.deliberation.ClearCurrentResponses()
	h.deliberationMu.Unlock()

	// Notify clients
	h.BroadcastToClients(protocol.CycleStartMsg{
		Type:           protocol.MsgTypeCycleStart,
		DeliberationID: h.deliberation.ID,
		CycleNum:       cycle,
		MaxCycles:      h.deliberation.Config.MaxCycles,
	})

	// Build prompt
	var systemPrompt, userPrompt string
	if isVerification {
		systemPrompt = deliberation.VerificationSystemPrompt
		userPrompt = deliberation.BuildVerificationPrompt(h.deliberation.Prompt, h.deliberation.PreviousResponses)
	} else {
		systemPrompt = deliberation.SystemPrompt
		userPrompt = deliberation.BuildCyclePrompt(h.deliberation.Prompt, h.deliberation.PreviousResponses, cycle)
	}

	// Send prompt to all workers
	promptMsg := protocol.PromptRequestMsg{
		Type:           protocol.MsgTypePromptRequest,
		DeliberationID: h.deliberation.ID,
		CycleNum:       cycle,
		SystemPrompt:   systemPrompt,
		UserPrompt:     userPrompt,
		MaxTokens:      h.deliberation.Config.MaxTokens,
		IsVerification: isVerification,
	}

	h.BroadcastToWorkers(promptMsg)

	// Wait for all responses with timeout
	h.waitForResponses(cycle)
}

// waitForResponses waits for all workers to respond or timeout
func (h *Hub) waitForResponses(cycle int) {
	timeout := time.After(h.deliberation.Config.CycleTimeout)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	expectedWorkers := len(h.deliberation.ParticipatingWorkers)

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-timeout:
			log.Printf("Cycle %d timeout, proceeding with %d/%d responses",
				cycle, h.deliberation.ResponseCount(), expectedWorkers)
			return
		case <-ticker.C:
			if h.deliberation.ResponseCount() >= expectedWorkers {
				return
			}
		}
	}
}

// runVerification runs the verification cycle
func (h *Hub) runVerification() {
	log.Println("Starting verification round")

	h.BroadcastToClients(protocol.VerificationStartMsg{
		Type:           protocol.MsgTypeVerificationStart,
		DeliberationID: h.deliberation.ID,
	})

	h.runCycle(0, true) // Cycle 0 for verification

	h.deliberationMu.Lock()
	defer h.deliberationMu.Unlock()

	responses := h.deliberation.GetCurrentResponses()
	verified, verifiedPct, weightedPct, issues := deliberation.CalculateVerification(responses)

	h.deliberation.Verification = &protocol.VerificationResult{
		Verified:              verified,
		VerificationResponses: responses,
		VerifiedPct:           verifiedPct,
		WeightedVerified:      weightedPct,
		Issues:                issues,
	}

	h.BroadcastToClients(protocol.VerificationResultMsg{
		Type:             protocol.MsgTypeVerificationResult,
		DeliberationID:   h.deliberation.ID,
		Verified:         verified,
		WeightedVerified: weightedPct,
		Issues:           issues,
	})
}

// runSynthesis asks the best model to synthesize a final answer from all responses
func (h *Hub) runSynthesis() {
	log.Println("Starting synthesis round")

	h.deliberationMu.Lock()
	h.deliberation.Status = StatusSynthesizing

	// Find the worker with highest confidence response
	var bestWorkerID string
	bestConfidence := -1
	for _, r := range h.deliberation.PreviousResponses {
		if r.Confidence > bestConfidence {
			bestConfidence = r.Confidence
			// Find worker ID by model name
			for _, wid := range h.deliberation.ParticipatingWorkers {
				w := h.workers.GetByID(wid)
				if w != nil && w.ModelName == r.Model {
					bestWorkerID = wid
					break
				}
			}
		}
	}

	if bestWorkerID == "" && len(h.deliberation.ParticipatingWorkers) > 0 {
		bestWorkerID = h.deliberation.ParticipatingWorkers[0]
	}

	h.deliberation.ClearCurrentResponses()
	h.deliberationMu.Unlock()

	if bestWorkerID == "" {
		log.Println("No worker available for synthesis")
		return
	}

	worker := h.workers.GetByID(bestWorkerID)
	if worker == nil {
		log.Printf("Worker %s not found for synthesis", bestWorkerID)
		return
	}

	log.Printf("Using %s (%s) for synthesis", worker.ModelName, worker.ID)

	// Build synthesis prompt
	systemPrompt := deliberation.SynthesisSystemPrompt
	userPrompt := deliberation.BuildSynthesisPrompt(h.deliberation.Prompt, h.deliberation.PreviousResponses)

	// Send prompt to single worker
	promptMsg := protocol.PromptRequestMsg{
		Type:           protocol.MsgTypePromptRequest,
		DeliberationID: h.deliberation.ID,
		CycleNum:       -1, // Special cycle for synthesis
		SystemPrompt:   systemPrompt,
		UserPrompt:     userPrompt,
		MaxTokens:      h.deliberation.Config.MaxTokens,
		IsVerification: false,
	}
	worker.Conn.Send(promptMsg)

	// Wait for response with timeout
	timeout := time.After(h.deliberation.Config.CycleTimeout)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-timeout:
			log.Println("Synthesis timeout")
			return
		case <-ticker.C:
			if h.deliberation.ResponseCount() >= 1 {
				// Got the synthesis response
				h.deliberationMu.Lock()
				responses := h.deliberation.GetCurrentResponses()
				if len(responses) > 0 {
					// Use raw text as synthesized answer (not JSON)
					h.deliberation.SynthesizedAnswer = responses[0].RawText
				}
				h.deliberationMu.Unlock()
				return
			}
		}
	}
}

// sendFinalResult sends the final deliberation result to all clients
func (h *Hub) sendFinalResult() {
	h.deliberationMu.RLock()
	defer h.deliberationMu.RUnlock()

	// Use synthesized answer if available, otherwise extract from responses
	consensusAnswer := h.deliberation.SynthesizedAnswer
	if consensusAnswer == "" {
		consensusAnswer = deliberation.ExtractConsensusAnswer(h.deliberation.PreviousResponses)
	}

	result := &protocol.DeliberationResult{
		Agreed:            h.deliberation.Agreed,
		FinalCycle:        h.deliberation.FinalCycle,
		ConsensusAnswer:   consensusAnswer,
		AgreementPct:      h.deliberation.SimpleAgreement,
		WeightedAgreement: h.deliberation.WeightedAgreement,
		Verification:      h.deliberation.Verification,
		// Note: Individual responses are omitted - clients only get the consensus answer
	}

	h.BroadcastToClients(protocol.DeliberationEndMsg{
		Type:           protocol.MsgTypeDeliberationEnd,
		DeliberationID: h.deliberation.ID,
		Result:         result,
	})

	log.Printf("Deliberation %s completed: agreed=%v, cycle=%d, agreement=%.1f%%",
		h.deliberation.ID, h.deliberation.Agreed, h.deliberation.FinalCycle, h.deliberation.WeightedAgreement)
}
