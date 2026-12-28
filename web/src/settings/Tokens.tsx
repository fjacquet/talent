// The personal tokens that let an AI assistant read through /mcp. Absent while the server has it off.
import { useQuery } from '@tanstack/react-query'
import { Bot, Copy, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import { useRefresh } from '../api/queries'
import { useReauth } from '../auth/reauth'
import { useSession } from '../auth/session'
import { dateText, today } from '../lib/dateInput'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

export function Tokens() {
  const { t, i18n } = useTranslation()
  const refresh = useRefresh()
  const [creating, setCreating] = useState(false)
  const [removing, setRemoving] = useState<{ id: string; name: string }>()
  const query = useQuery({
    queryKey: ['tokens'],
    queryFn: async () => {
      try {
        return (await api.GET('/me/tokens')).data!.tokens
      } catch (error) {
        if (error instanceof ApiError && error.code === 'not_found') return null
        throw error
      }
    },
  })
  // Nothing while it loads: with /mcp off there is no card, and none should flash by.
  if (query.data === null || query.isPending) return null
  if (!query.data) return <Pending queries={[query]} />
  const day = (moment: string) => dateText(today(new Date(moment)), i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  return (
    <Card>
      <div className="item">
        <span className="disc disc-teal" aria-hidden="true">
          <Bot />
        </span>
        <div>
          <h3>{t('tokens')}</h3>
          <p className="hint">{t('tokensWhat')}</p>
        </div>
      </div>
      <p>
        <strong>{t('tokensWarning')}</strong>
      </p>
      {query.data.length > 0 && (
        <ul className="list" aria-label={t('tokens')}>
          {query.data.map((token) => (
            <li key={token.id} className="item">
              <div>
                <h4>{token.name}</h4>
                <p className="hint">
                  {token.space_name} · {t('tokenUntil', { day: day(token.expires_at) })} ·{' '}
                  {token.last_used_at ? t('tokenUsed', { day: day(token.last_used_at) }) : t('tokenUnused')}
                </p>
              </div>
              <Button aria-label={`${t('remove')} : ${token.name}`} onPress={() => setRemoving(token)}>
                {t('remove')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <Button onPress={() => setCreating(true)}>
        <Plus aria-hidden="true" />
        {t('tokenCreate')}
      </Button>
      {creating && (
        <NewToken
          onClose={() => {
            setCreating(false)
            void refresh()
          }}
        />
      )}
      {removing && (
        <Confirm
          title={t('tokenRemoveTitle')}
          confirm={t('tokenRemove')}
          onClose={() => setRemoving(undefined)}
          onConfirm={async () => {
            await api.DELETE('/me/tokens/{id}', { params: { path: { id: removing.id } } })
            setRemoving(undefined)
            await refresh()
          }}
        >
          <p>{t('tokenRemoveText', { name: removing.name })}</p>
        </Confirm>
      )}
    </Card>
  )
}

/** Asks for a name, then shows the token once, in the command that uses it. */
function NewToken({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const reauth = useReauth()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [name, setName] = useState('')
  const [token, setToken] = useState<string>()

  if (token) {
    const command = `claude mcp add --transport http --scope user talent ${location.origin}/mcp --header "Authorization: Bearer ${token}"`
    const copy = (text: string) =>
      navigator.clipboard.writeText(text).then(
        () => toast({ message: t('tokenCopied') }),
        () => toast({ message: t('tokenNotCopied') }),
      )
    // Not dismissed by Escape: the token is not shown again.
    return (
      <Dialog title={t('tokenShownTitle')}>
        <p>{t('tokenShownOnce')}</p>
        <p>{t('tokenCommandHint')}</p>
        <pre className="command" tabIndex={0}>
          {command}
        </pre>
        <Button variant="primary" onPress={() => void copy(command)}>
          <Copy aria-hidden="true" />
          {t('tokenCopyCommand')}
        </Button>
        <Button onPress={() => void copy(token)}>
          <Copy aria-hidden="true" />
          {t('tokenCopy')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('tokenDone')}
        </Button>
      </Dialog>
    )
  }
  return (
    <Dialog title={t('tokenCreate')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            const { data } = await reauth(() => api.POST('/me/tokens', { body: { name, space_id: space.id } }))
            setToken(data!.token)
          })
        }}
      >
        <p>{t('tokenFor', { family: space.name })}</p>
        <Field label={t('tokenName')} hint={t('tokenNameHint')} value={name} onChange={setName} isRequired maxLength={100} />
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('tokenConfirm')}
        </Button>
      </form>
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
