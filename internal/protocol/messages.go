package protocol

import (
	"encoding/json"
	"fmt"
)

// Message types
const (
	// Common
	MsgTypeError = "error"
	MsgTypeAck   = "ack"

	// Worker -> Hub (Registration)
	MsgTypeWorkerRegister  = "worker_register"
	MsgTypeWorkerHeartbeat = "worker_heartbeat"

	// Hub -> Worker (Commands)
	MsgTypePromptRequest = "prompt_request"
	MsgTypeCancelRequest = "cancel"

	// Worker -> Hub (Responses)
	MsgTypeResponseChunk    = "response_chunk"
	MsgTypeResponseComplete = "response_complete"
	MsgTypeResponseError    = "response_error"

	// Client -> Hub
	MsgTypeClientRegister = "client_register"
	MsgTypeSubmitPrompt   = "submit_prompt"

	// Hub -> Client
	MsgTypeDeliberationStart  = "deliberation_start"
	MsgTypeCycleStart         = "cycle_start"
	MsgTypeCycleEnd           = "cycle_end"
	MsgTypeModelChunk         = "model_chunk"
	MsgTypeModelComplete      = "model_complete"
	MsgTypeConsensusReached   = "consensus_reached"
	MsgTypeVerificationStart  = "verification_start"
	MsgTypeVerificationResult = "verification_result"
	MsgTypeDeliberationEnd    = "deliberation_end"
)

// Message is a generic message envelope
type Message struct {
	Type string `json:"type"`
}

// ParseMessageType extracts the message type from JSON
func ParseMessageType(data []byte) (string, error) {
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		return "", fmt.Errorf("failed to parse message type: %w", err)
	}
	return msg.Type, nil
}

// --- Worker Messages ---

// WorkerRegisterMsg is sent by worker to register with hub
type WorkerRegisterMsg struct {
	Type      string `json:"type"` // "worker_register"
	ModelName string `json:"model_name"`
	WorkerID  string `json:"worker_id,omitempty"`
	OllamaURL string `json:"ollama_url,omitempty"`
}

// WorkerHeartbeatMsg is sent periodically by worker
type WorkerHeartbeatMsg struct {
	Type     string `json:"type"` // "worker_heartbeat"
	WorkerID string `json:"worker_id"`
	Status   string `json:"status"` // "ready", "busy"
}

// PromptRequestMsg is sent by hub to worker to execute a prompt
type PromptRequestMsg struct {
	Type           string `json:"type"` // "prompt_request"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	SystemPrompt   string `json:"system_prompt"`
	UserPrompt     string `json:"user_prompt"`
	MaxTokens      int    `json:"max_tokens,omitempty"`
	IsVerification bool   `json:"is_verification"`
}

// CancelRequestMsg is sent by hub to cancel current work
type CancelRequestMsg struct {
	Type           string `json:"type"` // "cancel"
	DeliberationID string `json:"deliberation_id"`
}

// ResponseChunkMsg is sent by worker streaming response
type ResponseChunkMsg struct {
	Type           string `json:"type"` // "response_chunk"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	WorkerID       string `json:"worker_id"`
	ModelName      string `json:"model_name"`
	Content        string `json:"content"`
}

// ResponseCompleteMsg is sent by worker when response is complete
type ResponseCompleteMsg struct {
	Type           string `json:"type"` // "response_complete"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	WorkerID       string `json:"worker_id"`
	ModelName      string `json:"model_name"`
	FullResponse   string `json:"full_response"`
}

// ResponseErrorMsg is sent by worker on error
type ResponseErrorMsg struct {
	Type           string `json:"type"` // "response_error"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	WorkerID       string `json:"worker_id"`
	Error          string `json:"error"`
}

// --- Client Messages ---

// ClientRegisterMsg is sent by client to register
type ClientRegisterMsg struct {
	Type     string `json:"type"` // "client_register"
	ClientID string `json:"client_id,omitempty"`
}

// SubmitPromptMsg is sent by client to start deliberation
type SubmitPromptMsg struct {
	Type               string  `json:"type"` // "submit_prompt"
	Prompt             string  `json:"prompt"`
	AgreementThreshold float64 `json:"agreement_threshold,omitempty"`
	MaxCycles          int     `json:"max_cycles,omitempty"`
	MaxTokens          int     `json:"max_tokens,omitempty"`
	EnableVerification bool    `json:"enable_verification"`
}

// --- Hub -> Client Messages ---

// AckMsg is a generic acknowledgment
type AckMsg struct {
	Type       string `json:"type"` // "ack"
	Success    bool   `json:"success"`
	Message    string `json:"message,omitempty"`
	WorkerID   string `json:"worker_id,omitempty"`
	ClientID   string `json:"client_id,omitempty"`
	Registered bool   `json:"registered,omitempty"`
}

// ErrorMsg is a generic error response
type ErrorMsg struct {
	Type    string `json:"type"` // "error"
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

// DeliberationStartMsg notifies client that deliberation started
type DeliberationStartMsg struct {
	Type           string   `json:"type"` // "deliberation_start"
	DeliberationID string   `json:"deliberation_id"`
	Models         []string `json:"models"`
	Config         struct {
		AgreementThreshold float64 `json:"agreement_threshold"`
		MaxCycles          int     `json:"max_cycles"`
		EnableVerification bool    `json:"enable_verification"`
	} `json:"config"`
}

// CycleStartMsg notifies client of cycle start
type CycleStartMsg struct {
	Type           string `json:"type"` // "cycle_start"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	MaxCycles      int    `json:"max_cycles"`
}

// CycleEndMsg notifies client of cycle end with results
type CycleEndMsg struct {
	Type              string  `json:"type"` // "cycle_end"
	DeliberationID    string  `json:"deliberation_id"`
	CycleNum          int     `json:"cycle_num"`
	WeightedAgreement float64 `json:"weighted_agreement"`
	SimpleAgreement   float64 `json:"simple_agreement"`
	ConsensusReached  bool    `json:"consensus_reached"`
}

// ModelChunkMsg streams model output to client
type ModelChunkMsg struct {
	Type           string `json:"type"` // "model_chunk"
	DeliberationID string `json:"deliberation_id"`
	CycleNum       int    `json:"cycle_num"`
	ModelName      string `json:"model_name"`
	Content        string `json:"content"`
}

// ModelCompleteMsg notifies client of model completion
type ModelCompleteMsg struct {
	Type           string         `json:"type"` // "model_complete"
	DeliberationID string         `json:"deliberation_id"`
	CycleNum       int            `json:"cycle_num"`
	ModelName      string         `json:"model_name"`
	Response       *ModelResponse `json:"response,omitempty"`
	ParseError     bool           `json:"parse_error"`
}

// VerificationStartMsg notifies client of verification round
type VerificationStartMsg struct {
	Type           string `json:"type"` // "verification_start"
	DeliberationID string `json:"deliberation_id"`
}

// VerificationResultMsg sends verification results
type VerificationResultMsg struct {
	Type             string  `json:"type"` // "verification_result"
	DeliberationID   string  `json:"deliberation_id"`
	Verified         bool    `json:"verified"`
	WeightedVerified float64 `json:"weighted_verified"`
	Issues           []string `json:"issues,omitempty"`
}

// DeliberationEndMsg sends final results
type DeliberationEndMsg struct {
	Type           string              `json:"type"` // "deliberation_end"
	DeliberationID string              `json:"deliberation_id"`
	Result         *DeliberationResult `json:"result"`
}

// --- Shared Types (moved from deliberation) ---

// ModelResponse represents parsed model output
type ModelResponse struct {
	Confidence int     `json:"confidence"`
	Reasoning  string  `json:"reasoning"`
	Conclusion string  `json:"conclusion"`
	NeedsInfo  *string `json:"needs_info,omitempty"`
	Agrees     bool    `json:"agrees"`
	Issues     *string `json:"issues,omitempty"`
	Verified   bool    `json:"verified,omitempty"`
}

// CycleResult represents a single model's result in a cycle
type CycleResult struct {
	Model      string        `json:"model"`
	Response   ModelResponse `json:"response"`
	RawText    string        `json:"raw_text"`
	Agrees     bool          `json:"agrees"`
	Confidence int           `json:"confidence"`
	ParseError bool          `json:"parse_error"`
}

// VerificationResult represents verification round results
type VerificationResult struct {
	Verified              bool          `json:"verified"`
	VerificationResponses []CycleResult `json:"verification_responses"`
	VerifiedPct           float64       `json:"verified_pct"`
	WeightedVerified      float64       `json:"weighted_verified"`
	Issues                []string      `json:"issues"`
}

// DeliberationResult represents the final result
type DeliberationResult struct {
	Agreed            bool                `json:"agreed"`
	FinalCycle        int                 `json:"final_cycle"`
	ConsensusAnswer   string              `json:"consensus_answer"`
	Responses         []CycleResult       `json:"responses,omitempty"`
	AgreementPct      float64             `json:"agreement_pct"`
	WeightedAgreement float64             `json:"weighted_agreement"`
	Verification      *VerificationResult `json:"verification,omitempty"`
}
