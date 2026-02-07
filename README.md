# Consilium

A distributed LLM deliberation system that achieves consensus through multi-model collaboration. Consilium coordinates multiple AI models to deliberate on complex questions, particularly designed for medical and healthcare scenarios where diverse perspectives lead to better decisions.

## Architecture

Consilium consists of three main components:

```
┌─────────────────────────────────────────────────────────┐
│                         HUB                             │
│  (Orchestrator - coordinates deliberation cycles)       │
└────────────┬──────────────────────────────┬─────────────┘
             │                              │
    ┌────────▼────────┐           ┌────────▼────────┐
    │    WORKER 1     │           │    WORKER 2     │
    │  (Ollama Model) │    ...    │  (Ollama Model) │
    └─────────────────┘           └─────────────────┘
             │                              │
    ┌────────▼──────────────────────────────▼─────────┐
    │                   CLIENT                         │
    │  (Submits questions, receives consensus)         │
    └──────────────────────────────────────────────────┘
```

### Components

- **Hub** (`consilium-hub`): Central coordinator that manages deliberation sessions, tracks consensus, and orchestrates communication between workers and clients
- **Worker** (`consilium-worker`): Connects to an Ollama model instance and processes prompts during deliberation cycles
- **Client** (`consilium-client`): Submits questions and receives consensus answers from the deliberation process

## Prerequisites

- **Go 1.25.6+** - [Install Go](https://golang.org/doc/install)
- **Ollama** - [Install Ollama](https://ollama.ai/) for running local LLM models
- At least **2 different models** pulled in Ollama for meaningful deliberation

### Recommended Ollama Models

```bash
# Pull some models for deliberation
ollama pull llama3.2
ollama pull mistral
ollama pull qwen2.5
ollama pull gemma2
```

## Installation

1. Clone the repository:
```bash
git clone <repository-url>
cd consilium
```

2. Install dependencies:
```bash
go mod download
```

3. Build all components:
```bash
# Build hub
go build -o bin/consilium-hub ./cmd/consilium-hub

# Build worker
go build -o bin/consilium-worker ./cmd/consilium-worker

# Build client
go build -o bin/consilium-client ./cmd/consilium-client
```

## Quick Start

### 1. Start the Hub

The hub coordinates all deliberation activities. Start it first:

```bash
# Using default configuration
./bin/consilium-hub

# Or with custom configuration
HUB_ADDR=":9000" \
MIN_WORKERS=2 \
CYCLE_TIMEOUT="5m" \
DEFAULT_AGREEMENT_THRESHOLD="0.85" \
DEFAULT_MAX_CYCLES="10" \
./bin/consilium-hub
```

**Hub Configuration:**
- `HUB_ADDR` - Address to listen on (default: `:9000`)
- `MIN_WORKERS` - Minimum workers required to start deliberation (default: `2`)
- `CYCLE_TIMEOUT` - Max time per deliberation cycle (default: `5m`)
- `DEFAULT_AGREEMENT_THRESHOLD` - Consensus threshold 0-1 (default: `0.85`)
- `DEFAULT_MAX_CYCLES` - Maximum deliberation cycles (default: `10`)
- `DEFAULT_ENABLE_VERIFICATION` - Enable verification round (default: `false`)

### 2. Start Workers

Each worker connects to an Ollama model. Start at least 2 workers for deliberation:

**Terminal 2 - Worker 1:**
```bash
HUB_ADDR="localhost:9000" \
OLLAMA_URL="http://localhost:11434" \
MODEL_NAME="llama3.2" \
./bin/consilium-worker
```

**Terminal 3 - Worker 2:**
```bash
HUB_ADDR="localhost:9000" \
OLLAMA_URL="http://localhost:11434" \
MODEL_NAME="mistral" \
./bin/consilium-worker
```

**Terminal 4 - Worker 3 (optional):**
```bash
HUB_ADDR="localhost:9000" \
OLLAMA_URL="http://localhost:11434" \
MODEL_NAME="qwen2.5" \
./bin/consilium-worker
```

**Worker Configuration:**
- `HUB_ADDR` - Hub address to connect to (required)
- `OLLAMA_URL` - Ollama API endpoint (required, default: `http://localhost:11434`)
- `MODEL_NAME` - Model to use from Ollama (required)
- `WORKER_ID` - Custom worker identifier (optional, auto-generated if not set)
- `OLLAMA_AUTH_KEY` - Authentication key for Ollama API (optional)

### 3. Submit a Question

Use the client to submit questions for deliberation:

```bash
# Interactive mode
./bin/consilium-client

# Or pass question as argument
./bin/consilium-client "What are the symptoms of Type 2 diabetes?"

# With custom configuration
HUB_ADDR="localhost:9000" \
AGREEMENT_THRESHOLD="0.90" \
MAX_CYCLES="5" \
ENABLE_VERIFICATION="true" \
./bin/consilium-client "Should I take aspirin daily for heart health?"
```

**Client Configuration:**
- `HUB_ADDR` - Hub address to connect to (default: `localhost:9000`)
- `AGREEMENT_THRESHOLD` - Custom consensus threshold for this request (default: uses hub default)
- `MAX_CYCLES` - Maximum deliberation cycles for this request (default: uses hub default)
- `ENABLE_VERIFICATION` - Enable verification round (default: `false`)

## How It Works

1. **Client submits** a question to the hub
2. **Hub starts deliberation** with all available workers
3. **Workers process** the question through their models in parallel
4. **Hub analyzes** responses for agreement level
5. **Deliberation continues** for multiple cycles if consensus not reached
6. **Optional verification** round checks the consensus
7. **Final synthesis** produces a unified answer from the best model
8. **Client receives** the consensus result

### Consensus Mechanism

- **Weighted Agreement**: Takes into account model confidence levels
- **Simple Agreement**: Basic percentage of models that agree
- **Threshold**: Configurable (default 85%) - must be reached for consensus
- **Max Cycles**: Prevents infinite deliberation (default 10 cycles)

### Example Output

```
╔════════════════════════════════════════════════════════════╗
║            CONSILIUM CLIENT - Medical Deliberation         ║
╚════════════════════════════════════════════════════════════╝

Connecting to hub at localhost:9000...
Registered as client-abc123

Prompt: What are the symptoms of Type 2 diabetes?
─────────────────────────────────────────────────────────────
Waiting for consensus from LLM workers...

🔬 Deliberation started with 3 models
   Cycle 1/10...
   Cycle 1: 67% agreement (deliberating)
   Cycle 2/10...
   Cycle 2: 89% agreement (consensus reached)

════════════════════════════════════════════════════════════
✓ CONSENSUS REACHED (89% agreement)

ANSWER:
────────────────────────────────────────────────────────────
Common symptoms of Type 2 diabetes include:
- Increased hunger
- Unintended weight loss
- Fatigue and weakness
- Blurred vision
- Slow-healing sores or frequent infections
- Tingling or numbness in hands or feet

Many people with Type 2 diabetes have no symptoms initially...
════════════════════════════════════════════════════════════
```

## Connecting Multiple Ollama Instances

You can connect workers to different Ollama instances (e.g., remote servers, different machines):

```bash
# Worker on Machine 1 - Local Ollama
HUB_ADDR="hub-server.local:9000" \
OLLAMA_URL="http://localhost:11434" \
MODEL_NAME="llama3.2" \
./bin/consilium-worker

# Worker on Machine 2 - Remote Ollama
HUB_ADDR="hub-server.local:9000" \
OLLAMA_URL="http://ollama-server.company.com:11434" \
MODEL_NAME="mistral" \
OLLAMA_AUTH_KEY="your-api-key" \
./bin/consilium-worker
```

## Advanced Configuration

### Running with Docker (Future)

```bash
# Start hub
docker run -p 9000:9000 consilium-hub

# Start workers
docker run -e HUB_ADDR="host.docker.internal:9000" \
           -e OLLAMA_URL="http://host.docker.internal:11434" \
           -e MODEL_NAME="llama3.2" \
           consilium-worker
```

### Production Deployment

For production use:
1. Run hub on a reliable server with good network connectivity
2. Distribute workers across multiple machines for redundancy
3. Use different model types for diverse perspectives
4. Monitor hub logs for deliberation metrics
5. Adjust `CYCLE_TIMEOUT` based on your models' response times
6. Set appropriate `MIN_WORKERS` for your quality requirements

## Development

### Project Structure

```
consilium/
├── cmd/
│   ├── consilium-hub/      # Hub entry point
│   ├── consilium-worker/   # Worker entry point
│   └── consilium-client/   # Client entry point
├── internal/
│   ├── hub/               # Hub coordination logic
│   ├── worker/            # Worker processing logic
│   ├── protocol/          # Message protocol definitions
│   ├── deliberation/      # Consensus algorithms
│   └── server/            # Network server components
└── api/
    └── ollama/            # Ollama API client
```

### Running Tests

```bash
go test ./...
```


