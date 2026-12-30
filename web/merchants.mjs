// Opens once each site of internal/ledger/names/merchants.csv and says which do not answer. Run by hand,
// after changing the list: npm run merchants. It sends nothing but the request of each home page.
import { readFileSync } from 'node:fs'

const list = readFileSync(new URL('../internal/ledger/names/merchants.csv', import.meta.url), 'utf8')
const sites = [...new Set(list.split(/\r?\n/).filter((l) => l && !l.startsWith('#')).map((l) => l.split(';')[1]))]
const silent = []
let ok = 0

async function open(site) {
  try {
    const answer = await fetch(`https://${site}/`, { headers: { 'User-Agent': 'Mozilla/5.0 (compatible)' }, signal: AbortSignal.timeout(15_000) })
    await answer.body?.cancel()
    if (answer.ok) ok++
    else silent.push(`${site} ${answer.status}`)
  } catch (failure) {
    silent.push(`${site} ${failure.cause?.code ?? failure.name}`)
  }
}

const waiting = [...sites]
await Promise.all(Array.from({ length: 8 }, async () => {
  while (waiting.length) await open(waiting.shift())
}))
console.log(`${list.split(/\r?\n/).filter((l) => l && !l.startsWith('#')).length} brands, ${sites.length} sites, ${ok} answered 200`)
for (const line of silent.sort()) console.log(line)
