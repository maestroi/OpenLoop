import type { ProofRow } from './types'

export type ProofStatus = 'retired' | 'pending' | 'passed' | 'ratchet' | 'pass' | 'fail'
export type StatusFilter = 'all' | 'fail' | 'pending' | 'pass'

export function proofStatus(r: ProofRow): ProofStatus {
  if (r.retired) return 'retired'
  if (!r.ran) return r.lastPass ? 'passed' : 'pending'
  if (!r.pass) return 'fail' // a metric is a trend, never a verdict
  return r.metric !== undefined ? 'ratchet' : 'pass'
}

const rank: Record<ProofStatus, number> = {
  fail: 0,
  pending: 1,
  ratchet: 2,
  pass: 3,
  passed: 3,
  retired: 4,
}

export function proofStatusRank(r: ProofRow): number {
  return rank[proofStatus(r)]
}

/** Status filter chips: Pass includes pass/ratchet/passed; retired only under All. */
export function matchesStatusFilter(r: ProofRow, filter: StatusFilter): boolean {
  if (filter === 'all') return true
  const s = proofStatus(r)
  if (filter === 'fail') return s === 'fail'
  if (filter === 'pending') return s === 'pending'
  return s === 'pass' || s === 'ratchet' || s === 'passed'
}

export function pillClass(r: ProofRow): string {
  if (r.retired) return 'idle'
  if (!r.ran) return r.lastPass ? 'ok faint' : 'idle'
  return r.pass ? 'ok' : 'bad'
}

export function countByStatus(rows: ProofRow[]): { pass: number; fail: number; pending: number; retired: number } {
  let pass = 0, fail = 0, pending = 0, retired = 0
  for (const r of rows) {
    const s = proofStatus(r)
    if (s === 'fail') fail++
    else if (s === 'pending') pending++
    else if (s === 'retired') retired++
    else pass++ // pass | ratchet | passed
  }
  return { pass, fail, pending, retired }
}

/** Natural-ish milestone order: M2 before M10; non-M* labels after numbered ones. */
export function milestoneSortKey(m: string): string {
  const match = /^M(\d+)([a-z]*)$/i.exec(m)
  if (!match) return `zzz:${m}`
  return `M:${String(Number(match[1])).padStart(4, '0')}${match[2] || ''}`
}
