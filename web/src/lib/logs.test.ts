// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { NOTHING_FOLLOWED, appendLines, clock, filterLines, isNotice, levelCounts, logLevel, logsText, numbered, runLength } from './logs'

describe('logLevel', () => {
  it('reads a level written as a word', () => {
    expect(logLevel('2026-11-22 INFO listening on :3003')).toBe('info')
    expect(logLevel('WARN batch 32 slower than target')).toBe('warn')
    expect(logLevel('WARNING: disk almost full')).toBe('warn')
    expect(logLevel('ERR allocator: cannot reserve 512 MiB')).toBe('error')
    expect(logLevel('ERROR worker 3 died')).toBe('error')
    expect(logLevel('FATAL out of memory')).toBe('error')
    expect(logLevel('panic: runtime error: index out of range')).toBe('error')
  })

  it('reads key=value, JSON and bracketed levels, any case', () => {
    expect(logLevel('time=2026-11-22T01:00:00Z level=info msg=ready')).toBe('info')
    expect(logLevel('level=warning msg="slow"')).toBe('warn')
    expect(logLevel('{"level":"error","msg":"boom"}')).toBe('error')
    expect(logLevel('{"severity":"WARN","message":"x"}')).toBe('warn')
    expect(logLevel('2026/11/22 01:43:32 [error] 31#31: open() failed')).toBe('error')
    expect(logLevel('[warn] retrying')).toBe('warn')
    expect(logLevel('[INFO] up')).toBe('info')
  })

  it('reads klog prefixes', () => {
    expect(logLevel('I1122 01:43:32.275344       1 main.go:12] starting')).toBe('info')
    expect(logLevel('W1122 01:43:32.275344       1 reflector.go:5] watch closed')).toBe('warn')
    expect(logLevel('E1122 01:43:32.275344       1 main.go:40] failed')).toBe('error')
  })

  it('says nothing about a line without a level', () => {
    expect(logLevel('10.42.0.1 - - "GET /ready HTTP/1.1" 404 153')).toBe(null)
    expect(logLevel('loading model')).toBe(null)
    // A word in passing is not a level.
    expect(logLevel('0 errors, 2 warnings so far')).toBe(null)
    expect(logLevel('information about the error handler')).toBe(null)
    expect(logLevel('')).toBe(null)
  })

  it('takes the most severe-looking first match, not a later mention', () => {
    expect(logLevel('INFO retrying after ERROR from upstream')).toBe('info')
  })
})

describe('levelCounts', () => {
  it('counts errors and warnings, skipping notices', () => {
    const lines = [
      { ts: 't', text: 'ERROR a' },
      { ts: 't', text: 'WARN b' },
      { ts: 't', text: 'WARN c' },
      { ts: 't', text: 'INFO d' },
      { ts: '', text: 'ERROR unable to retrieve container logs' },
    ]
    expect(levelCounts(lines)).toEqual({ errors: 1, warnings: 2 })
    expect(levelCounts(numbered(lines))).toEqual({ errors: 1, warnings: 2 })
  })
})

describe('numbered', () => {
  it('gives every line a number higher than any before it, across calls', () => {
    const a = numbered([
      { ts: 't', text: 'INFO a' },
      { ts: 't', text: 'b' },
    ])
    const b = numbered([{ ts: 't', text: 'c' }])
    const seqs = [...a, ...b].map((l) => l.seq)
    expect(seqs[1]).toBeGreaterThan(seqs[0])
    expect(seqs[2]).toBeGreaterThan(seqs[1])
  })
  it('reads the level once, none for a notice', () => {
    const [err, plain, notice] = numbered([
      { ts: 't', text: 'ERROR boom' },
      { ts: 't', text: 'hello' },
      { ts: '', text: 'ERROR unable to retrieve container logs' },
    ])
    expect(err).toMatchObject({ ts: 't', text: 'ERROR boom', level: 'error' })
    expect(plain.level).toBeNull()
    expect(notice.level).toBeNull()
  })
})

describe('appendLines', () => {
  const ln = (text: string) => numbered([{ ts: 't', text }])[0]
  it('appends and counts the new lines', () => {
    const one = appendLines(NOTHING_FOLLOWED, [ln('ERROR a'), ln('WARN b')], 10)
    const two = appendLines(one, [ln('INFO c'), ln('WARN d')], 10)
    expect(two.lines.map((l) => l.text)).toEqual(['ERROR a', 'WARN b', 'INFO c', 'WARN d'])
    expect(two.counts).toEqual({ errors: 1, warnings: 2 })
  })
  it('drops the oldest lines past the cap, with their counts, and keeps the numbers of the rest', () => {
    const one = appendLines(NOTHING_FOLLOWED, [ln('ERROR a'), ln('WARN b'), ln('x')], 3)
    const kept = one.lines.slice(1).map((l) => l.seq)
    const two = appendLines(one, [ln('ERROR c')], 3)
    expect(two.lines.map((l) => l.text)).toEqual(['WARN b', 'x', 'ERROR c'])
    expect(two.lines.slice(0, 2).map((l) => l.seq)).toEqual(kept)
    expect(two.counts).toEqual(levelCounts(two.lines))
    const three = appendLines(two, [ln('a'), ln('b'), ln('c'), ln('d')], 3)
    expect(three.lines.map((l) => l.text)).toEqual(['b', 'c', 'd'])
    expect(three.counts).toEqual({ errors: 0, warnings: 0 })
  })
  it('returns the same log when nothing came', () => {
    expect(appendLines(NOTHING_FOLLOWED, [], 3)).toBe(NOTHING_FOLLOWED)
  })
})

describe('isNotice', () => {
  it('marks a line with no timestamp as a message from the kubelet, not the container', () => {
    expect(isNotice({ ts: '', text: 'unable to retrieve container logs for containerd://abc' })).toBe(true)
    expect(isNotice({ ts: '2026-11-22T01:43:24.367658780Z', text: 'loading model' })).toBe(false)
  })
})

describe('filterLines', () => {
  const lines = [
    { ts: '1', text: 'GET /ready 404' },
    { ts: '2', text: 'loading Model' },
    { ts: '3', text: 'model ready' },
  ]
  it('keeps lines containing the text, case-insensitively', () => {
    expect(filterLines(lines, 'model').map((l) => l.ts)).toEqual(['2', '3'])
  })
  it('keeps everything for an empty or blank filter', () => {
    expect(filterLines(lines, '  ')).toBe(lines)
  })
})

describe('clock', () => {
  it('writes a kubelet timestamp as local wall time with milliseconds', () => {
    expect(clock('2026-11-22T01:43:24.367658780Z')).toMatch(/^\d\d:\d\d:\d\d\.367$/)
    expect(clock('2026-11-22T01:43:24Z')).toMatch(/^\d\d:\d\d:\d\d\.000$/)
  })
  it('keeps the seconds and minutes of the instant', () => {
    expect(clock('2026-11-22T01:43:24.367658780Z').slice(3, 8)).toBe('43:24')
  })
  it('says nothing for a missing or unreadable timestamp', () => {
    expect(clock('')).toBe('')
    expect(clock('soon')).toBe('')
  })
})

describe('runLength', () => {
  it('writes how long a run lasted', () => {
    expect(runLength('2026-11-22T01:00:00Z', '2026-11-22T01:04:12Z')).toBe('4m 12s')
    expect(runLength('2026-11-22T01:00:00Z', '2026-11-22T01:00:18Z')).toBe('18s')
    expect(runLength('2026-11-22T01:00:00Z', '2026-11-22T03:05:00Z')).toBe('2h 5m')
    expect(runLength('2026-11-22T01:00:00Z', '2026-11-22T01:00:00Z')).toBe('0s')
  })
  it('says nothing when a bound is unknown', () => {
    expect(runLength('', '2026-11-22T01:00:00Z')).toBe('')
    expect(runLength('2026-11-22T01:00:00Z', 'x')).toBe('')
  })
})

describe('logsText', () => {
  it('writes one line per entry, timestamp first, for a download', () => {
    expect(
      logsText([
        { ts: '2026-11-22T01:43:24.367658780Z', text: 'loading model' },
        { ts: '', text: 'unable to retrieve container logs' },
      ]),
    ).toBe('2026-11-22T01:43:24.367658780Z loading model\nunable to retrieve container logs\n')
  })
})
