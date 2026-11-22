// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { age, ago, bytes, cores, count, DASH, parseBytes, parseCpu, percent, shortVersion } from './format'

describe('cores', () => {
  it('writes a fraction of a core in millicores', () => {
    expect(cores(0.072732671)).toBe('73m')
    expect(cores(0.5)).toBe('500m')
    expect(cores(0)).toBe('0')
  })
  it('writes whole cores without a decimal and others with one', () => {
    expect(cores(4)).toBe('4')
    expect(cores(15.24)).toBe('15.2')
    expect(cores(1.04)).toBe('1')
  })
  it('says nothing about an unknown value', () => {
    expect(cores(null)).toBe(DASH)
    expect(cores(undefined)).toBe(DASH)
  })
})

describe('bytes', () => {
  it('uses binary units', () => {
    expect(bytes(0)).toBe('0 B')
    expect(bytes(512)).toBe('512 B')
    expect(bytes(1536)).toBe('1.5 KiB')
    expect(bytes(725192704)).toBe('692 MiB')
    expect(bytes(8321462272)).toBe('7.7 GiB') // 7.7499…
    expect(bytes(8 * 1024 ** 3)).toBe('8 GiB')
    expect(bytes(160 * 1024 ** 3)).toBe('160 GiB')
    expect(bytes(97.6 * 1024 ** 3)).toBe('97.6 GiB')
    expect(bytes(2 * 1024 ** 4)).toBe('2 TiB')
  })
  it('can give the number and the unit apart', () => {
    expect(bytes(97.6 * 1024 ** 3, 'GiB')).toBe('97.6 GiB')
    expect(bytes(725192704, 'GiB')).toBe('0.7 GiB')
  })
  it('says nothing about an unknown value', () => {
    expect(bytes(null)).toBe(DASH)
  })
})

describe('age', () => {
  const now = new Date('2026-11-22T12:00:00Z')
  const before = (s: number) => new Date(now.getTime() - s * 1000).toISOString()
  it('counts seconds, minutes, hours, days, years', () => {
    expect(age(before(41), now)).toBe('41s')
    expect(age(before(41 * 60), now)).toBe('41m')
    expect(age(before(5 * 3600 + 59 * 60), now)).toBe('5h')
    expect(age(before(3 * 86400 + 3600), now)).toBe('3d')
    expect(age(before(100 * 86400), now)).toBe('100d')
    expect(age(before(800 * 86400), now)).toBe('2y')
  })
  it('never goes negative when the clocks disagree', () => {
    expect(age(before(-30), now)).toBe('0s')
  })
  it('says nothing about a missing or broken time', () => {
    expect(age(undefined, now)).toBe(DASH)
    expect(age('', now)).toBe(DASH)
    expect(age('not a time', now)).toBe(DASH)
  })
  it('ago adds the word, only when there is an age', () => {
    expect(ago(before(14 * 60), now)).toBe('14m ago')
    expect(ago('', now)).toBe(DASH)
  })
})

describe('percent', () => {
  it('rounds to a whole percent', () => {
    expect(percent(15.2, 40)).toBe('38%')
    expect(percent(0.0727, 4)).toBe('2%')
    expect(percent(1, 3)).toBe('33%')
  })
  it('keeps a small non-zero share visible', () => {
    expect(percent(0.001, 4)).toBe('<1%')
  })
  it('says nothing without a value or a denominator', () => {
    expect(percent(null, 40)).toBe(DASH)
    expect(percent(5, 0)).toBe(DASH)
  })
})

describe('count', () => {
  it('writes a number, or a dash for an unknown one, never 0', () => {
    expect(count(0)).toBe('0')
    expect(count(214)).toBe('214')
    expect(count(null)).toBe(DASH)
    expect(count(undefined)).toBe(DASH)
  })
})

describe('shortVersion', () => {
  it('drops the build suffix and the v', () => {
    expect(shortVersion('v1.36.6+k3s1')).toBe('1.36.6')
    expect(shortVersion('v1.31.2-eks-7f9249a')).toBe('1.31.2')
    expect(shortVersion(undefined)).toBe('')
  })
})

describe('parseCpu', () => {
  it('reads Kubernetes cpu quantities as cores', () => {
    expect(parseCpu('500m')).toBe(0.5)
    expect(parseCpu('2')).toBe(2)
    expect(parseCpu('1.5')).toBe(1.5)
    expect(parseCpu('250000u')).toBeCloseTo(0.25)
    expect(parseCpu('100000000n')).toBeCloseTo(0.1)
  })
  it('answers null for nothing or nonsense', () => {
    expect(parseCpu(undefined)).toBe(null)
    expect(parseCpu('lots')).toBe(null)
  })
})

describe('parseBytes', () => {
  it('reads binary and decimal memory quantities as bytes', () => {
    expect(parseBytes('16Mi')).toBe(16 * 1024 ** 2)
    expect(parseBytes('2Gi')).toBe(2 * 1024 ** 3)
    expect(parseBytes('512Ki')).toBe(512 * 1024)
    expect(parseBytes('1G')).toBe(1e9)
    expect(parseBytes('128M')).toBe(128e6)
    expect(parseBytes('1000')).toBe(1000)
    expect(parseBytes('1e3')).toBe(1000)
  })
  it('answers null for nothing or nonsense', () => {
    expect(parseBytes(undefined)).toBe(null)
    expect(parseBytes('')).toBe(null)
    expect(parseBytes('big')).toBe(null)
  })
})
