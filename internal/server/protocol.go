package server

// Message type constants
const (
	MsgTypeChunk      = "chunk"
	MsgTypeDone       = "done"
	MsgTypeCycleStart = "cycle_start"
	MsgTypeCycleEnd   = "cycle_end"
	MsgTypeInfo       = "info"
	MsgTypeError      = "error"
	MsgTypeSubscribe  = "subscribe"
	MsgTypeConsensus  = "consensus" // Final consensus result sent to clients
)

// ServerMessage is sent from server to connected clients
type ServerMessage struct {
	Type       string `json:"type"`
	Model      string `json:"model,omitempty"`
	Content    string `json:"content,omitempty"`
	Cycle      int    `json:"cycle,omitempty"`
	Confidence int    `json:"confidence,omitempty"`
	// Consensus fields
	Agreed    bool    `json:"agreed,omitempty"`
	Reasoning string  `json:"reasoning,omitempty"`
	Agreement float64 `json:"agreement,omitempty"`
}

// ClientMessage is sent from clients to server
type ClientMessage struct {
	Type          string `json:"type"`
	Model         string `json:"model"`
	MinConfidence int    `json:"min_confidence"`
}
