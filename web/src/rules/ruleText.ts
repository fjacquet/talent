/** As the server compares texts: no case, no accent, no sign. */
const fold = (text: string) =>
  text.normalize('NFKD').replace(/\p{Mn}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

// What a bank puts before the name, the same on every payment of a kind.
const generic = /^(?:(?:PMT CARTE|PMT TWINT|BCV-NET|VIRT BANC|PRLV SEPA|ACHAT|TWINT)(?![\p{L}\p{N}])[\s:*-]*)+/iu
const bare = (text: string) => text.trim().replace(generic, '')

/** The first stretch of the text without digits that says something: a date or a reference is that of one payment. */
const lasting = (bank: string) =>
  bare(bank)
    .split(/[^\s-]*\p{N}\S*/u)
    .map((part) => bare(part.replace(/^[^\p{L}]+|[^\p{L}\p{M}]+$/gu, '')))
    .find((part) => fold(part).replace(/ /g, '').length >= 2) ?? ''

/** What a rule made from an operation looks for, "" for nothing worth it. The bank writes the same text next
 * month, not the payee as somebody renamed it. */
export function ruleText(payee = '', bank = '') {
  const named = payee && (!bank || fold(bank).includes(fold(payee)))
  const text = named ? (bare(payee) ? payee : '') : lasting(bank)
  return text.slice(0, 200).trim()
}
