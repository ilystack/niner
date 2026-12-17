<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from '../../../lib/ui/Button.svelte'

  interface Props {
    onCreateClick: () => void
    right?: Snippet
  }

  let { onCreateClick, right }: Props = $props()
  let showGuide = $state(false)
</script>

<div class="flex flex-col gap-3">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-center gap-3">
      <Button icon="add" size="sm" onclick={onCreateClick}>
        Create Combo
      </Button>
      <button
        type="button"
        onclick={() => (showGuide = !showGuide)}
        aria-expanded={showGuide}
        class="inline-flex items-center gap-1 rounded-md py-1 text-xs font-medium text-text-muted transition-colors hover:text-text-main cursor-pointer focus-visible:outline-2 focus-visible:outline-brand-500"
      >
        <span
          class="material-symbols-outlined text-[16px] transition-transform duration-150 {showGuide ? 'rotate-90' : ''}"
          aria-hidden="true"
        >
          arrow_right
        </span>
        Routing strategy guide
      </button>
    </div>

    {#if right}
      <div class="flex w-full flex-wrap items-center gap-2 sm:w-auto">
        {@render right()}
      </div>
    {/if}
  </div>

  {#if showGuide}
    <ul class="grid max-w-2xl gap-1 rounded-lg border border-border-subtle bg-surface-2/40 px-4 py-3 text-xs text-text-muted">
      <li><strong class="text-text-main">Fallback</strong> tries models in order and moves on after a failure.</li>
      <li><strong class="text-text-main">Round Robin</strong> rotates models across requests to spread load.</li>
      <li><strong class="text-text-main">Fusion</strong> queries models in parallel. The judge combines their answers, so each request bills the models and the judge.</li>
    </ul>
  {/if}
</div>
