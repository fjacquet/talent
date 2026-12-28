import { useTranslation } from 'react-i18next'
import { shareText } from '../lib/share'
import { Money } from '../ui/Money'
import { savingsRate } from './savings'

/** The savings rate of one currency; nothing when nothing was received. */
export function SavingsRate({ received, spent, currency }: { received: string; spent: string; currency: string }) {
  const { t, i18n } = useTranslation()
  const rate = savingsRate(received, spent)
  if (!rate) return null
  return (
    <>
      <p>
        {rate.over !== undefined ? (
          <>
            {t('spentMore')} <Money value={rate.over} currency={currency} /> {t('spentMoreThan')}
          </>
        ) : (
          // A share of nothing saved is 0 %, not « < 1 % ».
          `${t('savingsRate')} ${rate.share === 0 ? '0 %' : shareText(rate.share, i18n.language)}`
        )}
      </p>
      <p className="hint">{t('savingsNote')}</p>
    </>
  )
}
