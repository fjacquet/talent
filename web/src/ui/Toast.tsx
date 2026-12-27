import { X } from 'lucide-react'
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './Button'

type Toast = { message: string; action?: { label: string; run: () => void } }

const Context = createContext<(toast: Toast) => void>(() => {})

/** Says something briefly, then leaves; with an action it stays longer, and as long as it is in use. */
export const useToast = () => useContext(Context)

export function ToastProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const [toast, setToast] = useState<Toast | null>(null)
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const close = useCallback(() => {
    setToast(null)
    // A removed element says neither that the pointer left nor that the focus did.
    setHovered(false)
    setFocused(false)
  }, [])
  useEffect(() => {
    if (!toast || hovered || focused) return
    const timer = setTimeout(close, toast.action ? 10_000 : 5000)
    return () => clearTimeout(timer)
  }, [toast, hovered, focused, close])
  return (
    <Context.Provider value={setToast}>
      {children}
      {/* The live region stays in the page so that screen readers announce what appears in it. */}
      <div role="status" className="toasts">
        {toast && (
          <div
            className="toast"
            onPointerEnter={() => setHovered(true)}
            onPointerLeave={() => setHovered(false)}
            onFocus={() => setFocused(true)}
            onBlur={(event) => !event.currentTarget.contains(event.relatedTarget) && setFocused(false)}
          >
            <p>{toast.message}</p>
            {toast.action && (
              <Button
                variant="link"
                onPress={() => {
                  toast.action!.run()
                  close()
                }}
              >
                {toast.action.label}
              </Button>
            )}
            <Button variant="link" aria-label={t('close')} onPress={close}>
              <X aria-hidden="true" />
            </Button>
          </div>
        )}
      </div>
    </Context.Provider>
  )
}
