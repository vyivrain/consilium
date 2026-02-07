package hub

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// WorkerStatus represents the status of a worker
type WorkerStatus int

const (
	WorkerReady WorkerStatus = iota
	WorkerBusy
	WorkerDisconnected
)

// Worker represents a connected model worker
type Worker struct {
	ID        string
	ModelName string
	Conn      *Connection
	Status    WorkerStatus
	LastSeen  time.Time
}

// WorkerManager manages worker connections
type WorkerManager struct {
	workers map[string]*Worker // keyed by worker ID
	byConn  map[*Connection]*Worker
	mu      sync.RWMutex
}

// NewWorkerManager creates a new worker manager
func NewWorkerManager() *WorkerManager {
	return &WorkerManager{
		workers: make(map[string]*Worker),
		byConn:  make(map[*Connection]*Worker),
	}
}

// Register registers a new worker
func (wm *WorkerManager) Register(conn *Connection, modelName, workerID string) (*Worker, error) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	// Check if already registered
	if existing, ok := wm.byConn[conn]; ok {
		return nil, fmt.Errorf("connection already registered as worker %s", existing.ID)
	}

	// Generate ID if not provided
	if workerID == "" {
		workerID = "worker-" + uuid.New().String()[:8]
	}

	// Check for duplicate ID
	if _, ok := wm.workers[workerID]; ok {
		return nil, fmt.Errorf("worker ID %s already exists", workerID)
	}

	worker := &Worker{
		ID:        workerID,
		ModelName: modelName,
		Conn:      conn,
		Status:    WorkerReady,
		LastSeen:  time.Now(),
	}

	wm.workers[workerID] = worker
	wm.byConn[conn] = worker

	return worker, nil
}

// Unregister removes a worker by ID
func (wm *WorkerManager) Unregister(workerID string) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	if worker, ok := wm.workers[workerID]; ok {
		delete(wm.byConn, worker.Conn)
		delete(wm.workers, workerID)
	}
}

// UnregisterByConnection removes a worker by connection
func (wm *WorkerManager) UnregisterByConnection(conn *Connection) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	if worker, ok := wm.byConn[conn]; ok {
		delete(wm.workers, worker.ID)
		delete(wm.byConn, conn)
	}
}

// GetByID returns a worker by ID
func (wm *WorkerManager) GetByID(workerID string) *Worker {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.workers[workerID]
}

// GetByConnection returns a worker by connection
func (wm *WorkerManager) GetByConnection(conn *Connection) *Worker {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.byConn[conn]
}

// GetAvailable returns all workers with Ready status
func (wm *WorkerManager) GetAvailable() []*Worker {
	wm.mu.RLock()
	defer wm.mu.RUnlock()

	result := make([]*Worker, 0)
	for _, w := range wm.workers {
		if w.Status == WorkerReady {
			result = append(result, w)
		}
	}
	return result
}

// GetAll returns all workers
func (wm *WorkerManager) GetAll() []*Worker {
	wm.mu.RLock()
	defer wm.mu.RUnlock()

	result := make([]*Worker, 0, len(wm.workers))
	for _, w := range wm.workers {
		result = append(result, w)
	}
	return result
}

// Count returns the number of workers
func (wm *WorkerManager) Count() int {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return len(wm.workers)
}

// SetStatus sets a worker's status
func (wm *WorkerManager) SetStatus(workerID string, status WorkerStatus) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	if worker, ok := wm.workers[workerID]; ok {
		worker.Status = status
		worker.LastSeen = time.Now()
	}
}

// Broadcast sends a message to all workers
func (wm *WorkerManager) Broadcast(msg interface{}) {
	wm.mu.RLock()
	defer wm.mu.RUnlock()

	for _, worker := range wm.workers {
		if worker.Status != WorkerDisconnected {
			go worker.Conn.Send(msg)
		}
	}
}

// CloseAll closes all worker connections
func (wm *WorkerManager) CloseAll() {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	for _, worker := range wm.workers {
		worker.Conn.Close()
	}
	wm.workers = make(map[string]*Worker)
	wm.byConn = make(map[*Connection]*Worker)
}
