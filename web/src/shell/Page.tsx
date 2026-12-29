import type { ReactNode } from 'react'
import { PageActions, type PageAction } from './PageActions'
import { useScreenTitle } from './useScreenTitle'

type Props = {
  title: string
  eyebrow?: string
  /** The answer of the screen, in its green head. */
  head?: ReactNode
  /** What is rare: to make, to change, to print. What one came to do is in the page. */
  actions?: PageAction[]
  children: ReactNode
}

/** A screen inside the shell: the green head, with what matters most, then the content. */
export function Page({ title, eyebrow, head, actions = [], children }: Props) {
  const heading = useScreenTitle(title)
  return (
    <>
      <div className="hero">
        {eyebrow && <p className="eyebrow">{eyebrow}</p>}
        <div className="hero-row">
          <h1 ref={heading} tabIndex={-1}>
            {title}
          </h1>
          <PageActions actions={actions} />
        </div>
        {head}
      </div>
      <div className="page-body">{children}</div>
    </>
  )
}
