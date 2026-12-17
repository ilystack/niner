import { request } from '../runtime'

export type BuiltInToolMode = 'auto' | 'native' | 'prompt_bridge'

export interface ProviderToolRule {
  enabled: boolean
  alwaysOn: boolean
  mode: BuiltInToolMode
  tools: string[]
}

export interface PromptPreset {
  name: string
  prefix?: string
  suffix?: string
}

export interface BuiltInToolsConfig {
  enabled: boolean
  systemPromptEnabled: boolean
  systemPrompt: string
  promptGuardEnabled: boolean
  systemPromptPrefix: string
  systemPromptSuffix: string
  promptPresets: PromptPreset[]
  activePromptPreset: string
  searxngUrl: string
  maxIterations: number
  defaultTools: string[]
  providers: Record<string, ProviderToolRule>
}

export interface BuiltInToolTestResult {
  ok: boolean
  result?: string
  error?: string
  durationMs?: number
}

const builtinToolsEndpoints = {
  getBuiltInTools: () => request<BuiltInToolsConfig>('/api/built-in-tools'),
  updateBuiltInTools: (cfg: BuiltInToolsConfig) =>
    request<BuiltInToolsConfig>('/api/built-in-tools', {
      method: 'PUT',
      body: JSON.stringify(cfg),
    }),
  testBuiltInTool: (payload: {
    tool: string
    query?: string
    url?: string
    timezone?: string
    expression?: string
    searxngUrl?: string
  }) =>
    request<BuiltInToolTestResult>('/api/built-in-tools/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
}

export default builtinToolsEndpoints
