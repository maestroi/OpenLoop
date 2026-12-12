export const clock = (iso: string) => iso.slice(11, 19)

export function elapsed(startedUnix: number, nowMs: number): string {
  const s = Math.max(0, Math.floor(nowMs / 1000 - startedUnix))
  const m = Math.floor(s / 60)
  return m >= 60 ? `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m` : m > 0 ? `${m}m${String(s % 60).padStart(2, '0')}s` : `${s}s`
}

export const kTok = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n))

// lineClass colours a log line the way the old dashboard did (serve.go lineClass): green, red, yellow, blue, cyan.
export function lineClass(l: string): string {
  if (l.includes('] green:') || l.includes('] tdd: red on old source as required')) return 'g'
  if (l.includes('ERROR') || l.includes('ABORT') || l.includes('] blocked:') || l.includes('failed')) return 'r'
  if (l.includes('WARN')) return 'y'
  if (l.includes('] increment: ')) return 'b'
  if (l.includes('] split [') || l.includes('] lead:') || l.includes('] handoff [')) return 'c'
  return ''
}

// ago: "12s ago", "4m ago", "3h ago", "2d ago" for a log timestamp ("2026-12-10T12:46:58", local time)
export function ago(ts: string, nowMs: number): string {
  const s = Math.max(0, Math.floor((nowMs - new Date(ts).getTime()) / 1000))
  if (Number.isNaN(s)) return ''
  return sinceSecs(s)
}

/** Relative age from a unix-ms instant (live "updated Xs ago"). */
export function since(thenMs: number, nowMs: number): string {
  return sinceSecs(Math.max(0, Math.floor((nowMs - thenMs) / 1000)))
}

function sinceSecs(s: number): string {
  return s < 60 ? `${s}s ago` : s < 3600 ? `${Math.floor(s / 60)}m ago` : s < 86400 ? `${Math.floor(s / 3600)}h ago` : `${Math.floor(s / 86400)}d ago`
}

// Progress bar share: closed milestones out of all of them (the DONE chip is not a milestone). PLAN.md items are a poor
// measure: the loop keeps adding fix items, so their share stalls while milestones close. Null without milestones.
export function milestoneShare(ms: { id: string; state: string }[] | null | undefined): { done: number; total: number } | null {
  const real = (ms ?? []).filter((m) => m.id !== 'DONE')
  return real.length ? { done: real.filter((m) => m.state === 'done').length, total: real.length } : null
}
