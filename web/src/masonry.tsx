/** A Javanese split gate (candi bentar) laid brick by brick, lit from its passage. */

const ROW = 10
const BRICK = 30
const PASSAGE = 74 // half the opening
const GROUND = 3 // courses the gate stands on, running past both edges of the view

/** Width of each course from the passage outwards, top row first; `lip` marks a cornice. */
const courses: { w: number; lip?: boolean }[] = []
const add = (rows: number, w: number, lip = false) => { for (let i = 0; i < rows; i++) courses.push({ w, lip }) }
add(3, 22); add(2, 34)
for (let t = 0; t < 6; t++) { // the stepped roof
  const w = 52 + t * 31
  add(1, w + 22, true); add(1, w + 12, true); add(4, w)
}
add(1, 262, true); add(1, 252, true); add(1, 242, true) // body
add(14, 226)
add(1, 238, true); add(1, 250, true); add(1, 262, true) // plinth
add(7, 276); add(2, 292, true); add(5, 300); add(2, 316, true)
add(GROUND, 1500)

// Stone courses in steps, then the same stone catching bronze light near the opening.
const cold = ['var(--brick-c0)', 'var(--brick-c1)', 'var(--brick-c2)', 'var(--brick-c3)', 'var(--brick-c4)']
const warm = ['var(--brick-w0)', 'var(--brick-w1)', 'var(--brick-w2)', 'var(--brick-w3)', 'var(--brick-w4)']

/** A fixed pseudo-random value per brick, so the wall never changes between visits. */
const rand = (a: number, b: number) => { const v = Math.sin(a * 127.1 + b * 311.7) * 43758.5453; return v - Math.floor(v) }

type Brick = { x: number; y: number; w: number; fill: string }
const bricks: Brick[] = []
courses.forEach(({ w, lip }, row) => {
  const shaded = !lip && courses[row - 1]?.lip
  for (const side of [-1, 1]) {
    let at = 0
    for (let i = 0; at < w; i++) {
      const size = Math.min(i === 0 && row % 2 ? BRICK / 2 : BRICK, w - at)
      const r = rand(row + (side > 0 ? 500 : 0), i)
      const reach = at / 100 + r * .9 // bricks nearer the passage catch more light
      const glow = reach < 1.25 ? Math.max(0, Math.min(4, Math.floor((1.25 - reach) * 4.2))) : -1
      const fill = glow >= 0 && !shaded ? warm[glow] : cold[shaded ? 0 : Math.min(4, Math.floor(r * 4) + (lip ? 1 : 0))]
      bricks.push({ x: side > 0 ? PASSAGE + at : -PASSAGE - at - size, y: row * ROW, w: size, fill })
      at += size
    }
  }
})
// Stairs through the opening.
const stairs = courses.length - GROUND - 7
for (let s = 0; s < 7 + GROUND; s++) {
  const y = (stairs + s) * ROW
  for (let x = -PASSAGE, i = 0; x < PASSAGE; i++) {
    const size = Math.min(i === 0 && s % 2 ? BRICK / 2 : BRICK, PASSAGE - x)
    bricks.push({ x, y, w: size, fill: warm[s < 7 ? Math.max(0, 4 - Math.floor(s * .6 + rand(s, i) * 1.4)) : 0] })
    x += size
  }
}

export function Masonry({ className }: { className?: string }) {
  const h = courses.length * ROW
  return (
    <svg viewBox={`-440 -60 880 ${h + 60}`} preserveAspectRatio="xMidYMax meet" overflow="visible" className={className} aria-hidden="true">
      {bricks.map((b, i) => <rect key={i} x={b.x + .6} y={b.y + .6} width={Math.max(b.w - 1.2, .5)} height={ROW - 1.2} fill={b.fill} />)}
    </svg>
  )
}
