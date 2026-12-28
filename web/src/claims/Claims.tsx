// What is still to be paid back, by who pays, the oldest first.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { writtenDate } from '../operations/fields'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { age, byPayer } from './order'
import { claimsQuery } from './queries'

export function Claims() {
  const { t } = useTranslation()
  const { space } = useSession()
  const [all, setAll] = useState(false)
  const query = useQuery(claimsQuery(space.id, all))
  const book = query.data
  const now = today()
  return (
    <Page title={t('claims')}>
      <label className="check">
        <input type="checkbox" checked={all} onChange={(event) => setAll(event.target.checked)} />
        {t('claimShowClosed')}
      </label>
      {!book ? (
        <Pending queries={[query]} />
      ) : (
        <>
          {book.claims.length === 0 && (
            <Card className="empty">
              <p>{t('claimNone')}</p>
            </Card>
          )}
          {byPayer(book.claims).map((group) => {
            const name = group.from || t('claimNobody')
            return (
              <section key={group.from} aria-label={name}>
                <h2>{name}</h2>
                <ul className="card list">
                  {group.claims.map((c) => (
                    <li key={c.operation_id} className="todo-row">
                      <span className="what">
                        <Link to={`/operations/${c.operation_id}`} className="name">
                          {c.payee || writtenDate(c.on)}
                        </Link>
                        <span className="hint">
                          {[writtenDate(c.on), t('claimAge', { count: age(c.on, now) }), c.closed && t('claimClosed')].filter(Boolean).join(' · ')}
                        </span>
                      </span>
                      <Money value={c.left.amount} currency={c.left.currency} />
                    </li>
                  ))}
                </ul>
              </section>
            )
          })}
          {book.totals.map((m) => (
            <p key={m.currency}>
              {t('claimTotal')} <Money value={m.amount} currency={m.currency} emphasis />
            </p>
          ))}
        </>
      )}
    </Page>
  )
}
