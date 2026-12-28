/** As the server compares texts: no case, no accent, no sign. */
const fold = (text: string) =>
  text.normalize('NFKD').replace(/\p{Mn}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

/** What a rule made from an operation looks for. The bank writes the same text next month, not the payee
 * as somebody renamed it. */
export function ruleText(payee = '', bank = '') {
  const named = payee && (!bank || fold(bank).includes(fold(payee)))
  return (named ? payee : bank).slice(0, 200).trim()
}
