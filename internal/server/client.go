package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"sync"
)

// Client represents a connected TCP client
type Client struct {
	conn          net.Conn
	hub           *Hub
	send          chan ServerMessage
	model         string // subscribed model, "*" for all
	minConfidence int    // minimum confidence threshold
	subscribed    bool   // whether client has subscribed
	mu            sync.RWMutex
	done          chan struct{}
}

// NewClient creates a new client for the given connection
func NewClient(conn net.Conn, hub *Hub) *Client {
	return &Client{
		conn:          conn,
		hub:           hub,
		send:          make(chan ServerMessage, 64),
		model:         "",
		minConfidence: 0,
		subscribed:    false,
		done:          make(chan struct{}),
	}
}

// Run starts the client's read and write loops
func (c *Client) Run() {
	go c.writeLoop()
	c.readLoop()
}

// Close gracefully closes the client connection
func (c *Client) Close() {
	select {
	case <-c.done:
		return
	default:
		close(c.done)
		c.conn.Close()
	}
}

// ShouldReceive checks if this client should receive the given message
func (c *Client) ShouldReceive(msg ServerMessage) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if !c.subscribed {
		return false
	}

	// Always receive cycle_start and cycle_end
	if msg.Type == MsgTypeCycleStart || msg.Type == MsgTypeCycleEnd {
		return true
	}

	// Check model filter
	if c.model != "*" && msg.Model != c.model {
		return false
	}

	// Check confidence filter (only for done messages which have confidence)
	if msg.Type == MsgTypeDone && msg.Confidence < c.minConfidence {
		return false
	}

	return true
}

// readLoop reads messages from the client connection
func (c *Client) readLoop() {
	defer func() {
		c.hub.Unregister(c)
		c.Close()
	}()

	scanner := bufio.NewScanner(c.conn)
	for scanner.Scan() {
		select {
		case <-c.done:
			return
		default:
		}

		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var msg ClientMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			c.hub.SendError(c, "invalid JSON: "+err.Error())
			continue
		}

		c.handleMessage(msg)
	}
}

// writeLoop writes messages to the client connection
func (c *Client) writeLoop() {
	encoder := json.NewEncoder(c.conn)

	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			if err := encoder.Encode(msg); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

// handleMessage processes a message from the client
func (c *Client) handleMessage(msg ClientMessage) {
	switch msg.Type {
	case MsgTypeSubscribe:
		c.handleSubscribe(msg)
	default:
		c.hub.SendError(c, "unknown message type: "+msg.Type)
	}
}

// handleSubscribe processes a subscribe request
func (c *Client) handleSubscribe(msg ClientMessage) {
	// Validate model
	if err := c.hub.ValidateSubscription(msg.Model); err != nil {
		c.hub.SendError(c, err.Error())
		return
	}

	// Update subscription
	c.mu.Lock()
	c.model = msg.Model
	c.minConfidence = msg.MinConfidence
	c.subscribed = true
	c.mu.Unlock()

	// Send confirmation
	modelInfo := msg.Model
	if msg.Model == "*" {
		modelInfo = "all models"
	}
	confInfo := ""
	if msg.MinConfidence > 0 {
		confInfo = fmt.Sprintf(" with min_confidence=%d", msg.MinConfidence)
	}
	c.hub.SendInfo(c, "subscribed to "+modelInfo+confInfo)
}
