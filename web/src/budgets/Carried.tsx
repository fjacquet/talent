import { useTranslation } from 'react-i18next'
import { Money } from '../ui/Money'

/** What is carried, beside the amount typed: « 200,00 +100,00 reportés ». */
export function Carried({ amount, currency }: { amount: string; currency: string }) {
  const { t } = useTranslation()
  return (
    <span className="hint">
      <Money value={amount} currency={currency} signed bare /> {t('tableCarried')}
    </span>
  )
}
