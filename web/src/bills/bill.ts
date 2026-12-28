// A Swiss QR-bill (SIX, version 0200): the text of its code, read into what an entry needs. That text
// comes from outside: it is data, and nothing in it is guessed.
import { parseMoney } from '../money/money'

export type Bill = { iban: string; creditor: string; amount?: string; currency: 'CHF' | 'EUR'; reference: string; message: string }

/** What the API accepts of a text: no control character, and no longer than it takes. */
const field = (text: string, max: number) => [...text.replace(/\p{Cc}/gu, '').trim()].slice(0, max).join('')

export function parseBill(text: string): Bill | undefined {
  if (text.length > 2000) return undefined
  // In the order of the standard; the lines left blank are the addresses and the debtor.
  const lines = text.split(/\r?\n/)
  const [type, version, , iban] = lines
  const [amount, currency] = lines.slice(18, 20)
  const [reference = '', message = '', trailer] = lines.slice(28, 31)
  if (type !== 'SPC' || version !== '0200' || trailer !== 'EPD') return undefined
  if (!/^(CH|LI)[0-9A-Z]{19}$/.test(iban) || (currency !== 'CHF' && currency !== 'EUR')) return undefined
  if (amount && !/^[0-9]{1,9}(\.[0-9]{1,2})?$/.test(amount)) return undefined
  return {
    iban,
    creditor: field(lines[5], 100),
    // Zero marks a notice that asks for no payment.
    ...(/[1-9]/.test(amount) && { amount: parseMoney(amount, currency).amount }),
    currency,
    reference: field(reference, 2000),
    message: field(message, 2000),
  }
}
