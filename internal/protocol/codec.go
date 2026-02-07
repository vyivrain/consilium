package protocol

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
)

// Encoder wraps a connection for sending NDJSON messages
type Encoder struct {
	conn net.Conn
	enc  *json.Encoder
}

// NewEncoder creates a new encoder for the connection
func NewEncoder(conn net.Conn) *Encoder {
	return &Encoder{
		conn: conn,
		enc:  json.NewEncoder(conn),
	}
}

// Encode sends a message as JSON followed by newline
func (e *Encoder) Encode(msg interface{}) error {
	return e.enc.Encode(msg)
}

// Decoder wraps a connection for receiving NDJSON messages
type Decoder struct {
	conn    net.Conn
	scanner *bufio.Scanner
}

// NewDecoder creates a new decoder for the connection
func NewDecoder(conn net.Conn) *Decoder {
	return &Decoder{
		conn:    conn,
		scanner: bufio.NewScanner(conn),
	}
}

// Decode reads the next JSON message
func (d *Decoder) Decode(v interface{}) error {
	if !d.scanner.Scan() {
		if err := d.scanner.Err(); err != nil {
			return fmt.Errorf("scanner error: %w", err)
		}
		return io.EOF
	}
	return json.Unmarshal(d.scanner.Bytes(), v)
}

// ReadRaw reads the next line as raw bytes
func (d *Decoder) ReadRaw() ([]byte, error) {
	if !d.scanner.Scan() {
		if err := d.scanner.Err(); err != nil {
			return nil, fmt.Errorf("scanner error: %w", err)
		}
		return nil, io.EOF
	}
	// Return a copy to avoid issues with scanner reusing buffer
	data := d.scanner.Bytes()
	result := make([]byte, len(data))
	copy(result, data)
	return result, nil
}

// SendError sends an error message
func SendError(enc *Encoder, message string) error {
	return enc.Encode(ErrorMsg{
		Type:    MsgTypeError,
		Message: message,
	})
}

// SendAck sends an acknowledgment message
func SendAck(enc *Encoder, success bool, message string) error {
	return enc.Encode(AckMsg{
		Type:    MsgTypeAck,
		Success: success,
		Message: message,
	})
}
