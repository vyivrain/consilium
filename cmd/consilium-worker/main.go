package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"consilium/internal/worker"
)

func main() {
	cfg := worker.Config{
		HubAddr:       os.Getenv("HUB_ADDR"),
		OllamaURL:     os.Getenv("OLLAMA_URL"),
		OllamaAuthKey: os.Getenv("OLLAMA_AUTH_KEY"),
		ModelName:     os.Getenv("MODEL_NAME"),
		WorkerID:      os.Getenv("WORKER_ID"),
	}

	// Validate required config
	if cfg.HubAddr == "" {
		log.Fatal("HUB_ADDR environment variable is required")
	}
	if cfg.OllamaURL == "" {
		log.Fatal("OLLAMA_URL environment variable is required")
	}
	if cfg.ModelName == "" {
		log.Fatal("MODEL_NAME environment variable is required")
	}

	// Print configuration
	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║            CONSILIUM WORKER - Model Processor              ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Printf("\nConfiguration:\n")
	fmt.Printf("  Hub address:  %s\n", cfg.HubAddr)
	fmt.Printf("  Ollama URL:   %s\n", cfg.OllamaURL)
	fmt.Printf("  Model name:   %s\n", cfg.ModelName)
	if cfg.WorkerID != "" {
		fmt.Printf("  Worker ID:    %s\n", cfg.WorkerID)
	}
	if cfg.OllamaAuthKey != "" {
		fmt.Printf("  Auth key:     %s\n", "****" + cfg.OllamaAuthKey[max(0, len(cfg.OllamaAuthKey)-4):])
	}
	fmt.Println()

	// Create worker
	w := worker.New(cfg)

	// Connect to hub with retry
	var connected bool
	for i := 0; i < 5; i++ {
		if err := w.Connect(); err != nil {
			log.Printf("Failed to connect to hub (attempt %d/5): %v", i+1, err)
			time.Sleep(2 * time.Second)
			continue
		}
		connected = true
		break
	}

	if !connected {
		log.Fatal("Failed to connect to hub after 5 attempts")
	}

	fmt.Println("Connected to hub, waiting for prompts...")
	fmt.Println()

	// Handle shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// Run worker in background
	errCh := make(chan error, 1)
	go func() {
		errCh <- w.Run()
	}()

	// Wait for shutdown or error
	select {
	case <-sigCh:
		fmt.Println("\nShutting down...")
		w.Stop()
	case err := <-errCh:
		if err != nil {
			log.Printf("Worker error: %v", err)
		}
	}
}
