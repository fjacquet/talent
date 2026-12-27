import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { setSingleKeys, singleKeys } from '../lib/shortcuts'
import { Button } from './Button'
import { Dialog } from './Dialog'

// A name that starts with `key` is a text to translate; the others are what is written on the key.
const groups = [
  ['keysEverywhere', [['N', 'newOperation'], ['R  /', 'keySearch'], ['?', 'keyHelp'], ['Z', 'keyUndo'], ['keyEscape', 'close']]],
  ['keysList', [['↑ ↓', 'keyMove'], ['keyEnter', 'keyOpen'], ['E', 'edit'], ['P', 'keyClear'], ['D', 'duplicate']]],
  [
    'keysEntry',
    [['keySaveKeys', 'save'], ['18', 'keyDay'], ['1804', 'keyDayMonth'], ['180426', 'keyDayMonthYear'], ['↑ ↓', 'keyDateArrows'], ['+ − × ÷ ( )', 'keyCalculate']],
  ],
] as const

export function SingleKeysCheck() {
  const { t } = useTranslation()
  const [on, set] = useState(singleKeys)
  return (
    <label className="check">
      <input
        type="checkbox"
        checked={on}
        onChange={(event) => {
          setSingleKeys(event.target.checked)
          set(event.target.checked)
        }}
      />
      {t('singleKeys')}
    </label>
  )
}

export function ShortcutsHelp({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <Dialog title={t('shortcuts')} onClose={onClose}>
      {/* First: the focus opens on it, and a long list is read from its top. */}
      <SingleKeysCheck />
      {groups.map(([name, keys]) => (
        <section key={name}>
          <h3>{t(name)}</h3>
          <dl className="keys">
            {keys.map(([key, text]) => (
              <div key={key}>
                <dt>
                  <kbd>{key.startsWith('key') ? t(key) : key}</kbd>
                </dt>
                <dd>{t(text)}</dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
      <Button onPress={onClose}>{t('close')}</Button>
    </Dialog>
  )
}
