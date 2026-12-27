// The bank behind an IBAN, read on the device from the public lists of banks.csv: the number goes nowhere.
export type Bank = { country: string; codes: string[]; name: string; site: string }
export type Iban = { country: string; bank?: Bank; currency?: string }

// Countries whose length is checked; of the others, only the check digits are.
const lengths: Record<string, number> = { CH: 21, LI: 21, FR: 27, LT: 20, GB: 22, DE: 22 }
const euro = 'AD AT BE BG CY DE EE ES FI FR GR HR IE IT LT LU LV MC MT NL PT SI SK SM VA'.split(' ')

export const currencyOf = (country: string): string | undefined =>
  country === 'CH' || country === 'LI' ? 'CHF' : country === 'US' ? 'USD' : euro.includes(country) ? 'EUR' : undefined

export function readIban(text: string, banks: Bank[] = []): Iban | undefined {
  const iban = text.replace(/\s/g, '').toUpperCase()
  if (!/^[A-Z]{2}\d{2}[A-Z0-9]{11,30}$/.test(iban)) return
  const country = iban.slice(0, 2)
  if (country in lengths && iban.length !== lengths[country]) return
  let rest = 0
  for (const c of iban.slice(4) + iban.slice(0, 4)) {
    const value = parseInt(c, 36)
    rest = (rest * (value < 10 ? 10 : 100) + value) % 97
  }
  if (rest !== 1) return
  // Liechtenstein banks are in the Swiss list; CH, LI, FR and LT all put five digits of bank after the check digits.
  const list = country === 'LI' ? 'CH' : country
  const code = iban.slice(4, 9)
  const bank = banks.find((b) => b.country === list && b.codes.includes(code))
  return { country, currency: currencyOf(country), ...(bank && { bank }) }
}

const header = 'country;code;name;site'

/** The banks of the file, or none when it is something else. */
export function parseBanks(text: string): Bank[] {
  const [first, ...lines] = text.trim().split('\n')
  if (first !== header) return []
  return lines.map((line) => {
    const [country, codes, name, site] = line.split(';')
    return { country, codes: codes ? codes.split(' ') : [], name, site }
  })
}

let loading: Promise<Bank[]> | undefined

/** Fetched once. Offline or missing, an empty list, and the next call tries again. */
export function loadBanks(): Promise<Bank[]> {
  return (loading ??= fetch('/banks.csv')
    .then(async (response) => (response.ok ? parseBanks(await response.text()) : []))
    .catch(() => [])
    .then((banks) => {
      if (!banks.length) loading = undefined
      return banks
    }))
}
