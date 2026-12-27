import { CircleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { errorText } from './errorText'

export function ErrorMessage({ error }: { error: unknown }) {
  const { t } = useTranslation()
  if (!error) return null
  return (
    <p role="alert" className="error">
      <CircleAlert aria-hidden="true" />
      {errorText(t, error)}
    </p>
  )
}
