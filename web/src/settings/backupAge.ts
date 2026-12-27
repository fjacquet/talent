/** How long ago the last backup was, as of `now`, and whether that is too long; null where none was made. */
export function backupAge(at: string | undefined, now: number, language: string) {
  if (!at) return null
  // The server writes it, this device reads it: clocks a little apart never put it ahead.
  const minutes = Math.max(1, Math.floor((now - Date.parse(at)) / 60_000))
  const [value, unit] =
    minutes < 60 ? ([minutes, 'minute'] as const) : minutes < 48 * 60 ? ([Math.floor(minutes / 60), 'hour'] as const) : ([Math.floor(minutes / 1440), 'day'] as const)
  return { ago: new Intl.RelativeTimeFormat(language, { style: 'short' }).format(-value, unit), late: minutes >= 180 }
}
