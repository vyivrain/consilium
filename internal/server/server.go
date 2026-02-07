package server

import (
	"context"
	"fmt"
	"net"
	"sync"
)

// Server manages the TCP listener and accepts connections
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

// Start begins listening and accepting connections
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

// Stop gracefully shuts down the server
func (s *Server) Stop() error {
	s.cancel()
	if s.listener != nil {
		s.listener.Close()
	}
	s.hub.Stop()
	s.wg.Wait()
	return nil
}

// Hub returns the server's hub
func (s *Server) Hub() *Hub {
	return s.hub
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
				continue
			}
		}

		client := NewClient(conn, s.hub)
		s.hub.Register(client)
		go client.Run()
	}
}
