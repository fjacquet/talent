import { Copy, Download, Printer } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { useToast } from '../ui/Toast'

/** The codes, shown this once: keeping them is up to the person, who says so before going on. */
export function RecoveryCodes({ codes, done, onDone }: { codes: string[]; done?: string; onDone: () => void }) {
  const { t } = useTranslation()
  const toast = useToast()
  const [kept, setKept] = useState(false)
  const text = codes.join('\n') + '\n'

  function download() {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    link.download = t('codesFile')
    link.click()
    URL.revokeObjectURL(link.href)
  }

  return (
    <>
      <Card className="codes-card">
        <p>
          {t('codesUse')} <strong>{t('codesOnce')}</strong>
        </p>
        <ol className="codes">
          {codes.map((code) => (
            <li key={code}>{code}</li>
          ))}
        </ol>
        <div className="actions">
          <Button
            onPress={() =>
              navigator.clipboard.writeText(text).then(
                () => toast({ message: t('codesCopied') }),
                () => toast({ message: t('codesNotCopied') }),
              )
            }
          >
            <Copy aria-hidden="true" />
            {t('copy')}
          </Button>
          <Button onPress={download}>
            <Download aria-hidden="true" />
            {t('download')}
          </Button>
          <Button onPress={() => print()}>
            <Printer aria-hidden="true" />
            {t('print')}
          </Button>
        </div>
      </Card>
      <label className="check">
        <input type="checkbox" checked={kept} onChange={(event) => setKept(event.target.checked)} />
        {t('codesKept')}
      </label>
      <Button variant="primary" isDisabled={!kept} onPress={onDone}>
        {done ?? t('openApp')}
      </Button>
    </>
  )
}
