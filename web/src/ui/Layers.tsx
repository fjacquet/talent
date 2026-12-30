// The two layers under a curve: what of each day is below, and the rest up to the line.

/** The stretches are those of the line, whose gaps are those of below. */
export function Layers({ runs, below, x, y }: {
  runs: (readonly (readonly [string, number])[])[]
  below: Map<string, number>
  x: (day: string) => number
  y: (value: number) => number
}) {
  return runs.map((run) => {
    const top = run.map(([day, v]) => `${x(day)},${y(v)}`)
    const between = run.map(([day]) => `${x(day)},${y(below.get(day)!)}`)
    const ground = [`${x(run[run.length - 1][0])},${y(0)}`, `${x(run[0][0])},${y(0)}`]
    return (
      <g key={run[0][0]}>
        <polygon className="layer accounts" points={[...between, ...ground].join(' ')} />
        <polygon className="layer securities" points={[...top, ...between.toReversed()].join(' ')} />
        <polyline className="accounts" points={between.join(' ')} />
      </g>
    )
  })
}
