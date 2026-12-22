package relaycommon

import (
	"encoding/json"
	"math"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

const (
	// MaxRequestedOutputTokens is a safety bound for client supplied output
	// budgets. It protects the fixed-point billing math and the upstream from
	// absurd values without imposing a product-level truncation limit.
	MaxRequestedOutputTokens = 200_000
	// DefaultClaudeMaxTokens is used when a Claude model has no configured
	// MaxOutput. The Messages API requires max_tokens on every request.
	DefaultClaudeMaxTokens = 8192
	// DefaultEstimateTokens is the completion budget used by pre-flight cost
	// estimates when neither the client nor the model specifies one.
	DefaultEstimateTokens = 4096
	// MaxTokenCount mirrors the int32 range used by upstream usage accounting.
	MaxTokenCount = math.MaxInt32
)

// RequestedOutputTokens reads the client's completion budget without allowing
// a uint to overflow the int conversion.
func RequestedOutputTokens(req *dto.GeneralOpenAIRequest) int {
	if req == nil {
		return 0
	}
	if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		return boundedUint(*req.MaxCompletionTokens)
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		return boundedUint(*req.MaxTokens)
	}
	return 0
}

func boundedUint(value uint) int {
	if value > uint(MaxRequestedOutputTokens) {
		return MaxRequestedOutputTokens
	}
	return int(value)
}

// ClampOutputTokens resolves the output budget. Zero requested means the model
// default (MaxOutput, then DefaultClaudeMaxTokens). A positive request is
// honoured up to the model ceiling and the global safety bound.
func ClampOutputTokens(item *model.Model, requested int) int {
	if requested > 0 {
		limit := min(requested, MaxRequestedOutputTokens)
		if item != nil && item.MaxOutput > 0 {
			limit = min(limit, item.MaxOutput)
		}
		return limit
	}
	if item != nil && item.MaxOutput > 0 {
		return min(item.MaxOutput, MaxRequestedOutputTokens)
	}
	return DefaultClaudeMaxTokens
}

// BoundTokens clamps a usage count to the int32 range and never produces a
// negative value.
func BoundTokens(value int) int {
	switch {
	case value < 0:
		return 0
	case value > MaxTokenCount:
		return MaxTokenCount
	default:
		return value
	}
}

// EstimateTextTokens is the conservative character-based token estimate used
// when a provider omits usage.
func EstimateTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return len([]rune(text))/3 + 1
}

// EstimatePromptTokens estimates the prompt size of one chat request.
func EstimatePromptTokens(req *dto.GeneralOpenAIRequest) int {
	if req == nil {
		return 0
	}
	total := 0
	for index := range req.Messages {
		total += EstimateTextTokens(req.Messages[index].StringContent()) + 8
	}
	if len(req.Tools) > 0 {
		if raw, err := json.Marshal(req.Tools); err == nil {
			total += EstimateTextTokens(string(raw))
		}
	}
	return BoundTokens(total)
}

// EstimateResponseTokens estimates the completion size of one chat response.
func EstimateResponseTokens(response *dto.OpenAITextResponse) int {
	if response == nil {
		return 0
	}
	total := 0
	for index := range response.Choices {
		message := &response.Choices[index].Message
		total += EstimateTextTokens(message.StringContent())
		total += EstimateTextTokens(message.GetReasoningContent())
		if len(message.ToolCalls) > 0 {
			total += EstimateTextTokens(string(message.ToolCalls))
		}
	}
	return total
}

// ChatUsageFromDTO converts relaykit usage into the fixed-point billing shape,
// clamping every count to the int32 range and never producing negatives.
func ChatUsageFromDTO(usage *dto.Usage) ChatUsage {
	if usage == nil {
		return ChatUsage{}
	}
	prompt := usage.PromptTokens
	if prompt == 0 {
		prompt = usage.InputTokens
	}
	completion := usage.CompletionTokens
	if completion == 0 {
		completion = usage.OutputTokens
	}
	prompt = BoundTokens(prompt)
	completion = BoundTokens(completion)
	total := BoundTokens(usage.TotalTokens)
	if sum := prompt + completion; total < sum {
		total = min(sum, MaxTokenCount)
	}
	cacheHit := max(usage.PromptCacheHitTokens, usage.PromptTokensDetails.CachedTokens)
	cacheWrite := max(
		usage.PromptTokensDetails.CacheWriteTokens,
		usage.PromptTokensDetails.CachedCreationTokens,
		usage.PromptTokensDetails.CacheCreationInputTokens,
		usage.ClaudeCacheCreation5mTokens+usage.ClaudeCacheCreation1hTokens,
	)
	if details := usage.InputTokensDetails; details != nil {
		cacheHit = max(cacheHit, details.CachedTokens)
		cacheWrite = max(cacheWrite,
			details.CacheWriteTokens,
			details.CachedCreationTokens,
			details.CacheCreationInputTokens,
		)
	}
	if billing := usage.BillingUsage; billing != nil {
		if native := billing.OpenAIUsage; native != nil {
			cacheHit = max(cacheHit, native.PromptCacheHitTokens, native.PromptTokensDetails.CachedTokens)
			cacheWrite = max(cacheWrite,
				native.PromptTokensDetails.CacheWriteTokens,
				native.PromptTokensDetails.CachedCreationTokens,
				native.PromptTokensDetails.CacheCreationInputTokens,
			)
		}
		if claude := billing.ClaudeUsage; claude != nil {
			cacheHit = max(cacheHit, claude.CacheReadInputTokens)
			cacheWrite = max(cacheWrite, claude.GetCacheCreationTotalTokens())
		}
		if gemini := billing.GeminiUsageMetadata; gemini != nil {
			cacheHit = max(cacheHit, gemini.CachedContentTokenCount)
		}
	}
	return ChatUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      total,
		CacheHitTokens:   BoundTokens(cacheHit),
		CacheWriteTokens: BoundTokens(cacheWrite),
	}
}
