// A line at a glance: it is read nowhere, what stands beside it says the figures.
import { drawn, knownDays, type Point } from './points'

export function Spark({ points }: { points: Point[] }) {
  // Its place is kept without a line.
  if (knownDays(points) < 2) return <span className="spark" />
  const { real, low, high } = drawn(points)
  const from = Date.parse(points[0].day)
  const span = Date.parse(points[points.length - 1].day) - from || 1
  const x = (day: string) => ((Date.parse(day) - from) / span) * 100
  const y = (value: number) => (high === low ? 15 : 2 + ((high - value) / (high - low)) * 26)
  return (
    <svg className="spark" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true">
      {real.map((run) => (
        <polyline key={run[0][0]} points={run.map(([day, value]) => `${x(day)},${y(value)}`).join(' ')} />
      ))}
    </svg>
  )
}
