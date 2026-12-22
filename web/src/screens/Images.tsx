// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type ReactNode } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowRight, Check, MousePointerClick, Package, WifiOff } from 'lucide-react'
import type { ImageCluster, ImageRow, Images as ImagesData } from '../lib/api'
import { ago } from '../lib/format'
import { imagePath, noneShown, releaseAge, releaseDate, repoHome, usePickedClusters, workloadsLabel } from '../lib/images'
import { useIsDesktop } from '../lib/media'
import { useImages } from '../lib/queries'
import { Badge } from '../components/Badge'
import { Card, SectionHead } from '../components/Card'
import { Empty } from '../components/Empty'
import { ImageNotes } from '../components/ImageNotes'
import { Segmented } from '../components/Segmented'
import { TopBar } from '../components/TopBar'
import { ImageDetail } from './ImageDetail'

/** /images/detail?repo=…: the image alone on a phone, beside the list on the desktop. */
export function ImageDetailRoute() {
  const desktop = useIsDesktop()
  const [params] = useSearchParams()
  if (desktop) return <Images />
  return <ImageDetail repo={params.get('repo') ?? ''} />
}

type Show = 'all' | 'newer' | 'unmaintained'

/**
 * Every image running in the clusters picked, the oldest release in use
 * first: when it came out (the colour, graded by the server), what is newer,
 * and where it runs. On the desktop the list is a table with the image
 * picked beside it.
 */
export function Images() {
  const { picked, ready, error: pickError, toggle } = usePickedClusters()
  const q = useImages(picked, ready)
  const desktop = useIsDesktop()
  const [show, setShow] = useState<Show>('all')
  const [params] = useSearchParams()
  const selected = params.get('repo') ?? ''
  const d = q.data
  // Without the cluster list a pick needs, the images are never asked for.
  const error = pickError ?? q.error

  const rows = (d?.images ?? []).filter((r) => (show === 'newer' ? r.newest !== undefined : show === 'unmaintained' ? r.unmaintained : true))
  const picks = d?.clusters.filter((c) => c.selected).length ?? 0
  const scope = d ? (picks === d.clusters.length ? `${d.clusters.length} ${d.clusters.length === 1 ? 'cluster' : 'clusters'}` : `${picks} of ${d.clusters.length} clusters`) : ''
  const sub = d
    ? [`${d.summary.total} ${d.summary.total === 1 ? 'image' : 'images'}`, scope, d.lookups ? (d.readAt ? `read ${ago(d.readAt)}` : 'registries not read yet') : 'registry lookups off'].join(' · ')
    : '…'

  const filters = d && (
    <>
      <div className="mt-3">
        <Segmented<Show>
          label="Show"
          fit
          value={show}
          onChange={setShow}
          options={[
            { value: 'all', label: `All ${d.summary.total}` },
            { value: 'newer', label: `Newer out ${d.summary.newer}` },
            { value: 'unmaintained', label: `Unmaintained ${d.summary.unmaintained}` },
          ]}
        />
      </div>
      <ClusterChips clusters={d.clusters} toggle={toggle} />
    </>
  )

  const body = (
    <>
      {(q.isPending || !ready) && !error && <div className="card mt-5 h-[240px]" aria-hidden="true" />}
      {error && !d && (
        <Card className="mt-5">
          <Empty icon={<WifiOff size={22} />} title="Cannot load the images">
            {error.message}
          </Empty>
        </Card>
      )}
      {d && d.summary.total === 0 && (
        <Card className="mt-5">
          <Empty icon={<Package size={22} />} title={picks === 0 ? 'No cluster picked' : 'No images running'}>
            {picks === 0 ? 'Pick a cluster above to see its images.' : 'The clusters picked run no workloads yet.'}
          </Empty>
        </Card>
      )}
      {d && d.summary.total > 0 && rows.length === 0 && show !== 'all' && (
        <Card className="mt-5">
          <Empty icon={<Check size={22} />} title={noneShown(show)} />
        </Card>
      )}
    </>
  )

  if (desktop) {
    return (
      <div className="grid min-h-full grid-cols-[minmax(0,1fr)_380px] gap-3">
        <div className="card min-w-0 self-start overflow-hidden pb-2">
          <div className="px-4 pt-3">
            <h1 className="t-title">Images</h1>
            <p className="t-sub mt-1">{sub}</p>
            {filters}
          </div>
          <div className="px-4">{body}</div>
          {d && rows.length > 0 && <ImageTable rows={rows} selected={selected} />}
        </div>
        <aside className="sticky top-0 max-h-[calc(100dvh-24px)] self-start overflow-y-auto rounded-card" aria-label="Image">
          {selected ? (
            <ImageDetail repo={selected} embedded />
          ) : (
            <div className="card grid min-h-[240px] place-items-center p-6 text-center">
              <div className="text-dim">
                <MousePointerClick size={22} className="mx-auto" aria-hidden="true" />
                <p className="t-mono mt-3 text-[11.5px]">Pick an image to see it here.</p>
              </div>
            </div>
          )}
        </aside>
      </div>
    )
  }

  return (
    <div className="px-4 pb-6">
      <TopBar />
      <h1 className="t-title mt-2">Images</h1>
      <p className="t-sub mt-1">{sub}</p>
      {d && d.summary.total > 0 && <Summary d={d} />}
      {filters}
      {body}
      {d && rows.length > 0 && (
        <>
          <SectionHead title="Oldest release first" aside={scope} />
          <div className="flex flex-col gap-2">
            {rows.map((r) => (
              <ImageCard key={r.repo} r={r} />
            ))}
          </div>
        </>
      )}
    </div>
  )
}

/** The rows by the age of their release in use: a stacked bar and four tiles. */
function Summary({ d }: { d: ImagesData }) {
  const s = d.summary
  const seg = (n: number, cls: string, label: string) =>
    n > 0 && <i key={label} title={`${n} ${label}`} className={`h-full ${cls}`} style={{ flexGrow: n }} />
  return (
    <Card bad={s.bad > 0} className="mt-3">
      <div className="p-3">
        <div className="flex h-1.5 gap-[2px] overflow-hidden rounded-full bg-track" aria-label={`${s.total} images`}>
          {seg(s.bad, 'bg-bad', 'over 2 months')}
          {seg(s.warn, 'bg-warn-fill', '1–2 months')}
          {seg(s.ok, 'bg-ok', 'last month')}
          {seg(s.unknown, 'bg-cell-unknown', 'unknown')}
        </div>
        <div className="mt-3 grid grid-cols-2 gap-2">
          <Tile n={s.bad} label="Over 2 months" note="release in use" fill="bg-bad" alarm={s.bad > 0} />
          <Tile n={s.warn} label="1–2 months" note="release in use" fill="bg-warn-fill" />
          <Tile n={s.ok} label="Last month" note="release in use" fill="bg-ok" />
          <Tile n={s.unknown} label="Unknown" note={d.lookups ? 'private · no date' : 'lookups off'} fill="bg-done-fill" />
        </div>
        <p className="t-mono mt-3 flex gap-4 px-0.5 text-[11px] text-muted">
          <span>
            <b className="font-semibold text-text">{s.newer}</b> have a newer release
          </span>
          <span>
            <b className="font-semibold text-text">{s.unmaintained}</b> look unmaintained
          </span>
        </p>
      </div>
    </Card>
  )
}

function Tile({ n, label, note, fill, alarm = false }: { n: number; label: string; note: string; fill: string; alarm?: boolean }) {
  return (
    <div className={`flex items-center gap-2.5 rounded-[10px] border p-2 ${alarm ? 'border-bad-edge bg-bad-soft' : 'border-rule'}`}>
      <b className={`t-mono grid h-8 min-w-9 place-items-center rounded-[7px] px-1.5 text-[13px] font-semibold ${n > 0 ? `${fill} text-on-status` : 'bg-track text-muted'}`}>
        {n}
      </b>
      <div className="min-w-0">
        <div className="text-[13px] leading-tight font-semibold">{label}</div>
        <div className="t-mono truncate text-[10px] leading-tight text-muted">{note}</div>
      </div>
    </div>
  )
}

/** One chip per cluster, picked or not; a row that scrolls sideways when the clusters do not fit. */
function ClusterChips({ clusters, toggle }: { clusters: ImageCluster[]; toggle: (c: string) => void }) {
  if (clusters.length < 2) return null
  return (
    <div className="-mx-4 mt-2 flex gap-1.5 overflow-x-auto px-4 pb-0.5 [scrollbar-width:none] lg:mx-0 lg:flex-wrap lg:px-0" role="group" aria-label="Clusters">
      {clusters.map((c) => (
        <button
          key={c.name}
          type="button"
          aria-pressed={c.selected}
          onClick={() => toggle(c.name)}
          className={`t-mono inline-flex h-[30px] shrink-0 items-center gap-1.5 rounded-segment border px-2.5 text-[11.5px] ${
            c.selected ? 'border-ink bg-ink text-on-ink' : `bg-card text-muted ${c.reachable ? 'border-edge' : 'border-dashed border-edge text-dim'}`
          }`}
        >
          {c.selected && <Check size={12} strokeWidth={3} aria-hidden="true" />}
          {c.name}
          <span className="opacity-65">{c.reachable ? c.images : 'unreachable'}</span>
        </button>
      ))}
    </div>
  )
}

/** "16.4 → 17.7 · 16.11 in the 16 line", "latest ● up to date", or the tag alone. */
function VersionLine({ r }: { r: ImageRow }) {
  const major = r.inLine?.tag.replace(/^v/, '').split('.')[0]
  return (
    <div className="t-mono mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] font-semibold">
      <span>{r.inUse.tag}</span>
      {r.newest && (
        <>
          <ArrowRight size={14} className="text-dim" aria-label="newer:" />
          <span>{r.newest.tag}</span>
        </>
      )}
      {r.inLine && (
        <span className="text-[10.5px] font-normal text-muted">
          · {r.inLine.tag} in the {major} line
        </span>
      )}
      {r.upToDate && <span className="text-[10.5px] font-medium text-ok">● up to date</span>}
    </div>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <span className="t-label block">{label}</span>
      <p className="t-mono mt-0.5 truncate text-[11px] text-muted">{children}</p>
    </div>
  )
}

/** A date and how old: "<b>2 Oct 2025</b> · 14 mo", or a word when unknown. */
function When({ iso, none }: { iso?: string; none: string }) {
  if (!iso) return <>{none}</>
  return (
    <>
      <b className="font-medium text-text">{releaseDate(iso)}</b> · {releaseAge(iso)}
    </>
  )
}

function ImageCard({ r }: { r: ImageRow }) {
  const newest = r.upToDate ? 'same release' : r.newest ? undefined : r.error ? '—' : 'nothing newer'
  return (
    <Link to={imagePath(r.repo)} className="card press block overflow-hidden">
      <div className="px-3.5 py-3">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="t-name truncate text-[18px] leading-tight">{r.name}</div>
            <div className="t-mono truncate text-[10.5px] text-dim">{r.repo}</div>
          </div>
          <Badge status={r.status} />
        </div>
        <VersionLine r={r} />
        {(r.inUse.released || r.newest || r.upToDate) && (
          <div className="mt-2 grid grid-cols-2 gap-2">
            <Fact label="In use">
              <When iso={r.inUse.released} none="date unknown" />
            </Fact>
            <Fact label="Newest">{newest ?? <When iso={r.newest?.released} none="date unknown" />}</Fact>
          </div>
        )}
        <div className="t-mono mt-2.5 border-t border-rule pt-2 text-[10.5px] text-dim">{where(r)}</div>
      </div>
      <ImageNotes r={r} />
    </Link>
  )
}

/** "homelab · cloud-arm · 2 statefulsets · 2 tags". */
function where(r: ImageRow): string {
  const parts = [...r.clusters, workloadsLabel(r.kinds, r.workloads)]
  if (r.otherTags) parts.push(`${r.otherTags + 1} tags`)
  if (r.via) parts.push(`via ${r.via}`)
  return parts.join(' · ')
}

function ImageTable({ rows, selected }: { rows: ImageRow[]; selected: string }) {
  const navigate = useNavigate()
  const th = 't-label border-y border-rule bg-band px-2 py-2 text-left font-medium whitespace-nowrap'
  const td = 't-mono border-b border-rule px-2 py-2 text-[11.5px] whitespace-nowrap text-muted'
  return (
    <table className="mt-3 w-full border-collapse">
      <thead>
        <tr>
          <th className={`${th} pl-4`}>Image</th>
          <th className={th}>In use · released</th>
          <th className={th}>Newest</th>
          <th className={th}>Where</th>
          <th className={`${th} pr-4 text-right`}>Age</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r) => {
          const on = r.repo === selected
          return (
            <tr
              key={r.repo}
              onClick={() => navigate(imagePath(r.repo))}
              aria-current={on ? 'true' : undefined}
              className={`press cursor-pointer ${on ? 'bg-raised shadow-[inset_3px_0_0_var(--color-text)]' : ''}`}
            >
              <td className={`${td} max-w-[220px] pl-4`}>
                <Link to={imagePath(r.repo)} className="t-name block truncate font-sans text-[14px] text-text" onClick={(e) => e.stopPropagation()}>
                  {r.name}
                </Link>
                <span className="block truncate text-[10px] text-dim">{repoHome(r.repo)}</span>
              </td>
              <td className={td}>
                <span className="block font-semibold text-text">
                  {r.inUse.tag}
                  {r.otherTags ? <span className="font-normal text-dim"> +{r.otherTags}</span> : null}
                </span>
                <span className="block text-[10px] text-dim">{releaseDate(r.inUse.released) || '—'}</span>
              </td>
              <td className={td}>
                {r.upToDate ? (
                  <span className="text-ok">● up to date</span>
                ) : r.newest ? (
                  <>
                    <b className="font-semibold text-text">{r.newest.tag}</b>
                    {r.newest.released && ` · ${releaseAge(r.newest.released)}`}
                  </>
                ) : r.unmaintained ? (
                  <span className="text-warn">▪ none since {new Date(r.lastRelease ?? '').getUTCFullYear()}</span>
                ) : (
                  <span>{r.error ? r.error.replace(/ — .*/, '') : '—'}</span>
                )}
              </td>
              <td className={`${td} max-w-[180px] truncate`}>
                {r.clusters.length === 1 ? r.clusters[0] : `${r.clusters.length} clusters`} · {r.workloads}
              </td>
              <td className={`${td} pr-4 text-right`}>
                <Badge status={r.status} />
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
