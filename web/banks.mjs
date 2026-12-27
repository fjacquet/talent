// Writes public/banks.csv from the official lists of banks. Run by hand:
//   npm run banks -- <SIX bank master, bm.csv> <FGDR list of members, as text (pdftotext -layout)>
// Sources:
// - Switzerland and Liechtenstein: bank master of SIX Interbank Clearing, free to use.
// - France: list of the members of the Fonds de garantie des dépôts et de résolution (those with a CIB).
// - bank-extra.csv: the banks no such list gives, each with its source.
// - bank-sites.csv: "name or code;site", written by hand; a name ending in * stands for all that start so.
import { readFileSync, writeFileSync } from 'node:fs'

const [bm, fgdr] = process.argv.slice(2)
if (!fgdr) throw new Error('usage: npm run banks -- <bm.csv> <fgdr.txt>')

const lines = (path) => readFileSync(path, 'utf8').replace(/^\uFEFF/, '').split(/\r?\n/)
const ours = (name) => lines(new URL(name, import.meta.url)).filter((l) => l && !l.startsWith('#'))
const banks = []

// Switzerland: one bank per headquarters, holding the numbers of its branches.
const [head, ...rows] = lines(bm).filter(Boolean).map((l) => l.split(';'))
const column = (name) => {
  const n = head.indexOf(name)
  if (n < 0) throw new Error(`no column ${name} in the bank master`)
  return n
}
const [iid, renamed, headquarters, name] = ['IID/QR-IID', 'New IID/QR-IID', 'Headquarters', 'Name of bank/institution'].map(column)
const byIid = new Map(rows.map((r) => [r[iid], r]))
const swiss = new Map()
for (const row of rows) {
  // QR-IIDs stand in references of bills, never in the number of an account.
  if (row[iid] >= '30000' && row[iid] <= '31999' && row[iid].length === 5) continue
  // A number given up after a merger still stands in old account numbers: it leads to the new one.
  let now = row
  while (now[renamed]) now = byIid.get(now[renamed])
  const main = byIid.get(now[headquarters])
  if (!swiss.has(main[iid])) swiss.set(main[iid], { country: 'CH', codes: [], name: main[name] })
  swiss.get(main[iid]).codes.push(row[iid].padStart(5, '0'))
}
banks.push(...swiss.values())

// France: "CIB  name". A long name goes on in one indented line; a run of them is the members without a CIB.
const text = lines(fgdr)
const indented = (l = '') => /^ {4,}[^ ]/.test(l) && !/CIB +DENOMINATION/.test(l)
text.forEach((line, i) => {
  const entry = line.match(/^ *(\d{5}) +(.+?) *$/)
  if (!entry) return
  let [, code, label] = entry
  const next = text[i + 1]
  if (indented(next) && !indented(text[i + 2])) label += (label.endsWith('-') ? '' : ' ') + next.trim()
  banks.push({ country: 'FR', codes: [code], name: label })
})

for (const line of ours('bank-extra.csv')) {
  const [country, codes, label, site] = line.split(';')
  banks.push({ country, codes: codes ? codes.split(' ') : [], name: label, site })
}

const sites = ours('bank-sites.csv').map((l) => l.split(';'))
const used = new Set()
for (const bank of banks) {
  const found = sites.find(([key]) =>
    key.endsWith('*') ? bank.name.startsWith(key.slice(0, -1)) : key === bank.name || bank.codes.includes(key),
  )
  if (found) used.add(found)
  bank.site ??= found?.[1] ?? ''
  if (bank.name.includes(';')) throw new Error(`a semicolon in ${bank.name}`)
  bank.codes.sort()
}
const unused = sites.filter((s) => !used.has(s))
if (unused.length) throw new Error(`bank-sites.csv names no bank with: ${unused.map(([key]) => key).join(', ')}`)

const order = (a, b) => (a < b ? -1 : a > b ? 1 : 0)
banks.sort((a, b) => order(a.country, b.country) || a.name.localeCompare(b.name, 'fr') || order(a.codes[0], b.codes[0]))
const out = banks.map((b) => [b.country, b.codes.join(' '), b.name, b.site].join(';'))
writeFileSync(new URL('public/banks.csv', import.meta.url), ['country;code;name;site', ...out, ''].join('\n'))
for (const country of new Set(banks.map((b) => b.country))) console.log(country, banks.filter((b) => b.country === country).length)
