package deliberation

import (
	"fmt"
	"strings"

	"consilium/internal/protocol"
)

// SystemPrompt is the system prompt for deliberation
const SystemPrompt = `You're a medical consultation assistant participating in a collaborative diagnosis.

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

// VerificationSystemPrompt is the system prompt for verification round
const VerificationSystemPrompt = `You're a medical consultation assistant performing a FINAL VERIFICATION of a consensus diagnosis.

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

// BuildCyclePrompt builds the user prompt for a deliberation cycle
func BuildCyclePrompt(userPrompt string, previousResponses []protocol.CycleResult, cycle int) string {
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

// SynthesisSystemPrompt is the system prompt for final answer synthesis
const SynthesisSystemPrompt = `You are a medical assistant synthesizing a final consensus answer.

Your task is to provide a SINGLE, CLEAR, ACTIONABLE response based on the consensus reached by multiple medical AI assistants.

RESPONSE FORMAT: Provide a plain text response (NOT JSON) that is:
- Concise and information-dense
- Structured with clear recommendations
- No pros/cons lists - just direct guidance
- Maximum useful information in minimum words

Do NOT include:
- Disclaimers about seeing a doctor (assumed)
- Hedging language
- Pros and cons
- Multiple options unless medically necessary

DO include:
- Primary recommendation
- Key reasoning (1-2 sentences)
- Specific actionable steps
- Any critical warnings if applicable`

// BuildSynthesisPrompt builds the prompt for final answer synthesis
func BuildSynthesisPrompt(userPrompt string, responses []protocol.CycleResult) string {
	var sb strings.Builder

	sb.WriteString("ORIGINAL QUESTION:\n")
	sb.WriteString(userPrompt)
	sb.WriteString("\n\n")

	sb.WriteString("CONSENSUS RESPONSES FROM DELIBERATION:\n\n")
	for _, r := range responses {
		sb.WriteString(fmt.Sprintf("--- %s (confidence: %d%%) ---\n", r.Model, r.Confidence))
		sb.WriteString(fmt.Sprintf("Reasoning: %s\n", r.Response.Reasoning))
		sb.WriteString(fmt.Sprintf("Conclusion: %s\n\n", r.Response.Conclusion))
	}

	sb.WriteString("Based on the above consensus, provide a SINGLE FINAL ANSWER that synthesizes all responses into a clear, concise, actionable recommendation.")

	return sb.String()
}

// BuildVerificationPrompt builds the user prompt for verification cycle
func BuildVerificationPrompt(userPrompt string, consensusResponses []protocol.CycleResult) string {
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
