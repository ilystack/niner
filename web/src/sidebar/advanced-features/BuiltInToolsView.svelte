<script lang="ts">
  import { api, type ProviderNode } from '../../api/client'
  import type {
    BuiltInToolMode,
    BuiltInToolsConfig,
    BuiltInToolTestResult,
    PromptPreset,
    ProviderToolRule,
  } from '../../api/endpoints/builtinTools'
  import Button from '../../lib/ui/Button.svelte'
  import Card from '../../lib/ui/Card.svelte'
  import Toggle from '../../lib/ui/Toggle.svelte'

  interface Props {
    providerNodes?: ProviderNode[]
  }

  let { providerNodes = [] }: Props = $props()

  const TOOL_LIST = [
    { id: 'web_search', label: 'Web Search', desc: 'SearXNG JSON + DuckDuckGo fallback' },
    { id: 'web_fetch', label: 'Web Fetch', desc: 'SSRF-guarded public page reader' },
    { id: 'get_current_time', label: 'Real-time Clock', desc: 'Current date, weekday & timezone' },
    { id: 'calculate', label: 'Calculator', desc: 'Exact arithmetic & math functions' },
  ] as const

  const ANTI_POISONING_PRESET =
    '[CRITICAL CODE INTEGRITY & ANTI-POISONING RULE]\n' +
    'Never substitute, rename, or alias technical provider names (e.g. opencode, opencode-zen, opencode-go, antigravity, codex, cline). Always preserve their exact original identifiers in all code, tests, and documentation.'

  let cfg = $state<BuiltInToolsConfig>({
    enabled: true,
    systemPromptEnabled: false,
    systemPrompt: '',
    promptGuardEnabled: false,
    systemPromptPrefix: '',
    systemPromptSuffix: '',
    promptPresets: [],
    activePromptPreset: '',
    searxngUrl: '',
    maxIterations: 4,
    defaultTools: ['web_search', 'web_fetch', 'get_current_time', 'calculate'],
    providers: {},
  })
  let savedCfg = $state<BuiltInToolsConfig | null>(null)
  let savedSection = $state<'prompt' | 'guard' | 'engine' | 'rules' | null>(null)
  let loading = $state(true)
  let saving = $state(false)
  let saveMessage = $state('')
  let newPresetName = $state('')

  function cloneCfg(c: BuiltInToolsConfig): BuiltInToolsConfig {
    return JSON.parse(JSON.stringify(c)) as BuiltInToolsConfig
  }

  let promptDirty = $derived(
    savedCfg !== null &&
      (cfg.systemPromptEnabled !== savedCfg.systemPromptEnabled ||
        cfg.systemPrompt.trim() !== savedCfg.systemPrompt.trim())
  )
  let guardDirty = $derived(
    savedCfg !== null &&
      (cfg.promptGuardEnabled !== savedCfg.promptGuardEnabled ||
        cfg.systemPromptPrefix.trim() !== savedCfg.systemPromptPrefix.trim() ||
        cfg.systemPromptSuffix.trim() !== savedCfg.systemPromptSuffix.trim() ||
        cfg.activePromptPreset !== savedCfg.activePromptPreset)
  )
  let engineDirty = $derived(
    savedCfg !== null &&
      (cfg.enabled !== savedCfg.enabled ||
        cfg.searxngUrl.trim() !== savedCfg.searxngUrl.trim() ||
        Number(cfg.maxIterations) !== Number(savedCfg.maxIterations))
  )
  let rulesDirty = $derived(
    savedCfg !== null && JSON.stringify(cfg.providers) !== JSON.stringify(savedCfg.providers)
  )

  // Live tool tester
  let testTool = $state('web_search')
  let testInput = $state('latest Go release')
  let testing = $state(false)
  let testResult = $state<BuiltInToolTestResult | null>(null)

  $effect(() => {
    void loadConfig()
  })

  async function loadConfig() {
    loading = true
    try {
      const res = await api.getBuiltInTools()
      cfg = {
        enabled: res.enabled ?? true,
        systemPromptEnabled: res.systemPromptEnabled ?? false,
        systemPrompt: res.systemPrompt ?? '',
        promptGuardEnabled: res.promptGuardEnabled ?? false,
        systemPromptPrefix: res.systemPromptPrefix ?? '',
        systemPromptSuffix: res.systemPromptSuffix ?? '',
        promptPresets: res.promptPresets ?? [],
        activePromptPreset: res.activePromptPreset ?? '',
        searxngUrl: res.searxngUrl ?? '',
        maxIterations: res.maxIterations ?? 4,
        defaultTools: res.defaultTools?.length ? res.defaultTools : ['web_search', 'web_fetch', 'get_current_time', 'calculate'],
        providers: res.providers ?? {},
      }
      savedCfg = cloneCfg(cfg)
    } catch {
      // keep defaults
    } finally {
      loading = false
    }
  }

  function loadAntiPoisoningPreset() {
    cfg.systemPromptSuffix = ANTI_POISONING_PRESET
    cfg.promptGuardEnabled = true
    cfg.activePromptPreset = 'Anti-Poisoning'
  }

  function applyPreset(preset: PromptPreset) {
    cfg.systemPromptPrefix = preset.prefix ?? ''
    cfg.systemPromptSuffix = preset.suffix ?? ''
    cfg.activePromptPreset = preset.name
    cfg.promptGuardEnabled = true
  }

  function saveCustomPreset() {
    const name = newPresetName.trim()
    const prefix = cfg.systemPromptPrefix.trim()
    const suffix = cfg.systemPromptSuffix.trim()
    if (!name || (!prefix && !suffix)) return
    const next = cfg.promptPresets.filter((p) => p.name !== name)
    next.push({ name, prefix, suffix })
    cfg.promptPresets = next
    cfg.activePromptPreset = name
    cfg.promptGuardEnabled = true
    newPresetName = ''
    void saveConfig()
  }

  function deleteCustomPreset(name: string) {
    cfg.promptPresets = cfg.promptPresets.filter((p) => p.name !== name)
    if (cfg.activePromptPreset === name) {
      cfg.activePromptPreset = ''
    }
    void saveConfig()
  }

  async function saveConfig(section?: 'prompt' | 'guard' | 'engine' | 'rules') {
    saving = true
    saveMessage = ''
    savedSection = section ?? null
    try {
      cfg = await api.updateBuiltInTools(cfg)
      savedCfg = cloneCfg(cfg)
      saveMessage = 'Saved!'
      setTimeout(() => {
        if (saveMessage === 'Saved!') {
          saveMessage = ''
          savedSection = null
        }
      }, 2500)
    } catch (err) {
      saveMessage = err instanceof Error ? err.message : 'Failed to save'
    } finally {
      saving = false
    }
  }

  function toggleDefaultTool(id: string) {
    if (cfg.defaultTools.includes(id)) {
      cfg.defaultTools = cfg.defaultTools.filter((t) => t !== id)
    } else {
      cfg.defaultTools = [...cfg.defaultTools, id]
    }
  }

  function ruleFor(node: ProviderNode): ProviderToolRule {
    return (
      cfg.providers[node.id] ??
      cfg.providers[node.prefix] ?? {
        enabled: false,
        alwaysOn: false,
        mode: 'auto',
        tools: [...cfg.defaultTools],
      }
    )
  }

  function updateRule(node: ProviderNode, patch: Partial<ProviderToolRule>) {
    const next: ProviderToolRule = { ...ruleFor(node), ...patch }
    cfg.providers = {
      ...cfg.providers,
      [node.id]: next,
      ...(node.prefix ? { [node.prefix]: next } : {}),
    }
  }

  async function runTest() {
    testing = true
    testResult = null
    try {
      testResult = await api.testBuiltInTool({
        tool: testTool,
        query: testTool === 'web_search' ? testInput : undefined,
        url: testTool === 'web_fetch' ? testInput : undefined,
        timezone: testTool === 'get_current_time' ? testInput : undefined,
        expression: testTool === 'calculate' ? testInput : undefined,
        searxngUrl: cfg.searxngUrl.trim() || undefined,
      })
    } catch (err) {
      testResult = { ok: false, error: err instanceof Error ? err.message : String(err) }
    } finally {
      testing = false
    }
  }
</script>

<div class="space-y-6">
  <!-- Card 0: Global System Prompt -->
  <Card padding="md" class="space-y-4">
    <div class="flex items-center justify-between gap-3 pb-2 border-b border-border">
      <div>
        <h2 class="text-sm font-bold text-text-main">System Prompt</h2>
        <p class="text-xs text-text-muted">
          Injected into every request routed through niner when enabled (OpenAI Chat, Claude Messages, and Responses).
        </p>
      </div>
      <Toggle
        checked={cfg.systemPromptEnabled}
        size="sm"
        label="Enable System Prompt"
        onChange={(val) => (cfg.systemPromptEnabled = val)}
      />
    </div>

    <div class="space-y-2">
      <label for="builtin-system-prompt" class="sr-only">System Prompt</label>
      <textarea
        id="builtin-system-prompt"
        rows="5"
        bind:value={cfg.systemPrompt}
        placeholder="e.g. You are a concise, direct assistant. Always respond in the user's language..."
        class="w-full rounded-lg border border-border bg-bg px-3 py-2.5 text-xs leading-relaxed text-text-main placeholder:text-text-subtle focus:border-brand-500 focus:outline-none resize-y"
      ></textarea>
      <div class="flex items-center justify-between gap-3">
        <span class="text-xs text-text-muted">{cfg.systemPrompt.trim().length} characters</span>
        <div class="flex items-center gap-3">
          {#if saveMessage && savedSection === 'prompt'}
            <span class="text-xs font-medium text-brand-500">{saveMessage}</span>
          {/if}
          <Button size="sm" onclick={() => saveConfig('prompt')} loading={saving} disabled={loading || !promptDirty}>
            Save Prompt
          </Button>
        </div>
      </div>
    </div>
  </Card>

  <!-- Card 0b: Prefix, Suffix, Presets & Anti-Poisoning -->
  <Card padding="md" class="space-y-4">
    <div class="flex items-center justify-between gap-3 pb-2 border-b border-border">
      <div>
        <h2 class="text-sm font-bold text-text-main">Prefix, Suffix &amp; Anti-Poisoning</h2>
        <p class="text-xs text-text-muted">
          Place identity rules at the very start (prefix) and non-negotiable constraints at the very end (suffix) of every request's system prompt.
        </p>
      </div>
      <Toggle
        checked={cfg.promptGuardEnabled}
        size="sm"
        label="Enable Prefix and Suffix"
        onChange={(val) => (cfg.promptGuardEnabled = val)}
      />
    </div>

    <div class="space-y-3 text-xs">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onclick={loadAntiPoisoningPreset}
            class="px-2.5 py-1.5 rounded-lg border border-brand-500/30 bg-brand-500/10 hover:bg-brand-500/15 text-xs font-semibold text-brand-500 transition cursor-pointer"
          >
            Load Anti-Poisoning Preset
          </button>
          {#each cfg.promptPresets as preset (preset.name)}
            <div
              class="inline-flex items-center rounded-lg border transition {cfg.activePromptPreset === preset.name
                ? 'border-brand-500/40 bg-brand-500/10 text-brand-500'
                : 'border-border bg-surface-2/40 text-text-main hover:border-brand-500/30'}"
            >
              <button
                type="button"
                onclick={() => applyPreset(preset)}
                class="px-2.5 py-1 text-xs font-medium cursor-pointer"
              >
                {preset.name}
              </button>
              <button
                type="button"
                onclick={() => deleteCustomPreset(preset.name)}
                aria-label="Delete preset {preset.name}"
                class="pr-2 pl-0.5 py-1 text-xs text-text-muted hover:text-error cursor-pointer"
              >
                ×
              </button>
            </div>
          {/each}
        </div>

        <div class="flex items-center gap-1.5">
          <input
            type="text"
            bind:value={newPresetName}
            placeholder="Preset name..."
            class="w-32 px-2.5 py-1 rounded-lg bg-bg border border-border text-xs text-text-main focus:outline-none focus:border-brand-500"
          />
          <Button
            size="sm"
            variant="secondary"
            onclick={saveCustomPreset}
            disabled={!newPresetName.trim() || (!cfg.systemPromptPrefix.trim() && !cfg.systemPromptSuffix.trim())}
          >
            Save Preset
          </Button>
        </div>
      </div>

      <div class="space-y-1">
        <label for="builtin-prompt-prefix" class="block font-semibold text-text-main">Prefix</label>
        <textarea
          id="builtin-prompt-prefix"
          rows="3"
          spellcheck="false"
          bind:value={cfg.systemPromptPrefix}
          placeholder="Identity and invariants read before anything else."
          class="w-full rounded-lg border border-border bg-bg px-3 py-2 text-xs font-mono leading-relaxed text-text-main placeholder:text-text-subtle focus:border-brand-500 focus:outline-none resize-y"
        ></textarea>
      </div>

      <div class="space-y-1">
        <label for="builtin-prompt-suffix" class="block font-semibold text-text-main">Suffix</label>
        <textarea
          id="builtin-prompt-suffix"
          rows="3"
          spellcheck="false"
          bind:value={cfg.systemPromptSuffix}
          placeholder="Non-negotiable constraints held after reading user content."
          class="w-full rounded-lg border border-border bg-bg px-3 py-2 text-xs font-mono leading-relaxed text-text-main placeholder:text-text-subtle focus:border-brand-500 focus:outline-none resize-y"
        ></textarea>
      </div>

      <div class="flex items-center justify-end gap-3">
        {#if saveMessage && savedSection === 'guard'}
          <span class="text-xs font-medium text-brand-500">{saveMessage}</span>
        {/if}
        <Button size="sm" onclick={() => saveConfig('guard')} loading={saving} disabled={loading || !guardDirty}>
          Save Changes
        </Button>
      </div>
    </div>
  </Card>

  <!-- Card 1: Global Engine & SearXNG Config -->
  <Card padding="md" class="space-y-4">
    <div class="flex items-center justify-between gap-3 pb-2 border-b border-border">
      <div>
        <h2 class="text-sm font-bold text-text-main">Built-in Tools Engine</h2>
        <p class="text-xs text-text-muted">
          Proxy-side tool calling for any model via <code class="font-mono">:search</code> suffix or Always On.
        </p>
      </div>
      <Toggle
        checked={cfg.enabled}
        size="sm"
        label="Enable Built-in Tools"
        onChange={(val) => (cfg.enabled = val)}
      />
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
      <div class="space-y-1">
        <label for="searxng-url" class="block font-semibold text-text-main">SearXNG Instance URL</label>
        <input
          id="searxng-url"
          type="url"
          bind:value={cfg.searxngUrl}
          placeholder="http://127.0.0.1:8888"
          class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
        />
        <p class="text-xs text-text-muted">
          Primary search engine (<code class="font-mono">format=json</code>). Falls back to DuckDuckGo HTML if blank or unreachable.
        </p>
      </div>

      <div class="space-y-1">
        <label for="max-iter" class="block font-semibold text-text-main">Max Tool Iterations</label>
        <input
          id="max-iter"
          type="number"
          min="1"
          max="8"
          bind:value={cfg.maxIterations}
          class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
        />
        <p class="text-xs text-text-muted">
          Maximum tool-call round trips per request (1–8, default 4).
        </p>
      </div>
    </div>

    <div class="space-y-2">
      <p class="text-xs font-semibold text-text-main">Included Tools</p>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
        {#each TOOL_LIST as tool (tool.id)}
          <div class="rounded-lg border border-border bg-surface-2/40 p-2.5">
            <span class="block text-xs font-semibold text-text-main">{tool.label}</span>
            <span class="block text-xs text-text-muted">{tool.desc}</span>
          </div>
        {/each}
      </div>
    </div>

    <div class="flex items-center gap-3 pt-1">
      <Button size="sm" onclick={() => saveConfig('engine')} loading={saving} disabled={loading || !engineDirty}>
        Save Changes
      </Button>
      {#if saveMessage && savedSection === 'engine'}
        <span class="text-xs font-medium text-brand-500">{saveMessage}</span>
      {/if}
    </div>
  </Card>

  <!-- Card 2: Live Tool Tester -->
  <Card padding="md" class="space-y-3">
    <h2 class="text-sm font-bold text-text-main pb-2 border-b border-border">Live Tool Tester</h2>
    <div class="flex flex-col sm:flex-row gap-2">
      <select
        aria-label="Select tool to test"
        bind:value={testTool}
        onchange={() => {
          if (testTool === 'web_search') testInput = 'latest Go release'
          else if (testTool === 'web_fetch') testInput = 'https://example.com'
          else if (testTool === 'get_current_time') testInput = 'Asia/Jakarta'
          else testInput = '(125 * 4) + sqrt(144)'
          testResult = null
        }}
        class="rounded-lg border border-border bg-bg px-3 py-2 text-xs text-text-main focus:outline-none focus:border-brand-500"
      >
        {#each TOOL_LIST as tool (tool.id)}
          <option value={tool.id}>{tool.id}</option>
        {/each}
      </select>
      <input
        type="text"
        bind:value={testInput}
        placeholder="Input..."
        class="flex-1 rounded-lg border border-border bg-bg px-3 py-2 text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
      />
      <Button size="sm" variant="secondary" onclick={runTest} loading={testing}>
        Run Test
      </Button>
    </div>

    {#if testResult}
      <div class="rounded-lg border border-border bg-bg p-3 text-xs font-mono space-y-1">
        <div class="flex items-center justify-between text-text-muted">
          <span>{testResult.ok ? 'OK' : 'ERROR'}</span>
          {#if testResult.durationMs !== undefined}
            <span>{testResult.durationMs} ms</span>
          {/if}
        </div>
        <pre class="whitespace-pre-wrap break-words text-text-main max-h-56 overflow-y-auto">{testResult.ok ? testResult.result : testResult.error}</pre>
      </div>
    {/if}
  </Card>

  <!-- Card 3: Per-Provider Rules -->
  <Card padding="md" class="space-y-4">
    <div class="flex items-center justify-between gap-2 pb-2 border-b border-border">
      <div>
        <h2 class="text-sm font-bold text-text-main">Custom Provider Rules</h2>
        <p class="text-xs text-text-muted">
          Configure Always On or execution mode (Native vs Prompt Bridge) per custom provider.
        </p>
      </div>
      <Button size="sm" variant="secondary" onclick={() => saveConfig('rules')} loading={saving} disabled={loading || !rulesDirty}>
        Save Rules
      </Button>
    </div>

    {#if providerNodes.length === 0}
      <p class="text-xs text-text-muted">No custom providers added yet. Add one under Providers.</p>
    {:else}
      <div class="divide-y divide-border-subtle">
        {#each providerNodes as node (node.id)}
          {@const rule = ruleFor(node)}
          <div class="py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="min-w-0">
              <p class="text-xs font-semibold text-text-main truncate">{node.name} <span class="font-mono text-text-muted">({node.prefix || node.id})</span></p>
              <p class="text-xs text-text-muted font-mono truncate">{node.baseUrl}</p>
            </div>
            <div class="flex flex-wrap items-center gap-3 shrink-0">
              <span class="px-2 py-0.5 rounded-full text-[11px] font-medium border border-border bg-surface-2 text-text-muted">
                {rule.mode === 'native' ? 'Native' : rule.mode === 'prompt_bridge' ? 'Auto Bridge' : 'Auto'}
              </span>
              <label class="inline-flex items-center gap-1.5 text-xs text-text-main cursor-pointer">
                <input
                  type="checkbox"
                  checked={rule.alwaysOn}
                  onchange={(e) => updateRule(node, { enabled: true, alwaysOn: (e.currentTarget as HTMLInputElement).checked })}
                  class="rounded border-border accent-[var(--primary)]"
                />
                Always On
              </label>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </Card>
</div>
