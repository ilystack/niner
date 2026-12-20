import { parseCustomModelsResponse, parseDisabledModelsMap, type CustomModelEntry } from '../../../lib/customModels'

export interface PickerExtrasSource {
  getSettings: () => Promise<{ devinCliDisabled?: boolean; openCodeDisabled?: boolean } | null>
  getModelAliases: () => Promise<{ aliases?: Record<string, string> } | null>
  getCustomModels: () => Promise<unknown>
  getDisabledModels: () => Promise<unknown>
  getModelDeprecations: () => Promise<{ deprecations?: Record<string, unknown> } | null>
}

export interface ResolvedPickerExtras {
  devinCliDisabled: boolean
  openCodeDisabled: boolean
  modelAliases: Record<string, string>
  customModels: CustomModelEntry[]
  disabledModels: Record<string, string[]>
  /** Models the gateway saw refuse with a 410, keyed "<provider>/<model>". */
  deprecations: Record<string, unknown>
}

export const EMPTY_PICKER_EXTRAS: ResolvedPickerExtras = {
  devinCliDisabled: true,
  openCodeDisabled: true,
  modelAliases: {},
  customModels: [],
  disabledModels: {},
  deprecations: {},
}

/**
 * Fetch picker settings and model metadata in one batch and hand back one
 * object, so the picker can publish it in a single state write.
 *
 * The modal used to chain three independent `.then()` callbacks, each writing
 * its own `$state`. Every settle re-ran `resolveModelPickerGroups` and
 * re-rendered the whole pill list — three full passes per open even when the
 * payload had not changed, which is most of the cost behind issue #61.
 *
 * Each endpoint catches on its own: one failing request must not discard the
 * two that succeeded.
 */
export async function loadPickerExtras(source: PickerExtrasSource): Promise<ResolvedPickerExtras> {
  const [settings, aliasRes, customRes, disabledRes, deprecationRes] = await Promise.all([
    source.getSettings().catch(() => null),
    source.getModelAliases().catch(() => null),
    source.getCustomModels().catch(() => null),
    source.getDisabledModels().catch(() => null),
    source.getModelDeprecations().catch(() => null),
  ])

  return {
    devinCliDisabled: !settings || settings.devinCliDisabled === true,
    openCodeDisabled: !settings || settings.openCodeDisabled === true,
    modelAliases: aliasRes?.aliases || {},
    customModels: parseCustomModelsResponse(customRes),
    disabledModels: parseDisabledModelsMap(disabledRes),
    deprecations: deprecationRes?.deprecations || {},
  }
}
