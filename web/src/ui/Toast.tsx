import { X } from 'lucide-react'
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './Button'

type Toast = { message: string; action?: { label: string; run: () => void } }

const Context = createContext<(toast: Toast) => void>(() => {})

/** Says something briefly. With an action it stays until used or closed. */
export const useToast = () => useContext(Context)

export function ToastProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const [toast, setToast] = useState<Toast | null>(null)
  const close = useCallback(() => setToast(null), [])
  useEffect(() => {
    if (!toast || toast.action) return
    const timer = setTimeout(close, 5000)
    return () => clearTimeout(timer)
  }, [toast, close])
  return (
    <Context.Provider value={setToast}>
      {children}
      {/* The live region stays in the page so that screen readers announce what appears in it. */}
      <div role="status" className="toasts">
        {toast && (
          <div className="toast">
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
