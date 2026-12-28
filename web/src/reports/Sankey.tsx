// Where the money comes from, on the left, and where it goes, on the right. A band is touched to be read.
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { components } from '../api/schema'
import { D, formatMoney } from '../money/money'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { bandOf, flows, place, wrap, type Band } from './flows'
import { shareText } from '../lib/share'

type Report = components['schemas']['SpendingReport']['currencies'][number]
type Side = 'left' | 'right'

const gap = 6
const line = 15

export function Sankey({ report, link }: { report: Report; link: (row: components['schemas']['ReportRow'], side: 'spent' | 'received') => string }) {
  const { t, i18n } = useTranslation()
  const { currency } = report
  const [picked, setPicked] = useState<string>()
  const [opened, setOpened] = useState<string[]>([])
  const focus = useRef<string>(undefined)
  const svg = useRef<SVGSVGElement>(null)
  // The pressed band or button is gone: the keyboard goes on from the band it leads to, or the first one.
  useEffect(() => {
    if (focus.current)
      (svg.current?.querySelector<SVGElement>(`[data-band="${focus.current}"]`) ?? svg.current?.querySelector<SVGElement>('[data-band]'))?.focus()
    focus.current = undefined
  })

  const { left, right, total } = flows(report)
  if (!left.length && !right.length) return null

  const unfold = (bands: Band[], side: Side): Band[] =>
    bands.flatMap((band) => (band.within && opened.includes(`${side}:${band.key}`) ? unfold(band.within.map(bandOf), side) : [band]))
  const shown = { left: unfold(left, 'left'), right: unfold(right, 'right') }

  // The total is what went out when the reserves made up for it, else what came in.
  const shareOf = left.some((b) => b.kind === 'reserves') ? 'shareOfOut' : 'shareOfIn'

  const nameOf = ({ kind, row }: Band) => {
    if (!row) return t(kind === 'others' ? 'bandOthers' : kind === 'rest' ? 'bandRest' : 'bandReserves')
    return row.direct ? t('directly') : row.id ? row.name : t('noCategory')
  }
  const money = (amount: string) => formatMoney({ amount, currency }, i18n.language)
  const refunded = (band: Band, name: string) => (band.kind === 'refunded' ? t('refundedOf', { name }) : name)
  // A row of a category's own lines carries the name of that category: two unfolded ones are told apart by it.
  const fullName = (band: Band) => refunded(band, band.row?.direct ? `${nameOf(band)} (${band.row.name})` : nameOf(band))
  // The name, then the amount, each on lines of their own; a finger finds even a band of one line.
  const lines = (band: Band) => wrap(refunded(band, nameOf(band)))
  const least = (band: Band) => 4 + line * (lines(band).length + 1)
  const needed = (bands: Band[]) => bands.reduce((s, band) => s + least(band) + gap, 0)
  const height = Math.max(360, needed(shown.left), needed(shown.right))
  const percent = (amount: string) => shareText(new D(amount).div(total).toNumber(), i18n.language)

  const touch = (id: string, band: Band, side: Side) => {
    if (picked !== id || !band.within) return setPicked(id)
    focus.current = `${side}:${bandOf(band.within[0]).key}`
    setOpened([...opened, id])
    setPicked(undefined)
  }

  const draw = (side: Side) => {
    // The end at the centre bar is in true proportion; the outer end has the size that a finger finds.
    let centre = 0
    return place(shown[side], height, gap, least).map(({ band, y, size }) => {
      const id = `${side}:${band.key}`
      const top = centre
      const wide = (Number(band.amount) / Number(total)) * height
      centre += wide
      const [outer, inner, text] = side === 'left' ? [112, 175, 0] : [246, 183, 252]
      const name = lines(band)
      const first = y + size / 2 - 3 - ((name.length - 1) * line) / 2
      const middle = (outer + inner) / 2
      return (
        // The name is written beside the button, not in it: wrapped or cut, it is not the name that is read out.
        <g key={id} className={`band ${side} ${band.kind}`}>
          <g
            data-band={id}
            role="button"
            tabIndex={0}
            aria-pressed={picked === id}
            aria-label={`${fullName(band)}, ${money(band.amount)}`}
            onClick={() => touch(id, band, side)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' && event.key !== ' ') return
              event.preventDefault()
              touch(id, band, side)
            }}
          >
            <rect x={side === 'left' ? 0 : outer} y={y} width="112" height={size} />
            <path
              d={`M${outer},${y} C${middle},${y} ${middle},${top} ${inner},${top} V${top + wide} C${middle},${top + wide} ${middle},${y + size} ${outer},${y + size} Z`}
            />
          </g>
          <g aria-hidden="true">
            {name.map((part, i) => (
              <text key={i} x={text} y={first + i * line}>
                {part}
              </text>
            ))}
            <text className="figure" x={text} y={first + name.length * line}>
              {money(band.amount)}
            </text>
          </g>
        </g>
      )
    })
  }

  const all = [...shown.left.map((band) => [`left:${band.key}`, band] as const), ...shown.right.map((band) => [`right:${band.key}`, band] as const)]
  const chosen = all.find(([id]) => id === picked)
  const band = chosen?.[1]
  // A category turned around by refunds keeps its operations on the side it came from.
  const from = band && chosen[0].startsWith('left') === (band.kind !== 'refunded') ? 'received' : 'spent'

  return (
    <Card className="sankey-card no-print">
      <h2>{t('sankeyIn', { currency })}</h2>
      <svg ref={svg} className="sankey" viewBox={`0 0 358 ${height}`} role="group" aria-label={t('sankeyIn', { currency })}>
        <rect className="centre" x="175" width="8" height={height} />
        <g role="group" aria-label={t('sankeyFrom')}>
          {draw('left')}
        </g>
        <g role="group" aria-label={t('sankeyTo')}>
          {draw('right')}
        </g>
      </svg>
      <div className="sankey-detail" aria-live="polite">
        {band && (
          <>
            <p className="total">
              <span>{fullName(band)}</span>
              <Money value={band.amount} currency={currency} emphasis />
            </p>
            <p className="hint">{t(shareOf, { share: percent(band.amount) })}</p>
            {band.row && <Link to={link(band.row, from)}>{t('seeOperations')}</Link>}
            {band.within && <p className="hint">{t('touchToUnfold')}</p>}
          </>
        )}
      </div>
      {opened.length > 0 && (
        <Button
          onPress={() => {
            focus.current = opened[0]
            setOpened([])
            setPicked(undefined)
          }}
        >
          {t('foldAll')}
        </Button>
      )}
      <p className="hint">{t('noTransfers')}</p>
    </Card>
  )
}
