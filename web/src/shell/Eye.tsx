import { Eye as Open, EyeOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { hideAmounts, useAmountsHidden } from '../theme'

/** Hides every amount of the app from an onlooker, or shows them again. */
export function Eye() {
  const { t } = useTranslation()
  const hidden = useAmountsHidden()
  const Icon = hidden ? EyeOff : Open
  return (
    <button type="button" className="eye" aria-pressed={hidden} aria-label={t('hideAmounts')} title={t('hideAmounts')} onClick={() => hideAmounts(!hidden)}>
      <Icon aria-hidden="true" />
    </button>
  )
}
