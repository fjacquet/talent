// The platform's modal dialog: it keeps the focus in and the page behind out of reach, and injects no style.
// A popover opened inside must be rendered inside it too, or it lands behind.
import { useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

/** Open while mounted. Without `onClose` it cannot be dismissed. */
export function Dialog({ title, onClose, children }: { title: string; onClose?: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  const show = () => {
    if (ref.current?.isConnected && !ref.current.open) ref.current.showModal()
  }
  // Closed while still in the page, so that the focus goes back where it was.
  useLayoutEffect(() => {
    const dialog = ref.current
    show()
    return () => dialog?.close()
  }, [])
  // Outside the page: a part switched off without network must not take the way out of a dialog with it.
  return createPortal(
    <dialog
      ref={ref}
      className="dialog"
      aria-labelledby={id}
      onCancel={(event) => {
        event.preventDefault()
        onClose?.()
      }}
      // A browser may close on a second Escape whatever onCancel said.
      onClose={() => !onClose && show()}
    >
      <h2 id={id}>{title}</h2>
      {children}
    </dialog>,
    document.body,
  )
}
