import { describe, expect, test } from 'bun:test'
import { contextTierFor, contextTierLabel, formatLimitEvidence, isEstimatedLimit, trustedMaxOutput } from './types'

describe('context ladder grouping and plausible max output', () => {
  test('groups 1M spelling variants into one tier', () => {
    expect(contextTierFor(1_000_000)).toBe('1m')
    expect(contextTierFor(1_048_576)).toBe('1m')
    expect(contextTierFor(1_050_000)).toBe('1m')
    expect(contextTierLabel('1m')).toBe('1M')
  })

  test('groups 128K spelling variants into one tier', () => {
    expect(contextTierFor(128_000)).toBe('128k')
    expect(contextTierFor(131_072)).toBe('128k')
    expect(contextTierLabel('128k')).toBe('128K')
  })

  test('maps intermediate values to nearest lower tier without creating a new group', () => {
    expect(contextTierFor(300_000)).toBe('200-256k')
    expect(contextTierLabel('200-256k')).toBe('200–256K')
    expect(contextTierFor(200_000)).toBe('200-256k')
    expect(contextTierFor(256_000)).toBe('200-256k')
    expect(contextTierFor(262_144)).toBe('200-256k')
    expect(contextTierFor(400_000)).toBe('400-512k')
    expect(contextTierFor(512_000)).toBe('400-512k')
    expect(contextTierFor(524_288)).toBe('400-512k')
    expect(contextTierFor(32_000)).toBe('<=64k')
    expect(contextTierFor(64_000)).toBe('<=64k')
    expect(contextTierFor(65_536)).toBe('<=64k')
    expect(contextTierFor(2_000_000)).toBe('2m+')
    expect(contextTierFor(2_097_152)).toBe('2m+')
    expect(contextTierFor(0)).toBe('unknown')
  })

  test('treats fabricated max output (>50% context) as unknown while keeping real values', () => {
    expect(trustedMaxOutput(1_048_576, 943_718)).toBe(0)
    expect(trustedMaxOutput(262_144, 235_929)).toBe(0)
    expect(trustedMaxOutput(1_048_576, 65_536)).toBe(65_536)
    expect(trustedMaxOutput(128_000, 64_000)).toBe(64_000)
    expect(trustedMaxOutput(128_000, 64_001)).toBe(0)
  })

  test('labels family pattern estimates as perkiraan', () => {
    expect(isEstimatedLimit({ source: 'estimate', model: '*gemini-2.5*' })).toBe(true)
    expect(isEstimatedLimit({ source: 'catalog', provider: 'google', model: 'gemini-2.5-pro' })).toBe(false)
    expect(formatLimitEvidence({ source: 'estimate', model: '*gemini-2.5*' })).toBe('perkiraan · *gemini-2.5*')
  })
})
