import { Button as AriaButton, type ButtonProps } from 'react-aria-components'

/** `primary` is the one main action of a screen. */
export function Button({ variant = 'plain', className, ...props }: Omit<ButtonProps, 'className'> & { variant?: 'primary' | 'plain' | 'link'; className?: string }) {
  return <AriaButton className={['button', variant, className].filter(Boolean).join(' ')} {...props} />
}
