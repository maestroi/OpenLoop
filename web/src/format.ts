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
