// clock: the event's time on the viewer's own clock (the server sends RFC 3339 with its zone)
export function clock(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso.slice(11, 19) : d.toTimeString().slice(0, 8)
}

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

// ago: "12s ago", "4m ago", "3h ago", "2d ago" for an event time (RFC 3339 with zone, from the server)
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

// Role names as a newcomer reads them, with a one-line tooltip. The loop's own ids stay in the log file and settings.
const roles: Record<string, [string, string]> = {
  increment: ['builder', 'works on the next plan item until its check passes'],
  qa: ['tester', 'checks a closed milestone by running the program like a user'],
  ux: ['player', 'plays the program the way a person would and files what is wrong'],
  review: ['code reviewer', 'reads the change before it is kept'],
  lead: ['lead', 'runs the checks, decides what comes next and rules on contradictions'],
  triage: ['lead', 'runs the checks, decides what comes next and rules on contradictions'],
  refine: ['lead (old refine)', 'older runs: re-planned when the plan was empty; the lead does this now'],
  split: ['splitter', 'breaks a failed item into smaller ones'],
  tighten: ['plan tidier', 'merges duplicate plan items'],
  curate: ['note-keeper', 'turns NOTES.md into LESSONS.md, the short playbook every session reads'],
  handoff: ['handover', 'a session out of room writes what the next one needs'],
  analyze: ['rethink', 'a stuck item gets a fresh look and a new approach'],
  'bug-hunt': ['bug hunter', 'runs every check when nothing is left to plan and fixes what fails'],
  play: ['visitor', 'light loop: a fresh session uses the product like a person and lists what is wrong'],
  solo: ['solo builder', 'fast path: one session builds or fixes toward the whole goal before the checks and a tester judge it'],
}
export const roleLabel = (r: string) => roles[r]?.[0] ?? r
export const roleHelp = (r: string) => roles[r]?.[1] ?? ''

// Short plain name for a milestone chip: the part before " — " when the title has one, else the first words up to
// the first ":", ",", ";", "(" or "[", at most 5 words. Backticks are dropped, their text kept.
export function milestoneName(title: string): string {
  const t = title.replace(/`/g, '').trim()
  const dash = t.split(/\s+[—–]\s+/)[0]
  const head = dash !== t ? dash : t.split(/[:,;([]/)[0]
  const words = head.trim().split(/\s+/)
  return words.slice(0, 5).join(' ') + (words.length > 5 ? '…' : '')
}

// The milestone where a person can first really use the product (its title says MVP).
export const isMVP = (title: string) => /\bMVP\b/.test(title)

// detour: the running item is not the active milestone's own work (a fix: or [ux] play the tester filed), so the active
// chip says so; without it qwen8080 showed "M3" for 13h of terminal-typing fixes (2026-12-17)
export function detour(increment?: string): string {
  const t = (increment ?? '').trim()
  if (!t || /^\[?M\d+/.test(t)) return ''
  return /^\[ux\]/.test(t) ? 'play-test first' : 'fixing first'
}
