package hub

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Client represents a connected client
type Client struct {
	ID         string
	Conn       *Connection
	Subscribed bool
	JoinedAt   time.Time
}

// ClientManager manages client connections
type ClientManager struct {
	clients map[string]*Client // keyed by client ID
	byConn  map[*Connection]*Client
	mu      sync.RWMutex
}

// NewClientManager creates a new client manager
func NewClientManager() *ClientManager {
	return &ClientManager{
		clients: make(map[string]*Client),
		byConn:  make(map[*Connection]*Client),
	}
}

// Register registers a new client
func (cm *ClientManager) Register(conn *Connection, clientID string) (*Client, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	// Check if already registered
	if existing, ok := cm.byConn[conn]; ok {
		return nil, fmt.Errorf("connection already registered as client %s", existing.ID)
	}

	// Generate ID if not provided
	if clientID == "" {
		clientID = "client-" + uuid.New().String()[:8]
	}

	// Check for duplicate ID
	if _, ok := cm.clients[clientID]; ok {
		return nil, fmt.Errorf("client ID %s already exists", clientID)
	}

	client := &Client{
		ID:         clientID,
		Conn:       conn,
		Subscribed: true,
		JoinedAt:   time.Now(),
	}

	cm.clients[clientID] = client
	cm.byConn[conn] = client

	return client, nil
}

// Unregister removes a client by ID
func (cm *ClientManager) Unregister(clientID string) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if client, ok := cm.clients[clientID]; ok {
		delete(cm.byConn, client.Conn)
		delete(cm.clients, clientID)
	}
}

// UnregisterByConnection removes a client by connection
func (cm *ClientManager) UnregisterByConnection(conn *Connection) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if client, ok := cm.byConn[conn]; ok {
		delete(cm.clients, client.ID)
		delete(cm.byConn, conn)
	}
}

// GetByID returns a client by ID
func (cm *ClientManager) GetByID(clientID string) *Client {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.clients[clientID]
}

// GetByConnection returns a client by connection
func (cm *ClientManager) GetByConnection(conn *Connection) *Client {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.byConn[conn]
}

// GetAll returns all clients
func (cm *ClientManager) GetAll() []*Client {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	result := make([]*Client, 0, len(cm.clients))
	for _, c := range cm.clients {
		result = append(result, c)
	}
	return result
}

// Count returns the number of clients
func (cm *ClientManager) Count() int {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return len(cm.clients)
}

// Broadcast sends a message to all subscribed clients
func (cm *ClientManager) Broadcast(msg interface{}) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	for _, client := range cm.clients {
		if client.Subscribed {
			go client.Conn.Send(msg)
		}
	}
}

// CloseAll closes all client connections
func (cm *ClientManager) CloseAll() {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	for _, client := range cm.clients {
		client.Conn.Close()
	}
	cm.clients = make(map[string]*Client)
	cm.byConn = make(map[*Connection]*Client)
}
