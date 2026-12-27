// Several categories for one operation, in amounts or in percentages.
import { Plus, Trash2 } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { amountError } from '../accounts/fields'
import type { Category } from '../api/queries'
import type { Direction } from '../lib/amountInput'
import { evaluate } from '../money/expression'
import { add, type Money as Amount } from '../money/money'
import { Money } from '../ui/Money'
import { belongs, tree } from './CategoryPicker'
import { convert, isZero, negate, unfinished, type Division, type Line, type Mode } from './entry'
import { typed } from './fields'

export function SplitEditor({
  lines,
  onChange,
  mode,
  onMode,
  division,
  categories,
  direction,
  total,
  asked,
  onSingle,
}: {
  lines: Line[]
  onChange: (lines: Line[]) => void
  mode: Mode
  onMode: (mode: Mode) => void
  division: Division
  categories: Category[]
  direction: Direction
  total?: Amount
  asked: boolean
  onSingle: () => void
}) {
  const { t, i18n } = useTranslation()
  const options = tree(categories)
  const change = (i: number, part: Partial<Line>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...part } : l)))
  // Lines are written like the operation itself: without its sign.
  const asTyped = (m: Amount) => (direction === 'expense' ? negate(m) : m)
  const { rest, percentLeft } = division
  const done = mode === 'amounts' ? !!rest && isZero(rest) : !!percentLeft?.isZero()

  const errorId = useId()
  // What the last change of mode replaced: going back gives it again, to the cent.
  const last = useRef<{ from: Line[]; to: Line[] }>(null)
  const [stuck, setStuck] = useState<Line[]>()
  const switchTo = (next: Mode) => {
    const before = last.current
    const untouched = before && before.to.length === lines.length && lines.every((l, i) => l.text === before.to[i].text)
    const written = untouched
      ? lines.map((l, i) => ({ ...l, text: before.from[i].text }))
      : convert(lines, next, total, direction)?.map((l) => ({ ...l, text: typed(l.text, i18n.language) }))
    if (!written) return setStuck(lines)
    last.current = { from: lines, to: written }
    setStuck(undefined)
    onMode(next)
    onChange(written)
  }

  const takeRest = (i: number) => {
    if (mode === 'percent') {
      // An empty line, or one that cannot be read, holds nothing yet.
      const current = division.errors[i] || !lines[i].text.trim() ? 0 : evaluate(lines[i].text)
      change(i, { text: typed(percentLeft!.plus(current).toString(), i18n.language) })
      return
    }
    const m = division.amounts[i]
    change(i, { text: typed(asTyped(m ? add(m, rest!) : rest!).amount, i18n.language) })
  }

  return (
    <fieldset className="split">
      <legend>{t('splitLines')}</legend>
      <div className="segments">
        {(['amounts', 'percent'] as const).map((m) => (
          <label key={m}>
            <input
              type="radio"
              name="split-mode"
              checked={mode === m}
              onChange={() => switchTo(m)}
            />
            <span>{t(`split_${m}`)}</span>
          </label>
        ))}
      </div>
      {stuck === lines && (
        <p className="error" role="alert">
          {t('cannotConvert')}
        </p>
      )}
      {lines.map((line, i) => {
        const refused = division.errors[i] && (asked || !unfinished(line.text)) ? division.errors[i] : undefined
        return (
          <div key={i} className="card line">
            <label className="field">
              <span>{t('categoryN', { n: i + 1 })}</span>
              <select value={line.category ?? ''} disabled={line.kind === 'adjustment'} onChange={(event) => change(i, { category: event.target.value || null, refund: undefined })}>
                <option value="">{t('noCategory')}</option>
                {options
                  .filter((c) => belongs(c, direction) || (direction === 'income' && c.sense === 'expense') || c.id === line.category)
                  .map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.parent_id ? `\u2003${c.name}` : c.name}
                    </option>
                  ))}
              </select>
            </label>
            <label className="field">
              <span>{t(mode === 'amounts' ? 'amountN' : 'percentN', { n: i + 1 })}</span>
              <input inputMode="decimal" autoComplete="off" value={line.text} aria-invalid={refused ? true : undefined} aria-describedby={refused ? `${errorId}-${i}` : undefined} onChange={(event) => change(i, { text: event.target.value })} />
            </label>
            {refused && total && (
              <p id={`${errorId}-${i}`} className="error" role="alert">
                {mode === 'percent' ? t('percentRange') : amountError(t, refused, line.text, total.currency)}
              </p>
            )}
            {mode === 'percent' && division.amounts[i] && (
              <p className="hint">
                = <Money value={asTyped(division.amounts[i]!).amount} currency={total!.currency} />
              </p>
            )}
            <div className="actions">
              {!done && (mode === 'percent' || !!rest) && (
                <button type="button" className="button link" aria-label={t('takeRestOf', { n: i + 1 })} onClick={() => takeRest(i)}>
                  {t('takeRest')}
                </button>
              )}
              {lines.length > 1 && (
                <button type="button" className="button link danger" aria-label={t('removeLine', { n: i + 1 })} onClick={() => onChange(lines.filter((_, j) => j !== i))}>
                  <Trash2 aria-hidden="true" />
                </button>
              )}
            </div>
          </div>
        )
      })}
      <button type="button" className="button plain" onClick={() => onChange([...lines, { category: null, text: '' }])}>
        <Plus aria-hidden="true" />
        {t('addLine')}
      </button>
      <p className={done ? 'rest done' : 'rest'} aria-live="polite">
        {done ? (
          <span>{t('allSplit')}</span>
        ) : (
          <>
            <span>{t('restToSplit')}</span>
            <strong>
              {mode === 'percent' ? `${typed(percentLeft!.toString(), i18n.language)} %` : rest && <Money value={asTyped(rest).amount} currency={rest.currency} />}
            </strong>
          </>
        )}
      </p>
      <button type="button" className="button link" onClick={onSingle}>
        {t('oneCategory')}
      </button>
    </fieldset>
  )
}
