import { useId, type SelectHTMLAttributes } from 'react'

/** A native list with its label apart: around it, its name would take in every option. */
export function Select({ label, note, ...props }: SelectHTMLAttributes<HTMLSelectElement> & { label: string; note?: string }) {
  const id = useId()
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select id={id} aria-describedby={note ? `${id}note` : undefined} {...props} />
      {note && (
        <span id={`${id}note`} className="example">
          {note}
        </span>
      )}
    </div>
  )
}
