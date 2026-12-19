import type { SystemVersionInfo } from '../api/types'

/** Older gateways cannot confirm whether binary replacement is safe. */
export function updateGuide(info: SystemVersionInfo | null): NonNullable<SystemVersionInfo['installation']> {
  return info?.installation ?? {
    method: 'unknown',
    label: 'Installation method unknown',
    canSelfUpdate: false,
    instructions: 'Use the same method you used to install Niner. For containers, update the image on the host and reuse the existing data volume.',
  }
}
