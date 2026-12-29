// the theme's icon font only has the icons it was built with, anything else
// shows up as an empty box
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { brotliDecompressSync } from 'node:zlib'

const here = import.meta.dirname
const font = join(here, 'node_modules/vitepress-theme-pawbar/src/fonts/symbols-nerd-font.woff2')

// cmap out of a woff2, https://www.w3.org/TR/WOFF2/
function codepoints(file) {
  const b = readFileSync(file)
  let at = 48
  const base128 = () => {
    let n = 0, c
    do { c = b[at++]; n = n * 128 + (c & 127) } while (c & 128)
    return n
  }
  let offset = 0, cmap = -1
  for (let i = b.readUInt16BE(12); i > 0; i--) {
    const flags = b[at++], tag = flags & 63, version = flags >> 6
    if (tag === 63) at += 4
    let size = base128()
    // glyf and loca are transformed unless the version is 3, the rest unless it's 0
    if (tag === 10 || tag === 11 ? version !== 3 : version !== 0) size = base128()
    if (tag === 0) cmap = offset
    offset += size
  }
  assert.notEqual(cmap, -1, 'no cmap in the icon font')
  const t = brotliDecompressSync(b.subarray(at, at + b.readUInt32BE(20))).subarray(cmap)
  const found = new Set()
  for (let i = 0; i < t.readUInt16BE(2); i++) {
    const s = t.readUInt32BE(4 + i * 8 + 4)
    if (t.readUInt16BE(s) !== 12) continue
    for (let g = 0; g < t.readUInt32BE(s + 12); g++) {
      const p = s + 16 + g * 12
      for (let c = t.readUInt32BE(p); c <= t.readUInt32BE(p + 4); c++) found.add(c)
    }
  }
  assert.ok(found.size, 'no icons in the icon font')
  return found
}

test('the icon font has every icon in the docs', () => {
  const have = codepoints(font), missing = []
  for (const dir of ['.', 'docs']) {
    for (const name of readdirSync(join(here, dir), { recursive: dir !== '.' }).filter(f => f.endsWith('.md'))) {
      readFileSync(join(here, dir, name), 'utf8').split('\n').forEach((line, i) => {
        for (const c of line.match(/\p{Co}/gu) ?? []) {
          const cp = c.codePointAt(0)
          if (!have.has(cp)) missing.push(`${join(dir, name)}:${i + 1} ${c} U+${cp.toString(16).toUpperCase()}`)
        }
      })
    }
  }
  assert.equal(missing.length, 0, `add these to symbols-nerd-font.woff2 in vitepress-theme-pawbar:\n${missing.join('\n')}`)
})
