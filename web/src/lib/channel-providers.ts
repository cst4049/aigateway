export type ChannelProviderOption = {
  value: string
  // label is the English source string used as the i18n key.
  label: string
  // baseUrl is the default API base URL for the provider. Channels store the
  // full base URL, so the form shows this as a hint and placeholder.
  baseUrl: string
}

// channelProviderOptions lists the vendors the portal can reach with one API
// key and one base URL. Vendor-specific endpoints that need extra credentials
// or signatures (Azure deployments, AWS Bedrock, Vertex AI, Baidu, Xunfei,
// Cohere and similar) are not offered here.
export const channelProviderOptions: readonly ChannelProviderOption[] = [
  { value: 'openai', label: 'OpenAI', baseUrl: 'https://api.openai.com/v1' },
  { value: 'anthropic', label: 'Anthropic', baseUrl: 'https://api.anthropic.com' },
  { value: 'gemini', label: 'Google Gemini', baseUrl: 'https://generativelanguage.googleapis.com' },
  { value: 'deepseek', label: 'DeepSeek', baseUrl: 'https://api.deepseek.com' },
  { value: 'moonshot', label: 'Moonshot (Kimi)', baseUrl: 'https://api.moonshot.cn/v1' },
  { value: 'zhipu', label: 'Zhipu AI (GLM)', baseUrl: 'https://open.bigmodel.cn/api/paas/v4' },
  { value: 'ali', label: 'Alibaba Cloud (DashScope)', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
  { value: 'tencent', label: 'Tencent (TokenHub)', baseUrl: 'https://tokenhub.tencentmaas.com/v1' },
  { value: 'volcengine', label: 'Volcengine (Ark)', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3' },
  { value: 'siliconflow', label: 'SiliconFlow', baseUrl: 'https://api.siliconflow.cn/v1' },
  { value: 'ai360', label: '360 AI', baseUrl: 'https://api.360.cn/v1' },
  { value: 'lingyiwanwu', label: '01.AI (LingYiWanWu)', baseUrl: 'https://api.lingyiwanwu.com/v1' },
  { value: 'mistral', label: 'Mistral', baseUrl: 'https://api.mistral.ai/v1' },
  { value: 'perplexity', label: 'Perplexity', baseUrl: 'https://api.perplexity.ai' },
  { value: 'xai', label: 'xAI', baseUrl: 'https://api.x.ai/v1' },
  { value: 'openrouter', label: 'OpenRouter', baseUrl: 'https://openrouter.ai/api/v1' },
  { value: 'ollama', label: 'Ollama', baseUrl: 'http://localhost:11434/v1' },
  { value: 'vllm', label: 'vLLM', baseUrl: 'http://localhost:8000/v1' },
  { value: 'sglang', label: 'SGLang', baseUrl: 'http://localhost:30000/v1' },
  { value: 'xinference', label: 'Xinference', baseUrl: 'http://localhost:9997/v1' },
  { value: 'submodel', label: 'Submodel', baseUrl: 'https://llm.submodel.ai/v1' },
  { value: 'newapi', label: 'New API', baseUrl: 'https://api.example.com/v1' },
  { value: 'sub2api', label: 'Sub2API', baseUrl: 'https://api.example.com/v1' },
]

// channelProviderOption resolves a stored provider value, falling back to
// OpenAI for rows saved before the value was recognised.
export function channelProviderOption(value: string): ChannelProviderOption {
  return channelProviderOptions.find((option) => option.value === value) ?? channelProviderOptions[0]
}
