import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { chooseColor, chooseFont, chooseLook, chooseMenu, colors, font, fonts, look, looks, menu, menus, showAliases, useAliases, type Color, type Font, type Look, type Menu } from '../theme'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Select } from '../imports/Select'
import { useAction } from '../ui/useAction'
import { useWide } from '../ui/useWide'

const lookNames: Record<Look, string> = { rounded: 'lookRounded', ledger: 'lookLedger', plain: 'lookPlain' }
const fontNames: Record<Font, string> = { default: 'fontDefault', legible: 'fontLegible', dyslexic: 'fontDyslexic', serif: 'fontSerif' }
const menuNames: Record<Menu, string> = { left: 'menuLeft', top: 'menuTop' }

const colorNames: Record<Color, string> = { green: 'colorGreen', blue: 'colorBlue', plum: 'colorPlum', terracotta: 'colorTerracotta', slate: 'colorSlate' }

/** The colour of the app, for the person on all their devices: shown once the server has it. */
export function ColorChoice() {
  const { t } = useTranslation()
  const { me } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  return (
    <fieldset disabled={busy}>
      <legend>{t('color')}</legend>
      {colors.map((choice) => (
        <label key={choice} className="check">
          <input
            type="radio"
            name="color-of-app"
            checked={(me.color ?? 'green') === choice}
            onChange={() =>
              run(async () => {
                await api.PATCH('/me', { body: { color: choice } })
                chooseColor(choice)
                await refresh()
              })
            }
          />
          <span className="swatch" data-color={choice} aria-hidden="true" />
          <span>{t(colorNames[choice])}</span>
        </label>
      ))}
      <ErrorMessage error={error} />
    </fieldset>
  )
}

const currencies = ['CHF', 'EUR', 'USD', 'GBP'] as const

/** « Ma situation » on the home page: each currency by itself, or all in one; for the person on all their devices. */
export function SituationChoice() {
  const { t } = useTranslation()
  const { me } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const chosen = me.situation_currency
  const choose = (situation_currency: '' | (typeof currencies)[number]) =>
    run(async () => {
      await api.PATCH('/me', { body: { situation_currency } })
      await refresh()
    })
  return (
    <fieldset disabled={busy}>
      <legend>{t('mySituation')}</legend>
      <label className="check">
        <input type="radio" name="situation" checked={!chosen} onChange={() => choose('')} />
        <span>{t('situationEach')}</span>
      </label>
      <label className="check">
        <input type="radio" name="situation" checked={!!chosen} onChange={() => choose('CHF')} />
        <span>{t('situationOne')}</span>
      </label>
      {chosen && (
        <Select label={t('currency')} value={chosen} onChange={(event) => choose(event.target.value as typeof chosen)}>
          {currencies.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </Select>
      )}
      <p className="hint">{t('situationHint')}</p>
      <ErrorMessage error={error} />
    </fieldset>
  )
}

/** The style, the font, and on a computer the place of the menu; kept like the theme. */
export function Appearance() {
  const { t } = useTranslation()
  const [chosenLook, setLook] = useState(look)
  const [chosenFont, setFont] = useState(font)
  const [chosenMenu, setMenu] = useState(menu)
  // A phone has its bar at the bottom whatever is chosen: nothing to choose there.
  const wide = useWide()
  const grouped = useAliases()
  return (
    <>
      <fieldset>
        <legend>{t('look')}</legend>
        <div className="segments">
          {looks.map((choice) => (
            <label key={choice}>
              <input
                type="radio"
                name="look"
                checked={chosenLook === choice}
                onChange={() => {
                  chooseLook(choice)
                  setLook(choice)
                }}
              />
              <span>{t(lookNames[choice])}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset>
        <legend>{t('font')}</legend>
        {fonts.map((choice) => (
          <label key={choice} className="check">
            <input
              type="radio"
              name="font"
              checked={chosenFont === choice}
              onChange={() => {
                chooseFont(choice)
                setFont(choice)
              }}
            />
            <span className={`font-${choice}`}>{t(fontNames[choice])}</span>
          </label>
        ))}
      </fieldset>
      {wide && (
        <fieldset>
          <legend>{t('menuPlace')}</legend>
          <div className="segments">
            {menus.map((choice) => (
              <label key={choice}>
                <input
                  type="radio"
                  name="menu"
                  checked={chosenMenu === choice}
                  onChange={() => {
                    chooseMenu(choice)
                    setMenu(choice)
                  }}
                />
                <span>{t(menuNames[choice])}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      <label className="check">
        <input type="checkbox" checked={grouped} onChange={(event) => showAliases(event.target.checked)} aria-describedby="aliases-hint" />
        <span>{t('groupByAlias')}</span>
      </label>
      <p className="hint" id="aliases-hint">
        {t('groupByAliasHint')}
      </p>
    </>
  )
}
