import type { LucideIcon } from 'lucide-react'
import { useState } from 'react'

type Props = {
  icon: LucideIcon
  title: string
  hint?: string
  accept: string
  multiple?: boolean
  /** Opens the camera of a phone at once. */
  camera?: boolean
  disabled?: boolean
  onFiles: (files: File[]) => void
}

/** A zone to press to choose files, or to drop them on. */
export function Drop({ icon: Icon, title, hint, accept, multiple, camera, disabled, onFiles }: Props) {
  const [over, setOver] = useState(false)
  return (
    <label
      className={over ? 'drop over' : 'drop'}
      onDragOver={(event) => {
        event.preventDefault()
        setOver(true)
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(event) => {
        event.preventDefault()
        setOver(false)
        if (!disabled) onFiles([...event.dataTransfer.files])
      }}
    >
      <Icon aria-hidden="true" />
      <strong>{title}</strong>
      {hint && <span>{hint}</span>}
      <input
        type="file"
        multiple={multiple}
        accept={accept}
        capture={camera ? 'environment' : undefined}
        disabled={disabled}
        onChange={(event) => {
          const files = [...(event.target.files ?? [])]
          event.target.value = '' // so that the same files can be chosen again
          onFiles(files)
        }}
      />
    </label>
  )
}
