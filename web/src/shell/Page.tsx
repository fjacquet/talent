import type { ReactNode } from 'react'
import { useScreenTitle } from './useScreenTitle'

/** A screen inside the shell: the green head, with what matters most, then the content. */
export function Page({ title, eyebrow, head, children }: { title: string; eyebrow?: string; head?: ReactNode; children: ReactNode }) {
  const heading = useScreenTitle(title)
  return (
    <>
      <div className="hero">
        {eyebrow && <p className="eyebrow">{eyebrow}</p>}
        <h1 ref={heading} tabIndex={-1}>
          {title}
        </h1>
        {head}
      </div>
      <div className="page-body">{children}</div>
    </>
  )
}
