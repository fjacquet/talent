import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Download, KeyRound, LogOut, MonitorSmartphone, Plus, Shapes, ShieldCheck, Store, UsersRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
// The notice that the licence wants with every copy, taken from the package itself.
import iconLicence from '../../node_modules/lucide-react/LICENSE?raw'
import { version } from '../../package.json'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { addPasskey, signalKeys } from '../auth/passkey'
import { useReauth } from '../auth/reauth'
import { privacyPage, unanswered } from '../auth/Invitation'
import { administers, useSession } from '../auth/session'
import { dateText, shiftDate, today } from '../lib/dateInput'
import { DeviceStorage, NeedsNetwork, SignOutButton } from '../offline/Offline'
import { LanguageSelect } from '../shell/LanguageSelect'
import { Page } from '../shell/Page'
import { useShowCodes } from '../shell/Shell'
import { chooseTheme, theme, type Theme } from '../theme'
import { Appearance, ColorChoice, SituationChoice } from './Appearance'
import { LastBackup } from './LastBackup'
import { Tokens } from './Tokens'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { ShortcutsHelp, SingleKeysCheck } from '../ui/ShortcutsHelp'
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
  const { me, space } = useSession()
  const [chosen, setChosen] = useState(theme)
  const several = me.spaces.length > 1

  return (
    <Page title={t('navSettings')} eyebrow={me.name}>
      <div className="columns narrow">
        <div className="stack">
          <h2>{t('myself')}</h2>
          <NeedsNetwork>
            <Card>
              <ColorChoice />
              <SituationChoice />
            </Card>
            <Passkeys />
            <Codes />
            <Sessions />
            <Tokens />
          </NeedsNetwork>
          <Card className="links">
            <Link to="/settings/export" className="link-row">
              <span className="disc disc-blue" aria-hidden="true">
                <Download />
              </span>
              {/* What it takes is what one sees of the family shown: named when there is a choice. */}
              <span>
                {t('exportTitle')}
                {several && <span className="hint">{space.name}</span>}
              </span>
              <ChevronRight aria-hidden="true" />
            </Link>
          </Card>
        </div>
        <div className="stack">
          <h2>{t('family')}</h2>
          <Card className="links">
            <Link to="/settings/family" className="link-row">
              <span className="disc disc-blue" aria-hidden="true">
                <UsersRound />
              </span>
              <span>{space.name}</span>
              <ChevronRight aria-hidden="true" />
            </Link>
            {administers(me) && (
              <Link to="/settings/family/new" className="link-row">
                <span className="disc disc-blue" aria-hidden="true">
                  <Plus />
                </span>
                <span>{t('newFamily')}</span>
                <ChevronRight aria-hidden="true" />
              </Link>
            )}
            <Link to="/settings/categories" className="link-row">
              <span className="disc disc-green" aria-hidden="true">
                <Shapes />
              </span>
              <span>{t('categories')}</span>
              <ChevronRight aria-hidden="true" />
            </Link>
            <Link to="/settings/payees" className="link-row">
              <span className="disc disc-amber" aria-hidden="true">
                <Store />
              </span>
              <span>{t('payees')}</span>
              <ChevronRight aria-hidden="true" />
            </Link>
          </Card>
          <LastBackup />
        </div>
        <div className="stack">
          <h2>{t('thisDevice')}</h2>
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
            <Appearance />
          </Card>
          <Keyboard />
          <DeviceStorage />
          <Card>
            <a href="https://fjacquet.github.io/talent/" target="_blank" rel="noopener">
              {t('documentation')}
            </a>
            <p>
              <a href={privacyPage} target="_blank" rel="noopener">
                {t('privacyLink')}
              </a>
            </p>
            <details className="licence">
              <summary>{t('iconLicence')}</summary>
              <pre lang="en" tabIndex={0}>{iconLicence}</pre>
            </details>
            {/* A new window: an installed app has no way back from a plain text file. */}
            <a href="/third-party-licences.txt" target="_blank" rel="noopener">
              {t('thirdPartyLicences')}
            </a>
            <Version />
          </Card>
          <SignOutButton>
            <LogOut aria-hidden="true" />
            {t('signOut')}
          </SignOutButton>
        </div>
      </div>
    </Page>
  )
}

/** What this screen is made of: an installed app may keep it for a while after an update of the server. */
function Version() {
  const { t, i18n } = useTranslation()
  const { VITE_COMMIT: commit, VITE_COMMITTED: day } = import.meta.env
  const source = 'https://github.com/fjacquet/talent'
  return (
    <p>
      <a href={`${source}/releases/tag/v${version}`} target="_blank" rel="noopener">
        {t('version', { version })}
      </a>
      {commit && day && (
        <small className="hint">
          {' '}
          <a href={`${source}/commit/${commit}`} target="_blank" rel="noopener">
            {t('buildReference', { commit: commit.slice(0, 7), date: dateText(day, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' }) })}
          </a>
        </small>
      )}
    </p>
  )
}

function Keyboard() {
  const { t } = useTranslation()
  const [help, setHelp] = useState(false)
  // The list has the same box: seen again as it was left there.
  const [seen, setSeen] = useState(0)
  return (
    <>
      <Card>
        <SingleKeysCheck key={seen} />
        <Button onPress={() => setHelp(true)}>{t('showShortcuts')}</Button>
      </Card>
      {help && (
        <ShortcutsHelp
          onClose={() => {
            setHelp(false)
            setSeen(seen + 1)
          }}
        />
      )}
    </>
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
    <Card>
      <h3>{t('devices')}</h3>
      <ul className="list" aria-label={t('devices')}>
        {query.data.map((session) => (
          <li key={session.id} className="item">
            <span className="disc disc-blue" aria-hidden="true">
              <MonitorSmartphone />
            </span>
            <div>
              <h4>{session.device || t('unknownDevice')}</h4>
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
    </Card>
  )
}

function Passkeys() {
  const { t } = useTranslation()
  const { me } = useSession()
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
            void signalKeys(me.id)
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

/**
 * The old codes die when the new ones are made, which may be long before they are read. Until they are
 * kept, this device remembers that codes were asked for, so that a lost answer or a closed page is said.
 */
function useUnsettled(user: string) {
  const key = `talent.codes.${user}`
  const [unsettled, set] = useState(() => {
    try {
      return localStorage.getItem(key) !== null
    } catch {
      return false
    }
  })
  return [
    unsettled,
    (value: boolean) => {
      set(value)
      try {
        if (value) localStorage.setItem(key, '1')
        else localStorage.removeItem(key)
      } catch {
        // Storage refused: said while the page lasts.
      }
    },
  ] as const
}

function Codes() {
  const { t } = useTranslation()
  const { me } = useSession()
  const reauth = useReauth()
  const refresh = useRefresh()
  const show = useShowCodes()
  const [asking, setAsking] = useState(false)
  const [unsettled, setUnsettled] = useUnsettled(me.id)

  async function ask() {
    try {
      const { data } = await reauth(async () => {
        setUnsettled(true)
        try {
          return await api.POST('/me/recovery-codes')
        } catch (error) {
          // A clear refusal: nothing was changed.
          if (!unanswered(error)) setUnsettled(false)
          throw error
        }
      })
      show({
        codes: data!.recovery_codes,
        onDone: () => {
          setUnsettled(false)
          void refresh()
        },
      })
    } catch (error) {
      if (!unanswered(error)) throw error
      setAsking(false)
    }
  }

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
      {unsettled && !asking && (
        <p role="alert" className="error">
          {t('codesUnsettled')}
        </p>
      )}
      <Button onPress={() => setAsking(true)}>{t('newCodes')}</Button>
      {asking && (
        <Confirm title={t('newCodesTitle')} confirm={t('newCodesConfirm')} onClose={() => setAsking(false)} onConfirm={ask}>
          <p>{t('newCodesText')}</p>
        </Confirm>
      )}
    </Card>
  )
}
