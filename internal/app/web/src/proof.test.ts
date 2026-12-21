import { describe, expect, it } from 'vitest'
import type { ProofRow } from './types'
import { countByStatus, matchesStatusFilter, milestoneSortKey, proofStatus, proofStatusRank } from './proof'

const row = (o: Partial<ProofRow>): ProofRow => ({ check: 'c', pass: true, ran: true, ...o })

describe('proof helpers', () => {
  it('classifies status', () => {
    expect(proofStatus(row({}))).toBe('pass')
    expect(proofStatus(row({ pass: false }))).toBe('fail')
    expect(proofStatus(row({ ran: false, pass: false }))).toBe('pending')
    expect(proofStatus(row({ ran: false, lastPass: 'abc' }))).toBe('passed')
    expect(proofStatus(row({ metric: 3 }))).toBe('ratchet')
    expect(proofStatus(row({ metric: 3, pass: false }))).toBe('fail')
    expect(proofStatus(row({ retired: 'gone', pass: false }))).toBe('retired')
  })

  it('ranks fails before pending before pass before retired', () => {
    expect(proofStatusRank(row({ pass: false }))).toBeLessThan(proofStatusRank(row({ ran: false, pass: false })))
    expect(proofStatusRank(row({ ran: false, pass: false }))).toBeLessThan(proofStatusRank(row({})))
    expect(proofStatusRank(row({}))).toBeLessThan(proofStatusRank(row({ retired: 'x', pass: false })))
  })

  it('filters status chips', () => {
    expect(matchesStatusFilter(row({ pass: false }), 'fail')).toBe(true)
    expect(matchesStatusFilter(row({}), 'fail')).toBe(false)
    expect(matchesStatusFilter(row({ metric: 1 }), 'pass')).toBe(true)
    expect(matchesStatusFilter(row({ retired: 'x', pass: false }), 'fail')).toBe(false)
    expect(matchesStatusFilter(row({ retired: 'x', pass: false }), 'all')).toBe(true)
  })

  it('counts labelled statuses', () => {
    expect(countByStatus([
      row({}),
      row({ pass: false }),
      row({ ran: false, pass: false }),
      row({ retired: 'x', pass: false }),
      row({ metric: 9 }),
      row({ metric: 9, pass: false }),
    ])).toEqual({ pass: 2, fail: 2, pending: 1, retired: 1 })
  })

  it('sorts milestones numerically', () => {
    const ms = ['M10', 'M2', 'M2a', 'DONE']
    expect([...ms].sort((a, b) => milestoneSortKey(a).localeCompare(milestoneSortKey(b)))).toEqual(['M2', 'M2a', 'M10', 'DONE'])
  })
})
