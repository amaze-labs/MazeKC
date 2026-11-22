// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * A Kubernetes object (already JSON) written as YAML, for reading. A small
 * emitter rather than a library: the input is plain JSON, so only maps,
 * lists, strings, numbers, booleans and null exist, and the only hard part
 * is knowing when a string must be quoted so it reads back as a string.
 *
 * Nothing is dropped or rewritten: the server's `<redacted: N bytes>` stands
 * in for every Secret value and comes out exactly as it went in.
 */

const RESERVED = /^(true|false|yes|no|on|off|y|n|null|~)$/i
const SPECIAL_NUMBER = /^[-+]?(\.inf|\.nan|0x[0-9a-f]+|0o[0-7]+)$/i
/** A date or time would read back as a timestamp in YAML 1.1. */
const TIMESTAMP = /^\d{4}-\d\d-\d\d/
/** Characters that start something else when they open a plain scalar. */
const INDICATOR = /^[,[\]{}#&*!|>'"%@`]/
// oxlint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u001f\u007f]/
const PLAIN_KEY = /^[A-Za-z0-9._/-]+$/

function needsQuotes(s: string): boolean {
  if (s === '') return true
  if (RESERVED.test(s) || SPECIAL_NUMBER.test(s) || TIMESTAMP.test(s)) return true
  if (Number.isFinite(Number(s))) return true
  if (INDICATOR.test(s)) return true
  // `-`, `?` and `:` open a plain scalar only when no space follows.
  if (/^[-?:](\s|$)/.test(s)) return true
  if (/^\s|\s$/.test(s)) return true
  if (s.includes(': ') || s.includes(' #') || s.endsWith(':')) return true
  return CONTROL.test(s)
}

/** A JSON string literal is a valid YAML double-quoted scalar. */
const quote = (s: string) => JSON.stringify(s)

function scalar(v: unknown): string {
  if (v === null || v === undefined) return 'null'
  if (typeof v === 'string') return needsQuotes(v) ? quote(v) : v
  if (typeof v === 'number') return Number.isFinite(v) ? String(v) : quote(String(v))
  if (typeof v === 'boolean') return String(v)
  return quote(String(v))
}

const key = (k: string) => (PLAIN_KEY.test(k) && !needsQuotes(k) ? k : quote(k))

/**
 * The header (`|` or `|-`) and lines of a literal block for a multi-line
 * string, or null when a block would not read back the same: a first
 * non-empty line starting with a space or a tab (it would set the
 * indentation, and a later line with less would end the block), more than one final
 * newline, or a control character other than a tab.
 */
function literal(s: string): { head: string; lines: string[] } | null {
  if (!s.includes('\n') || s.includes('\r')) return null
  // oxlint-disable-next-line no-control-regex
  if (/[\u0000-\u0008\u000b-\u001f\u007f]/.test(s)) return null
  if (s.endsWith('\n\n')) return null
  const keep = s.endsWith('\n')
  const body = keep ? s.slice(0, -1) : s
  const lines = body.split('\n')
  // The first non-empty line sets the block's indentation, wherever it is.
  if (/^[ \t]/.test(lines.find((l) => l !== '') ?? '')) return null
  return { head: keep ? '|' : '|-', lines }
}

const isMap = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)
const isEmpty = (v: unknown) => (Array.isArray(v) ? v.length === 0 : isMap(v) && Object.keys(v).length === 0)
const inline = (v: unknown) => (Array.isArray(v) ? '[]' : isMap(v) ? '{}' : scalar(v))

/** A value after `key:` or `-`: on the same line, a literal block, or nested lines. */
function value(prefix: string, v: unknown, indent: number, out: string[]) {
  const pad = ' '.repeat(indent + 2)
  if (typeof v === 'string') {
    const block = literal(v)
    if (block) {
      out.push(`${prefix} ${block.head}`)
      for (const l of block.lines) out.push(l === '' ? '' : pad + l)
      return
    }
  }
  if ((Array.isArray(v) || isMap(v)) && !isEmpty(v)) {
    out.push(prefix)
    emit(v, indent + 2, out)
    return
  }
  out.push(`${prefix} ${inline(v)}`)
}

function emit(v: unknown, indent: number, out: string[]) {
  const pad = ' '.repeat(indent)
  if (isMap(v)) {
    for (const [k, val] of Object.entries(v)) value(`${pad}${key(k)}:`, val, indent, out)
    return
  }
  if (Array.isArray(v)) {
    for (const item of v) {
      if ((Array.isArray(item) || isMap(item)) && !isEmpty(item)) {
        // The item's first line shares the dash's line: `- name: x`, `- - a`.
        const lines: string[] = []
        emit(item, indent + 2, lines)
        lines[0] = `${pad}- ${lines[0].slice(indent + 2)}`
        out.push(...lines)
      } else {
        value(`${pad}-`, item, indent, out)
      }
    }
    return
  }
  out.push(pad + inline(v))
}

/** `v` as a YAML document, ending with a newline. */
export function toYaml(v: unknown): string {
  const out: string[] = []
  emit(v, 0, out)
  return out.join('\n') + '\n'
}
