// A line over time of which any day can be read: by finger or mouse on the drawing, by the keyboard or a
// screen reader on a range that is not seen.
import { useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { dateText, shiftDate } from '../lib/dateInput'
import { D } from '../money/money'
import { runs } from '../reports/runs'
import { knownDays, nearest, pointOn, type Point } from './points'

const width = 320
const height = 140
const margin = 6
/** The pixels within which a finger counts as still. */
const still = 8

export function Curve({ label, points, say, text, percent, approximate, marks, level, behind, children }: {
  label: string
  points: Point[]
  /** Draws a value, and says it aloud. */
  say: (value: string) => ReactNode
  text: (value: string) => string
  /** The difference since the first point also as a percentage. */
  percent?: boolean
  approximate?: (p: Point) => boolean
  marks?: { day: string; hollow: boolean }[]
  level?: { value: string; label: string }
  /** Another line to compare with, its days being those of this one. */
  behind?: Point[]
  /** Said under the line about the days that the chosen point covers, both included. */
  children?: (from: string, to: string) => ReactNode
}) {
  const { t, i18n } = useTranslation()
  // Kept by its day, so that figures read again do not move it. Give a key to forget it with the period.
  const [choice, setChoice] = useState<string>()
  const press = useRef<{ x: number; y: number; drag: boolean }>(null)

  const known = points.flatMap((p, i) => (p.value === undefined ? [] : [i]))
  if (!known.length) return null
  const found = known.find((i) => points[i].day === choice) ?? known[known.length - 1]
  const [first, chosen] = [points[known[0]], points[found]]
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })

  const difference = new D(chosen.value!).minus(first.value!)
  const share =
    percent && !new D(first.value!).isZero() &&
    new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1, signDisplay: 'exceptZero' })
      .format(difference.div(new D(first.value!).abs()).toNumber())
  const carriedOn = (p: Point) => (p.known && p.known !== p.day ? t('quotesDay', { day: day(p.known) }) : undefined)
  const about = approximate?.(chosen) ? t('about') : undefined

  // Floats place the line; the figures shown are the values as they came.
  const from = Date.parse(points[0].day)
  const span = Date.parse(points[points.length - 1].day) - from
  const x = (date: string) => margin + ((Date.parse(date) - from) * (width - 2 * margin)) / (span || 1)
  const other = behind?.filter((p) => p.day >= points[0].day && p.day <= points[points.length - 1].day) ?? []
  const values = [...points, ...other, ...(level ? [level] : [])].flatMap((p) => (p.value === undefined ? [] : [Number(p.value)]))
  const [low, high] = [Math.min(...values), Math.max(...values)]
  const y = (v: number) => (high === low ? height / 2 : margin + ((high - v) * (height - 2 * margin)) / (high - low))
  const lines = (list: Point[], keep: (p: Point, i: number) => boolean, className?: string) =>
    runs(list.map((p, i) => (p.value !== undefined && keep(p, i) ? Number(p.value) : undefined))).map((run) => (
      <polyline key={run[0][0]} className={className} points={run.map(([i, v]) => `${x(list[i].day)},${y(v)}`).join(' ')} />
    ))
  const expected = (i: number) => !!(approximate && points[i] && approximate(points[i]))
  // Dots while they can be told apart, and where there is no line to see.
  const dots = known.filter((i) => points.length <= 13 || (points[i - 1]?.value === undefined && points[i + 1]?.value === undefined))

  const to = (rank: number) => setChoice(points[known[Math.max(0, Math.min(known.length - 1, rank))]].day)
  const key = (e: KeyboardEvent) => {
    const rank = known.indexOf(found)
    const next = { ArrowLeft: rank - 1, ArrowDown: rank - 1, ArrowRight: rank + 1, ArrowUp: rank + 1,
      PageDown: rank - 10, PageUp: rank + 10, Home: 0, End: known.length - 1 }[e.key]
    if (next === undefined) return
    e.preventDefault()
    to(next)
  }
  const choose = (e: PointerEvent<SVGSVGElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    const at = (((e.clientX - box.left) / box.width) * width - margin) / (width - 2 * margin)
    setChoice(points[nearest(points, Math.max(0, Math.min(1, at)))].day)
  }
  // A finger chooses once it goes sideways or lifts where it came down: one that scrolls the page chooses nothing.
  const down = (e: PointerEvent<SVGSVGElement>) => {
    if (e.button) return
    press.current = { x: e.clientX, y: e.clientY, drag: e.pointerType === 'mouse' }
    e.currentTarget.setPointerCapture(e.pointerId)
    if (press.current.drag) choose(e)
  }
  const move = (e: PointerEvent<SVGSVGElement>) => {
    const p = press.current
    if (!p) return
    const [dx, dy] = [Math.abs(e.clientX - p.x), Math.abs(e.clientY - p.y)]
    p.drag ||= dx > still && dx > dy
    if (p.drag) choose(e)
  }
  const up = (e: PointerEvent<SVGSVGElement>) => {
    const p = press.current
    press.current = null
    if (p && (p.drag || Math.hypot(e.clientX - p.x, e.clientY - p.y) <= still)) choose(e)
  }

  return (
    <div className="curve">
      <p className="hint curve-day">{day(chosen.day)}</p>
      {/* Held open while another day may have something to say, so that the line does not move under a finger. */}
      {points.some(carriedOn) && <p className="hint curve-known">{carriedOn(chosen) ?? '\u00a0'}</p>}
      <p className="now">
        {about && `${about} `}
        {say(chosen.value!)}
      </p>
      {knownDays(points) > 1 && (
        <>
          <p className="hint curve-change">
            {difference.gt(0) && '+'}
            {say(difference.toFixed())}
            {share && ` (${share})`} {t('curveSince', { day: day(first.day) })}
          </p>
          <input
            type="range"
            className="sr-only"
            aria-label={label}
            min={0}
            max={known.length - 1}
            value={known.indexOf(found)}
            aria-valuetext={[day(chosen.day), [about, text(chosen.value!)].filter(Boolean).join(' '), carriedOn(chosen)].filter(Boolean).join(', ')}
            onChange={(e) => to(Number(e.target.value))}
            onKeyDown={key}
          />
          <svg
            className="line-chart"
            viewBox={`0 0 ${width} ${height}`}
            role="img"
            aria-label={label}
            onPointerDown={down}
            onPointerMove={move}
            onPointerUp={up}
            onPointerCancel={() => (press.current = null)}
          >
            {low < 0 && high > 0 && <line className="zero" x1={0} x2={width} y1={y(0)} y2={y(0)} />}
            {level && <line className="level" x1={0} x2={width} y1={y(Number(level.value))} y2={y(Number(level.value))} />}
            {lines(other, () => true, 'behind')}
            {lines(points, (_, i) => !expected(i))}
            {approximate && lines(points, (_, i) => expected(i) || expected(i + 1), 'expected')}
            {dots.map((i) => (
              <circle key={points[i].day} cx={x(points[i].day)} cy={y(Number(points[i].value))} r={3} />
            ))}
            {marks?.map((m, i) => {
              const on = pointOn(points, m.day)
              return on?.value === undefined ? null : (
                <circle key={i} className={m.hollow ? 'mark sold' : 'mark'} cx={x(on.day)} cy={y(Number(on.value))} r={4} />
              )
            })}
            <line className="cursor" x1={x(chosen.day)} x2={x(chosen.day)} y1={0} y2={height} />
            <circle className="chosen" cx={x(chosen.day)} cy={y(Number(chosen.value))} r={5} />
          </svg>
          {level && (
            <p className="hint">
              {level.label} {say(level.value)}
            </p>
          )}
          <p className="hint span">
            <span>{day(points[0].day)}</span>
            <span>{day(points[points.length - 1].day)}</span>
          </p>
        </>
      )}
      {children?.(found ? shiftDate(points[found - 1].day, 1) : chosen.day, chosen.day)}
    </div>
  )
}
