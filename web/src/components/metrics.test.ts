import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MetricsCard from './MetricsCard.vue'

afterEach(() => vi.unstubAllGlobals())

it('MetricsCard shows run times, totals and one row per milestone from /metrics', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({
    startedAt: '2026-12-12T00:00:00Z', sessions: 3, sessionMs: 5_400_000, tokens: { input: 1000, output: 500 },
    verifiedMilestones: 1, tokensPerVerifiedMilestone: 1500, budgetStops: 1, budgetStopPct: 33.3,
    endReasons: { finished: 2, timeout: 1 }, toolCallPct: { command: 60, editWrite: 40 },
    milestones: { 'M1 Skeleton — long text (check: x)': { sessions: 3, sessionMs: 5_400_000, tokens: { input: 1000, output: 500 }, verified: true } },
    firstHumanPlayableMs: 9_000_000,
  }), { headers: { 'Content-Type': 'application/json' } })))
  const w = mount(MetricsCard, { props: { name: 'x' } })
  await flushPromises()
  const t = w.text()
  expect(t).toContain('2h30m') // first playable
  expect(t).toContain('1h30m model')
  expect(t).toContain('1.5k')
  expect(t).toContain('timeout 1')
  expect(w.findAll('tbody tr').map((r) => r.find('td').text())).toEqual(['M1 Skeleton'])
  w.unmount()
})
