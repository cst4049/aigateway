export type ChannelProviderProtocol = 'openai' | 'anthropic' | 'gemini'

export type ChannelProviderOption = {
  value: string
  // label is the English source string used as the i18n key.
  label: string
  // protocol is the upstream request format; the relay uses it to choose the
  // request converter, endpoint and authentication header.
  protocol: ChannelProviderProtocol
  // baseUrl is the default API base URL for the provider. Channels store the
  // full base URL, so the form shows this as a hint and placeholder.
  baseUrl: string
}

// channelProviderOptions lists the vendors the portal can reach with one API
// key and one base URL. Vendor-specific endpoints that need extra credentials
// or signatures (Azure deployments, AWS Bedrock, Vertex AI, Baidu, Xunfei,
// Cohere and similar) are not offered here.
export const channelProviderOptions: readonly ChannelProviderOption[] = [
  { value: 'openai', label: 'OpenAI', protocol: 'openai', baseUrl: 'https://api.openai.com/v1' },
  { value: 'anthropic', label: 'Anthropic', protocol: 'anthropic', baseUrl: 'https://api.anthropic.com' },
  { value: 'gemini', label: 'Google Gemini', protocol: 'gemini', baseUrl: 'https://generativelanguage.googleapis.com' },
  { value: 'deepseek', label: 'DeepSeek', protocol: 'openai', baseUrl: 'https://api.deepseek.com' },
  { value: 'moonshot', label: 'Moonshot (Kimi)', protocol: 'openai', baseUrl: 'https://api.moonshot.cn/v1' },
  { value: 'zhipu', label: 'Zhipu AI (GLM)', protocol: 'openai', baseUrl: 'https://open.bigmodel.cn/api/paas/v4' },
  { value: 'ali', label: 'Alibaba Cloud (DashScope)', protocol: 'openai', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
  { value: 'tencent', label: 'Tencent (TokenHub)', protocol: 'openai', baseUrl: 'https://tokenhub.tencentmaas.com/v1' },
  { value: 'volcengine', label: 'Volcengine (Ark)', protocol: 'openai', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3' },
  { value: 'siliconflow', label: 'SiliconFlow', protocol: 'openai', baseUrl: 'https://api.siliconflow.cn/v1' },
  { value: 'ai360', label: '360 AI', protocol: 'openai', baseUrl: 'https://api.360.cn/v1' },
  { value: 'lingyiwanwu', label: '01.AI (LingYiWanWu)', protocol: 'openai', baseUrl: 'https://api.lingyiwanwu.com/v1' },
  { value: 'mistral', label: 'Mistral', protocol: 'openai', baseUrl: 'https://api.mistral.ai/v1' },
  { value: 'perplexity', label: 'Perplexity', protocol: 'openai', baseUrl: 'https://api.perplexity.ai' },
  { value: 'xai', label: 'xAI', protocol: 'openai', baseUrl: 'https://api.x.ai/v1' },
  { value: 'openrouter', label: 'OpenRouter', protocol: 'openai', baseUrl: 'https://openrouter.ai/api/v1' },
  { value: 'ollama', label: 'Ollama', protocol: 'openai', baseUrl: 'http://localhost:11434/v1' },
  { value: 'vllm', label: 'vLLM', protocol: 'openai', baseUrl: 'http://localhost:8000/v1' },
  { value: 'sglang', label: 'SGLang', protocol: 'openai', baseUrl: 'http://localhost:30000/v1' },
  { value: 'xinference', label: 'Xinference', protocol: 'openai', baseUrl: 'http://localhost:9997/v1' },
  { value: 'submodel', label: 'Submodel', protocol: 'openai', baseUrl: 'https://llm.submodel.ai/v1' },
  { value: 'newapi', label: 'New API', protocol: 'openai', baseUrl: 'https://api.example.com/v1' },
  { value: 'sub2api', label: 'Sub2API', protocol: 'openai', baseUrl: 'https://api.example.com/v1' },
]

// channelProviderOption resolves a stored provider value, falling back to
// OpenAI for rows saved before the value was recognised.
export function channelProviderOption(value: string): ChannelProviderOption {
  return channelProviderOptions.find((option) => option.value === value) ?? channelProviderOptions[0]
}
