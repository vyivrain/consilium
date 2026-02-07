package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"sync"

	"consilium/internal/protocol"
)

// Server handles TCP connections for the hub
type Server struct {
	addr     string
	hub      *Hub
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewServer creates a new TCP server
func NewServer(addr string, hub *Hub) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{
		addr:   addr,
		hub:    hub,
		ctx:    ctx,
		cancel: cancel,
	}
}

// Start starts the TCP server
func (s *Server) Start() error {
	var err error
	s.listener, err = net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.addr, err)
	}

	s.wg.Add(1)
	go s.acceptLoop()

	return nil
}

// Stop gracefully stops the server
func (s *Server) Stop() error {
	s.cancel()
	if s.listener != nil {
		s.listener.Close()
	}
	s.wg.Wait()
	return nil
}

// acceptLoop accepts incoming connections
func (s *Server) acceptLoop() {
	defer s.wg.Done()

	for {
		select {
		case <-s.ctx.Done():
			return
		default:
		}

		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				log.Printf("Accept error: %v", err)
				continue
			}
		}

		s.wg.Add(1)
		go s.handleConnection(conn)
	}
}

// handleConnection handles a single connection
func (s *Server) handleConnection(netConn net.Conn) {
	defer s.wg.Done()
	defer netConn.Close()

	conn := NewConnection(netConn)
	log.Printf("New connection from %s", netConn.RemoteAddr())

	for {
		select {
		case <-s.ctx.Done():
			return
		default:
		}

		data, err := conn.decoder.ReadRaw()
		if err != nil {
			if err == io.EOF {
				log.Printf("Connection closed: %s", netConn.RemoteAddr())
			} else {
				log.Printf("Read error from %s: %v", netConn.RemoteAddr(), err)
			}

			// Clean up worker/client registration
			s.hub.workers.UnregisterByConnection(conn)
			s.hub.clients.UnregisterByConnection(conn)
			return
		}

		if err := s.handleMessage(conn, data); err != nil {
			log.Printf("Error handling message from %s: %v", netConn.RemoteAddr(), err)
			conn.SendError(err.Error())
		}
	}
}

// handleMessage routes a message to the appropriate handler
func (s *Server) handleMessage(conn *Connection, data []byte) error {
	msgType, err := protocol.ParseMessageType(data)
	if err != nil {
		return fmt.Errorf("failed to parse message type: %w", err)
	}

	switch msgType {
	// Worker messages
	case protocol.MsgTypeWorkerRegister:
		var msg protocol.WorkerRegisterMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse worker register: %w", err)
		}
		return s.hub.HandleWorkerRegister(conn, msg)

	case protocol.MsgTypeWorkerHeartbeat:
		// TODO: Update worker last seen time
		return nil

	case protocol.MsgTypeResponseChunk:
		var msg protocol.ResponseChunkMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse response chunk: %w", err)
		}
		return s.hub.HandleWorkerResponseChunk(conn, msg)

	case protocol.MsgTypeResponseComplete:
		var msg protocol.ResponseCompleteMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse response complete: %w", err)
		}
		return s.hub.HandleWorkerResponseComplete(conn, msg)

	case protocol.MsgTypeResponseError:
		var msg protocol.ResponseErrorMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse response error: %w", err)
		}
		return s.hub.HandleWorkerResponseError(conn, msg)

	// Client messages
	case protocol.MsgTypeClientRegister:
		var msg protocol.ClientRegisterMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse client register: %w", err)
		}
		return s.hub.HandleClientRegister(conn, msg)

	case protocol.MsgTypeSubmitPrompt:
		var msg protocol.SubmitPromptMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("failed to parse submit prompt: %w", err)
		}
		return s.hub.HandleSubmitPrompt(conn, msg)

	default:
		return fmt.Errorf("unknown message type: %s", msgType)
	}
}

// Connection wraps a net.Conn with protocol encoding/decoding
type Connection struct {
	conn    net.Conn
	encoder *protocol.Encoder
	decoder *protocol.Decoder
	mu      sync.Mutex
}

// NewConnection creates a new connection wrapper
func NewConnection(conn net.Conn) *Connection {
	return &Connection{
		conn:    conn,
		encoder: protocol.NewEncoder(conn),
		decoder: protocol.NewDecoder(conn),
	}
}

// Send sends a message over the connection
func (c *Connection) Send(msg interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.encoder.Encode(msg)
}

// SendError sends an error message
func (c *Connection) SendError(message string) error {
	return c.Send(protocol.ErrorMsg{
		Type:    protocol.MsgTypeError,
		Message: message,
	})
}

// Close closes the connection
func (c *Connection) Close() error {
	return c.conn.Close()
}

// RemoteAddr returns the remote address
func (c *Connection) RemoteAddr() net.Addr {
	return c.conn.RemoteAddr()
}
