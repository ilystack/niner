<script lang="ts">
  import { api } from '../../../api/client'
  import Badge from '../../../lib/ui/Badge.svelte'
  import Button from '../../../lib/ui/Button.svelte'
  import Input from '../../../lib/ui/Input.svelte'
  import Modal from '../../../lib/ui/Modal.svelte'
  import ProviderNodeLimitsField from './ProviderNodeLimitsField.svelte'
  import { EMPTY_NODE_LIMITS, nodeLimitsPatchOf, type NodeLimitsDraft } from '../../../lib/node-limits'
  import { getReservedPrefixes } from '../../../lib/providers'
  import { suggestPrefixFromName, suggestUrlSuffixFromName } from '../../../lib/provider-name-slug'
  import type { ProviderNodeLimitsPatch } from '../../../api/client'
  import type { BuiltInToolMode, ProviderToolRule } from '../../../api/endpoints/builtinTools'
  import { copyToClipboard } from '../../../lib/clipboard'
  import { untrack } from 'svelte'

  export type CompatibleNodeType = 'openai-compatible' | 'anthropic-compatible' | 'custom-embedding'

  interface Props {
    isOpen: boolean
    /** Initial node type. The user can switch it inside the modal. */
    type?: CompatibleNodeType
    /** Types offered by the type switch; omit to offer all three. */
    allowedTypes?: CompatibleNodeType[]
    isSubmitting?: boolean
    onClose: () => void
    onSubmit: (data: {
      name: string
      prefix: string
      baseUrl: string
      apiType?: 'chat' | 'responses'
      type: string
      urlSuffix: string
      /** Capacity limits to apply once the node exists; all zero means unlimited. */
      limits: ProviderNodeLimitsPatch
      builtInTools?: ProviderToolRule
    }) => Promise<void> | void
  }

  let {
    isOpen,
    type = 'openai-compatible',
    allowedTypes = ['openai-compatible', 'anthropic-compatible'],
    onClose,
    onSubmit,
  }: Props = $props()

  const VARIANT_CONFIG: Record<CompatibleNodeType, {
    label: string
    summary: string
    title: string
    defaultBaseUrl: string
    namePlaceholder: string
    prefixPlaceholder: string
    baseUrlHint: string
    modelIdPlaceholder: string
    nameHint: string
    prefixHint: string
    /** A blank prefix is legal for chat providers, not for embeddings. */
    prefixRequired: boolean
    modelIdHint: string
    hasApiType: boolean
  }> = {
    'openai-compatible': {
      label: 'OpenAI Compatible',
      summary: 'Chat Completions or Responses endpoints',
      title: 'Add Custom Provider',
      defaultBaseUrl: 'https://api.openai.com/v1',
      namePlaceholder: 'OpenAI Compatible (Prod)',
      prefixPlaceholder: 'oc-prod',
      baseUrlHint: 'Use the base URL (ending in /v1) for your OpenAI-compatible API.',
      modelIdPlaceholder: 'e.g. gpt-4, claude-3-opus',
      nameHint: 'Required. A friendly label for this node.',
      prefixHint:
        'Optional. Follows the name you type (spaces become dashes, capitals lowercase) until you edit it. Left blank it reuses this provider’s URL suffix, or a short token when the suffix is generated.',
      prefixRequired: false,
      modelIdHint: 'If provider lacks /models endpoint, enter a model ID to validate via chat/completions instead.',
      hasApiType: true,
    },
    'anthropic-compatible': {
      label: 'Anthropic Compatible',
      summary: 'Endpoints speaking the Anthropic Messages API',
      title: 'Add Custom Provider',
      defaultBaseUrl: 'https://api.anthropic.com/v1',
      namePlaceholder: 'Anthropic Compatible (Prod)',
      prefixPlaceholder: 'ac-prod',
      baseUrlHint: 'Use the base URL (ending in /v1) for your Anthropic-compatible API. The system will append /messages.',
      modelIdPlaceholder: 'e.g. claude-3-opus',
      nameHint: 'Required. A friendly label for this node.',
      prefixHint:
        'Optional. Follows the name you type (spaces become dashes, capitals lowercase) until you edit it. Left blank it reuses this provider’s URL suffix, or a short token when the suffix is generated.',
      prefixRequired: false,
      modelIdHint: 'If provider lacks /models endpoint, enter a model ID to validate via messages instead.',
      hasApiType: false,
    },
    'custom-embedding': {
      label: 'Custom Embedding',
      summary: 'OpenAI-compatible /embeddings endpoints',
      title: 'Add Custom Embedding',
      defaultBaseUrl: 'https://api.openai.com/v1',
      namePlaceholder: 'Voyage AI',
      prefixPlaceholder: 'voyage',
      baseUrlHint: 'Most embedding APIs are OpenAI-compatible: Voyage, Cohere, Jina, Mistral, Together...',
      modelIdPlaceholder: 'e.g. voyage-3, embed-english-v3.0, text-embedding-3-small',
      nameHint: 'Required. A friendly label for this embedding provider.',
      prefixHint: 'Required. Used as the provider prefix for model IDs (e.g. voyage/voyage-3).',
      prefixRequired: true,
      modelIdHint: 'Required for validation. Will send a test embeddings request.',
      hasApiType: false,
    },
  }

  // The node type lives in local state so switching it inside the modal keeps
  // every field the user already typed. Picking the wrong protocol used to
  // mean closing the modal and retyping the whole form (#182).
  let selectedType = $state<CompatibleNodeType>('openai-compatible')

  let formName = $state('')
  let formPrefix = $state('')
  let formUrlSuffix = $state('')
  let formApiType = $state<'chat' | 'responses'>('chat')
  let formBaseUrl = $state('')
  let checkKey = $state('')
  let checkModelId = $state('')
  let validating = $state(false)
  let validationResult = $state<{
    valid: boolean
    error?: string
    method?: string
    dimensions?: number
    toolSupport?: 'native' | 'prompt_bridge' | 'unknown'
    recommendedMode?: 'native' | 'prompt_bridge'
    detectedModel?: string
  } | null>(null)
  let submitting = $state(false)
  let btAlwaysOn = $state(false)
  let btMode = $state<BuiltInToolMode>('auto')
  let copiedAlias = $state('')

  async function copyAlias(val: string) {
    await copyToClipboard(val)
    copiedAlias = val
    setTimeout(() => {
      if (copiedAlias === val) copiedAlias = ''
    }, 1500)
  }
  // A new node has no policy yet, so the section starts closed; the values travel
  // with the create and are written right after it (the limits endpoint needs the
  // node id, which only exists once the create answers).
  let limitsDraft = $state<NodeLimitsDraft>({ ...EMPTY_NODE_LIMITS })

  // Both fields follow the Name until the operator types in them, then stop.
  //
  // "Typed in" is a real event, forwarded from the native input, rather than a
  // guess from the value: a field the operator cleared is empty exactly like
  // one nobody has reached yet, and refilling the cleared one would undo the
  // choice they just made.
  let prefixTouched = $state(false)
  let suffixTouched = $state(false)

  function takeOverPrefix() {
    prefixTouched = true
  }
  function takeOverSuffix() {
    suffixTouched = true
  }
  let availability = $state<import('../../../api/client').ProviderNodeAvailability | null>(null)
  let availabilityError = $state('')
  let availabilityLoading = $state(false)
  let availabilitySequence = 0

  let typeOptions = $derived(allowedTypes.map((t) => ({ value: t, ...VARIANT_CONFIG[t] })))
  let config = $derived(VARIANT_CONFIG[selectedType])

  // One rule for the button and the submit handler: a blank prefix blocks the
  // create only for the node types that still require one.
  let canSubmit = $derived(
    !!formName.trim() && !(config.prefixRequired && !formPrefix.trim()) && !!formBaseUrl.trim()
  )

  // The literal the backend pins in front of the suffix, so the field can show
  // the provider id the user is about to create instead of a bare "suffix".
  let idLiteral = $derived(
    selectedType === 'anthropic-compatible'
      ? 'anthropic-compatible'
      : selectedType === 'custom-embedding'
        ? 'custom-embedding'
        : `openai-compatible-${formApiType}`
  )
  let composedID = $derived(formUrlSuffix.trim() ? `${idLiteral}-${formUrlSuffix.trim()}` : '')

  // Reset the form when the modal opens.
  $effect(() => {
    if (isOpen) {
      selectedType = type
      formName = ''
      formPrefix = ''
      formUrlSuffix = ''
      prefixTouched = false
      suffixTouched = false
      formApiType = 'chat'
      checkKey = ''
      checkModelId = ''
      validationResult = null
      submitting = false
      btAlwaysOn = false
      btMode = 'auto'
      copiedAlias = ''
      formBaseUrl = (VARIANT_CONFIG[type] ?? VARIANT_CONFIG[selectedType]).defaultBaseUrl
    }
  })

  // Autofill: the Name decides both the prefix and the URL suffix until the
  // operator types in either field.
  //
  // Only the two chat-compatible types are filled. custom-embedding requires a
  // prefix and reads it as the catalog namespace, so a guess there is a value
  // the operator did not ask for on the one type where being wrong matters.
  //
  // Reading the two form fields inside untrack keeps this effect from
  // re-running on its own writes: the dependency is the name, and the fields
  // are here only to be written.
  $effect(() => {
    if (!isOpen) return
    const name = formName
    if (selectedType === 'custom-embedding') return
    untrack(() => {
      if (!prefixTouched) formPrefix = suggestPrefixFromName(name, getReservedPrefixes())
      if (!suffixTouched) formUrlSuffix = suggestUrlSuffixFromName(name)
    })
  })

  // Check both suggestions against the live database as they change. The
  // sequence token drops stale replies when a later keystroke is already in
  // flight; a short debounce avoids turning every key into a REST request.
  $effect(() => {
    if (!isOpen || selectedType === 'custom-embedding') return
    const prefix = formPrefix.trim()
    const urlSuffix = formUrlSuffix.trim()
    const nodeType = selectedType
    const apiType = formApiType
    const sequence = ++availabilitySequence
    availability = null
    availabilityError = ''
    if (!prefix && !urlSuffix) {
      availabilityLoading = false
      return
    }
    availabilityLoading = true
    const timer = setTimeout(() => {
      void api.checkProviderNodeAvailability({ prefix, urlSuffix, type: nodeType, apiType })
        .then((result) => {
          if (sequence !== availabilitySequence) return
          availability = result
          availabilityError = ''
        })
        .catch((err) => {
          if (sequence !== availabilitySequence) return
          availability = null
          availabilityError = err instanceof Error ? err.message : String(err)
        })
        .finally(() => {
          if (sequence === availabilitySequence) availabilityLoading = false
        })
    }, 250)
    return () => clearTimeout(timer)
  })

  // Switching type mid-form is the whole point of the unified dialog (#182), so
  // only the protocol-specific parts move: the base URL follows the new
  // protocol when it still holds the old default, everything the user typed
  // survives, and a stale Check result is dropped rather than shown as valid.
  function selectType(next: CompatibleNodeType) {
    if (next === selectedType) return
    const previousDefault = VARIANT_CONFIG[selectedType].defaultBaseUrl
    selectedType = next
    validationResult = null
    if (formBaseUrl.trim() === '' || formBaseUrl.trim() === previousDefault) {
      formBaseUrl = VARIANT_CONFIG[next].defaultBaseUrl
    }
  }


  async function handleCheck() {
    validating = true
    try {
      const res = await api.validateProviderNode({
        baseUrl: formBaseUrl.trim(),
        apiKey: checkKey.trim(),
        type: selectedType,
        modelId: checkModelId.trim() || undefined,
      })
      validationResult = res
      if (res.valid && selectedType !== 'custom-embedding') {
        btMode = res.recommendedMode || 'auto'
      }
    } catch (err) {
      validationResult = {
        valid: false,
        error: err instanceof Error ? err.message : String(err),
      }
    } finally {
      validating = false
    }
  }

  function handleSubmit() {
    if (!canSubmit || submitting) return
    submitting = true
    Promise.resolve(onSubmit({
      name: formName.trim(),
      prefix: formPrefix.trim(),
      baseUrl: formBaseUrl.trim(),
      apiType: config.hasApiType ? formApiType : undefined,
      type: selectedType,
      urlSuffix: formUrlSuffix.trim(),
      limits: nodeLimitsPatchOf(limitsDraft),
      builtInTools:
        selectedType !== 'custom-embedding' && validationResult?.valid
          ? {
              enabled: true,
              alwaysOn: btAlwaysOn,
              mode: btMode,
              tools: ['web_search', 'web_fetch', 'get_current_time', 'calculate'],
            }
          : undefined,
    })).finally(() => {
      submitting = false
    })
  }
</script>

<Modal {isOpen} title={config.title} {onClose}>
  <div class="flex flex-col gap-4">
    <fieldset class="flex flex-col gap-2.5">
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2" role="radiogroup">
        {#each typeOptions as option (option.value)}
          {@const active = selectedType === option.value}
          <button
            type="button"
            role="radio"
            aria-checked={active}
            onclick={() => selectType(option.value)}
            class="group relative flex flex-col items-start gap-3 rounded-xl border p-4 text-left transition-all duration-150 cursor-pointer focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-500/50 {active
              ? 'border-brand-500 bg-brand-500/[0.08] ring-1 ring-brand-500/25'
              : 'border-border bg-surface-2/60 hover:bg-surface-2 hover:border-brand-500/40'}"
          >
            <div class="flex w-full items-start justify-between gap-2">
              {#if option.value === 'openai-compatible'}
                <svg
                  viewBox="0 0 24 24"
                  fill="currentColor"
                  aria-hidden="true"
                  class="size-10 shrink-0 transition-colors {active
                    ? 'text-brand-500 dark:text-brand-400'
                    : 'text-text-main/80 group-hover:text-text-main'}"
                >
                  <path d="M22.2819 9.8211a5.9847 5.9847 0 0 0-.5157-4.9108 6.0462 6.0462 0 0 0-6.5098-2.9A6.0651 6.0651 0 0 0 4.9807 4.1818a5.9847 5.9847 0 0 0-3.9977 2.9 6.0462 6.0462 0 0 0 .7427 7.0966 5.98 5.98 0 0 0 .511 4.9107 6.051 6.051 0 0 0 6.5146 2.9001A5.9847 5.9847 0 0 0 13.2599 24a6.0557 6.0557 0 0 0 5.7718-4.2058 5.9894 5.9894 0 0 0 3.9977-2.9001 6.0557 6.0557 0 0 0-.7475-7.0729zm-9.022 12.6081a4.4755 4.4755 0 0 1-2.8764-1.0408l.1419-.0804 4.7783-2.7582a.7948.7948 0 0 0 .3927-.6813v-6.7369l2.02 1.1686a.071.071 0 0 1 .038.052v5.5826a4.504 4.504 0 0 1-4.4945 4.4944zm-9.6607-4.1254a4.4708 4.4708 0 0 1-.5346-3.0137l.142.0852 4.783 2.7582a.7712.7712 0 0 0 .7806 0l5.8428-3.3685v2.3324a.0804.0804 0 0 1-.0332.0615L9.74 19.9502a4.4992 4.4992 0 0 1-6.1408-1.6464zM2.3408 7.8956a4.485 4.485 0 0 1 2.3655-1.9728V11.6a.7664.7664 0 0 0 .3879.6765l5.8144 3.3543-2.0201 1.1685a.0757.0757 0 0 1-.071 0l-4.8303-2.7865A4.504 4.504 0 0 1 2.3408 7.872zm16.5963 3.8558L13.1038 8.364 15.1192 7.2a.0757.0757 0 0 1 .071 0l4.8303 2.7913a4.4944 4.4944 0 0 1-.6765 8.1042v-5.6772a.79.79 0 0 0-.407-.667zm2.0107-3.0231l-.142-.0852-4.7735-2.7818a.7759.7759 0 0 0-.7854 0L9.409 9.2297V6.8974a.0662.0662 0 0 1 .0284-.0615l4.8303-2.7866a4.4992 4.4992 0 0 1 6.6802 4.66zM8.3065 12.863l-2.02-1.1638a.0804.0804 0 0 1-.038-.0567V6.0742a4.4992 4.4992 0 0 1 7.3757-3.4537l-.142.0805L8.704 5.459a.7948.7948 0 0 0-.3927.6813zm1.0976-2.3654l2.602-1.4998 2.6069 1.4998v2.9994l-2.5974 1.4997-2.6067-1.4997Z" />
                </svg>
              {:else if option.value === 'anthropic-compatible'}
                <svg
                  viewBox="0 0 24 24"
                  fill="currentColor"
                  aria-hidden="true"
                  class="size-10 shrink-0 transition-colors {active
                    ? 'text-brand-500 dark:text-brand-400'
                    : 'text-text-main/80 group-hover:text-text-main'}"
                >
                  <path d="M17.3041 3.541h-3.6718l6.696 16.918H24Zm-10.6082 0L0 20.459h3.7442l1.3693-3.5527h7.0052l1.3693 3.5528h3.7442L10.5363 3.5409Zm-.3712 10.2232 2.2914-5.9456 2.2914 5.9456Z" />
                </svg>
              {:else}
                <span
                  class="material-symbols-outlined text-[40px] leading-none transition-colors {active
                    ? 'text-brand-500 dark:text-brand-400'
                    : 'text-text-main/80 group-hover:text-text-main'}"
                  aria-hidden="true"
                >
                  data_array
                </span>
              {/if}

              <span
                class="size-5 rounded-full flex items-center justify-center shrink-0 transition-colors {active
                  ? 'bg-brand-500 text-white'
                  : 'border border-border bg-transparent'}"
                aria-hidden="true"
              >
                {#if active}
                  <span class="material-symbols-outlined text-[13px] leading-none">check</span>
                {/if}
              </span>
            </div>

            <div class="flex flex-col gap-1">
              <span class="text-[15px] font-semibold tracking-tight leading-snug text-text-main">
                {option.label}
              </span>
              <span class="text-xs leading-relaxed text-text-muted">
                {option.summary}
              </span>
            </div>
          </button>
        {/each}
      </div>
      <p class="text-[11px] leading-relaxed text-text-subtle">
        Already entered your endpoint? Switch type here — your name, prefix and base URL stay put.
      </p>
    </fieldset>

    <Input
      label="Name"
      bind:value={formName}
      placeholder={config.namePlaceholder}
      hint={config.nameHint}
      required
    />

    <Input
      label="Prefix"
      bind:value={formPrefix}
      oninput={takeOverPrefix}
      placeholder={config.prefixPlaceholder}
      hint={config.prefixHint}
      required={config.prefixRequired}
    />

    <Input
      label="Custom URL Suffix"
      bind:value={formUrlSuffix}
      oninput={takeOverSuffix}
      placeholder="e.g. bai"
      hint={composedID
        ? `Optional. Follows the name until you edit it. Replaces the random suffix of this provider id: ${composedID}`
        : `Optional. Follows the name until you edit it; leave blank to keep a randomized suffix for '${idLiteral}-<this_is_user_custom_suffix>'.`}
      inputClass="font-mono"
    />

    {#if selectedType !== 'custom-embedding'}
      <!-- Live availability, the way a username picker reports taken names.
           One row per identifier, only rendered once a value exists to judge. -->
      {#if availabilityLoading}
        <p class="text-xs text-text-muted" role="status">Checking availability…</p>
      {:else if availabilityError}
        <p class="text-xs text-error" role="alert">{availabilityError}</p>
      {:else if availability}
        <ul class="flex flex-col gap-1" aria-label="Name availability">
          {#each [availability.prefix, availability.urlSuffix] as field, i (i)}
            {#if field.value !== '' || field.status === 'automatic' || field.status === 'random'}
              <li class="flex items-center gap-2 text-xs">
                {#if field.status === 'available'}
                  <Badge tone="success">{field.value}</Badge>
                  <span class="text-text-muted">available</span>
                {:else if field.status === 'taken'}
                  <Badge tone="error">{field.value}</Badge>
                  <span class="text-text-muted">{field.reason}</span>
                {:else if field.status === 'invalid'}
                  <Badge tone="error">{field.value}</Badge>
                  <span class="text-text-muted">{field.reason}</span>
                {:else if field.status === 'automatic'}
                  <span class="text-text-muted">{field.reason}</span>
                {:else if field.status === 'random'}
                  <span class="text-text-muted">{field.reason}</span>
                {/if}
              </li>
            {/if}
          {/each}
        </ul>
      {/if}
    {/if}

    {#if config.hasApiType}
      <div>
        <label for="api-type" class="text-sm font-medium text-text-main mb-1.5 block">API Type</label>
        <select
          id="api-type"
          bind:value={formApiType}
          class="w-full py-2.5 px-3 text-sm text-text-main bg-surface-2 rounded-[10px] border border-transparent focus:outline-none focus:ring-2 focus:ring-brand-500/30 focus:border-brand-500/40 transition-all duration-150 ease-out text-[16px] sm:text-sm"
        >
          <option value="chat">Chat Completions</option>
          <option value="responses">Responses API</option>
        </select>
      </div>
    {/if}

    <Input
      label="Base URL"
      bind:value={formBaseUrl}
      placeholder={config.defaultBaseUrl}
      hint={config.baseUrlHint}
      inputClass="font-mono"
      required
    />

    <Input
      label="API Key (for Check)"
      type="password"
      bind:value={checkKey}
    />

    <Input
      label="Model ID (for Check)"
      bind:value={checkModelId}
      placeholder={config.modelIdPlaceholder}
      hint={config.modelIdHint}
    />

    <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
      <Button
        onclick={handleCheck}
        disabled={!checkKey.trim() || validating || !formBaseUrl.trim()}
        variant="secondary"
        class="w-full sm:w-auto"
      >
        {validating ? 'Checking...' : 'Check'}
      </Button>
      {#if validationResult}
        {#if validationResult.valid}
          <span class="inline-flex flex-wrap items-center gap-1.5">
            <Badge tone="success">Valid</Badge>
            {#if validationResult.toolSupport === 'native'}
              <Badge tone="primary">Native Tools</Badge>
            {:else if validationResult.toolSupport === 'prompt_bridge'}
              <Badge tone="info">Auto Bridge</Badge>
            {/if}
            {#if validationResult.method === 'chat'}
              <span class="text-sm text-text-muted">(via inference test)</span>
            {:else if validationResult.dimensions}
              <span class="text-sm text-text-muted">{validationResult.dimensions} dims</span>
            {/if}
          </span>
        {:else}
          <div class="flex flex-col gap-1">
            <Badge tone="error">Invalid</Badge>
            {#if validationResult.error}
              <span class="text-sm text-red-500">{validationResult.error}</span>
            {/if}
          </div>
        {/if}
      {/if}
    </div>

    {#if validationResult?.valid && selectedType !== 'custom-embedding'}
      {@const previewPrefix = formPrefix.trim() || 'prefix'}
      {@const previewModel = checkModelId.trim() || validationResult.detectedModel || 'model-id'}
      {@const readyModelId = btAlwaysOn ? `${previewPrefix}/${previewModel}` : `${previewPrefix}/${previewModel}:search`}
      <div class="rounded-xl border border-border bg-surface-2/40 p-4 space-y-3">
        <div class="space-y-1">
          <h3 class="text-xs font-semibold uppercase tracking-wider text-text-muted">Built-in Tools Included</h3>
          {#if validationResult.toolSupport === 'prompt_bridge'}
            <p class="text-xs text-text-muted">
              This model does not support native tool calling — niner automatically bridges tools via prompt injection.
            </p>
          {/if}
        </div>

        <div class="flex flex-wrap gap-1.5">
          {#each ['Web Search', 'Web Fetch', 'Real-time Clock', 'Calculator'] as toolLabel (toolLabel)}
            <Badge tone="neutral" size="sm">{toolLabel}</Badge>
          {/each}
        </div>

        <div class="rounded-lg border border-border-subtle bg-bg px-3 py-2.5 space-y-1">
          <p class="text-[11px] font-medium text-text-muted">Ready-to-use Model ID</p>
          <div class="flex items-center justify-between gap-2 text-xs font-mono">
            <span class="truncate font-semibold text-text-main">{readyModelId}</span>
            <button
              type="button"
              onclick={() => copyAlias(readyModelId)}
              class="shrink-0 px-2.5 py-1 rounded-md border border-border bg-surface-2 text-[11px] font-sans font-medium text-text-muted hover:text-text-main hover:border-brand-500/40 cursor-pointer"
            >
              {copiedAlias === readyModelId ? 'Copied' : 'Copy'}
            </button>
          </div>
        </div>

        <label class="flex items-center gap-2 text-xs text-text-muted cursor-pointer">
          <input type="checkbox" bind:checked={btAlwaysOn} class="rounded border-border accent-[var(--primary)]" />
          <span>
            <strong class="text-text-main">Always On</strong> — enable directly on <code class="font-mono text-text-main">{previewPrefix}/{previewModel}</code> (without <code class="font-mono">:search</code>)
          </span>
        </label>
      </div>
    {/if}

    <!-- Capacity limits use the same fields as the ones above, separated by a rule
         and collapsed until needed. They travel with the create and are written
         immediately afterwards, because the limits endpoint needs the node id. -->
    <ProviderNodeLimitsField bind:draft={limitsDraft} />

    <div class="flex flex-col gap-2 sm:flex-row">
      <Button
        type="button"
        onclick={handleSubmit}
        fullWidth
        disabled={!canSubmit || submitting}
      >
        {submitting ? 'Creating...' : 'Create'}
      </Button>
      <Button onclick={onClose} variant="ghost" fullWidth>
        Cancel
      </Button>
    </div>
  </div>
</Modal>