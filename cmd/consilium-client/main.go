package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"

	"consilium/internal/protocol"
)

func main() {
	hubAddr := os.Getenv("HUB_ADDR")
	if hubAddr == "" {
		hubAddr = "localhost:9000"
	}

	// Prompt is required - either from args or stdin
	var prompt string
	if len(os.Args) > 1 {
		prompt = strings.Join(os.Args[1:], " ")
	} else {
		// Read from stdin if no args provided
		fmt.Print("Enter your medical question: ")
		scanner := bufio.NewScanner(os.Stdin)
		if scanner.Scan() {
			prompt = strings.TrimSpace(scanner.Text())
		}
	}

	if prompt == "" {
		log.Fatal("No prompt provided")
	}

	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║            CONSILIUM CLIENT - Medical Deliberation         ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Printf("\nConnecting to hub at %s...\n", hubAddr)

	// Connect to hub
	conn, err := net.Dial("tcp", hubAddr)
	if err != nil {
		log.Fatalf("Failed to connect to hub: %v", err)
	}
	defer conn.Close()

	encoder := json.NewEncoder(conn)
	decoder := bufio.NewScanner(conn)

	// Register as client
	if err := encoder.Encode(protocol.ClientRegisterMsg{
		Type: protocol.MsgTypeClientRegister,
	}); err != nil {
		log.Fatalf("Failed to register: %v", err)
	}

	// Read registration response
	if !decoder.Scan() {
		log.Fatal("Failed to read registration response")
	}
	var ack protocol.AckMsg
	if err := json.Unmarshal(decoder.Bytes(), &ack); err != nil {
		log.Fatalf("Failed to parse response: %v", err)
	}
	if !ack.Registered {
		log.Fatalf("Registration failed: %s", ack.Message)
	}
	fmt.Printf("Registered as %s\n", ack.ClientID)

	// Submit the prompt
	submitPrompt(encoder, prompt)

	// Read responses until deliberation ends
	for decoder.Scan() {
		done := handleMessage(decoder.Bytes())
		if done {
			break
		}
	}
	if err := decoder.Err(); err != nil && err != io.EOF {
		log.Printf("Connection error: %v", err)
	}
}

func submitPrompt(encoder *json.Encoder, prompt string) {
	// Parse optional config from environment
	threshold := 0.85
	if t := os.Getenv("AGREEMENT_THRESHOLD"); t != "" {
		if parsed, err := strconv.ParseFloat(t, 64); err == nil {
			threshold = parsed
		}
	}

	maxCycles := 10
	if m := os.Getenv("MAX_CYCLES"); m != "" {
		if parsed, err := strconv.Atoi(m); err == nil {
			maxCycles = parsed
		}
	}

	enableVerification := false
	if v := os.Getenv("ENABLE_VERIFICATION"); v != "" {
		enableVerification = v == "1" || v == "true" || v == "yes"
	}

	msg := protocol.SubmitPromptMsg{
		Type:               protocol.MsgTypeSubmitPrompt,
		Prompt:             prompt,
		AgreementThreshold: threshold,
		MaxCycles:          maxCycles,
		EnableVerification: enableVerification,
	}

	fmt.Printf("\nPrompt: %s\n", prompt)
	fmt.Println("─────────────────────────────────────────────────────────────")
	fmt.Println("Waiting for consensus from LLM workers...")

	if err := encoder.Encode(msg); err != nil {
		log.Fatalf("Failed to submit prompt: %v", err)
	}
}

// handleMessage processes a message and returns true if deliberation is complete
func handleMessage(data []byte) bool {
	msgType, err := protocol.ParseMessageType(data)
	if err != nil {
		return false
	}

	switch msgType {
	case protocol.MsgTypeDeliberationStart:
		var msg protocol.DeliberationStartMsg
		if json.Unmarshal(data, &msg) == nil {
			fmt.Printf("\n🔬 Deliberation started with %d models\n", len(msg.Models))
		}

	case protocol.MsgTypeCycleStart:
		var msg protocol.CycleStartMsg
		if json.Unmarshal(data, &msg) == nil {
			fmt.Printf("   Cycle %d/%d...\n", msg.CycleNum, msg.MaxCycles)
		}

	case protocol.MsgTypeCycleEnd:
		var msg protocol.CycleEndMsg
		if json.Unmarshal(data, &msg) == nil {
			status := "deliberating"
			if msg.ConsensusReached {
				status = "consensus reached"
			}
			fmt.Printf("   Cycle %d: %.0f%% agreement (%s)\n",
				msg.CycleNum, msg.WeightedAgreement, status)
		}

	case protocol.MsgTypeVerificationStart:
		fmt.Println("   Verifying consensus...")

	case protocol.MsgTypeDeliberationEnd:
		var msg protocol.DeliberationEndMsg
		if json.Unmarshal(data, &msg) == nil {
			fmt.Println("\n════════════════════════════════════════════════════════════")
			if msg.Result.Agreed {
				fmt.Printf("✓ CONSENSUS REACHED (%.0f%% agreement)\n\n", msg.Result.WeightedAgreement)
			} else {
				fmt.Printf("✗ NO CONSENSUS after %d cycles (%.0f%% agreement)\n\n",
					msg.Result.FinalCycle, msg.Result.WeightedAgreement)
			}

			// Show the consensus answer (hub sends it in ConsensusAnswer field)
			fmt.Println("ANSWER:")
			fmt.Println("────────────────────────────────────────────────────────────")
			if msg.Result.ConsensusAnswer != "" {
				fmt.Printf("%s\n", msg.Result.ConsensusAnswer)
			} else {
				fmt.Println("(No consensus answer available)")
			}
			fmt.Println("════════════════════════════════════════════════════════════")
		}
		return true // Done!

	case protocol.MsgTypeError:
		var msg protocol.ErrorMsg
		if json.Unmarshal(data, &msg) == nil {
			fmt.Printf("\n❌ Error: %s\n", msg.Message)
		}
		return true // Exit on error
	}

	return false
}
