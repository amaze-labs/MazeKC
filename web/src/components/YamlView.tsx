// SPDX-License-Identifier: AGPL-3.0-or-later
import { useMemo, useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { toYaml } from '../lib/yaml'

/** One line of YAML with its key quieter than its value. */
function Line({ text }: { text: string }) {
  const m = /^(\s*(?:- )*)((?:"[^"]*"|[^\s:"][^:]*?):)(\s|$)(.*)$/.exec(text)
  if (!m) return <>{text}</>
  return (
    <>
      {m[1]}
      <span className="text-muted">{m[2]}</span>
      {m[3]}
      {m[4]}
    </>
  )
}

/**
 * The object as the server sent it, in YAML: managed fields gone, Secret
 * values already replaced by `<redacted: N bytes>`. Copying copies exactly
 * what is shown.
 */
export function YamlView({ object }: { object: unknown }) {
  const yaml = useMemo(() => toYaml(object), [object])
  const lines = useMemo(() => yaml.replace(/\n$/, '').split('\n'), [yaml])
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(yaml)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      /* no clipboard here (an insecure origin); nothing to say */
    }
  }
  return (
    <div className="card overflow-hidden">
      <div className="t-mono flex items-center justify-between border-b border-rule bg-band px-3.5 py-2 text-[10.5px] text-muted">
        <span>{lines.length} lines</span>
        <button type="button" onClick={copy} className="flex items-center gap-1.5 rounded-badge px-1.5 py-0.5 text-text hover:bg-raised">
          {copied ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
          {copied ? 'copied' : 'copy'}
        </button>
      </div>
      <pre className="t-mono overflow-x-auto px-3.5 py-3 text-[11.5px] leading-[1.6]">
        {lines.map((l, i) => (
          <div key={i}>
            <Line text={l || " "} />
          </div>
        ))}
      </pre>
    </div>
  )
}
