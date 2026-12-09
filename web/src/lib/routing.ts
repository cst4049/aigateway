import type { ModelRoutingStrategy, SmartRouteStrategy } from './types'

// modelRoutingStrategies lists the strategies an administrator can save on a
// model policy. Auto is not offered: every model without an enabled policy
// already routes automatically across all of its channels.
export const modelRoutingStrategies: ModelRoutingStrategy[] = [
  'priority',
  'round_robin',
  'weight',
  'cost',
  'stability',
]

// modelRoutingStrategyLabelKey maps a strategy to its English translation key.
export const modelRoutingStrategyLabelKey: Record<ModelRoutingStrategy, string> = {
  auto: 'Automatic',
  priority: 'Priority',
  round_robin: 'Round robin',
  weight: 'Weighted',
  cost: 'Lowest cost first',
  stability: 'Most stable first',
}

export const modelRoutingStrategyHintKey: Record<ModelRoutingStrategy, string> = {
  auto: 'Automatic picks the channel with the fewest calls in flight and the best recent success rate.',
  priority: 'Priority tries channels in the configured priority order; weight breaks ties.',
  round_robin: 'Round robin rotates through the channels of each model in turn.',
  weight: 'Weighted picks the first channel at random in proportion to the configured weights.',
  cost: 'Lowest cost first prefers the channel with the smallest purchase price.',
  stability: 'Most stable first prefers the channel with the best recent health results.',
}

// smartRouteStrategies lists how a smart route orders its target models. Smart
// routing chooses between models; smart scheduling chooses between channels.
export const smartRouteStrategies: SmartRouteStrategy[] = [
  'priority',
  'round_robin',
  'weight',
  'cost',
  'stability',
]

export const smartRouteStrategyLabelKey: Record<SmartRouteStrategy, string> = {
  priority: 'Priority',
  round_robin: 'Round robin',
  weight: 'Weighted',
  cost: 'Lowest cost first',
  stability: 'Most stable first',
}

export const smartRouteStrategyHintKey: Record<SmartRouteStrategy, string> = {
  priority: 'Priority tries the target models from top to bottom.',
  round_robin: 'Round robin takes turns through the target models in the configured order.',
  weight: 'Weighted picks the first target by weight, then falls back in order.',
  cost: 'Lowest cost first tries the cheapest target model first, then falls back in order.',
  stability: 'Most stable first tries the target model with the best recent health results first, then falls back in order.',
}

export const smartRouteTargetHintKey: Record<SmartRouteStrategy, string> = {
  priority: 'The gateway tries these models from top to bottom.',
  round_robin: 'The gateway takes turns through these models in this order.',
  weight: 'Lower rows are fallbacks. Weight affects only the first pick.',
  cost: 'The gateway tries the cheapest model first, then falls back in this order.',
  stability: 'The gateway tries the most stable model first, then falls back in this order.',
}
