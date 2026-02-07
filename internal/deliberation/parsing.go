package deliberation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"consilium/internal/protocol"
)

// fallbackConfidence is used when parsing fails
const fallbackConfidence = 50

// ParseModelResponse parses a raw model response into a structured ModelResponse
func ParseModelResponse(raw string) (protocol.ModelResponse, error) {
	raw = strings.TrimSpace(raw)

	var resp protocol.ModelResponse

	// Try direct JSON parse
	if err := json.Unmarshal([]byte(raw), &resp); err == nil {
		resp.Confidence = ClampConfidence(resp.Confidence)
		return resp, nil
	}

	// Try to extract JSON from markdown code blocks
	jsonRegex := regexp.MustCompile("(?s)```(?:json)?\\s*(.+?)\\s*```")
	if matches := jsonRegex.FindStringSubmatch(raw); len(matches) > 1 {
		if err := json.Unmarshal([]byte(matches[1]), &resp); err == nil {
			resp.Confidence = ClampConfidence(resp.Confidence)
			return resp, nil
		}
	}

	// Try to find any JSON object in the text
	jsonObjRegex := regexp.MustCompile(`(?s)\{.+\}`)
	if match := jsonObjRegex.FindString(raw); match != "" {
		if err := json.Unmarshal([]byte(match), &resp); err == nil {
			resp.Confidence = ClampConfidence(resp.Confidence)
			return resp, nil
		}
	}

	// Fallback: create response from raw text
	return protocol.ModelResponse{
		Confidence: fallbackConfidence,
		Reasoning:  "Failed to parse structured response",
		Conclusion: raw,
		Agrees:     strings.Contains(strings.ToLower(raw), "agree"),
	}, fmt.Errorf("failed to parse JSON response")
}

// ClampConfidence ensures confidence is within 0-100 range
func ClampConfidence(c int) int {
	if c < 0 {
		return 0
	}
	if c > 100 {
		return 100
	}
	return c
}

// BuildCycleResult creates a CycleResult from raw response text
func BuildCycleResult(model string, rawText string) protocol.CycleResult {
	parsed, parseErr := ParseModelResponse(rawText)

	return protocol.CycleResult{
		Model:      model,
		Response:   parsed,
		RawText:    rawText,
		Agrees:     parsed.Agrees,
		Confidence: parsed.Confidence,
		ParseError: parseErr != nil,
	}
}

// BuildVerificationCycleResult creates a CycleResult for verification (uses Verified instead of Agrees)
func BuildVerificationCycleResult(model string, rawText string) protocol.CycleResult {
	parsed, parseErr := ParseModelResponse(rawText)

	return protocol.CycleResult{
		Model:      model,
		Response:   parsed,
		RawText:    rawText,
		Agrees:     parsed.Verified, // Use Verified for agreement in verification
		Confidence: parsed.Confidence,
		ParseError: parseErr != nil,
	}
}

// BuildErrorCycleResult creates a CycleResult for errors
func BuildErrorCycleResult(model string, err error) protocol.CycleResult {
	return protocol.CycleResult{
		Model:      model,
		RawText:    fmt.Sprintf("Error: %v", err),
		Agrees:     false,
		Confidence: 0,
		ParseError: true,
	}
}
