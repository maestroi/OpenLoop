import { expect, test } from 'vitest'
import { ago, clock, isMVP, milestoneName, milestoneShare, roleLabel, since } from './format'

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

test('milestone chip names are short and plain', () => {
  expect(milestoneName('old behaviour intact — `./verify.sh` ends `verify: OK`')).toBe('old behaviour intact')
  expect(milestoneName('v0.1.0 game on this branch, unchanged: `go build`')).toBe('v0.1.0 game on this branch')
  expect(milestoneName('`qwenban solve` on the Wiki example: `printf`')).toBe('qwenban solve on the Wiki…')
  expect(milestoneName('Sound: `--wav out.wav` writes')).toBe('Sound')
  expect(isMVP('Playing a level — the MVP: the board')).toBe(true)
  expect(isMVP('Level list screen')).toBe(false)
})

test('detour: a fix or [ux] item runs before the active milestone; milestone items and idle are not detours', async () => {
  const { detour } = await import('./format')
  expect(detour('fix: LIST echoes the typed line')).toBe('fixing first')
  expect(detour('[ux] re-check: re-run the play')).toBe('play-test first')
  expect(detour('M3a-2a EAR wiring')).toBe('')
  expect(detour(undefined)).toBe('')
})

test('event times carry the server zone', () => {
  const t = '2026-12-20T12:25:18Z'
  expect(ago(t, Date.parse('2026-12-20T12:30:18Z'))).toBe('5m ago')
  expect(clock(t)).toBe(new Date(t).toTimeString().slice(0, 8))
})
