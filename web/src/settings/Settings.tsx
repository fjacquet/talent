import { useQuery } from '@tanstack/react-query'
import { ChevronRight, KeyRound, LogOut, MonitorSmartphone, Plus, Shapes, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
// The notice that the licence wants with every copy, taken from the package itself.
import iconLicence from '../../node_modules/lucide-react/LICENSE?raw'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { addPasskey } from '../auth/passkey'
import { useReauth } from '../auth/reauth'
import { RecoveryCodes } from '../auth/RecoveryCodes'
import { useSession } from '../auth/session'
import { signOut } from '../auth/signOut'
import { dateText, shiftDate, today } from '../lib/dateInput'
import { LanguageSelect } from '../shell/LanguageSelect'
import { Page } from '../shell/Page'
import { chooseTheme, theme, type Theme } from '../theme'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'

const themes: Record<Theme, string> = { system: 'themeSystem', light: 'themeLight', dark: 'themeDark' }

/** "today", "yesterday" or "on 3 December", for a moment that the server gives. */
function useDay() {
  const { t, i18n } = useTranslation()
  return (moment: string) => {
    const day = today(new Date(moment))
    if (day === today()) return t('dayToday')
    if (day === shiftDate(today(), -1)) return t('dayYesterday')
    return t('dayOn', { date: dateText(day, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' }) })
  }
}

export function Settings() {
  const { t } = useTranslation()
  const { me } = useSession()
  const [chosen, setChosen] = useState(theme)
  const [codes, setCodes] = useState<string[]>()
  const { busy, error, run } = useAction()
  const refresh = useRefresh()

  // In place of the page, not in a dialog: printing a dialog cuts the codes.
  if (codes) {
    return (
      <Page title={t('codesTitle')}>
        <RecoveryCodes
          codes={codes}
          done={t('done')}
          onDone={() => {
            setCodes(undefined)
            void refresh()
          }}
        />
      </Page>
    )
  }

  return (
    <Page title={t('navSettings')} eyebrow={me.name}>
      <h2>{t('devices')}</h2>
      <Sessions />
      <h2>{t('security')}</h2>
      <Passkeys />
      <Codes onCodes={setCodes} />
      <h2>{t('books')}</h2>
      <Card className="links">
        <Link to="/settings/categories" className="link-row">
          <span className="disc disc-green" aria-hidden="true">
            <Shapes />
          </span>
          <span>{t('categories')}</span>
          <ChevronRight aria-hidden="true" />
        </Link>
      </Card>
      <h2>{t('display')}</h2>
      <Card>
        <LanguageSelect />
        <fieldset>
          <legend>{t('theme')}</legend>
          <div className="segments">
            {(Object.keys(themes) as Theme[]).map((choice) => (
              <label key={choice}>
                <input
                  type="radio"
                  name="theme"
                  checked={chosen === choice}
                  onChange={() => {
                    chooseTheme(choice)
                    setChosen(choice)
                  }}
                />
                <span>{t(themes[choice])}</span>
              </label>
            ))}
          </div>
        </fieldset>
      </Card>
      <Card>
        <details className="licence">
          <summary>{t('iconLicence')}</summary>
          <pre lang="en" tabIndex={0}>{iconLicence}</pre>
        </details>
      </Card>
      <ErrorMessage error={error} />
      <Button isPending={busy} onPress={() => run(signOut)}>
        <LogOut aria-hidden="true" />
        {t('signOut')}
      </Button>
    </Page>
  )
}

function Sessions() {
  const { t } = useTranslation()
  const day = useDay()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const query = useQuery({ queryKey: ['sessions'], queryFn: async () => (await api.GET('/me/sessions')).data!.sessions })
  if (!query.data) return <Pending queries={[query]} />
  return (
    <>
      <ul className="card list" aria-label={t('devices')}>
        {query.data.map((session) => (
          <li key={session.id} className="item">
            <span className="disc disc-blue" aria-hidden="true">
              <MonitorSmartphone />
            </span>
            <div>
              <h3>{session.device || t('unknownDevice')}</h3>
              <p className="hint">{t('activeOn', { day: day(session.last_used_at) })}</p>
            </div>
            {session.current ? (
              <span className="tag">{t('thisDevice')}</span>
            ) : (
              <Button
                aria-label={`${t('disconnect')} : ${session.device || t('unknownDevice')}`}
                isDisabled={busy}
                onPress={() =>
                  run(async () => {
                    await api.DELETE('/me/sessions/{id}', { params: { path: { id: session.id } } })
                    await refresh()
                  })
                }
              >
                {t('disconnect')}
              </Button>
            )}
          </li>
        ))}
      </ul>
      <ErrorMessage error={error} />
    </>
  )
}

function Passkeys() {
  const { t } = useTranslation()
  const day = useDay()
  const reauth = useReauth()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [removing, setRemoving] = useState<{ id: string; device: string }>()
  const query = useQuery({ queryKey: ['credentials'], queryFn: async () => (await api.GET('/me/credentials')).data!.credentials })
  if (!query.data) return <Pending queries={[query]} />
  const only = query.data.length < 2
  return (
    <Card>
      <h3>{t('passkeys')}</h3>
      <ul className="list" aria-label={t('passkeys')}>
        {query.data.map((key) => {
          const device = key.device || t('unknownDevice')
          return (
            <li key={key.id} className="item">
              <span className="disc disc-amber" aria-hidden="true">
                <KeyRound />
              </span>
              <div>
                <h4>{device}</h4>
                <p className="hint">
                  {t('createdOn', { day: day(key.created_at) })} · {t('usedOn', { day: day(key.last_used_at) })}
                </p>
                {key.current && <p className="hint">{t('keyInUse')}</p>}
              </div>
              {!only && (
                <Button aria-label={`${t('remove')} : ${device}`} onPress={() => setRemoving({ id: key.id, device })}>
                  {t('remove')}
                </Button>
              )}
            </li>
          )
        })}
      </ul>
      {only && <p className="hint">{t('onlyKey')}</p>}
      <ErrorMessage error={error} />
      <Button
        isPending={busy}
        onPress={() =>
          run(async () => {
            await reauth(addPasskey)
            await refresh()
          })
        }
      >
        <Plus aria-hidden="true" />
        {t('addKey')}
      </Button>
      {removing && (
        <Confirm
          title={t('removeKeyTitle')}
          confirm={t('removeKey')}
          onClose={() => setRemoving(undefined)}
          onConfirm={async () => {
            await reauth(() => api.DELETE('/me/credentials/{id}', { params: { path: { id: removing.id } } }))
            setRemoving(undefined)
            await refresh()
          }}
        >
          <p>{t('removeKeyText', { device: removing.device })}</p>
        </Confirm>
      )}
    </Card>
  )
}

function Codes({ onCodes }: { onCodes: (codes: string[]) => void }) {
  const { t } = useTranslation()
  const { me } = useSession()
  const reauth = useReauth()
  const [asking, setAsking] = useState(false)
  return (
    <Card>
      <div className="item">
        <span className="disc disc-teal" aria-hidden="true">
          <ShieldCheck />
        </span>
        <div>
          <h3>{t('recoveryCodes')}</h3>
          <p className="hint">{t('codesUsable', { count: me.recovery_codes_left })}</p>
        </div>
      </div>
      <Button onPress={() => setAsking(true)}>{t('newCodes')}</Button>
      {asking && (
        <Confirm
          title={t('newCodesTitle')}
          confirm={t('newCodesConfirm')}
          onClose={() => setAsking(false)}
          onConfirm={async () => {
            const { data } = await reauth(() => api.POST('/me/recovery-codes'))
            onCodes(data!.recovery_codes)
          }}
        >
          <p>{t('newCodesText')}</p>
        </Confirm>
      )}
    </Card>
  )
}
