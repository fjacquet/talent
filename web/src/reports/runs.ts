/** The stretches of known values, each value with its place among all of them. */
export function runs(values: (number | undefined)[]) {
  const out: [number, number][][] = []
  values.forEach((v, i) => {
    if (v === undefined) return
    if (values[i - 1] === undefined) out.push([])
    out[out.length - 1].push([i, v])
  })
  return out
}
