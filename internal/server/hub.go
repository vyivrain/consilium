package server

import (
	"fmt"
	"strings"
	"sync"
)

// Hub manages client connections and broadcasts messages
type Hub struct {
	validModels map[string]struct{}
	clients     map[*Client]struct{}
	register    chan *Client
	unregister  chan *Client
	broadcast   chan ServerMessage
	done        chan struct{}
	mu          sync.RWMutex
}

// NewHub creates a new Hub with the given valid model names
func NewHub(models []string) *Hub {
	validModels := make(map[string]struct{})
	for _, m := range models {
		validModels[m] = struct{}{}
	}

	return &Hub{
		validModels: validModels,
		clients:     make(map[*Client]struct{}),
		register:    make(chan *Client),
		unregister:  make(chan *Client),
		broadcast:   make(chan ServerMessage, 256),
		done:        make(chan struct{}),
	}
}

// Run starts the hub's main loop
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = struct{}{}
			h.mu.Unlock()

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
			h.mu.Unlock()

		case msg := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				if client.ShouldReceive(msg) {
					select {
					case client.send <- msg:
					default:
						// Client's buffer is full, skip
					}
				}
			}
			h.mu.RUnlock()

		case <-h.done:
			return
		}
	}
}

// Stop gracefully stops the hub
func (h *Hub) Stop() {
	close(h.done)
}

// Register adds a client to the hub
func (h *Hub) Register(c *Client) {
	h.register <- c
}

// Unregister removes a client from the hub
func (h *Hub) Unregister(c *Client) {
	h.unregister <- c
}

// Broadcast sends a message to all subscribed clients
func (h *Hub) Broadcast(msg ServerMessage) {
	select {
	case h.broadcast <- msg:
	default:
		// Broadcast buffer full, drop message
	}
}

// IsValidModel checks if a model name is valid
func (h *Hub) IsValidModel(model string) bool {
	if model == "*" {
		return true
	}
	_, ok := h.validModels[model]
	return ok
}

// ValidModels returns a comma-separated list of valid model names
func (h *Hub) ValidModels() string {
	models := make([]string, 0, len(h.validModels))
	for m := range h.validModels {
		models = append(models, m)
	}
	return strings.Join(models, ", ")
}

// StreamCallback returns a callback function compatible with deliberation.Run
func (h *Hub) StreamCallback(cycle int) func(model, content string) {
	return func(model, content string) {
		h.Broadcast(ServerMessage{
			Type:    MsgTypeChunk,
			Model:   model,
			Content: content,
			Cycle:   cycle,
		})
	}
}

// NotifyCycleStart broadcasts a cycle start event
func (h *Hub) NotifyCycleStart(cycle int) {
	h.Broadcast(ServerMessage{
		Type:  MsgTypeCycleStart,
		Cycle: cycle,
	})
}

// NotifyCycleEnd broadcasts a cycle end event
func (h *Hub) NotifyCycleEnd(cycle int) {
	h.Broadcast(ServerMessage{
		Type:  MsgTypeCycleEnd,
		Cycle: cycle,
	})
}

// NotifyModelDone broadcasts that a model has finished for this cycle
func (h *Hub) NotifyModelDone(model string, cycle int, confidence int) {
	h.Broadcast(ServerMessage{
		Type:       MsgTypeDone,
		Model:      model,
		Cycle:      cycle,
		Confidence: confidence,
	})
}

// SendError sends an error message to a specific client
func (h *Hub) SendError(c *Client, message string) {
	c.send <- ServerMessage{
		Type:    MsgTypeError,
		Content: message,
	}
}

// SendInfo sends an info message to a specific client
func (h *Hub) SendInfo(c *Client, message string) {
	c.send <- ServerMessage{
		Type:    MsgTypeInfo,
		Content: message,
	}
}

// ValidateSubscription checks if a subscription request is valid and returns an error message if not
func (h *Hub) ValidateSubscription(model string) error {
	if !h.IsValidModel(model) {
		return fmt.Errorf("unknown model '%s', available: %s", model, h.ValidModels())
	}
	return nil
}
