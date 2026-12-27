// SVG attributes, not styles: the page allows no inline style.
export function Bar({ share, mark, over }: { share: number; mark?: number; over?: 'near' | 'over' }) {
  return (
    <svg className={over ? `gauge ${over}` : 'gauge'} aria-hidden="true">
      <rect className="track" width="100%" height="100%" />
      <rect className="fill" width={`${Math.min(share, 1) * 100}%`} height="100%" />
      {mark !== undefined && <rect className="mark" x={`${mark * 100}%`} width="2" height="100%" />}
    </svg>
  )
}
