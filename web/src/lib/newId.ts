// UUID version 7: ids made later sort later, like those of the server.
let last = 0n

export function newId(): string {
  const random = crypto.getRandomValues(new Uint8Array(10))
  const hex = Array.from(random, (b) => b.toString(16).padStart(2, '0')).join('')
  // Milliseconds, then 12 random bits; one more than the last id when that would not be later.
  let stamp = (BigInt(Date.now()) << 12n) | BigInt(`0x${hex.slice(0, 3)}`)
  if (stamp <= last) stamp = last + 1n
  last = stamp
  const time = (stamp >> 12n).toString(16).padStart(12, '0')
  const sequence = (stamp & 0xfffn).toString(16).padStart(3, '0')
  const variant = (8 + (parseInt(hex[3], 16) & 3)).toString(16)
  return `${time.slice(0, 8)}-${time.slice(8)}-7${sequence}-${variant}${hex.slice(4, 7)}-${hex.slice(7, 19)}`
}
