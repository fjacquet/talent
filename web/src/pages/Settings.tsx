import { KeyRound, LogOut } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '../auth/session'
import { signOut } from '../auth/signOut'
import { LanguageSelect } from '../shell/LanguageSelect'
import { Page } from '../shell/Page'
import { chooseTheme, theme, type Theme } from '../theme'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'

const themes: Record<Theme, string> = { system: 'themeSystem', light: 'themeLight', dark: 'themeDark' }

export function Settings() {
  const { t } = useTranslation()
  const { me } = useSession()
  const [chosen, setChosen] = useState(theme)
  const { busy, error, run } = useAction()
  return (
    <Page title={t('navSettings')} eyebrow={me.name}>
      <h2>{t('display')}</h2>
      <Card>
        <LanguageSelect />
        <fieldset>
          <legend>{t('theme')}</legend>
          <div className="segments">
            {(Object.keys(themes) as Theme[]).map((choice) => (
            <label key={choice}>
              <input
                type="radio"
                name="theme"
                checked={chosen === choice}
                onChange={() => {
                  chooseTheme(choice)
                  setChosen(choice)
                }}
              />
              <span>{t(themes[choice])}</span>
            </label>
          ))}
          </div>
        </fieldset>
      </Card>
      <h2>{t('security')}</h2>
      <Card className="row">
        <span className="disc disc-amber" aria-hidden="true">
          <KeyRound />
        </span>
        <div>
          <h3>{t('recoveryCodes')}</h3>
          <p className="hint">{t('codesUsable', { count: me.recovery_codes_left })}</p>
        </div>
      </Card>
      <ErrorMessage error={error} />
      <Button isPending={busy} onPress={() => run(signOut)}>
        <LogOut aria-hidden="true" />
        {t('signOut')}
      </Button>
    </Page>
  )
}
