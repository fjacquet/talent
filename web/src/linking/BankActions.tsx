// What may be done with the bank lines of one operation: take them off, or separate it in two.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { formatMoney, type Money } from '../money/money'
import { writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Confirm } from '../ui/Confirm'
import { isZero, minus, sum } from './queries'

export function BankActions({ operation: o }: { operation: Operation }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const [asking, setAsking] = useState<'detach' | 'split'>()
  const [moved, setMoved] = useState<string[]>([])
  const bank = o.bank!
  const separable = bank.lines.length > 1 || !isZero(bank.left)
  const params = { path: { space: space.id, id: o.id } }
  const said = (m: Money) => formatMoney(m, i18n.language).replace('-', '−')
  const second = sum(o.amount.currency, ...bank.lines.filter((l) => moved.includes(l.id)).map((l) => l.amount))
  const first = sum(o.amount.currency, o.amount, minus(second))
  const close = () => {
    setAsking(undefined)
    setMoved([])
    void refresh()
  }
  return (
    <>
      <Button onPress={() => setAsking('detach')}>{t('detach')}</Button>
      {separable &&
        (o.transfer?.state === 'complete' ? (
          <p className="hint">{t('error_split_transfer')}</p>
        ) : (
          <Button onPress={() => setAsking('split')}>{t('splitTwo')}</Button>
        ))}
      {asking === 'detach' && (
        <Confirm
          title={t('detachTitle')}
          confirm={t('detach')}
          keep={t('keep')}
          onClose={close}
          onConfirm={async () => {
            await api.POST('/spaces/{space}/operations/{id}/detach', { params, body: { version: o.version } })
            close()
          }}
        >
          <p>{t('detachText')}</p>
        </Confirm>
      )}
      {asking === 'split' && (
        <Confirm
          title={t('splitTwo')}
          confirm={t('splitTwo')}
          onClose={close}
          onConfirm={async () => {
            await api.POST('/spaces/{space}/operations/{id}/split', { params, body: { version: o.version, line_ids: moved } })
            close()
          }}
        >
          <p>{t('splitText')}</p>
          {bank.lines.map((line) => (
            <label className="check" key={line.id}>
              <input
                type="checkbox"
                checked={moved.includes(line.id)}
                onChange={(event) => setMoved((now) => (event.target.checked ? [...now, line.id] : now.filter((x) => x !== line.id)))}
              />
              {`${writtenDate(line.date)} · ${said(line.amount)} · ${line.text}`}
            </label>
          ))}
          {moved.length > 0 && <p role="status">{t('splitResult', { first: said(first), second: said(second) })}</p>}
        </Confirm>
      )}
    </>
  )
}
