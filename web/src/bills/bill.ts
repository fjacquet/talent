// A Swiss QR-bill (SIX, version 0200): the text of its code, read into what an entry needs. That text
// comes from outside: it is data, and nothing in it is guessed.
import type { Account } from '../api/queries'
import { parseMoney } from '../money/money'
import type { Input } from '../offline/queue'
import { canEdit } from '../operations/actions'

export type Bill = { iban: string; creditor: string; amount?: string; currency: 'CHF' | 'EUR'; reference: string; message: string }

/** What the API accepts of a text: no control nor format character, and no longer than it takes. */
const field = (text: string, max: number) => [...text.replace(/[\p{Cc}\p{Cf}]/gu, '').trim()].slice(0, max).join('')

export function parseBill(text: string): Bill | undefined {
  if (text.length > 2000) return undefined
  // In the order of the standard; the lines left blank are the addresses and the debtor.
  const lines = text.split(/\r?\n/)
  const [type, version, , iban] = lines
  const [amount, currency] = lines.slice(18, 20)
  const [reference = '', message = '', trailer] = lines.slice(28, 31)
  if (type !== 'SPC' || version !== '0200' || trailer !== 'EPD') return undefined
  if (!/^(CH|LI)[0-9A-Z]{19}$/i.test(iban) || (currency !== 'CHF' && currency !== 'EUR')) return undefined
  if (amount && !/^[0-9]{1,9}(\.[0-9]{1,2})?$/.test(amount)) return undefined
  return {
    iban: iban.toUpperCase(),
    creditor: field(lines[5], 100),
    // Zero marks a notice that asks for no payment.
    ...(/[1-9]/.test(amount) && { amount: parseMoney(amount, currency).amount }),
    currency,
    reference: field(reference, 2000),
    message: field(message, 2000),
  }
}

export type BillProblem = 'billUnreadable' | 'billNotABill' | 'billLocked' | 'billTooLarge' | 'billNoAccount'

/** Why a file gives no bill; its name is the key of the sentence. */
export class BillError extends Error {
  constructor(readonly problem: BillProblem) {
    super(problem)
  }
}

/** The bills among the codes of a file, each once: a page may also bear a TWINT code or a link. */
export function billsIn(texts: string[]): Bill[] {
  if (!texts.length) throw new BillError('billUnreadable')
  const bills = [...new Set(texts)].flatMap((text) => parseBill(text) ?? [])
  if (!bills.length) throw new BillError('billNotABill')
  return bills
}

export type BillStart = Partial<Pick<Input, 'account_id'>> & Pick<Input, 'payee' | 'note' | 'project_id' | 'splits'> & {
  amount?: Input['amount']
  /** Of a row of a bank file: a bill does not say when to pay. */
  operated_on?: string | null
}

/** The start of an expense from a bill: on the preferred account, else as the form chooses; none in another currency. */
export function billInput(bill: Bill, accounts: Account[], preferred: string | null): BillStart | undefined {
  const usable = accounts.filter((a) => canEdit(a) && a.currency === bill.currency)
  const account = usable.find((a) => a.id === preferred) ?? usable.find((a) => a.type !== 'loan') ?? usable[0]
  if (!account) return undefined
  return {
    account_id: account.id,
    ...(bill.amount && { amount: parseMoney(`-${bill.amount}`, bill.currency) }),
    payee: bill.creditor,
    note: bill.message || bill.reference,
    splits: [],
  }
}
