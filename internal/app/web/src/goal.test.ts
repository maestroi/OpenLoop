import { describe, expect, it } from 'vitest'
import { parseGoalGlance } from './goal'

describe('parseGoalGlance', () => {
  it('uses the first prose line as title (skips the Goal heading)', () => {
    const g = parseGoalGlance('# Goal\n\nA CHIP-8 emulator people play in the browser.\n\n## Success looks like\n- boots\n')
    expect(g).toEqual({
      title: 'A CHIP-8 emulator people play in the browser.',
      summary: '',
    })
  })

  it('takes a following prose line as summary when present', () => {
    const g = parseGoalGlance('# Goal\n\nBuild a Z80 core.\nPeople run CP/M software on it.\n')
    expect(g).toEqual({
      title: 'Build a Z80 core.',
      summary: 'People run CP/M software on it.',
    })
  })

  it('handles empty input', () => {
    expect(parseGoalGlance('')).toEqual({ title: 'Current goal', summary: '' })
  })
})
