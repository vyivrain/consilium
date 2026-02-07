package deliberation

import "consilium/internal/protocol"

// CalculateAgreement computes weighted and simple agreement percentages
func CalculateAgreement(responses []protocol.CycleResult) (weighted float64, simple float64) {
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

// CalculateVerification computes verification results from cycle results
func CalculateVerification(responses []protocol.CycleResult) (verified bool, verifiedPct float64, weightedPct float64, issues []string) {
	if len(responses) == 0 {
		return false, 0, 0, nil
	}

	verifiedCount := 0
	totalConfidence := 0
	weightedVerified := 0

	for _, r := range responses {
		totalConfidence += r.Confidence
		if r.Response.Verified {
			verifiedCount++
			weightedVerified += r.Confidence
		}
		if r.Response.Issues != nil && *r.Response.Issues != "" && *r.Response.Issues != "null" {
			issues = append(issues, "["+r.Model+"] "+*r.Response.Issues)
		}
	}

	verifiedPct = float64(verifiedCount) / float64(len(responses)) * 100
	if totalConfidence > 0 {
		weightedPct = float64(weightedVerified) / float64(totalConfidence) * 100
	}

	verified = weightedPct >= 85

	return verified, verifiedPct, weightedPct, issues
}

// CheckConsensus determines if consensus threshold is met
func CheckConsensus(responses []protocol.CycleResult, threshold float64) bool {
	weighted, _ := CalculateAgreement(responses)
	return weighted >= threshold*100
}

// ExtractConsensusAnswer returns a single consensus answer from agreeing models
// It selects the conclusion from the highest-confidence agreeing model
func ExtractConsensusAnswer(responses []protocol.CycleResult) string {
	if len(responses) == 0 {
		return ""
	}

	var bestConclusion string
	bestConfidence := -1

	for _, r := range responses {
		if r.Agrees && r.Confidence > bestConfidence {
			bestConfidence = r.Confidence
			bestConclusion = r.Response.Conclusion
		}
	}

	// If no models agree, return the highest confidence conclusion anyway
	if bestConclusion == "" {
		for _, r := range responses {
			if r.Confidence > bestConfidence {
				bestConfidence = r.Confidence
				bestConclusion = r.Response.Conclusion
			}
		}
	}

	return bestConclusion
}
