package contextengine

import (
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const approxCharsPerToken = 3.5

// Estimator tracks approx token counts with a per-session correction ratio.
type Estimator struct {
	ratio float64
}

// NewEstimator returns an estimator with ratio 1.
func NewEstimator() *Estimator {
	return &Estimator{ratio: 1}
}

// ApproxTokens estimates tokens from text length.
func ApproxTokens(text string) int {
	if text == "" {
		return 0
	}
	n := float64(len(text)) / approxCharsPerToken
	if n < 1 {
		return 1
	}
	return int(n)
}

// tokenSide is the side, in pixels, of the square that models count as about one token of
// a picture.
const tokenSide = 28

func imageTokens(images []provider.Image) int {
	total := 0
	for _, image := range images {
		total += ((image.Width + tokenSide - 1) / tokenSide) * ((image.Height + tokenSide - 1) / tokenSide)
	}
	return total
}

// EstimateMessages sums message content and pictures with the current ratio.
func (e *Estimator) EstimateMessages(msgs []provider.Message) int {
	if e == nil {
		e = NewEstimator()
	}
	total := 0
	for _, m := range msgs {
		total += ApproxTokens(m.Content) + imageTokens(m.Images)
		for _, tc := range m.ToolCalls {
			total += ApproxTokens(string(tc.Arguments))
		}
	}
	return int(float64(total) * e.ratio)
}

// ObserveUsage sets ratio from provider-reported prompt tokens vs estimate.
func (e *Estimator) ObserveUsage(reportedPromptTokens int, estimated int) {
	if e == nil || estimated <= 0 || reportedPromptTokens <= 0 {
		return
	}
	e.ratio = float64(reportedPromptTokens) / float64(estimated)
}
