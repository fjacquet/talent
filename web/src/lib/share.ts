/** What is there, however little, is not "0 %". */
export function shareText(share: number, language: string) {
  const format = new Intl.NumberFormat(language, { style: 'percent', maximumFractionDigits: 0 })
  return share < 0.005 ? `< ${format.format(0.01)}` : format.format(share)
}
