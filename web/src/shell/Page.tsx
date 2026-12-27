import { useEffect, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

/** A screen inside the shell: the green head, with what matters most, then the content. */
export function useTitle(title: string) {
  const { t } = useTranslation()
  useEffect(() => {
    document.title = `${title} · ${t('appName')}`
  }, [title, t])
}

export function Page({ title, eyebrow, head, children }: { title: string; eyebrow?: string; head?: ReactNode; children: ReactNode }) {
  useTitle(title)
  return (
    <>
      <div className="hero">
        {eyebrow && <p className="eyebrow">{eyebrow}</p>}
        <h1>{title}</h1>
        {head}
      </div>
      <div className="page-body">{children}</div>
    </>
  )
}
