// Shapes of the JSON the Go server sends (see view.go).
export interface PlanItem { id: string; text: string; state: 'open' | 'done' | 'blocked' | 'planned'; depth: number; section?: string; archived?: boolean }
export interface Ticket { id: string; kind: string; urgency: string; when: string; state: string; text: string; planIds?: string[] }
export interface Milestone { id: string; title: string; state: 'done' | 'active' | 'todo'; at?: string }
export interface TimelineEvent { time: string; kind: string; text: string; session?: string }
export interface NowView {
  role: string; model: string; increment: string; started: number; steps: number; tools: number
  ctx: number; ctxCap: number; calls: string[]; buildsOn: boolean
}
export interface ProofRow {
  check: string; milestone?: string; pass: boolean; ran: boolean; metric?: number; trend?: number[]
  when?: number; ours?: string; ref?: string; report?: string; unlabelled?: boolean; lastPass?: string; earlier?: boolean; retired?: string
  group?: string // folder of a [ux] session's numbered screenshots
  cmd?: string; tail?: string; last?: number // the check's command, its latest output's end, when it last ran
}
export interface GoalView { nn: string; slug: string; finished: string; pr: string }
export interface LightFault { text: string; state: 'open' | 'later' | 'fixing' | 'fixed' | 'back' }
export interface LightStep {
  kind: 'build' | 'round' | 'fix' | 'checks'; n?: number; part: number; start?: number; end?: number
  state: 'running' | 'done' | 'cut'; faults: LightFault[]; pics: string[]; left?: { text: string; why: string }[]; blind?: boolean; note?: string
}
export interface LightView { line: string; round: number; max: number; end?: string; parts?: string[]; part: number; steps: LightStep[] }
export interface ModeView { mode: 'light' | 'plan'; why?: string; by: 'architect' | 'person'; parts?: string[] }
export interface Overview {
  name: string
  state: 'running' | 'stopped' | 'done' | 'waiting' | 'awaiting-key' | 'failed'
  ladder: string; rev: string; uptime: string; age?: string; endpointUp?: boolean
  done: number; open: number; blocked: number
  milestones: Milestone[] | null
  stats: { greens: number; capAborts: number; medianCtx: string }
  now: NowView | null
  next: PlanItem[]; tickets: Ticket[]
  proof: ProofRow | null
  timeline: TimelineEvent[]; logTail: string[]
  goals: GoalView[]
  uses: string[]
  usedBy: string[]
  repo?: string // https://github.com/owner/name
  pr?: string // pull requests of the current goal branch
  light?: LightView // the goal runs, or ran, in the light loop
  mode?: ModeView // how the goal gets built, when somebody chose
  queued?: string[] // queued goal folders, next first; started when this goal's PR is merged
}
