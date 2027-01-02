// Jira 時間格式：一週 5 天、一天 8 小時（與後端 ParseDuration 相同）。
const units: [string, number][] = [['w', 5 * 8 * 3600], ['d', 8 * 3600], ['h', 3600], ['m', 60]]

export function parseDuration(text: string): number | null {
  const parts = text.trim().toLowerCase().split(/\s+/).filter(Boolean)
  let total = 0
  for (const p of parts) {
    const m = /^(\d+(?:\.\d+)?)([wdhm])$/.exec(p)
    if (!m) return null
    total += Number(m[1]) * units.find(([u]) => u === m[2])![1]
  }
  return parts.length ? Math.floor(total) : null
}

export function formatDuration(seconds: number | null | undefined): string {
  if (seconds == null) return ''
  if (seconds < 60) return '0m'
  let rest = seconds
  const out: string[] = []
  for (const [u, size] of units) {
    const n = Math.floor(rest / size)
    if (n) out.push(n + u)
    rest -= n * size
  }
  return out.join(' ')
}
