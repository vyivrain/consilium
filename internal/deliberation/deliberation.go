package deliberation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"consilium/api/ollama"
)

const systemPrompt = `You're a medical consultation assistant participating in a collaborative diagnosis.

TASK: Analyze the patient's symptoms and provide treatment recommendations.

RESPONSE FORMAT: You MUST respond with valid JSON only, no other text:
{
  "confidence": <0-100>,
  "reasoning": "<your step-by-step analysis>",
  "conclusion": "<your final recommendation with pros/cons>",
  "needs_info": "<optional: what additional info you need, or null>",
  "agrees": <true if you agree with consensus, false otherwise>
}

COLLABORATION RULES:
- You will see other assistants' opinions after the first round
- Set "agrees": true and confidence 90+ if you fully agree with the emerging consensus
- Set "agrees": false if you disagree or have refinements
- Stay focused on the medical question - do not go off-topic
- Be concise but thorough in your reasoning

Remember: Your goal is to reach a medically sound consensus with other assistants.`

const verificationPrompt = `You're a medical consultation assistant performing a FINAL VERIFICATION of a consensus diagnosis.

TASK: Critically review the proposed consensus and verify it is medically sound.

RESPONSE FORMAT: You MUST respond with valid JSON only, no other text:
{
  "confidence": <0-100>,
  "reasoning": "<your critical analysis of the consensus>",
  "conclusion": "<your verification: is this safe and appropriate?>",
  "issues": "<any concerns, risks, or issues found - or null if none>",
  "verified": <true if you verify this consensus is safe and sound, false if you have concerns>
}

VERIFICATION CHECKLIST:
- Is the diagnosis medically plausible given the symptoms?
- Are the recommended treatments appropriate and safe?
- Are there any dangerous interactions or contraindications missed?
- Are there any red flags or serious conditions that should be ruled out?
- Is the advice safe for a general patient population?

Be CRITICAL. It's better to flag a potential issue than to miss something dangerous.`

const defaultConfidence = 50

type Config struct {
	AgreementThreshold float64
	MaxCycles          int
	MaxTokens          int
	EnableVerification bool
}

type ModelResponse struct {
	Confidence int     `json:"confidence"`
	Reasoning  string  `json:"reasoning"`
	Conclusion string  `json:"conclusion"`
	NeedsInfo  *string `json:"needs_info,omitempty"`
	Agrees     bool    `json:"agrees"`
	// Verification fields
	Issues   *string `json:"issues,omitempty"`
	Verified bool    `json:"verified,omitempty"`
}

type CycleResult struct {
	Model      string
	Response   ModelResponse
	RawText    string
	Agrees     bool
	Confidence int
	ParseError bool
}

type VerificationResult struct {
	Verified              bool
	VerificationResponses []CycleResult
	VerifiedPct           float64
	WeightedVerified      float64
	Issues                []string
}

type DeliberationResult struct {
	Agreed            bool
	FinalCycle        int
	Responses         []CycleResult
	AgreementPct      float64
	WeightedAgreement float64
	Verification      *VerificationResult
}

func Run(client *ollama.Client, models []string, userPrompt string, cfg Config, onStream func(model string, content string, cycle int)) DeliberationResult {
	var previousResponses []CycleResult

	for cycle := 1; cycle <= cfg.MaxCycles; cycle++ {
		fmt.Printf("\n=== CYCLE %d/%d ===\n", cycle, cfg.MaxCycles)

		cyclePrompt := buildCyclePrompt(userPrompt, previousResponses, cycle)
		currentResponses := runCycle(client, models, cyclePrompt, cfg.MaxTokens, onStream, cycle)

		weightedAgreement, simpleAgreementPct := calculateAgreement(currentResponses)

		fmt.Printf("\n--- Cycle %d: %.1f%% weighted agreement (%.1f%% simple) ---\n",
			cycle, weightedAgreement, simpleAgreementPct)

		if weightedAgreement >= cfg.AgreementThreshold*100 {
			result := DeliberationResult{
				Agreed:            true,
				FinalCycle:        cycle,
				Responses:         currentResponses,
				AgreementPct:      simpleAgreementPct,
				WeightedAgreement: weightedAgreement,
			}

			if cfg.EnableVerification {
				result.Verification = runVerification(client, models, userPrompt, currentResponses, cfg.MaxTokens, onStream, cycle)
			}

			return result
		}

		previousResponses = currentResponses
	}

	weightedAgreement, simpleAgreementPct := calculateAgreement(previousResponses)
	return DeliberationResult{
		Agreed:            false,
		FinalCycle:        cfg.MaxCycles,
		Responses:         previousResponses,
		AgreementPct:      simpleAgreementPct,
		WeightedAgreement: weightedAgreement,
	}
}

func calculateAgreement(responses []CycleResult) (weighted float64, simple float64) {
	if len(responses) == 0 {
		return 0, 0
	}

	totalConfidence := 0
	weightedAgrees := 0
	simpleAgrees := 0

	for _, r := range responses {
		totalConfidence += r.Confidence
		if r.Agrees {
			simpleAgrees++
			weightedAgrees += r.Confidence
		}
	}

	simple = float64(simpleAgrees) / float64(len(responses)) * 100

	if totalConfidence > 0 {
		weighted = float64(weightedAgrees) / float64(totalConfidence) * 100
	}

	return weighted, simple
}

func buildCyclePrompt(userPrompt string, previousResponses []CycleResult, cycle int) string {
	var sb strings.Builder

	sb.WriteString("PATIENT CASE:\n")
	sb.WriteString(userPrompt)
	sb.WriteString("\n\n")

	if cycle == 1 {
		sb.WriteString("This is the FIRST round. Provide your initial analysis in the required JSON format.")
	} else {
		sb.WriteString(fmt.Sprintf("This is round %d. Here are the other assistants' responses from the previous round:\n\n", cycle))
		for _, r := range previousResponses {
			sb.WriteString(fmt.Sprintf("--- %s (confidence: %d%%) ---\n", r.Model, r.Confidence))
			sb.WriteString(fmt.Sprintf("Reasoning: %s\n", r.Response.Reasoning))
			sb.WriteString(fmt.Sprintf("Conclusion: %s\n", r.Response.Conclusion))
			if r.Response.NeedsInfo != nil && *r.Response.NeedsInfo != "" {
				sb.WriteString(fmt.Sprintf("Needs info: %s\n", *r.Response.NeedsInfo))
			}
			sb.WriteString("\n")
		}
		sb.WriteString("Review the above responses. Set 'agrees': true if you agree with the consensus.\n")
		sb.WriteString("Respond with the required JSON format.")
	}

	return sb.String()
}

func runCycle(client *ollama.Client, models []string, prompt string, maxTokens int, onStream func(model string, content string, cycle int), cycle int) []CycleResult {
	results := make([]CycleResult, len(models))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, model := range models {
		wg.Add(1)
		go func(idx int, modelName string) {
			defer wg.Done()

			var rawResponse strings.Builder

			err := client.ChatStream(modelName, systemPrompt, prompt, maxTokens, func(content string) {
				rawResponse.WriteString(content)
				if onStream != nil {
					onStream(modelName, content, cycle)
				}
			})

			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				results[idx] = CycleResult{
					Model:      modelName,
					RawText:    fmt.Sprintf("Error: %v", err),
					Agrees:     false,
					Confidence: 0,
					ParseError: true,
				}
				return
			}

			rawText := rawResponse.String()
			parsed, parseErr := parseModelResponse(rawText)

			results[idx] = CycleResult{
				Model:      modelName,
				Response:   parsed,
				RawText:    rawText,
				Agrees:     parsed.Agrees,
				Confidence: parsed.Confidence,
				ParseError: parseErr != nil,
			}
		}(i, model)
	}

	wg.Wait()
	return results
}

func parseModelResponse(raw string) (ModelResponse, error) {
	raw = strings.TrimSpace(raw)

	// Try direct JSON parse
	var resp ModelResponse
	if err := json.Unmarshal([]byte(raw), &resp); err == nil {
		resp.Confidence = clampConfidence(resp.Confidence)
		return resp, nil
	}

	// Try to extract JSON from markdown code blocks
	jsonRegex := regexp.MustCompile("(?s)```(?:json)?\\s*(.+?)\\s*```")
	if matches := jsonRegex.FindStringSubmatch(raw); len(matches) > 1 {
		if err := json.Unmarshal([]byte(matches[1]), &resp); err == nil {
			resp.Confidence = clampConfidence(resp.Confidence)
			return resp, nil
		}
	}

	// Try to find any JSON object in the text
	jsonObjRegex := regexp.MustCompile(`(?s)\{.+\}`)
	if match := jsonObjRegex.FindString(raw); match != "" {
		if err := json.Unmarshal([]byte(match), &resp); err == nil {
			resp.Confidence = clampConfidence(resp.Confidence)
			return resp, nil
		}
	}

	// Fallback: create response from raw text
	return ModelResponse{
		Confidence: defaultConfidence,
		Reasoning:  "Failed to parse structured response",
		Conclusion: raw,
		Agrees:     strings.Contains(strings.ToLower(raw), "agree"),
	}, fmt.Errorf("failed to parse JSON response")
}

func clampConfidence(c int) int {
	if c < 0 {
		return 0
	}
	if c > 100 {
		return 100
	}
	return c
}

func runVerification(client *ollama.Client, models []string, userPrompt string, consensusResponses []CycleResult, maxTokens int, onStream func(model string, content string, cycle int), cycle int) *VerificationResult {
	fmt.Printf("\n=== VERIFICATION ROUND ===\n")

	verifyPrompt := buildVerificationCyclePrompt(userPrompt, consensusResponses)
	verifyResponses := runVerificationCycle(client, models, verifyPrompt, maxTokens, onStream, cycle)

	verifiedCount := 0
	totalConfidence := 0
	weightedVerified := 0
	var issues []string

	for _, r := range verifyResponses {
		totalConfidence += r.Confidence
		if r.Response.Verified {
			verifiedCount++
			weightedVerified += r.Confidence
		}
		if r.Response.Issues != nil && *r.Response.Issues != "" && *r.Response.Issues != "null" {
			issues = append(issues, fmt.Sprintf("[%s] %s", r.Model, *r.Response.Issues))
		}
	}

	verifiedPct := float64(verifiedCount) / float64(len(models)) * 100
	weightedPct := float64(0)
	if totalConfidence > 0 {
		weightedPct = float64(weightedVerified) / float64(totalConfidence) * 100
	}

	fmt.Printf("\n--- Verification: %.1f%% verified (%.1f%% weighted) ---\n", verifiedPct, weightedPct)

	return &VerificationResult{
		Verified:              weightedPct >= 85,
		VerificationResponses: verifyResponses,
		VerifiedPct:           verifiedPct,
		WeightedVerified:      weightedPct,
		Issues:                issues,
	}
}

func buildVerificationCyclePrompt(userPrompt string, consensusResponses []CycleResult) string {
	var sb strings.Builder

	sb.WriteString("ORIGINAL PATIENT CASE:\n")
	sb.WriteString(userPrompt)
	sb.WriteString("\n\n")

	sb.WriteString("PROPOSED CONSENSUS FROM DELIBERATION:\n\n")
	for _, r := range consensusResponses {
		if r.Agrees {
			sb.WriteString(fmt.Sprintf("--- %s (confidence: %d%%, AGREED) ---\n", r.Model, r.Confidence))
		} else {
			sb.WriteString(fmt.Sprintf("--- %s (confidence: %d%%, dissented) ---\n", r.Model, r.Confidence))
		}
		sb.WriteString(fmt.Sprintf("Reasoning: %s\n", r.Response.Reasoning))
		sb.WriteString(fmt.Sprintf("Conclusion: %s\n\n", r.Response.Conclusion))
	}

	sb.WriteString("YOUR TASK: Critically verify this consensus. Check for safety issues, missed diagnoses, contraindications, or any concerns.\n")
	sb.WriteString("Respond with the required JSON format including 'verified' (true/false) and 'issues' fields.")

	return sb.String()
}

func runVerificationCycle(client *ollama.Client, models []string, prompt string, maxTokens int, onStream func(model string, content string, cycle int), cycle int) []CycleResult {
	results := make([]CycleResult, len(models))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, model := range models {
		wg.Add(1)
		go func(idx int, modelName string) {
			defer wg.Done()

			var rawResponse strings.Builder

			err := client.ChatStream(modelName, verificationPrompt, prompt, maxTokens, func(content string) {
				rawResponse.WriteString(content)
				if onStream != nil {
					onStream(modelName, content, cycle)
				}
			})

			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				results[idx] = CycleResult{
					Model:      modelName,
					RawText:    fmt.Sprintf("Error: %v", err),
					Agrees:     false,
					Confidence: 0,
					ParseError: true,
				}
				return
			}

			rawText := rawResponse.String()
			parsed, parseErr := parseModelResponse(rawText)

			results[idx] = CycleResult{
				Model:      modelName,
				Response:   parsed,
				RawText:    rawText,
				Agrees:     parsed.Verified,
				Confidence: parsed.Confidence,
				ParseError: parseErr != nil,
			}
		}(i, model)
	}

	wg.Wait()
	return results
}
