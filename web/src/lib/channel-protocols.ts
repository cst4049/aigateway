export type ChannelProtocol = 'openai' | 'anthropic' | 'gemini'

export type ChannelProtocolOption = {
  value: ChannelProtocol
  // label is the English source string used as the i18n key.
  label: string
}

// channelProtocolOptions lists the upstream request formats supported by the
// relay. Keep these values aligned with model.SupportedChannelProtocols().
export const channelProtocolOptions: readonly ChannelProtocolOption[] = [
  { value: 'openai', label: 'OpenAI' },
  { value: 'anthropic', label: 'Anthropic' },
  { value: 'gemini', label: 'Google Gemini' },
]

// channelProtocolOption resolves a stored protocol, falling back to OpenAI for
// rows saved before a protocol was selected.
export function channelProtocolOption(value: string): ChannelProtocolOption {
  return channelProtocolOptions.find((option) => option.value === value) ?? channelProtocolOptions[0]
}
