// What is done now and then on a screen: buttons in its head on a computer, behind « ⋯ » on a phone.
import { Ellipsis, type LucideIcon } from 'lucide-react'
import { useId, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Button } from '../ui/Button'
import { placed } from '../ui/popover'
import { useWide } from '../ui/useWide'

export type PageAction = { label: string; icon?: LucideIcon; disabled?: boolean } & ({ to: string } | { onPress: () => void })

export function PageActions({ actions }: { actions: PageAction[] }) {
  const { t } = useTranslation()
  const wide = useWide()
  const id = useId()
  const panel = useRef<HTMLUListElement>(null)
  if (!actions.length) return null
  const items = actions.map(({ label, icon: Icon, disabled, ...does }) => {
    const said = (
      <>
        {Icon && <Icon aria-hidden="true" />}
        {label}
      </>
    )
    return 'to' in does && !disabled ? (
      <Link key={label} to={does.to} className="button plain">
        {said}
      </Link>
    ) : (
      <Button
        key={label}
        isDisabled={disabled}
        onPress={() => {
          panel.current?.hidePopover()
          if ('onPress' in does) does.onPress()
        }}
      >
        {said}
      </Button>
    )
  })
  if (wide) return <div className="page-actions no-print">{items}</div>
  return (
    <div className="page-more no-print">
      <button type="button" popoverTarget={id} aria-label={t('moreActions')}>
        <Ellipsis aria-hidden="true" />
      </button>
      {/* The browser closes it on Escape or a touch elsewhere. */}
      <ul id={id} ref={panel} popover="auto" onBeforeToggle={placed}>
        {items.map((item) => (
          <li key={item.key}>{item}</li>
        ))}
      </ul>
    </div>
  )
}
