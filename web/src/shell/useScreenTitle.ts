import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

/** Names the page, and moves the focus to the returned heading when the screen changes. */
export function useScreenTitle(title: string) {
  const { t, i18n } = useTranslation()
  const heading = useRef<HTMLHeadingElement>(null)
  const last = useRef<{ title: string; language: string }>(undefined)
  useEffect(() => {
    document.title = `${title} · ${t('appName')}`
    const before = last.current
    // Another language changes the title too, but not the screen.
    if (!before || (before.title !== title && before.language === i18n.language)) heading.current?.focus()
    last.current = { title, language: i18n.language }
  }, [title, t, i18n.language])
  return heading
}
