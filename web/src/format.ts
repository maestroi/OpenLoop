export const clock = (iso: string) => iso.slice(11, 19)

export function elapsed(startedUnix: number, nowMs: number): string {
  const s = Math.max(0, Math.floor(nowMs / 1000 - startedUnix))
  const m = Math.floor(s / 60)
  return m >= 60 ? `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m` : m > 0 ? `${m}m${String(s % 60).padStart(2, '0')}s` : `${s}s`
}

export const kTok = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n))
