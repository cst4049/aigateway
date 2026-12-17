package relayimage

import (
	"context"
	"log"
	"net/http"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	"org-portal/internal/service/relay/adaptor"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// Deps is the set of host services the image relay needs.
type Deps struct {
	Client        *http.Client
	DecryptKey    func(encrypted string) (string, error)
	UpstreamModel func(channelID, modelID int64) (string, error)
	TrackChannel  func(channelID int64) func()
	OrderChannels func(modelID int64) ([]model.Channel, error)
	// CheckChannelModel enforces the effective RPM/TPM of the channel-model
	// link before an attempt. A nil hook disables the check.
	CheckChannelModel func(channelID int64, item *model.Model) error
}

// Service relays OpenAI-format image generation requests to one upstream
// channel.
type Service struct {
	deps Deps
}

// New returns an image relay service.
func New(deps Deps) *Service {
	return &Service{deps: deps}
}

// ImageWithRequest relays one OpenAI-format image generation request through
// one channel.
func (s *Service) ImageWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*relaycommon.ImageResult, error) {
	if channel == nil || item == nil || req == nil {
		return nil, common.ErrModelUnavailable
	}
	release := s.deps.TrackChannel(channel.ID)
	defer release()
	apiKey, err := s.deps.DecryptKey(channel.APIKeyEncrypted)
	if err != nil {
		log.Printf("channel %d credential decrypt failed: %v", channel.ID, err)
		return nil, common.ErrChannelCredential
	}
	imageAdaptor, err := adaptor.ImageFor(model.ChannelProtocolOrDefault(channel.Protocol))
	if err != nil {
		return nil, err
	}
	upstreamModel := item.Name
	linkModel, err := s.deps.UpstreamModel(channel.ID, item.ID)
	if err != nil {
		log.Printf("channel %d model %d link lookup failed: %v", channel.ID, item.ID, err)
		return nil, err
	}
	if strings.TrimSpace(linkModel) != "" {
		upstreamModel = strings.TrimSpace(linkModel)
	}
	target := adaptor.ImageTarget{BaseURL: channel.BaseURL, APIKey: apiKey, UpstreamModel: upstreamModel}
	body, err := imageAdaptor.Encode(raw, target, requested)
	if err != nil {
		return nil, err
	}
	payload, upstreamStatus, upstreamRequestID, err := relaycommon.PostUpstreamLimited(ctx, s.deps.Client, channel.ID, imageAdaptor.Endpoint(target), body, imageAdaptor.Headers(target), relaycommon.MaxUpstreamImageBody)
	if err != nil {
		return nil, err
	}
	result, err := imageAdaptor.Decode(payload, requested)
	if err != nil {
		log.Printf("channel %d returned an invalid image payload (%d bytes): %v", channel.ID, len(payload), err)
		return nil, err
	}
	result.UpstreamStatus = upstreamStatus
	result.UpstreamRequestID = upstreamRequestID
	return result, nil
}

// ImageRoute tries every active channel serving the model in the routing order
// and returns the first usable answer, so an unavailable upstream falls back
// to the next one exactly like a chat call.
func (s *Service) ImageRoute(ctx context.Context, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*relaycommon.ImageResult, *model.Channel, int, error) {
	if item == nil || req == nil || len(raw) == 0 {
		return nil, nil, 0, common.ErrModelUnavailable
	}
	channels, err := s.deps.OrderChannels(item.ID)
	if err != nil {
		return nil, nil, 0, err
	}
	attempts := 0
	var lastErr error
	var lastChannel *model.Channel
	for j := range channels {
		channel := &channels[j]
		lastChannel = channel
		if s.deps.CheckChannelModel != nil {
			if err := s.deps.CheckChannelModel(channel.ID, item); err != nil {
				lastErr = err
				continue
			}
		}
		attempts++
		result, err := s.ImageWithRequest(ctx, channel, item, req, raw, requested)
		if err == nil && result != nil {
			return result, channel, attempts, nil
		}
		if err == nil {
			err = common.ErrUpstream
		}
		lastErr = err
		if !common.IsRetryableUpstreamError(err) {
			return nil, channel, attempts, lastErr
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return nil, lastChannel, attempts, lastErr
}
