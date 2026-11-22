// SPDX-License-Identifier: AGPL-3.0-or-later
import { memo, type ReactNode } from 'react'
import { Info } from 'lucide-react'
import type { LogLine } from '../lib/api'
import { clock, isNotice, logLevel, type Level } from '../lib/logs'

const TAG: Record<Level, { label: string; cls: string }> = {
  info: { label: 'INFO', cls: 'text-progress' },
  warn: { label: 'WARN', cls: 'text-warn' },
  error: { label: 'ERR', cls: 'text-bad' },
}

const Line = memo(function Line({ l, wrap }: { l: LogLine; wrap: boolean }) {
  if (isNotice(l)) {
    // Not the container's output: the kubelet saying why it cannot serve it.
    return (
      <div className="flex items-start gap-2 px-3.5 py-2 text-muted">
        <Info size={13} className="mt-[2px] shrink-0" aria-hidden="true" />
        <span className="break-words whitespace-pre-wrap">{l.text}</span>
      </div>
    )
  }
  const level = logLevel(l.text)
  const tag = level ? TAG[level] : null
  return (
    <div className={`flex gap-3 px-3.5 ${level === 'error' ? 'bg-bad-soft' : ''}`}>
      <span className="shrink-0 text-dim select-none" title={l.ts}>
        {clock(l.ts)}
      </span>
      <span className={`w-[4ch] shrink-0 select-none ${tag?.cls ?? ''}`}>{tag?.label}</span>
      <span className={`min-w-0 ${level === 'error' ? 'text-bad' : ''} ${wrap ? 'break-words whitespace-pre-wrap' : 'whitespace-pre'}`}>{l.text}</span>
    </div>
  )
})

/**
 * Log lines in mono: local time, the level the line states (only to colour
 * it), the text; error lines tinted. A line without a timestamp is a notice
 * from the kubelet and is said as one. `head` and `foot` frame the lines.
 */
export function LogView({ lines, wrap, head, foot, empty }: { lines: LogLine[]; wrap: boolean; head?: ReactNode; foot?: ReactNode; empty?: ReactNode }) {
  // Notices are said in full above the lines, outside their sideways scroll
  // (the kubelet sends one instead of the lines, never among them).
  const notices = lines.filter(isNotice)
  const output = notices.length ? lines.filter((l) => !isNotice(l)) : lines
  return (
    <div className="card overflow-hidden">
      {head}
      {notices.length > 0 && (
        <div className="t-mono pt-2 text-[11px] leading-[1.6]">
          {notices.map((l, i) => (
            <Line key={i} l={l} wrap />
          ))}
        </div>
      )}
      {(output.length > 0 || notices.length === 0) && (
        <div className={`t-mono py-2 text-[11px] leading-[1.75] ${wrap ? '' : 'overflow-x-auto'}`}>
          <div className={wrap ? '' : 'w-max min-w-full'}>{output.length === 0 ? empty : output.map((l, i) => <Line key={i} l={l} wrap={wrap} />)}</div>
        </div>
      )}
      {foot}
    </div>
  )
}
