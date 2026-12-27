import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ImagePlus } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { Disc } from '../ui/Disc'
import { logoUrl } from '../ui/LogoPicker'

export type Suggestion = components['schemas']['PayeeSuggestion']

// Two writings that the server takes for one payee.
const key = (name: string) => name.normalize('NFC').trim().replace(/\s+/g, ' ').toLowerCase()

/** The payees that start like the text, the one it names, and the category that the known names give it. */
export function usePayees(space: string, text: string) {
  const prefix = text.trim()
  const { data, error, isPending, isPlaceholderData } = useQuery({
    queryKey: ['payees', space, prefix],
    queryFn: async () => (await api.GET('/spaces/{space}/payees', { params: { path: { space }, query: { prefix } } })).data!,
    // The list of the letters typed before still holds the name while the next one comes.
    placeholderData: keepPreviousData,
  })
  const payees = data?.payees ?? []
  const known = prefix ? payees.find((p) => key(p.name) === key(prefix)) : undefined
  return {
    known,
    suggestions: known ? [] : payees.slice(0, 5),
    // That of the letters typed before would flash another category.
    guess: prefix && !isPlaceholderData ? data?.guess : undefined,
    error,
    pending: !!prefix && (isPending || isPlaceholderData),
  }
}

export function PayeeField({
  label,
  value,
  onChange,
  known,
  suggestions,
  look,
  onAddLogo,
}: {
  label: string
  value: string
  onChange: (name: string) => void
  known?: Suggestion
  suggestions: Suggestion[]
  /** What the disc shows without a logo. */
  look?: Pick<components['schemas']['Category'], 'icon' | 'color'>
  onAddLogo: (payee: Suggestion) => void
}) {
  const { t } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const id = useId()
  return (
    <>
      <div className="card payee">
        <Disc name={value.trim()} logo={logoUrl(space.id, known?.logo)} icon={look?.icon ?? (value.trim() ? undefined : 'tag')} color={look?.color} />
        <div>
          <label htmlFor={id}>{label}</label>
          <input id={id} value={value} onChange={(event) => onChange(event.target.value)} maxLength={100} autoComplete="off" enterKeyHint="done" />
        </div>
        {known && !known.logo && (
          <button type="button" className="button link" disabled={offline} aria-label={t('addLogo')} title={t('addLogo')} onClick={() => onAddLogo(known)}>
            <ImagePlus aria-hidden="true" />
          </button>
        )}
      </div>
      {suggestions.length > 0 && (
        <div className="suggestions" role="group" aria-label={t('knownPayees')}>
          {suggestions.map((p) => (
            <button key={p.id} type="button" className="chip" onClick={() => onChange(p.name)}>
              <Disc name={p.name} logo={logoUrl(space.id, p.logo)} />
              {p.name}
            </button>
          ))}
        </div>
      )}
    </>
  )
}
