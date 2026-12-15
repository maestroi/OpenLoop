import { expect, test } from 'vitest'
import { milestoneShare, roleLabel, since } from './format'

test('bar share counts closed milestones, not the DONE chip; null without milestones', () => {
  expect(milestoneShare([{ id: 'M1', state: 'done' }, { id: 'M2', state: 'active' }, { id: 'DONE', state: 'done' }])).toEqual({ done: 1, total: 2 })
  expect(milestoneShare(null)).toBeNull()
})

test('since formats live update ages', () => {
  const now = 1_000_000
  expect(since(now - 12_000, now)).toBe('12s ago')
  expect(since(now - 120_000, now)).toBe('2m ago')
})

test('roles show a readable name and keep unknown ids', () => {
  expect(roleLabel('increment')).toBe('builder')
  expect(roleLabel('bootstrap ACCEPTANCE')).toBe('bootstrap ACCEPTANCE')
})
