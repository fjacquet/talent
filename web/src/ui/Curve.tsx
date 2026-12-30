// A line over time of which any day can be read: by finger or mouse on the drawing, by the keyboard or a
// screen reader on a range that is not seen.
import { useId, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { dateText, shiftDate } from '../lib/dateInput'
import { D } from '../money/money'
import { Layers } from './Layers'
import { drawn, knownDays, nearest, peaks, pointOn, type Point } from './points'
import { monthMarks, ticks } from './scale'
import { useWidth } from './useWidth'

const margin = 6
/** A little more than the average width of a letter of 13 pixels, to place words without measuring them. */
const letter = 7.5
/** The pixels within which a finger counts as still. */
const still = 8

export function Curve({ label, points, say, text, when, percent, approximate, marks, level, behind, behindName, below, stale, running, bars, children, quiet, tick, top }: {
  label: string
  points: Point[]
  /** Draws a value, and says it aloud; about is true of an approximate one. */
  say: (value: string, about?: boolean) => ReactNode
  text: (value: string, about?: boolean) => string
  /** Names a day of the line, where its date alone would not say enough. */
  when?: (day: string) => string
  /** The difference since the first point also as a percentage. */
  percent?: boolean
  /** True of the last points alone, those still to come: said "about" and drawn dashed. */
  approximate?: (p: Point) => boolean
  marks?: { day: string; hollow: boolean }[]
  level?: { value: string; label: string }
  /** Another line to compare with, its days being those of this one. */
  behind?: Point[]
  /** Names that line: it is then told apart, with its value on the day chosen said under this one's. */
  behindName?: string
  /**
   * Cuts what is under the line in two: these values, on the days of the line, and the rest up to it. names
   * are those of the two parts. The line then stands on zero.
   */
  below?: { points: Point[]; names: [string, string] }
  /** The line is still that of another period: a day chosen on it would be forgotten, so none is. */
  stale?: boolean
  /**
   * The values are totals added up since the start: the line stands on zero, and in place of the difference
   * since the first point comes what change says of the day chosen, if anything.
   */
  running?: { change: (day: string, value: string) => ReactNode }
  /** One bar per point instead of a line, each as wide as the others. */
  bars?: boolean
  /** Said under the line about the days that the chosen point covers, both included. */
  children?: (from: string, to: string) => ReactNode
  /**
   * The day and its value are said for another day than the last only: the last is said above the line. Such
   * a line is a glance: no months under it either.
   */
  quiet?: boolean
  /** Writes a value of the scale. Without it, neither scale nor highest and lowest are written on the line. */
  tick?: (value: number) => string
  /** The highest and lowest to write, where the line leaves days out. */
  top?: { high: Point; low: Point }
}) {
  const { t, i18n } = useTranslation()
  // Kept by its day, so that figures read again do not move it. Give a key to forget it with the period.
  const [choice, setChoice] = useState<string>()
  const press = useRef<{ x: number; y: number; drag: boolean }>(null)
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const fill = useId()

  const known = points.flatMap((p, i) => (p.value === undefined ? [] : [i]))
  if (!known.length) return null
  const found = known.find((i) => points[i].day === choice) ?? known[known.length - 1]
  const [first, chosen] = [points[known[0]], points[found]]
  // Unsaid, its place is kept: the line does not move under a finger.
  const unsaid = quiet && found === known[known.length - 1] ? ' unsaid' : ''
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })

  const difference = new D(chosen.value!).minus(first.value!)
  const share =
    percent && !new D(first.value!).isZero() &&
    new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1, signDisplay: 'exceptZero' })
      .format(difference.div(new D(first.value!).abs()).toNumber())
  const carriedOn = (p: Point) => (p.known && p.known !== p.day ? t('quotesDay', { day: day(p.known) }) : undefined)
  const rough = !!approximate?.(chosen)
  const about = rough ? t('about') : undefined
  const on = when ?? day
  const said = running?.change(chosen.day, chosen.value!)
  const other = behindName ? behind?.find((p) => p.day === chosen.day)?.value : undefined

  const under = below?.points.find((p) => p.day === chosen.day)?.value
  const parts = under === undefined ? [] :
    [under, new D(chosen.value!).minus(under).toFixed()].map((value, i) => ({ name: below!.names[i], value }))

  // Floats place the line; the figures shown are the values as they came.
  const from = Date.parse(points[0].day)
  const span = Date.parse(points[points.length - 1].day) - from
  const { real, tail, behind: before, ...range } = drawn(points, { approximate, level: level?.value, behind })
  const onZero = running || bars || below
  const [least, most] = onZero ? [Math.min(0, range.low), Math.max(0, range.high)] : [range.low, range.high]
  const scale = tick ? ticks(least, most) : []
  const [low, high] = tick ? [scale[0], scale[scale.length - 1]] : [least, most]
  const extremes = tick && !running && !bars ? (top ?? peaks(points)) : undefined

  // One unit of the drawing for each pixel, so that lines and words keep their size at any width.
  const height = Math.max(160, Math.min(320, width * 0.44))
  const left = tick ? Math.max(...scale.map((v) => tick(v).length)) * letter + 8 : margin
  const inner = width - left - margin
  // Room above the line for the highest, under it for the lowest, and under that for the months.
  const ceiling = extremes ? 22 : tick ? 8 : margin
  const floor = height - (quiet ? margin : 20) - (extremes ? 20 : 0)
  const slot = inner / points.length
  const x = (date: string) =>
    bars ? left + (points.findIndex((p) => p.day === date) + 0.5) * slot
    : left + ((Date.parse(date) - from) * inner) / (span || 1)
  const y = (v: number) => (high === low ? (ceiling + floor) / 2 : ceiling + ((high - v) * (floor - ceiling)) / (high - low))
  // A bar stands for its month, so its mark does too, whatever the day of its point.
  const months = bars ? points.map((p) => `${p.day.slice(0, 7)}-01`) : points.map((p) => p.day)
  const monthX = (date: string) => (bars ? left + (months.indexOf(date) + 0.5) * slot : x(date))
  // Words go inwards near the edges, so that none leaves the drawing.
  const anchor = (at: number, words: string) => {
    const half = (words.length * letter) / 2
    return at - half < left ? 'start' : at + half > width ? 'end' : 'middle'
  }
  // The minus sign of the amounts, as Money writes it.
  const signed = (words: string) => words.replace('-', '−')
  // Above its point for the highest, below for the lowest: the two never meet.
  const peak = (p: Point, word: string, dy: number) => {
    const rough = !!approximate?.(p)
    const words = [word, rough && t('about'), signed(text(p.value!, rough))].filter(Boolean).join(' ')
    const [cx, cy] = [x(p.day), y(Number(p.value))]
    return (
      <>
        <circle className="top" cx={cx} cy={cy} r={4} />
        <text className="peak" x={cx} y={cy + dy} textAnchor={anchor(cx, words)}>{words}</text>
      </>
    )
  }
  const lines = (list: typeof real, className?: string) =>
    list.map((run) => (
      <polyline key={run[0][0]} className={className} points={run.map(([on, v]) => `${x(on)},${y(v)}`).join(' ')} />
    ))
  // Dots while they can be told apart, and where there is no line to see.
  const dots = known.filter((i) => points.length <= 13 || (points[i - 1]?.value === undefined && points[i + 1]?.value === undefined))

  const pick = (i: number) => {
    if (!stale) setChoice(points[i].day)
  }
  const to = (rank: number) => pick(known[Math.max(0, Math.min(known.length - 1, rank))])
  const key = (e: KeyboardEvent) => {
    const rank = known.indexOf(found)
    const next = { ArrowLeft: rank - 1, ArrowDown: rank - 1, ArrowRight: rank + 1, ArrowUp: rank + 1,
      PageDown: rank - 10, PageUp: rank + 10, Home: 0, End: known.length - 1 }[e.key]
    if (next === undefined) return
    e.preventDefault()
    to(next)
  }
  const choose = (e: PointerEvent<SVGSVGElement>) => {
    const at = (e.clientX - e.currentTarget.getBoundingClientRect().left - left) / inner
    const share = Math.max(0, Math.min(1, at))
    pick(bars ? Math.min(points.length - 1, Math.floor(share * points.length)) : nearest(points, share))
  }
  // A finger chooses once it goes sideways or lifts where it came down: one that scrolls the page chooses nothing.
  const down = (e: PointerEvent<SVGSVGElement>) => {
    if (!e.isPrimary) {
      press.current = null
      return
    }
    if (e.button) return
    press.current = { x: e.clientX, y: e.clientY, drag: e.pointerType === 'mouse' }
    e.currentTarget.setPointerCapture(e.pointerId)
    if (press.current.drag) choose(e)
  }
  const move = (e: PointerEvent<SVGSVGElement>) => {
    const p = press.current
    if (!p || !e.isPrimary) return
    const [dx, dy] = [Math.abs(e.clientX - p.x), Math.abs(e.clientY - p.y)]
    p.drag ||= dx > still && dx > dy
    if (p.drag) choose(e)
  }
  const up = (e: PointerEvent<SVGSVGElement>) => {
    if (!e.isPrimary) return
    const p = press.current
    press.current = null
    if (p && (p.drag || Math.hypot(e.clientX - p.x, e.clientY - p.y) <= still)) choose(e)
  }

  const levelLine = level && (
    <p className="hint curve-level">
      {level.label} {say(level.value)}
    </p>
  )

  return (
    <div className="curve" ref={box}>
      <p className={`hint curve-day${unsaid}`}>{on(chosen.day)}</p>
      {/* Held open while another day may have something to say, so that the line does not move under a finger. */}
      {points.some(carriedOn) && <p className="hint curve-known">{carriedOn(chosen) ?? '\u00a0'}</p>}
      <p className={`now${unsaid}`}>
        {about && `${about} `}
        {say(chosen.value!, rough)}
      </p>
      {other !== undefined && (
        <p className="hint curve-other">
          <svg className="line-chart" viewBox="0 0 16 4" aria-hidden="true">
            <polyline className="supposed" points="0,2 16,2" />
          </svg>{' '}
          {behindName} : {about && `${about} `}
          {say(other, rough)}
        </p>
      )}
      {knownDays(points) > 1 && (
        <>
          {below && (
            <p className="hint curve-parts">
              {parts.map((part, i) => (
                <span key={part.name}>
                  <i className={i ? 'securities' : 'accounts'} />
                  {part.name} {say(part.value)}
                </span>
              ))}
            </p>
          )}
          {running ? (
            said && <p className="hint curve-change">{said}</p>
          ) : (
            <p className="hint curve-change">
              {about && `${about} `}
              {difference.gt(0) && '+'}
              {say(difference.toFixed(), rough)}
              {share && ` (${share})`} {t('curveSince', { day: day(first.day) })}
              {carriedOn(first) && ` (${carriedOn(first)})`}
            </p>
          )}
          <input
            type="range"
            className="sr-only"
            aria-label={label}
            min={0}
            max={known.length - 1}
            value={known.indexOf(found)}
            aria-valuetext={[
              on(chosen.day),
              [about, text(chosen.value!, rough)].filter(Boolean).join(' '),
              ...parts.map((part) => `${part.name} ${text(part.value)}`),
              carriedOn(chosen),
              other !== undefined && [behindName, about, text(other, rough)].filter(Boolean).join(' '),
            ].filter(Boolean).join(', ')}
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
            onPointerCancel={(e) => {
              if (e.isPrimary) press.current = null
            }}
          >
            {scale.map((v) => (
              <g key={v}>
                <line className="grid" x1={left} x2={width - margin} y1={y(v)} y2={y(v)} />
                <text className="tick" x={left - 8} y={y(v) + 4} textAnchor="end">{signed(tick!(v))}</text>
              </g>
            ))}
            {!quiet &&
              // The width of a month and the room around it.
              monthMarks(months, Math.floor(inner / 56)).map((m) => {
                const at = monthX(m.day)
                return (
                  <text key={m.day} className="month" x={at} y={height - 4} textAnchor={at + 40 > width ? 'end' : bars ? 'middle' : 'start'}>
                    {dateText(m.day, i18n.language, m.label === 'year' ? { year: 'numeric' } : { month: 'short' })}
                  </text>
                )
              })}
            {(bars ? low < 0 : low < 0 && high > 0) && <line className="zero" x1={left} x2={width - margin} y1={y(0)} y2={y(0)} />}
            {bars ? (
              known.map((i) => {
                const top = y(Number(points[i].value))
                return (
                  <rect
                    key={points[i].day}
                    className={i === found ? 'chosen' : undefined}
                    x={x(points[i].day) - slot * 0.35}
                    y={Math.min(top, y(0))}
                    width={slot * 0.7}
                    // A month at zero is a thin mark: without a height there is nothing to see when it is chosen.
                    height={Math.max(1, Math.abs(y(0) - top))}
                  />
                )
              })
            ) : (
              <>
                {below ? (
                  <Layers runs={real} below={new Map(below.points.map((p) => [p.day, Number(p.value)]))} x={x} y={y} />
                ) : (
                  <>
                    <defs>
                      <linearGradient id={fill} x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0" stopOpacity={0.22} />
                        <stop offset="1" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    {real.map((run) => (
                      <polygon
                        key={run[0][0]}
                        fill={`url(#${fill})`}
                        points={[
                          ...run.map(([on, v]) => `${x(on)},${y(v)}`),
                          `${x(run[run.length - 1][0])},${floor}`,
                          `${x(run[0][0])},${floor}`,
                        ].join(' ')}
                      />
                    ))}
                  </>
                )}
                {level && <line className="level" x1={left} x2={width - margin} y1={y(Number(level.value))} y2={y(Number(level.value))} />}
                {lines(before, behindName ? 'supposed' : 'behind')}
                {lines(real)}
                {lines(tail, 'expected')}
                {dots.map((i) => (
                  <circle key={points[i].day} cx={x(points[i].day)} cy={y(Number(points[i].value))} r={3} />
                ))}
                {marks?.map((m, i) => {
                  const on = pointOn(points, m.day)
                  return on?.value === undefined ? null : (
                    <circle key={i} className={m.hollow ? 'mark sold' : 'mark'} cx={x(on.day)} cy={y(Number(on.value))} r={4} />
                  )
                })}
                <line className="cursor" x1={x(chosen.day)} x2={x(chosen.day)} y1={ceiling} y2={floor} />
                <circle className="chosen" cx={x(chosen.day)} cy={y(Number(chosen.value))} r={5} />
                {extremes && (
                  <>
                    {peak(extremes.high, t('highest'), -10)}
                    {peak(extremes.low, t('lowest'), 18)}
                  </>
                )}
              </>
            )}
          </svg>
          {levelLine}
          <p className="hint span">
            <span>{on(points[0].day)}</span>
            <span>{on(points[points.length - 1].day)}</span>
          </p>
        </>
      )}
      {/* Said without a line too: a budget period one day old has its planned amount. */}
      {knownDays(points) <= 1 && levelLine}
      {children?.(found ? shiftDate(points[found - 1].day, 1) : chosen.day, chosen.day)}
    </div>
  )
}
