import { expect, test } from 'vitest'
import { milestoneShare } from './format'

test('bar share counts closed milestones, not the DONE chip; null without milestones', () => {
  expect(milestoneShare([{ id: 'M1', state: 'done' }, { id: 'M2', state: 'active' }, { id: 'DONE', state: 'done' }])).toEqual({ done: 1, total: 2 })
  expect(milestoneShare(null)).toBeNull()
})
