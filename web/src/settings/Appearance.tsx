import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { chooseFont, chooseMenu, font, fonts, menu, menus, type Font, type Menu } from '../theme'
import { useWide } from '../ui/useWide'

const fontNames: Record<Font, string> = { default: 'fontDefault', legible: 'fontLegible', dyslexic: 'fontDyslexic', serif: 'fontSerif' }
const menuNames: Record<Menu, string> = { left: 'menuLeft', top: 'menuTop' }

/** The font, and on a computer the place of the menu; kept like the theme. */
export function Appearance() {
  const { t } = useTranslation()
  const [chosenFont, setFont] = useState(font)
  const [chosenMenu, setMenu] = useState(menu)
  // A phone has its bar at the bottom whatever is chosen: nothing to choose there.
  const wide = useWide()
  return (
    <>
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
    </>
  )
}
