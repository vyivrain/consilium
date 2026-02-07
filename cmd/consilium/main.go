package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"consilium/api/ollama"
	"consilium/internal/deliberation"
	"consilium/internal/server"
)

const userPrompt = `The patient has clear lungs, but he coughs. Temperature is ok. What would be the recommended treatment?`

func main() {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		log.Fatal("OLLAMA_URL environment variable is required")
	}

	modelsEnv := os.Getenv("OLLAMA_MODELS")
	if modelsEnv == "" {
		log.Fatal("OLLAMA_MODELS environment variable is required (comma-separated list)")
	}

	models := strings.Split(modelsEnv, ",")
	for i := range models {
		models[i] = strings.TrimSpace(models[i])
	}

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

	maxTokens := 0 // 0 = unlimited
	if t := os.Getenv("MAX_TOKENS"); t != "" {
		if parsed, err := strconv.Atoi(t); err == nil {
			maxTokens = parsed
		}
	}

	enableVerification := false
	if v := os.Getenv("ENABLE_VERIFICATION"); v != "" {
		enableVerification = v == "1" || v == "true" || v == "yes"
	}

	streamPort := os.Getenv("STREAM_PORT")
	streamHost := os.Getenv("STREAM_HOST")
	if streamHost == "" {
		streamHost = "0.0.0.0"
	}

	ollamaAuthKey := os.Getenv("OLLAMA_AUTH_KEY")

	client := ollama.NewClient(ollamaURL, ollamaAuthKey)

	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║              CONSILIUM - Medical Deliberation              ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Printf("\nOllama URL: %s\n", ollamaURL)
	if ollamaAuthKey != "" {
		fmt.Printf("Auth key:   %s\n", "****"+ollamaAuthKey[max(0, len(ollamaAuthKey)-4):])
	}
	fmt.Printf("Models: %v\n", models)
	fmt.Printf("Agreement threshold: %.0f%%\n", threshold*100)
	fmt.Printf("Max cycles: %d\n", maxCycles)
	if maxTokens > 0 {
		fmt.Printf("Max tokens: %d\n", maxTokens)
	} else {
		fmt.Printf("Max tokens: unlimited\n")
	}
	fmt.Printf("Verification: %v\n", enableVerification)
	if streamPort != "" {
		fmt.Printf("Stream server: %s:%s\n", streamHost, streamPort)
	}
	fmt.Printf("\nUser prompt: %s\n", userPrompt)
	fmt.Println(strings.Repeat("─", 60))

	// Setup streaming server if STREAM_PORT is set
	var hub *server.Hub
	var srv *server.Server
	if streamPort != "" {
		hub = server.NewHub(models)
		go hub.Run()
		srv = server.NewServer(streamHost+":"+streamPort, hub)
		if err := srv.Start(); err != nil {
			log.Fatalf("Failed to start stream server: %v", err)
		}
		fmt.Printf("Stream server listening on %s:%s\n", streamHost, streamPort)

		// Setup graceful shutdown
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigCh
			fmt.Println("\nShutting down stream server...")
			srv.Stop()
			os.Exit(0)
		}()
	}

	cfg := deliberation.Config{
		AgreementThreshold: threshold,
		MaxCycles:          maxCycles,
		MaxTokens:          maxTokens,
		EnableVerification: enableVerification,
	}

	// Track which models have printed their header this cycle
	var printedHeaders sync.Map

	// Create callback that prints locally only (no broadcast to clients)
	// Clients will only receive the final consensus result
	// Model name only appears at the top, not with each chunk
	callback := func(model, content string, cycle int) {
		// Print model header only once per model per cycle
		key := fmt.Sprintf("%s-%d", model, cycle)
		if _, loaded := printedHeaders.LoadOrStore(key, true); !loaded {
			fmt.Printf("\n[%s]\n", model)
		}
		fmt.Print(content)
		// NOTE: We don't broadcast chunks to hub anymore
		// Client only receives final consensus answer
	}

	result := deliberation.Run(client, models, userPrompt, cfg, callback)

	// Broadcast final consensus to connected clients (if hub is running)
	if hub != nil {
		// Build consensus conclusion from agreeing models
		var consensusConclusion string
		for _, r := range result.Responses {
			if r.Agrees && r.Confidence >= 80 {
				consensusConclusion = r.Response.Conclusion
				break
			}
		}
		// Fallback to highest confidence response
		if consensusConclusion == "" && len(result.Responses) > 0 {
			highestConf := result.Responses[0]
			for _, r := range result.Responses {
				if r.Confidence > highestConf.Confidence {
					highestConf = r
				}
			}
			consensusConclusion = highestConf.Response.Conclusion
		}

		hub.Broadcast(server.ServerMessage{
			Type:       server.MsgTypeConsensus,
			Content:    consensusConclusion,
			Agreed:     result.Agreed,
			Cycle:      result.FinalCycle,
			Agreement:  result.WeightedAgreement,
			Confidence: int(result.WeightedAgreement),
		})
	}

	fmt.Println("\n" + strings.Repeat("═", 60))
	if result.Agreed {
		fmt.Printf("✓ CONSENSUS REACHED in cycle %d\n", result.FinalCycle)
	} else {
		fmt.Printf("✗ NO CONSENSUS after %d cycles\n", result.FinalCycle)
	}
	fmt.Printf("  Weighted agreement: %.1f%%\n", result.WeightedAgreement)
	fmt.Printf("  Simple agreement:   %.1f%%\n", result.AgreementPct)

	fmt.Println("\n" + strings.Repeat("─", 60))
	fmt.Println("FINAL RESPONSES:")
	for _, r := range result.Responses {
		status := "✗ disagrees"
		if r.Agrees {
			status = "✓ agrees"
		}
		parseStatus := ""
		if r.ParseError {
			parseStatus = " [parse error]"
		}
		fmt.Printf("\n┌─ %s (%s, confidence: %d%%)%s\n", r.Model, status, r.Confidence, parseStatus)
		fmt.Printf("│ Reasoning:  %s\n", r.Response.Reasoning)
		fmt.Printf("│ Conclusion: %s\n", r.Response.Conclusion)
		if r.Response.NeedsInfo != nil && *r.Response.NeedsInfo != "" {
			fmt.Printf("│ Needs info: %s\n", *r.Response.NeedsInfo)
		}
		fmt.Println("└" + strings.Repeat("─", 59))
	}

	// Display verification results if enabled
	if result.Verification != nil {
		fmt.Println("\n" + strings.Repeat("═", 60))
		if result.Verification.Verified {
			fmt.Println("✓ VERIFICATION PASSED")
		} else {
			fmt.Println("⚠ VERIFICATION FAILED")
		}
		fmt.Printf("  Weighted verified: %.1f%%\n", result.Verification.WeightedVerified)
		fmt.Printf("  Simple verified:   %.1f%%\n", result.Verification.VerifiedPct)

		if len(result.Verification.Issues) > 0 {
			fmt.Println("\n⚠ ISSUES RAISED:")
			for _, issue := range result.Verification.Issues {
				fmt.Printf("  • %s\n", issue)
			}
		}

		fmt.Println("\n" + strings.Repeat("─", 60))
		fmt.Println("VERIFICATION RESPONSES:")
		for _, r := range result.Verification.VerificationResponses {
			status := "✗ not verified"
			if r.Response.Verified {
				status = "✓ verified"
			}
			parseStatus := ""
			if r.ParseError {
				parseStatus = " [parse error]"
			}
			fmt.Printf("\n┌─ %s (%s, confidence: %d%%)%s\n", r.Model, status, r.Confidence, parseStatus)
			fmt.Printf("│ Analysis:   %s\n", r.Response.Reasoning)
			fmt.Printf("│ Conclusion: %s\n", r.Response.Conclusion)
			if r.Response.Issues != nil && *r.Response.Issues != "" && *r.Response.Issues != "null" {
				fmt.Printf("│ Issues:     %s\n", *r.Response.Issues)
			}
			fmt.Println("└" + strings.Repeat("─", 59))
		}
	}

	// Cleanup stream server
	if srv != nil {
		srv.Stop()
	}
}
