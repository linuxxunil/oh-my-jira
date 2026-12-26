/** 公式欄位：+ - * /、括號、數字、變數與 min、max、round。不使用 eval。 */
export type Vars = Record<string, number | null>

export function compile(source: string): ((vars: Vars) => number | null) | null {
  const tokens = source.match(/\d+(?:\.\d+)?|[A-Za-z_]+|[-+*/(),]|\S/g) ?? []
  let at = 0
  type Node = (v: Vars) => number | null
  const bad = new Error('formula')
  const eat = (t: string) => {
    if (tokens[at] !== t) return false
    at++
    return true
  }
  const binary = (next: () => Node, ops: Record<string, (a: number, b: number) => number>) => (): Node => {
    let left = next()
    while (tokens[at] && tokens[at] in ops) {
      const op = ops[tokens[at++]]
      const l = left
      const r = next()
      left = (v) => {
        const a = l(v)
        const b = r(v)
        return a === null || b === null ? null : op(a, b)
      }
    }
    return left
  }
  const factor = (): Node => {
    const t = tokens[at++]
    if (t === undefined) throw bad
    if (t === '-') {
      const x = factor()
      return (v) => { const n = x(v); return n === null ? null : -n }
    }
    if (t === '(') {
      const x = expr()
      if (!eat(')')) throw bad
      return x
    }
    if (/^\d/.test(t)) return () => Number(t)
    if (t === 'min' || t === 'max' || t === 'round') {
      if (!eat('(')) throw bad
      const args = [expr()]
      while (eat(',')) args.push(expr())
      if (!eat(')')) throw bad
      return (v) => {
        const values = args.map((a) => a(v))
        if (values.some((n) => n === null)) return null
        return (Math[t] as (...n: number[]) => number)(...(values as number[]))
      }
    }
    if (!variables.includes(t)) throw bad
    return (v) => v[t] ?? null
  }
  const term = binary(factor, { '*': (a, b) => a * b, '/': (a, b) => a / b })
  const expr = binary(term, { '+': (a, b) => a + b, '-': (a, b) => a - b })
  try {
    const root = expr()
    if (at !== tokens.length) return null
    return (v) => {
      const n = root(v)
      return n === null || !Number.isFinite(n) ? null : Math.round(n * 100) / 100
    }
  } catch {
    return null
  }
}

/** 時間以小時表示；count 與 done 是子樹的議題數。 */
export const variables = ['original', 'remaining', 'spent', 'count', 'done']
