package llm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
)

const modelComparisonEstimateTokens = 1024

// ModelComparisonInput describes one side-by-side request. Both models receive
// the same prompt and output budget so latency and cost stay comparable.
type ModelComparisonInput struct {
	ModelAID  int64
	ModelBID  int64
	Prompt    string
	MaxTokens int
	Options   ChatOptions
}

type ModelComparisonModel struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	DisplayName   string  `json:"display_name"`
	Provider      string  `json:"provider"`
	Type          int     `json:"type"`
	BillingMode   string  `json:"billing_mode"`
	InputPrice    float64 `json:"input_price"`
	OutputPrice   float64 `json:"output_price"`
	UnitPrice     float64 `json:"unit_price"`
	Currency      string  `json:"currency"`
	ContextLength int     `json:"context_length"`
	MaxOutput     int     `json:"max_output"`
}

type ModelComparisonRun struct {
	Model         ModelComparisonModel `json:"model"`
	Content       string               `json:"content"`
	Usage         ChatUsage            `json:"usage"`
	LatencyMillis int64                `json:"latency_millis"`
	CostMicros    int64                `json:"cost_micros"`
	ErrorCode     string               `json:"error_code,omitempty"`
	Error         string               `json:"error,omitempty"`
}

type ModelComparisonResult struct {
	Prompt             string               `json:"prompt"`
	Runs               []ModelComparisonRun `json:"runs"`
	RecommendedModelID int64                `json:"recommended_model_id"`
	Recommendation     string               `json:"recommendation"`
}

// CompareModels sends one prompt to two platform text models concurrently for
// the trial console. A provider failure is reported on that side only, so the
// other answer and the measured comparison remain useful. The recommendation
// uses the latency and cost measured by this run, not historical estimates.
// Access control and trial limits belong to the API layer.
func (s *Service) CompareModels(ctx context.Context, input ModelComparisonInput) (*ModelComparisonResult, error) {
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return nil, common.NewFieldError(400, "invalid_comparison_prompt", "Enter a question to compare", map[string]string{"prompt": "Enter a question"})
	}
	if len([]rune(prompt)) > maxChatContent {
		return nil, common.NewFieldError(400, "invalid_comparison_prompt", "The question is too long", map[string]string{"prompt": "Keep the question under 8000 characters"})
	}
	if input.ModelAID <= 0 || input.ModelBID <= 0 {
		return nil, common.NewFieldError(400, "invalid_comparison_models", "Choose two models to compare", map[string]string{"models": "Choose two models"})
	}
	if input.ModelAID == input.ModelBID {
		return nil, common.NewFieldError(400, "invalid_comparison_models", "Choose two different models", map[string]string{"models": "Choose two different models"})
	}
	maxTokens := input.MaxTokens
	if maxTokens < 0 {
		return nil, common.NewFieldError(400, "invalid_comparison_tokens", "Max tokens must be between 1 and 200000", map[string]string{"max_tokens": "Use at most 200000 tokens"})
	}
	if maxTokens > maxRequestedOutputTokens {
		return nil, common.NewFieldError(400, "invalid_comparison_tokens", "The output budget is too large", map[string]string{"max_tokens": "Use at most 200000 tokens"})
	}
	// Estimate with a bounded budget, but omit max_tokens upstream when the
	// caller left it empty so each provider applies its own default.
	estimateTokens := maxTokens
	if estimateTokens == 0 {
		estimateTokens = modelComparisonEstimateTokens
	}
	options, err := normalizeChatOptions(input.Options)
	if err != nil {
		return nil, err
	}

	targets := make([]comparisonTarget, 0, 2)
	for _, modelID := range []int64{input.ModelAID, input.ModelBID} {
		view, item, channel, err := s.CatalogModel(modelID)
		if err != nil {
			return nil, err
		}
		if item.Type != model.ModelTypeText {
			return nil, common.NewFieldError(400, "invalid_model_comparison", "Only text models can be compared", map[string]string{"models": "Choose a text model"})
		}
		targets = append(targets, comparisonTarget{view: view, item: item, channel: channel})
	}

	messages := []ChatMessage{{Role: "user", Content: prompt}}
	runs := make([]ModelComparisonRun, len(targets))
	var wg sync.WaitGroup
	for i := range targets {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			target := targets[index]
			started := time.Now()
			if err := s.AllowChannelModel(target.channel.ID, target.item, s.EstimateTokens(target.item, messages, estimateTokens)); err != nil {
				run := ModelComparisonRun{
					Model:         comparisonModelView(target.view),
					LatencyMillis: time.Since(started).Milliseconds(),
				}
				run.ErrorCode, run.Error = comparisonError(err)
				runs[index] = run
				return
			}
			result, err := s.Chat(ctx, target.channel, target.item, messages, maxTokens, options)
			run := ModelComparisonRun{
				Model:         comparisonModelView(target.view),
				LatencyMillis: time.Since(started).Milliseconds(),
			}
			if err != nil {
				run.ErrorCode, run.Error = comparisonError(err)
				runs[index] = run
				return
			}
			run.Content = result.Content
			run.Usage = result.Usage
			run.CostMicros = s.CostMicros(target.item, result.Usage)
			runs[index] = run
		}(i)
	}
	wg.Wait()

	recommendedID, recommendation := comparisonRecommendation(runs)
	return &ModelComparisonResult{
		Prompt:             prompt,
		Runs:               runs,
		RecommendedModelID: recommendedID,
		Recommendation:     recommendation,
	}, nil
}

type comparisonTarget struct {
	view    *CatalogModelView
	item    *model.Model
	channel *model.Channel
}

func comparisonModelView(view *CatalogModelView) ModelComparisonModel {
	return ModelComparisonModel{
		ID:            view.ID,
		Name:          view.Name,
		DisplayName:   view.DisplayName,
		Provider:      view.Provider,
		Type:          view.Type,
		BillingMode:   view.BillingMode,
		InputPrice:    view.InputPrice,
		OutputPrice:   view.OutputPrice,
		UnitPrice:     view.UnitPrice,
		Currency:      view.Currency,
		ContextLength: view.ContextLength,
		MaxOutput:     view.MaxOutput,
	}
}

func comparisonError(err error) (string, string) {
	var serviceErr *common.Error
	if errors.As(err, &serviceErr) {
		message := serviceErr.Message
		if message == "" {
			message = common.ErrUpstream.Message
		}
		return serviceErr.Code, message
	}
	return common.ErrUpstream.Code, common.ErrUpstream.Message
}

// comparisonRecommendation prefers the lowest measured cost, then latency,
// while avoiding a recommendation that is much slower or much more expensive
// than the alternative. Reasons are stable codes the console translates.
func comparisonRecommendation(runs []ModelComparisonRun) (int64, string) {
	successes := make([]ModelComparisonRun, 0, len(runs))
	for _, run := range runs {
		if run.Error == "" && run.ErrorCode == "" {
			successes = append(successes, run)
		}
	}
	if len(successes) == 1 {
		return successes[0].Model.ID, "only_success"
	}
	if len(successes) < 2 {
		return 0, "none"
	}

	a := successes[0]
	b := successes[1]
	maxCost := max(a.CostMicros, b.CostMicros)
	maxLatency := max(a.LatencyMillis, b.LatencyMillis)
	costFactor := func(cost int64) float64 {
		if maxCost <= 0 {
			return 0
		}
		return float64(cost) / float64(maxCost)
	}
	latencyFactor := func(latency int64) float64 {
		if maxLatency <= 0 {
			return 0
		}
		return float64(latency) / float64(maxLatency)
	}
	scoreA := 0.6*costFactor(a.CostMicros) + 0.4*latencyFactor(a.LatencyMillis)
	scoreB := 0.6*costFactor(b.CostMicros) + 0.4*latencyFactor(b.LatencyMillis)

	winner := a
	loser := b
	if scoreB < scoreA || (scoreB == scoreA && b.CostMicros < a.CostMicros) {
		winner = b
		loser = a
	}

	switch {
	case winner.CostMicros < loser.CostMicros && winner.LatencyMillis <= loser.LatencyMillis*3/2:
		return winner.Model.ID, "lower_cost"
	case winner.LatencyMillis < loser.LatencyMillis && winner.CostMicros <= loser.CostMicros*3/2:
		return winner.Model.ID, "lower_latency"
	default:
		return winner.Model.ID, "balanced"
	}
}
