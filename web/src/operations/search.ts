// One field for text and amount, "coop > 50". What is not understood stays text: typing is never an error.
import { currencies } from '../money/money'

export type Search = {
  text?: string
  /** An amount typed alone also finds the operations of exactly that amount. */
  or_amount?: string
  amount_gt?: string
  amount_gte?: string
  amount_lt?: string
  amount_lte?: string
  amount_currency?: string
}

// "1'200", "49.90", "49,90". "1,200" is a thousand to some: it stays text.
const number = String.raw`(?:[0-9]{1,3}(?:['’][0-9]{3})+|[0-9]+)(?:\.[0-9]{1,3}|,[0-9]{1,2})?`
const currency = String.raw`(\s*)([A-Za-z]{3})`
const alone = new RegExp(`^(${number})(?:${currency})?$`)
const compared = new RegExp(String.raw`(?<!\S)(?:(>=|<=|>|<|=)\s*(${number})|(${number})\.\.(${number}))(?:${currency})?(?!\S)`, 'g')
const bounds = { '>': ['amount_gt'], '>=': ['amount_gte'], '<': ['amount_lt'], '<=': ['amount_lte'], '=': ['amount_gte', 'amount_lte'] } as const

// As the server reads it, or nothing when no amount is that long.
function value(typed: string) {
  const plain = typed.replace(/['’]/g, '').replace(',', '.')
  return plain.split('.')[0].length <= 15 ? plain : undefined
}
const code = (typed?: string) => currencies.find((c) => c === typed?.toUpperCase())

export function parseSearch(typed: string): Search {
  const trimmed = typed.trim()
  const single = alone.exec(trimmed)
  if (single) {
    const [, amount, , word] = single
    const plain = value(amount)
    if (plain && (!word || code(word))) return { text: amount, or_amount: plain, ...(word && { amount_currency: code(word) }) }
  }

  const found: Search = {}
  const rest = trimmed.replace(compared, (all: string, sign?: keyof typeof bounds, one?: string, low?: string, high?: string, space?: string, word?: string) => {
    const set = sign ? bounds[sign].map((name) => [name, value(one!)] as const) : ([['amount_gte', value(low!)], ['amount_lte', value(high!)]] as const)
    const money = code(word)
    if (
      set.some(([name, amount]) => !amount || found[name]) ||
      (!sign && Number(value(low!)) > Number(value(high!))) ||
      (money && found.amount_currency && found.amount_currency !== money) ||
      // Letters stuck to the number that name no currency.
      (word && !money && !space)
    )
      return all
    for (const [name, amount] of set) found[name] = amount
    if (money) found.amount_currency = money
    return word && !money ? ` ${word}` : ''
  })
  const text = rest === trimmed ? trimmed : rest.trim().replace(/\s+/g, ' ')
  return { ...(text && { text }), ...found }
}
