package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"consilium/internal/hub"
)

func main() {
	cfg := hub.DefaultConfig()

	// Parse environment variables
	if addr := os.Getenv("HUB_ADDR"); addr != "" {
		cfg.Addr = addr
	}

	if minWorkers := os.Getenv("MIN_WORKERS"); minWorkers != "" {
		if n, err := strconv.Atoi(minWorkers); err == nil {
			cfg.MinWorkers = n
		}
	}

	if timeout := os.Getenv("CYCLE_TIMEOUT"); timeout != "" {
		if d, err := time.ParseDuration(timeout); err == nil {
			cfg.CycleTimeout = d
		}
	}

	if threshold := os.Getenv("DEFAULT_AGREEMENT_THRESHOLD"); threshold != "" {
		if t, err := strconv.ParseFloat(threshold, 64); err == nil {
			cfg.AgreementThreshold = t
		}
	}

	if maxCycles := os.Getenv("DEFAULT_MAX_CYCLES"); maxCycles != "" {
		if n, err := strconv.Atoi(maxCycles); err == nil {
			cfg.MaxCycles = n
		}
	}

	if verify := os.Getenv("DEFAULT_ENABLE_VERIFICATION"); verify != "" {
		cfg.EnableVerification = verify == "1" || verify == "true" || verify == "yes"
	}

	// Print configuration
	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║              CONSILIUM HUB - Medical Deliberation          ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Printf("\nConfiguration:\n")
	fmt.Printf("  Address:             %s\n", cfg.Addr)
	fmt.Printf("  Min workers:         %d\n", cfg.MinWorkers)
	fmt.Printf("  Cycle timeout:       %s\n", cfg.CycleTimeout)
	fmt.Printf("  Agreement threshold: %.0f%%\n", cfg.AgreementThreshold*100)
	fmt.Printf("  Max cycles:          %d\n", cfg.MaxCycles)
	fmt.Printf("  Verification:        %v\n", cfg.EnableVerification)
	fmt.Println()

	// Create and start hub
	h := hub.New(cfg)
	if err := h.Start(); err != nil {
		log.Fatalf("Failed to start hub: %v", err)
	}

	fmt.Printf("Hub listening on %s\n", cfg.Addr)
	fmt.Println("Waiting for workers and clients...")
	fmt.Println()

	// Wait for shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nShutting down...")
	if err := h.Stop(); err != nil {
		log.Fatalf("Failed to stop hub: %v", err)
	}
}
