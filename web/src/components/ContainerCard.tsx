// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import type { Container, Detail } from '../lib/api'
import { ago, bytes, cores, DASH, parseBytes, parseCpu, percent } from '../lib/format'
import { runLength } from '../lib/logs'
import { TEXT } from '../lib/tone'
import { Badge } from './Badge'
import { Meter } from './Meter'

type Usage = NonNullable<Detail['usage']>[number]

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex gap-3 py-[5px]">
      <dt className="t-label w-[92px] shrink-0 pt-[3px]">{label}</dt>
      <dd className="t-mono min-w-0 flex-1 text-[12px] break-words">{children}</dd>
    </div>
  )
}

const pair = (r: { cpu?: string; memory?: string }) => [r.cpu && `cpu ${r.cpu}`, r.memory && `mem ${r.memory}`].filter(Boolean).join(' · ') || DASH

/** Current use against the limit (or the request), as a meter in a band; the number alone without either. */
function UseMeter({ label, used, of, max, text }: { label: string; used: number; of: string; max: number | null; text: string }) {
  return (
    <div className="mt-2 rounded-[10px] border border-rule bg-band px-3 py-2.5">
      <div className={`t-mono flex justify-between gap-2 text-[10.5px] text-muted ${max ? 'mb-2' : ''}`}>
        <span>{label} now</span>
        <span>
          <b className="font-semibold text-text">{text}</b>
          {max ? ` / ${of} · ${percent(used, max)}` : ' · no limit'}
        </span>
      </div>
      {/* Without a limit or request there is nothing to measure against. */}
      {max ? <Meter value={used} max={max} label={`${label} use`} /> : null}
    </div>
  )
}

/**
 * One container of a pod: its state, image, last exit, requests and limits,
 * and its use from metrics-server when there is one, against its limit.
 */
export function ContainerCard({ c, usage }: { c: Container; usage?: Usage }) {
  const lt = c.lastTermination
  const memLimit = parseBytes(c.limits.memory) ?? parseBytes(c.requests.memory)
  const cpuLimit = parseCpu(c.limits.cpu) ?? parseCpu(c.requests.cpu)
  const bad = c.state.state === 'bad'
  return (
    <div className={`card overflow-hidden ${bad ? 'card-bad' : ''}`}>
      <div className="flex items-center justify-between gap-3 border-b border-rule bg-band px-3.5 py-2.5">
        <div className="min-w-0">
          <span className="t-name text-[15px] break-all">{c.name}</span>
          <span className="t-mono ml-1.5 text-[10.5px] text-dim">{c.init ? 'init' : c.ready ? 'ready' : 'not ready'}</span>
        </div>
        <Badge status={c.state} />
      </div>
      <dl className="px-3.5 py-2">
        <Row label="Image">{c.image}</Row>
        {c.state.message && <Row label="State"><span className={TEXT[c.state.state]}>{c.state.message}</span></Row>}
        {c.restarts > 0 && <Row label="Restarts">{c.restarts}</Row>}
        {lt && (
          <Row label="Last exit">
            <span className={lt.exitCode !== 0 ? TEXT.bad : ''}>
              {lt.reason} · exit {lt.exitCode}
            </span>
            {runLength(lt.startedAt, lt.finishedAt) && ` · ran ${runLength(lt.startedAt, lt.finishedAt)}`}
            {lt.finishedAt && ` · ${ago(lt.finishedAt)}`}
          </Row>
        )}
        <Row label="Requests">{pair(c.requests)}</Row>
        <Row label="Limits">{pair(c.limits)}</Row>
        {usage && (
          <>
            <UseMeter label="memory" used={usage.memory} max={memLimit} of={bytes(memLimit)} text={bytes(usage.memory)} />
            <UseMeter label="cpu" used={usage.cpu} max={cpuLimit} of={cores(cpuLimit)} text={cores(usage.cpu)} />
          </>
        )}
      </dl>
    </div>
  )
}
