<script module lang="ts">
  import type { ResolvedPickerExtras } from './pickerExtras'
  let cachedPickerExtras: ResolvedPickerExtras | null = null
  // Ref-count for the body scroll lock below (see the effect on isOpen).
  let openPickers = 0
  let previousBodyOverflow = ''
</script>

<script lang="ts">
  import { Info, Search, X } from 'lucide-svelte'
  import { api, type Combo, type ProviderConnection, type ProviderNode } from '../../../api/client'
  import ModelPill from './ModelPill.svelte'
  import ProviderArtwork from '../providers/ProviderArtwork.svelte'
  import {
    LIVE_CATALOG_PROVIDERS,
    fetchLiveProviderModels,
    resolveFilteredCombos,
    resolveFilteredGroups,
    resolveModelPickerGroups,
  } from './pickerData'
  import { EMPTY_PICKER_EXTRAS, loadPickerExtras } from './pickerExtras'
  import { emailPrivacy, formatEmailLabel } from '../../../lib/privacy'
  import { parseSearchQuery } from '../../../lib/modelSearchFilter'
  import { pushEscapeHandler } from '../../../lib/ui/escapeStack'
  import { formatTokenAmount, parseTokenAmount } from '../../../lib/tokenUnits'
  import { formatLimitEvidence, metaLookup, type LimitEvidence, type ModelMetaMap } from './types'

  interface Props {
    isOpen: boolean
    target: 'combo' | 'vision' | 'audio' | 'judge' | 'router' | 'key'
    connections?: ProviderConnection[]
    combos?: Combo[]
    providerNodes?: ProviderNode[]
    modelAliases?: Record<string, string>
    customModels?: Array<{ providerAlias?: string; id: string; name?: string; type?: string }>
    disabledModels?: Record<string, string[]>
    /** Overrides the batched fetch; the provider page passes its own cache. */
    deprecations?: Record<string, unknown>
    currentComboName?: string
    addedModelValues?: string[]
    onSelect: (modelValue: string) => void
    onDeselect?: (modelValue: string) => void
    onContextUpdated?: () => void
    onClose: () => void
  }

  let {
    isOpen,
    target,
    connections = [],
    combos = [],
    providerNodes = [],
    modelAliases,
    customModels,
    disabledModels,
    deprecations,
    currentComboName,
    addedModelValues = [],
    onSelect,
    onDeselect,
    onContextUpdated,
    onClose,
  }: Props = $props()

  /**
   * Live catalogues for the CLI-tool providers, keyed by provider id. These
   * change upstream faster than the static bundle, so the picker reads them
   * from the gateway (which resolves the capability block server-side).
   */
  let liveModels = $state<Record<string, unknown[]>>({})

  // One request per active connection of each live-catalog provider, in one
  // batch, flattened and deduped by model id (upstream useLiveProviderModels).
  // A failed fetch leaves that provider on the static bundle instead of
  // emptying it.
  $effect(() => {
    if (!isOpen) return
    void fetchLiveProviderModels(connections, LIVE_CATALOG_PROVIDERS, (id) =>
      api.getConnectionModels(id, target === 'combo')
    ).then((next) => {
      liveModels = next
    })
  })
  let searchQuery = $state('')
  let parsedQuery = $derived(parseSearchQuery(searchQuery))
  let fetchedExtras = $state<ResolvedPickerExtras>(cachedPickerExtras ?? EMPTY_PICKER_EXTRAS)
  let settingsReady = $state(false)

  // Combo picker context metadata & inline manual entry (DB/cache only — never fetches upstream).
  let pickerMeta = $state<ModelMetaMap | null>(null)
  let loadingPickerMeta = $state(false)
  let pickerMetaRevision = $state(0)
  let editingContext = $state<{ groupId: string; model: string } | null>(null)
  let contextDraft = $state('')
  let contextSaveError = $state('')
  let savingContext = $state(false)

  $effect(() => {
    if (!isOpen || target !== 'combo') return
    void pickerMetaRevision
    let cancelled = false
    loadingPickerMeta = true
    void api.getModelMeta()
      .then((res) => {
        if (!cancelled) pickerMeta = res.meta
      })
      .catch(() => {
        if (!cancelled) pickerMeta = {}
      })
      .finally(() => {
        if (!cancelled) loadingPickerMeta = false
      })
    return () => {
      cancelled = true
    }
  })

  function candidateContext(model: { value: string; caps: { contextWindow?: number } }): {
    window: number
    evidence?: LimitEvidence
  } {
    const meta = metaLookup(model.value, pickerMeta ?? undefined)
    if (meta?.contextWindow && meta.contextWindow > 0) {
      return { window: meta.contextWindow, evidence: meta.contextEvidence }
    }
    if (model.caps.contextWindow && model.caps.contextWindow > 0) {
      return { window: model.caps.contextWindow }
    }
    return { window: 0 }
  }

  function startContextEdit(groupId: string, model: string) {
    editingContext = { groupId, model }
    contextDraft = ''
    contextSaveError = ''
  }

  async function saveCandidateContext(model: string) {
    const tokens = parseTokenAmount(contextDraft)
    if (!tokens || tokens > 10_000_000) {
      contextSaveError = 'Enter a context window from 1 to 10M tokens.'
      return
    }
    savingContext = true
    contextSaveError = ''
    try {
      await api.setComboModelContext(model, tokens)
      const slash = model.indexOf('/')
      const key = slash > 0 ? `${model.slice(0, slash)}|${model.slice(slash + 1)}` : model
      const prev = pickerMeta?.[key]
      pickerMeta = {
        ...(pickerMeta ?? {}),
        [key]: {
          provider: prev?.provider ?? (slash > 0 ? model.slice(0, slash) : ''),
          model: prev?.model ?? (slash > 0 ? model.slice(slash + 1) : model),
          ttftMs: prev?.ttftMs ?? 0,
          totalMs: prev?.totalMs ?? 0,
          samples: prev?.samples ?? 0,
          contextWindow: tokens,
          maxOutput: prev?.maxOutput,
          contextEvidence: { source: 'operator' },
          outputEvidence: prev?.outputEvidence,
          kind: prev?.kind ?? '',
          vision: prev?.vision ?? false,
          reasoning: prev?.reasoning ?? false,
          audioInput: prev?.audioInput ?? false,
        },
      }
      editingContext = null
      pickerMetaRevision += 1
      onContextUpdated?.()
    } catch (error) {
      contextSaveError = error instanceof Error ? error.message : 'Could not save context window.'
    } finally {
      savingContext = false
    }
  }

  $effect(() => {
    if (isOpen) {
      searchQuery = ''
      editingContext = null
      contextSaveError = ''
      let cancelled = false
      // Upstream parity (ComboFormModal fetchModalData): aliases drive
      // passthrough + custom-node rows; customs/disabled complete the merge.
      // One batch, one write: three chained fetches each published their own
      // $state and rebuilt the whole pill list on every settle (#61).
      void loadPickerExtras(api).then((extras) => {
        if (cancelled) return
        cachedPickerExtras = extras
        fetchedExtras = extras
        settingsReady = true
      })
      return () => {
        cancelled = true
        settingsReady = false
      }
    }
  })

  // The picker opens over Create/Edit Combo. Registering on the shared stack
  // makes Escape close the picker alone; without it the dialog underneath
  // took the key and closed, leaving the picker floating over nothing.
  $effect(() => {
    if (!isOpen) return
    return pushEscapeHandler(() => onClose())
  })
  // Same scroll lock as the shared Modal: the page behind the picker must not
  // scroll while it is up. Ref-counted like Modal's own lock so closing the
  // picker does not restore scrolling while the dialog underneath is open.
  $effect(() => {
    if (!isOpen) return
    if (openPickers++ === 0) {
      previousBodyOverflow = document.body.style.overflow
      document.body.style.overflow = 'hidden'
    }
    return () => {
      if (--openPickers === 0) document.body.style.overflow = previousBodyOverflow
    }
  })

  let groups = $derived(
    resolveModelPickerGroups(connections, providerNodes, {
      devinCliDisabled: !settingsReady || fetchedExtras.devinCliDisabled,
      openCodeDisabled: !settingsReady || fetchedExtras.openCodeDisabled,
      modelAliases: modelAliases ?? fetchedExtras.modelAliases,
      customModels: customModels ?? fetchedExtras.customModels,
      disabledModels: disabledModels ?? fetchedExtras.disabledModels,
      deprecations: deprecations ?? fetchedExtras.deprecations,
      liveModels,
    })
  )
  let filteredCombos = $derived(
    resolveFilteredCombos(combos, currentComboName, searchQuery, target)
  )
  let filteredGroups = $derived(resolveFilteredGroups(groups, searchQuery, target))

  function handleToggle(val: string) {
    if (addedModelValues.includes(val)) {
      if (onDeselect) {
        onDeselect(val)
      } else {
        onSelect(val)
      }
    } else {
      onSelect(val)
    }
  }

  function clearSearch() {
    searchQuery = ''
  }
</script>

{#if isOpen}
  <!-- z-[110] sits above the shared Modal (z-[100]) the combo editor and the
       confirm dialogs render in: at z-[70] the picker opened behind Edit
       Combo, its overlay swallowed under the editor's backdrop. -->
  <div class="fixed inset-0 z-[110] flex items-center justify-center p-4">
    <!-- Overlay -->
    <div class="absolute inset-0 bg-black/50 backdrop-blur-[2px] fade-in" onclick={onClose} aria-hidden="true"></div>

    <div
      class="relative w-full max-w-md bg-surface border border-border-subtle rounded-[14px] shadow-[var(--shadow-elev)] fade-in overflow-hidden flex flex-col max-h-[85vh] z-10 p-4!"
      role="dialog"
      aria-modal="true"
    >
      <!-- Header -->
      <div class="flex items-center justify-between px-4 py-3 border-b border-border-subtle -m-4 mb-4">
        <div class="flex items-center">
          <h2 class="text-lg font-semibold text-text-main">
            {target === 'vision'
              ? 'Add Vision Model'
              : target === 'audio'
                ? 'Add Audio Model'
                : target === 'judge'
                  ? 'Select Judge Model'
                  : target === 'router'
                    ? 'Select System One Router'
                    : target === 'key'
                      ? 'Models this key may call'
                      : 'Add Model to Combo'}
          </h2>
        </div>
        <button
          type="button"
          onclick={onClose}
          aria-label="Close"
          class="p-1.5 rounded-[10px] text-text-muted hover:bg-surface-2 hover:text-text-main transition-colors cursor-pointer"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <!-- Info bar -->
      <div class="flex items-center gap-2 mb-3 px-2.5 py-2 bg-brand-500/10 border border-brand-500/20 rounded-lg text-xs text-text-muted">
        <Info class="w-3.5 h-3.5 text-brand-500 shrink-0" />
        <span>
          {target === 'key'
            ? 'Click to add or remove a model. The change is applied when the policy is saved.'
            : 'Click to add, click again to remove. Changes are saved automatically.'}
        </span>
      </div>

      <!-- Search -->
      <div class="mb-3">
        <div class="relative">
          <Search class="w-3.5 h-3.5 absolute left-2.5 top-1/2 -translate-y-1/2 text-text-muted pointer-events-none" />
          <input
            type="text"
            placeholder="Search models (e.g. claude -haiku, !embed, /regex/)..."
            bind:value={searchQuery}
            class="w-full bg-surface border border-border rounded pl-8 pr-24 py-1.5 text-xs text-text-main placeholder:text-text-muted focus:outline-none focus:ring-1 focus:ring-brand-500/50"
          />
          <div class="absolute right-2 top-1/2 -translate-y-1/2 flex items-center gap-1">
            {#if parsedQuery.isRegex}
              <span class="text-[10px] px-1 py-0.2 rounded bg-brand-500/10 text-brand-500 font-mono font-medium">regex</span>
            {:else if parsedQuery.negativeTerms.length > 0}
              <span class="text-[10px] px-1 py-0.2 rounded bg-amber-500/10 text-amber-500 font-mono font-medium">!exclude</span>
            {/if}
            {#if searchQuery}
              <button
                type="button"
                onclick={clearSearch}
                aria-label="Clear search"
                class="p-1 rounded text-text-muted hover:text-text-main hover:bg-surface-2 transition-colors"
              >
                <X class="w-3.5 h-3.5" />
              </button>
            {/if}
          </div>
        </div>
      </div>

      <!-- Categories & Models List -->
      <div class="max-h-[400px] overflow-y-auto space-y-3 custom-scrollbar">
        <!-- Combos section - always first -->
        {#if filteredCombos.length > 0}
          <div>
            <div class="flex items-center gap-1.5 mb-1.5 sticky top-0 bg-surface py-0.5 z-10">
              <span class="text-xs font-medium text-brand-500">Combos</span>
              <span class="text-[10px] text-text-muted">({filteredCombos.length})</span>
            </div>
            <div class="flex flex-wrap gap-1.5">
              {#each filteredCombos as combo (combo.id)}
                <ModelPill
                  label={combo.name}
                  value={combo.name}
                  isAdded={addedModelValues.includes(combo.name)}
                  onToggle={handleToggle}
                />
              {/each}
            </div>
          </div>
        {/if}

        <!-- Provider sections -->
        {#each filteredGroups as group (group.id)}
          <div>
            <div class="flex items-center gap-1.5 mb-1.5 sticky top-0 bg-surface py-0.5 z-10">
              <ProviderArtwork
                id={group.id}
                alt={group.name}
                class="w-3.5 h-3.5 object-contain rounded-sm text-[9px] leading-none font-semibold"
              />
              <span class="text-xs font-medium text-brand-500">
                {formatEmailLabel(group.name, $emailPrivacy)}
              </span>
              <span class="text-[10px] text-text-muted">
                ({group.models.length})
              </span>
            </div>
            <div class="flex flex-wrap gap-1.5">
              {#each group.models as model (model.value)}
                {#if target === 'combo'}
                  {@const ctx = candidateContext(model)}
                  <div class="inline-flex items-center gap-0.5">
                    <ModelPill
                      label={model.name}
                      value={model.value}
                      isAdded={addedModelValues.includes(model.value)}
                      vision={model.caps.vision}
                      reasoning={model.caps.reasoning}
                      deprecated={model.deprecated}
                      onToggle={handleToggle}
                    />
                    {#if model.id.startsWith('__placeholder__')}
                    {:else if ctx.window > 0}
                      <span
                        class="text-[10px] tabular-nums text-text-muted px-0.5"
                        title={formatLimitEvidence(ctx.evidence) || `${ctx.window.toLocaleString()} tokens`}
                      >
                        {formatTokenAmount(ctx.window)}
                      </span>
                    {:else if !loadingPickerMeta}
                      <button
                        type="button"
                        aria-label={'Set context for ' + model.value}
                        onclick={() => startContextEdit(group.id, model.value)}
                        class="rounded px-1 py-0.5 text-[10px] text-brand-500 hover:bg-brand-500/10 hover:underline cursor-pointer"
                        title="Context unknown — set manually"
                      >
                        Unknown
                      </button>
                    {/if}
                  </div>
                {:else}
                  <ModelPill
                    label={model.name}
                    value={model.value}
                    isAdded={addedModelValues.includes(model.value)}
                    vision={model.caps.vision}
                    reasoning={model.caps.reasoning}
                    deprecated={model.deprecated}
                    onToggle={handleToggle}
                  />
                {/if}
              {/each}
            </div>
            {#if target === 'combo' && editingContext?.groupId === group.id}
              {@const editModel = editingContext.model}
              <form
                class="mt-2 flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-2 p-2"
                onsubmit={(event) => {
                  event.preventDefault()
                  void saveCandidateContext(editModel)
                }}
              >
                <span class="w-full font-mono text-[10px] text-text-muted truncate">{editModel}</span>
                <input
                  aria-label={'Context window for ' + editModel}
                  placeholder="e.g. 128K or 1M"
                  bind:value={contextDraft}
                  class="min-w-0 flex-1 rounded border border-border bg-surface px-2 py-1 text-xs text-text-main focus:outline-none focus:border-brand-500"
                />
                <button
                  type="submit"
                  disabled={savingContext}
                  class="rounded px-2 py-1 text-xs font-medium text-brand-500 hover:bg-brand-500/10 cursor-pointer disabled:opacity-50"
                >
                  Save context
                </button>
                <button
                  type="button"
                  onclick={() => (editingContext = null)}
                  class="rounded px-2 py-1 text-xs text-text-muted hover:text-text-main cursor-pointer"
                >
                  Cancel
                </button>
                {#if contextSaveError}
                  <p class="w-full text-xs text-red-500" role="alert">{contextSaveError}</p>
                {/if}
              </form>
            {/if}
          </div>
        {/each}

        {#if filteredCombos.length === 0 && filteredGroups.length === 0}
          <div class="text-center py-4 text-text-muted">
            <Search class="w-6 h-6 mx-auto mb-1 opacity-50" />
            <p class="text-xs">No models found</p>
          </div>
        {/if}
      </div>
    </div>
  </div>
{/if}
