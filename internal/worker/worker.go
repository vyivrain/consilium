package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"consilium/api/ollama"
	"consilium/internal/protocol"

	"github.com/google/uuid"
)

// Config holds worker configuration
type Config struct {
	HubAddr      string
	OllamaURL    string
	OllamaAuthKey string
	ModelName    string
	WorkerID     string
}

// Worker represents a model worker that connects to the hub
type Worker struct {
	config  Config
	conn    net.Conn
	encoder *protocol.Encoder
	decoder *protocol.Decoder
	ollama  *ollama.Client

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.Mutex
}

// New creates a new worker
func New(cfg Config) *Worker {
	if cfg.WorkerID == "" {
		cfg.WorkerID = "worker-" + uuid.New().String()[:8]
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &Worker{
		config: cfg,
		ollama: ollama.NewClient(cfg.OllamaURL, cfg.OllamaAuthKey),
		ctx:    ctx,
		cancel: cancel,
	}
}

// Connect connects to the hub
func (w *Worker) Connect() error {
	var err error
	w.conn, err = net.Dial("tcp", w.config.HubAddr)
	if err != nil {
		return fmt.Errorf("failed to connect to hub: %w", err)
	}

	w.encoder = protocol.NewEncoder(w.conn)
	w.decoder = protocol.NewDecoder(w.conn)

	// Register with hub
	if err := w.encoder.Encode(protocol.WorkerRegisterMsg{
		Type:      protocol.MsgTypeWorkerRegister,
		ModelName: w.config.ModelName,
		WorkerID:  w.config.WorkerID,
		OllamaURL: w.config.OllamaURL,
	}); err != nil {
		w.conn.Close()
		return fmt.Errorf("failed to register: %w", err)
	}

	// Wait for ack
	data, err := w.decoder.ReadRaw()
	if err != nil {
		w.conn.Close()
		return fmt.Errorf("failed to read registration response: %w", err)
	}

	var ack protocol.AckMsg
	if err := json.Unmarshal(data, &ack); err != nil {
		w.conn.Close()
		return fmt.Errorf("failed to parse registration response: %w", err)
	}

	if !ack.Registered {
		w.conn.Close()
		return fmt.Errorf("registration failed: %s", ack.Message)
	}

	log.Printf("Registered as %s with hub at %s", w.config.WorkerID, w.config.HubAddr)
	return nil
}

// Run starts the worker's main loop
func (w *Worker) Run() error {
	w.wg.Add(1)
	go w.heartbeatLoop()

	defer w.wg.Done()

	for {
		select {
		case <-w.ctx.Done():
			return nil
		default:
		}

		data, err := w.decoder.ReadRaw()
		if err != nil {
			if err == io.EOF {
				log.Println("Connection to hub closed")
				return nil
			}
			log.Printf("Read error: %v", err)
			return err
		}

		if err := w.handleMessage(data); err != nil {
			log.Printf("Error handling message: %v", err)
		}
	}
}

// Stop gracefully stops the worker
func (w *Worker) Stop() {
	w.cancel()
	if w.conn != nil {
		w.conn.Close()
	}
	w.wg.Wait()
}

// handleMessage routes incoming messages
func (w *Worker) handleMessage(data []byte) error {
	msgType, err := protocol.ParseMessageType(data)
	if err != nil {
		return err
	}

	switch msgType {
	case protocol.MsgTypePromptRequest:
		var msg protocol.PromptRequestMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse prompt request: %w", err)
		}
		go w.processPrompt(msg)
		return nil

	case protocol.MsgTypeCancelRequest:
		// TODO: Implement cancellation
		return nil

	case protocol.MsgTypeAck:
		// Info message from hub, log it
		var ack protocol.AckMsg
		if err := json.Unmarshal(data, &ack); err == nil && ack.Message != "" {
			log.Printf("Hub: %s", ack.Message)
		}
		return nil

	case protocol.MsgTypeError:
		var errMsg protocol.ErrorMsg
		if err := json.Unmarshal(data, &errMsg); err == nil {
			log.Printf("Hub error: %s", errMsg.Message)
		}
		return nil

	default:
		log.Printf("Unknown message type: %s", msgType)
		return nil
	}
}

// processPrompt processes a prompt request from the hub
func (w *Worker) processPrompt(msg protocol.PromptRequestMsg) {
	log.Printf("Processing prompt for deliberation %s, cycle %d", msg.DeliberationID, msg.CycleNum)

	var fullResponse strings.Builder

	err := w.ollama.ChatStream(w.config.ModelName, msg.SystemPrompt, msg.UserPrompt, msg.MaxTokens, func(content string) {
		fullResponse.WriteString(content)

		// Send chunk to hub
		w.mu.Lock()
		w.encoder.Encode(protocol.ResponseChunkMsg{
			Type:           protocol.MsgTypeResponseChunk,
			DeliberationID: msg.DeliberationID,
			CycleNum:       msg.CycleNum,
			WorkerID:       w.config.WorkerID,
			ModelName:      w.config.ModelName,
			Content:        content,
		})
		w.mu.Unlock()
	})

	w.mu.Lock()
	defer w.mu.Unlock()

	if err != nil {
		log.Printf("Error processing prompt: %v", err)
		w.encoder.Encode(protocol.ResponseErrorMsg{
			Type:           protocol.MsgTypeResponseError,
			DeliberationID: msg.DeliberationID,
			CycleNum:       msg.CycleNum,
			WorkerID:       w.config.WorkerID,
			Error:          err.Error(),
		})
		return
	}

	// Send complete response
	w.encoder.Encode(protocol.ResponseCompleteMsg{
		Type:           protocol.MsgTypeResponseComplete,
		DeliberationID: msg.DeliberationID,
		CycleNum:       msg.CycleNum,
		WorkerID:       w.config.WorkerID,
		ModelName:      w.config.ModelName,
		FullResponse:   fullResponse.String(),
	})

	log.Printf("Completed prompt for deliberation %s, cycle %d", msg.DeliberationID, msg.CycleNum)
}

// heartbeatLoop sends periodic heartbeats to the hub
func (w *Worker) heartbeatLoop() {
	defer w.wg.Done()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-w.ctx.Done():
			return
		case <-ticker.C:
			w.mu.Lock()
			w.encoder.Encode(protocol.WorkerHeartbeatMsg{
				Type:     protocol.MsgTypeWorkerHeartbeat,
				WorkerID: w.config.WorkerID,
				Status:   "ready",
			})
			w.mu.Unlock()
		}
	}
}
