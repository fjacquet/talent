/** As the server compares texts: no case, no accent, no sign. */
const fold = (text: string) =>
  text.normalize('NFKD').replace(/\p{Mn}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

/** What a rule made from an operation looks for. The bank writes the same text next month, not the payee
 * as somebody renamed it. */
export function ruleText(payee = '', bank = '') {
  const named = payee && (!bank || fold(bank).includes(fold(payee)))
  // What comes before the first digit: a date or a reference is that of one payment.
  const lasting = bank.split(/\s*\S*\p{N}/u)[0].trim()
  const text = named ? payee : fold(lasting).replace(/ /g, '').length >= 2 ? lasting : bank
  return text.slice(0, 200).trim()
}
