// Parse GOAL.md for the Overview glance. Title matches Go firstGoalLine: the first
// non-heading prose line (GOAL.md's heading is usually just "Goal"). Summary is the
// next non-heading prose line when the brief has more than one sentence up front.

export function parseGoalGlance(md: string): { title: string; summary: string } {
  let title = ''
  let summary = ''
  for (const raw of md.split('\n')) {
    const line = raw.trim()
    if (!line) continue
    if (line.startsWith('#')) {
      if (title) break // later sections are for the full modal, not the glance
      continue
    }
    if (!title) {
      title = line
      continue
    }
    summary = line
    break
  }
  return { title: title || 'Current goal', summary }
}
