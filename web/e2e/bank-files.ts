// Invented bank files: no real bank, name, person or amount.
import { day } from './app'

export const iban = 'CH9300762011623852957'
export const otherIban = 'DE89370400440532013000'

type Entry = [daysAgo: number, amount: string, text: string]

const written = (amount: string) =>
  `<Amt Ccy="CHF">${amount.replace('-', '')}</Amt><CdtDbtInd>${amount.startsWith('-') ? 'DBIT' : 'CRDT'}</CdtDbtInd>`

/** A camt.053 statement; with `opening`, the balances are written too. */
export function camt(name: string, account: string, entries: Entry[], opening?: string) {
  const cents = (s: string) => Math.round(Number(s) * 100)
  const closing = opening && (entries.reduce((sum, [, amount]) => sum + cents(amount), cents(opening)) / 100).toFixed(2)
  const balance = (code: string, amount: string, at: number) =>
    `<Bal><Tp><CdOrPrtry><Cd>${code}</Cd></CdOrPrtry></Tp>${written(amount)}<Dt><Dt>${day(-at)}</Dt></Dt></Bal>`
  const days = entries.map(([ago]) => ago)
  const body = entries
    .map(
      ([ago, amount, text], i) =>
        `<Ntry>${written(amount)}<Sts>BOOK</Sts><BookgDt><Dt>${day(-ago)}</Dt></BookgDt><AcctSvcrRef>${name}-${i}</AcctSvcrRef><AddtlNtryInf>${text}</AddtlNtryInf></Ntry>`,
    )
    .join('')
  return {
    name,
    mimeType: 'text/xml',
    buffer: Buffer.from(
      `<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>` +
        `<FrToDt><FrDtTm>${day(-Math.max(...days))}T00:00:00</FrDtTm><ToDtTm>${day(-Math.min(...days))}T23:59:59</ToDtTm></FrToDt>` +
        `<Acct><Id><IBAN>${account}</IBAN></Id><Ccy>CHF</Ccy></Acct>` +
        (opening ? balance('OPBD', opening, Math.max(...days)) + balance('CLBD', closing!, Math.min(...days)) : '') +
        `${body}</Stmt></BkToCstmrStmt></Document>`,
    ),
  }
}

/** A CSV of a layout that nothing knows: its titles say little. */
export function csv(name: string, lines: [daysAgo: number, amount: string, text: string][]) {
  const date = (ago: number) => day(-ago).split('-').reverse().join('.')
  return {
    name,
    mimeType: 'text/csv',
    buffer: Buffer.from(['Jour;Somme;Motif', ...lines.map(([ago, amount, text]) => `${date(ago)};${amount};${text}`)].join('\n') + '\n'),
  }
}

/** A Revolut export of one move to a pocket. */
export function pocketMove(name: string) {
  const at = `${day(-3)} 10:00:00`
  return {
    name,
    mimeType: 'text/csv',
    buffer: Buffer.from(
      `Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\nTransfer,Savings,${at},${at},From CHF,20.00,0.00,CHF,COMPLETED,20.00\n`,
    ),
  }
}
