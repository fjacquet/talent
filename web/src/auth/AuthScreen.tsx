import { useEffect, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Brand } from '../shell/Brand'
import { LanguageSelect } from '../shell/LanguageSelect'

/** The frame of every screen before the app: a green head, then cards. */
export function AuthScreen({ title, step, welcome, children }: { title: string; step?: string; welcome?: boolean; children?: ReactNode }) {
  const { t } = useTranslation()
  useEffect(() => {
    document.title = `${title} · ${t('appName')}`
  }, [title, t])
  return (
    <div className={welcome ? 'auth welcome' : 'auth'}>
      <header className="hero">
        <div className="auth-top">
          {!welcome && <Brand />}
          <LanguageSelect compact />
        </div>
        {welcome && <Brand />}
        {step && <p className="eyebrow">{step}</p>}
        <h1>{title}</h1>
      </header>
      <main className="auth-body">{children}</main>
    </div>
  )
}
