import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { db, loadMemory, sync, type Contact, type Memory } from './queue'

const isInstalled = () =>
  matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true

const passkeyErrors: Record<string, string> = {
  NotAllowedError: 'trialPasskeyCancelled',
  NotSupportedError: 'trialPasskeyUnsupported',
  SecurityError: 'trialPasskeyInsecure',
}

const randomChallenge = () => crypto.getRandomValues(new Uint8Array(32))

export function Trial() {
  const { t, i18n } = useTranslation()
  const [memory, setMemory] = useState<Memory>()
  const [waiting, setWaiting] = useState<number>()
  const [contact, setContact] = useState<Contact>()
  const [cookie, setCookie] = useState<{ since: string | null; at: string }>()
  const [persisted, setPersisted] = useState<boolean | 'unsupported'>()
  const [text, setText] = useState('')
  const [passkey, setPasskey] = useState<{ key: string; name?: string }>()
  const [summary, setSummary] = useState<{ text: string; copied: boolean }>()
  const [broken, setBroken] = useState(false)
  const [replacing, setReplacing] = useState(false)

  const refresh = useCallback(async () => {
    setMemory(await loadMemory())
    setWaiting(await db.queue.count())
  }, [])

  const send = useCallback(async () => {
    try {
      await refresh()
      const result = await sync()
      setContact(result)
      if (result.kind === 'ok') {
        const reading = { since: result.cookieSince, at: new Date().toISOString() }
        // A loss must show even in a page kept in memory for days, and the cookie that the server sets
        // right after it must not hide it. So: no cookie always wins, another date never does.
        setCookie((kept) => (!kept || !reading.since || reading.since === kept.since ? reading : kept))
      }
      await refresh()
      setBroken(false)
    } catch {
      setBroken(true)
    }
  }, [refresh])

  useEffect(() => {
    // Adding to the home screen follows the manifest: the icon must open this page, not the home page.
    document.querySelector('link[rel="manifest"]')?.setAttribute('href', '/essai.webmanifest')
    void (navigator.storage?.persist?.() ?? Promise.resolve('unsupported' as const)).then(setPersisted)
    const whenVisible = () => {
      if (document.visibilityState === 'visible') void send()
    }
    const now = () => void send()
    addEventListener('online', now)
    addEventListener('offline', now)
    document.addEventListener('visibilitychange', whenVisible)
    void send()
    return () => {
      removeEventListener('online', now)
      removeEventListener('offline', now)
      document.removeEventListener('visibilitychange', whenVisible)
    }
  }, [send])

  async function add(event: FormEvent) {
    event.preventDefault()
    if (!text.trim()) return
    // Cleared before the write: clearing after it would wipe what is being typed next.
    setText('')
    try {
      await db.queue.add({ id: crypto.randomUUID(), text })
    } catch {
      setText(text)
      setBroken(true)
      return
    }
    await send()
  }

  // Safari wants the passkey call right after the tap: nothing may be awaited before it.
  async function withPasskey(action: () => Promise<string>) {
    setPasskey(undefined)
    if (!window.isSecureContext) return setPasskey({ key: 'trialPasskeyInsecure' })
    if (!window.PublicKeyCredential) return setPasskey({ key: 'trialPasskeyUnsupported' })
    try {
      setPasskey({ key: await action() })
      await refresh()
    } catch (error) {
      const name = (error as Error).name
      setPasskey({ key: passkeyErrors[name] ?? 'trialPasskeyFailed', name })
    }
  }

  // Two taps, not confirm(): Safari wants the passkey call to come straight from a tap.
  const createKey = () => {
    setReplacing(false)
    return withPasskey(async () => {
      const credential = await navigator.credentials.create({
        publicKey: {
          challenge: randomChallenge(),
          rp: { id: location.hostname, name: 'Talent' },
          // A fixed user id: creating again replaces the key instead of piling up a second one.
          user: { id: new TextEncoder().encode('talent-essai'), name: 'essai', displayName: t('trialTitle') },
          pubKeyCredParams: [
            { type: 'public-key', alg: -7 },
            { type: 'public-key', alg: -257 },
          ],
          authenticatorSelection: { residentKey: 'required', requireResidentKey: true, userVerification: 'required' },
        },
      })
      await db.memory.update('trial', { passkeyId: credential!.id, passkeyCreated: new Date().toISOString() })
      return 'trialPasskeyWasCreated'
    })
  }

  const useKey = () =>
    withPasskey(async () => {
      const credential = await navigator.credentials.get({
        publicKey: { challenge: randomChallenge(), rpId: location.hostname, userVerification: 'required' },
      })
      if (!memory?.passkeyId) return 'trialPasskeyForgotten'
      if (credential!.id !== memory.passkeyId) return 'trialPasskeyOther'
      await db.memory.update('trial', { passkeyUsed: new Date().toISOString() })
      return 'trialPasskeyWorks'
    })

  const date = (iso: string | undefined, none: string) =>
    iso ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }) : t(none)
  // Until IndexedDB has answered, "never" or 0 would read as data lost.
  const stored = (iso: string | undefined) => date(iso, memory ? 'trialNever' : 'trialUnknown')

  const rows: [string, string][] = [
    ['trialFirstLaunch', date(memory?.firstLaunch, 'trialUnknown')],
    [
      'trialCookie',
      cookie
        ? t('trialReadAt', {
            value: date(cookie.since ?? undefined, 'trialNoCookie'),
            at: date(cookie.at, 'trialUnknown'),
          })
        : t('trialUnknown'),
    ],
    [
      'trialPersist',
      t(
        persisted === undefined
          ? 'trialUnknown'
          : persisted === 'unsupported'
            ? 'trialUnsupported'
            : persisted
              ? 'trialGranted'
              : 'trialDenied',
      ),
    ],
    ['trialMode', t(isInstalled() ? 'trialInstalled' : 'trialBrowser')],
    ['trialWaiting', String(waiting ?? t('trialUnknown'))],
    ['trialSent', String(memory?.sent ?? t('trialUnknown'))],
    ['trialReceived', String(memory?.received ?? t('trialUnknown'))],
    ['trialLastContact', stored(memory?.lastContact)],
    ['trialKeyCreated', stored(memory?.passkeyCreated)],
    ['trialKeyUsed', stored(memory?.passkeyUsed)],
  ]
  const passkeyText = passkey && t(passkey.key, { name: passkey.name })

  async function copy() {
    const lines = [...rows.map(([key, value]) => [t(key), value]), [t('trialPasskeyResult'), passkeyText ?? '-']]
    const content = [new Date().toISOString(), ...lines.map((line) => line.join(' : '))].join('\n')
    try {
      await navigator.clipboard.writeText(content)
      setSummary({ text: content, copied: true })
    } catch {
      setSummary({ text: content, copied: false })
    }
  }

  return (
    <main className="trial">
      <h1>{t('trialTitle')}</h1>
      <p>{t('trialIntro')}</p>
      <p role="status" className="notice">
        {broken
          ? t('trialStorageError')
          : contact?.kind === 'offline'
            ? t('trialOffline')
            : contact?.kind === 'inactive'
              ? t('trialInactive')
            : contact?.kind === 'error'
              ? t(contact.code === 'trial_full' ? 'trialFull' : 'trialServerError')
              : ''}
      </p>

      <dl>
        {rows.map(([key, value]) => (
          <div key={key}>
            <dt>{t(key)}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <p>{t('trialRestart')}</p>

      <form onSubmit={(event) => void add(event)}>
        <label htmlFor="trial-text">{t('trialText')}</label>
        <input id="trial-text" value={text} maxLength={200} onChange={(event) => setText(event.target.value)} />
        <button type="submit">{t('trialAdd')}</button>
      </form>

      <h2>{t('trialPasskey')}</h2>
      <button type="button" onClick={() => (memory?.passkeyId ? setReplacing(true) : void createKey())}>
        {t('trialCreateKey')}
      </button>
      <button type="button" onClick={() => (setReplacing(false), void useKey())}>
        {t('trialUseKey')}
      </button>
      <p role="status" className="notice">
        {replacing ? t('trialKeyExists') : passkeyText}
      </p>
      {replacing && (
        <button type="button" onClick={() => void createKey()}>
          {t('trialReplaceKey')}
        </button>
      )}

      <h2>{t('trialSummary')}</h2>
      <button type="button" onClick={() => void copy()}>
        {t('trialCopy')}
      </button>
      <p role="status" className="notice">
        {summary && t(summary.copied ? 'trialCopied' : 'trialCopyFailed')}
      </p>
      {summary && !summary.copied && <pre>{summary.text}</pre>}
    </main>
  )
}
