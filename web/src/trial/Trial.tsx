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
  const [waiting, setWaiting] = useState(0)
  const [contact, setContact] = useState<Contact>()
  // The first answer of this page load: later ones would show a cookie set meanwhile.
  const [cookie, setCookie] = useState<string | null>()
  const [persisted, setPersisted] = useState<boolean | 'unsupported'>()
  const [text, setText] = useState('')
  const [passkey, setPasskey] = useState<{ key: string; name?: string }>()
  const [summary, setSummary] = useState<{ text: string; copied: boolean }>()
  const [broken, setBroken] = useState(false)

  const refresh = useCallback(async () => {
    setMemory(await loadMemory())
    setWaiting(await db.queue.count())
  }, [])

  const send = useCallback(async () => {
    try {
      await refresh()
      const result = await sync()
      setContact(result)
      if (result.kind === 'ok') setCookie((first) => (first === undefined ? result.cookieSince : first))
      await refresh()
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

  const createKey = () =>
    withPasskey(async () => {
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

  const rows: [string, string][] = [
    ['trialFirstLaunch', date(memory?.firstLaunch, 'trialUnknown')],
    ['trialCookie', cookie === null ? t('trialNoCookie') : date(cookie, 'trialUnknown')],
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
    ['trialWaiting', String(waiting)],
    ['trialSent', String(memory?.sent ?? 0)],
    ['trialReceived', String(memory?.received ?? t('trialUnknown'))],
    ['trialLastContact', date(memory?.lastContact, 'trialNever')],
    ['trialKeyCreated', date(memory?.passkeyCreated, 'trialNever')],
    ['trialKeyUsed', date(memory?.passkeyUsed, 'trialNever')],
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

  if (contact?.kind === 'inactive') {
    return (
      <main className="trial">
        <h1>{t('trialTitle')}</h1>
        <p role="status">{t('trialInactive')}</p>
      </main>
    )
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
      <button type="button" onClick={() => void createKey()}>
        {t('trialCreateKey')}
      </button>
      <button type="button" onClick={() => void useKey()}>
        {t('trialUseKey')}
      </button>
      <p role="status" className="notice">
        {passkeyText}
      </p>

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
