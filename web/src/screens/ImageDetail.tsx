// SPDX-License-Identifier: AGPL-3.0-or-later
import { ArrowRight, Package, WifiOff } from 'lucide-react'
import type { ImageRelease, Status } from '../lib/api'
import { ApiError } from '../lib/api'
import { ago } from '../lib/format'
import { releaseAge, releaseDate, repoHome, usePickedClusters } from '../lib/images'
import { useBack } from '../lib/nav'
import { refPath } from '../lib/paths'
import { useImageDetail } from '../lib/queries'
import { Badge } from '../components/Badge'
import { Card } from '../components/Card'
import { Chip } from '../components/Chip'
import { Empty } from '../components/Empty'
import { ImageNotes } from '../components/ImageNotes'
import { ResourceRow } from '../components/ResourceRow'
import { TopBar } from '../components/TopBar'

/**
 * One image over the clusters picked: how to move up from the release in
 * use, the workloads running it, the releases around it, and what the
 * registry said and when.
 */
export function ImageDetail({ repo, embedded = false }: { repo: string; embedded?: boolean }) {
  const { picked, ready, error: pickError } = usePickedClusters()
  const q = useImageDetail(repo, picked, ready)
  const back = useBack({ to: '/images', label: 'Images' })
  const d = q.data
  const r = d?.image
  const error = pickError ?? q.error
  const notRunning = error instanceof ApiError && error.status === 404

  return (
    <div className={embedded ? '' : 'px-4 pb-6'}>
      {!embedded && <TopBar back={back} />}
      {(q.isPending || !ready) && !error && repo && <div className="card mt-3 h-[240px]" aria-hidden="true" />}
      {(!repo || (error && !d)) && (
        <Card className={embedded ? '' : 'mt-3'}>
          <Empty
            icon={notRunning ? <Package size={22} /> : <WifiOff size={22} />}
            title={notRunning ? 'Not running in the clusters picked' : 'Cannot load the image'}
          >
            {notRunning ? 'Pick more clusters on the Images screen.' : (error?.message ?? 'No image named.')}
          </Empty>
        </Card>
      )}
      {d && r && (
        <div className={`flex flex-col gap-2.5 ${embedded ? '' : 'mt-3'}`}>
          <Card>
            <div className="px-3.5 pt-3.5 pb-3">
              <div className="flex flex-wrap gap-1.5">
                <Chip>{repoHome(r.repo)}</Chip>
                {r.via && <Chip>via {r.via}</Chip>}
              </div>
              <h1 className="t-title mt-2 break-words">{r.name}</h1>
              <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                <Badge status={inUse(r.status)} />
                {r.newest && <Chip>newer: {r.newest.tag}</Chip>}
                {r.upToDate && <Chip>up to date</Chip>}
                <Chip>
                  {r.workloads} {r.workloads === 1 ? 'workload' : 'workloads'} · {(r.otherTags ?? 0) + 1} {(r.otherTags ?? 0) === 0 ? 'tag' : 'tags'}
                </Chip>
              </div>
            </div>
            <ImageNotes r={r} />
          </Card>

          {(r.newest || r.inLine) && (
            <Card>
              <Head title={`Ways up from ${r.inUse.tag}`} aside={r.inUse.released ? `released ${releaseDate(r.inUse.released)}` : undefined} />
              {r.inLine && <Path label="Same line" from={r.inUse.tag} to={r.inLine.tag} released={r.inLine.released} note="patch releases" />}
              {r.newest && (
                <Path label="Newest" from={r.inUse.tag} to={r.newest.tag} released={r.newest.released} note={majorOf(r.newest.tag) !== majorOf(r.inUse.tag) ? 'new major version' : ''} />
              )}
            </Card>
          )}

          <Card>
            <Head title="Where it runs" aside={d.uses.length > 1 ? 'oldest first' : undefined} />
            <ul className="divide-y divide-rule border-t border-rule">
              {d.uses.map((u) => (
                <li key={`${u.cluster}/${u.ref.kind}/${u.ref.namespace}/${u.ref.name}/${u.container}`}>
                  <ResourceRow
                    to={refPath(u.cluster, u.ref)}
                    back={r.name}
                    name={u.ref.name}
                    status={u.status}
                    sub={[u.cluster, u.ref.namespace, u.ref.kind, u.container !== u.ref.name ? u.container : ''].filter(Boolean).join(' · ')}
                    aside={u.tag}
                  />
                </li>
              ))}
            </ul>
          </Card>

          {d.releases.length > 0 && d.lookups && (
            <Card>
              <Head title="Releases" aside="from the registry" />
              <ul className="border-t border-rule">
                {d.releases.map((x) => (
                  <ReleaseRow key={x.tag} x={x} />
                ))}
              </ul>
              {(d.moreReleases ?? 0) > 0 && (
                <p className="t-mono border-t border-rule px-3.5 py-2 pl-[38px] text-[10.5px] text-dim">… {d.moreReleases} more releases above the one in use</p>
              )}
            </Card>
          )}

          <Card>
            <Head title="Registry" aside={!d.lookups ? 'lookups off' : r.readAt ? `read ${ago(r.readAt)}` : 'not read yet'} />
            <dl className="t-mono grid grid-cols-[104px_minmax(0,1fr)] gap-x-2.5 gap-y-2 border-t border-rule px-3.5 py-3 text-[11.5px]">
              <dt className="t-label pt-0.5">Repository</dt>
              <dd className="break-all">{r.repo}</dd>
              {digests(d.uses).map(([tag, digest]) => (
                <Row key={tag} label={`Digest ${tag}`} value={`${digest.slice(0, 15)}…${digest.slice(-6)}`} />
              ))}
              {d.nextCheck && <Row label="Next check" value={until(d.nextCheck)} />}
            </dl>
          </Card>
          <p className="t-mono px-1 pt-1 text-[10.5px] leading-relaxed text-dim">
            Release date = when the image was built, read from the registry. Tags that are not versions (latest) are dated by the digest that runs.
          </p>
        </div>
      )}
    </div>
  )
}

const inUse = (s: Status): Status => (s.label === '?' ? s : { ...s, label: `${s.label} in use` })

const majorOf = (tag: string) => tag.replace(/^v/, '').split(/[.-]/)[0]

function Head({ title, aside }: { title: string; aside?: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3 px-3.5 pt-3 pb-2">
      <h2 className="t-h2">{title}</h2>
      {aside && <span className="t-mono text-[10.5px] text-dim">{aside}</span>}
    </div>
  )
}

function Path({ label, from, to, released, note }: { label: string; from: string; to: string; released?: string; note: string }) {
  const age = releaseAge(released)
  return (
    <div className="flex items-center gap-3 border-t border-rule px-3.5 py-2.5">
      <span className="t-label w-[66px] shrink-0">{label}</span>
      <div className="min-w-0 flex-1">
        <div className="t-mono flex items-center gap-1.5 text-[14px] font-semibold">
          {from}
          <ArrowRight size={14} className="text-dim" aria-hidden="true" />
          {to}
        </div>
        <div className="t-mono mt-0.5 text-[10.5px] text-muted">{[releaseDate(released), note].filter(Boolean).join(' · ')}</div>
      </div>
      {age && <span className="t-mono shrink-0 text-[11px] text-muted">{age}</span>}
    </div>
  )
}

function ReleaseRow({ x }: { x: ImageRelease }) {
  const used = (x.inUse?.length ?? 0) > 0
  const note = used ? x.inUse!.join(' · ') : x.newest ? 'newest' : x.inLine ? 'newest in line' : ''
  return (
    <li className={`t-mono grid grid-cols-[14px_64px_minmax(0,1fr)_auto] items-center gap-2 border-t border-rule px-3.5 py-2 text-[11.5px] first:border-t-0 ${used ? 'text-text' : 'text-muted'}`}>
      <span className={`size-[9px] rounded-full border-2 ${used ? 'border-ink bg-ink' : 'border-edge'}`} aria-label={used ? 'in use' : undefined} />
      <span className="truncate font-semibold text-text">{x.tag}</span>
      <span>{releaseDate(x.released) || 'date unknown'}</span>
      <span className="truncate text-right">{note}</span>
    </li>
  )
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="t-label pt-0.5">{label}</dt>
      <dd className="truncate">{value}</dd>
    </>
  )
}

/** One digest per tag in use: the first workload's. */
function digests(uses: { tag: string; digest?: string }[]): [string, string][] {
  const out = new Map<string, string>()
  for (const u of uses) if (u.digest && !out.has(u.tag)) out.set(u.tag, u.digest)
  return [...out.entries()]
}

/** "in 5 h 48 min", or "due now". */
function until(iso: string, now: Date = new Date()): string {
  const min = Math.round((Date.parse(iso) - now.getTime()) / 60_000)
  if (!(min > 0)) return 'due now'
  const h = Math.floor(min / 60)
  return h > 0 ? `in ${h} h ${min % 60} min` : `in ${min} min`
}
