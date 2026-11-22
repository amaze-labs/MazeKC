// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { toYaml } from './yaml'

describe('toYaml', () => {
  it('writes nested maps with two-space indents, in key order', () => {
    expect(toYaml({ apiVersion: 'v1', kind: 'Pod', metadata: { name: 'photo-ml', namespace: 'media' } })).toBe(
      'apiVersion: v1\nkind: Pod\nmetadata:\n  name: photo-ml\n  namespace: media\n',
    )
  })

  it('writes lists of scalars and of maps as block sequences', () => {
    expect(toYaml({ args: ['--port', '3003'], ports: [{ name: 'http', containerPort: 80 }, { containerPort: 443 }] })).toBe(
      'args:\n  - --port\n  - "3003"\nports:\n  - name: http\n    containerPort: 80\n  - containerPort: 443\n',
    )
  })

  it('keeps numbers, booleans and null as they are', () => {
    expect(toYaml({ replicas: 3, ratio: 0.5, ready: false, paused: true, nodeName: null })).toBe(
      'replicas: 3\nratio: 0.5\nready: false\npaused: true\nnodeName: null\n',
    )
  })

  it('quotes strings that would read back as something else', () => {
    expect(toYaml({ a: 'true', b: 'null', c: '42', d: '1.5', e: 'yes', f: '', g: '~', h: '0x1F', i: '1e3' })).toBe(
      'a: "true"\nb: "null"\nc: "42"\nd: "1.5"\ne: "yes"\nf: ""\ng: "~"\nh: "0x1F"\ni: "1e3"\n',
    )
  })

  it('quotes strings with YAML syntax in them, and keys that need it', () => {
    expect(toYaml({ s: 'a: b', t: '- x', u: '#c', v: 'x #y', w: '{x}', x: ' padded', y: '*ref', 'app.kubernetes.io/name': 'web', 'a key': 1 })).toBe(
      's: "a: b"\nt: "- x"\nu: "#c"\nv: "x #y"\nw: "{x}"\nx: " padded"\n"y": "*ref"\napp.kubernetes.io/name: web\n"a key": 1\n',
    )
  })

  it('preserves the server redaction of Secret values, visibly and intact', () => {
    const y = toYaml({ kind: 'Secret', data: { password: '<redacted: 24 bytes>', url: '<redacted: 67 bytes>' } })
    expect(y).toBe('kind: Secret\ndata:\n  password: "<redacted: 24 bytes>"\n  url: "<redacted: 67 bytes>"\n')
  })

  it('writes multi-line strings as literal blocks, keeping the final newline right', () => {
    expect(toYaml({ conf: 'a=1\nb=2\n' })).toBe('conf: |\n  a=1\n  b=2\n')
    expect(toYaml({ conf: 'a=1\nb=2' })).toBe('conf: |-\n  a=1\n  b=2\n')
    expect(toYaml({ list: ['x\ny\n'] })).toBe('list:\n  - |\n    x\n    y\n')
  })

  it('falls back to a quoted string when a block would not read back the same', () => {
    expect(toYaml({ s: '  indented\nnext' })).toBe('s: "  indented\\nnext"\n')
    expect(toYaml({ s: 'a\n\n\n' })).toBe('s: "a\\n\\n\\n"\n')
    expect(toYaml({ s: 'tab\there' })).toBe('s: "tab\\there"\n')
    // The first line that sets the indentation may come after empty ones.
    expect(toYaml({ s: '\n  x\ny' })).toBe('s: "\\n  x\\ny"\n')
    expect(toYaml({ s: '\n\n\tx\ny\n' })).toBe('s: "\\n\\n\\tx\\ny\\n"\n')
  })

  it('still writes a block when the leading empty lines come before an unindented one', () => {
    expect(toYaml({ s: '\nx\n  y' })).toBe('s: |-\n\n  x\n    y\n')
  })

  it('writes empty maps and lists inline', () => {
    expect(toYaml({ annotations: {}, finalizers: [] })).toBe('annotations: {}\nfinalizers: []\n')
    expect(toYaml({ items: [[], {}] })).toBe('items:\n  - []\n  - {}\n')
  })

  it('nests lists in lists', () => {
    expect(toYaml({ m: [['a', 'b'], ['c']] })).toBe('m:\n  - - a\n    - b\n  - - c\n')
  })

  it('writes a top-level scalar or list too', () => {
    expect(toYaml('x')).toBe('x\n')
    expect(toYaml([1, 2])).toBe('- 1\n- 2\n')
  })
})
