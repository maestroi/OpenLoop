import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

const models = ['local/qwen4#medium', 'local/qwen4#high']
const ladder = models.join(',')
const files: Record<string,string> = {
  goal: '# Sokoban\n\nBuild a Go puzzle game with undo and a campaign that survives restarts.',
  accept: '# Acceptance\n\n- Undo restores the previous board.\n- Restart loads the last unlocked level.',
  arch: '# Architecture\n\nThe board engine emits moves. The campaign store saves progress.',
  plan: '# Campaign\n\n- [x] P14 Undo history\n- [!] P15 Save migration\n- [ ] P16 Campaign progression',
  'plan-archive': '# Completed\n\n- [x] P1 Load a level',
  notes: '# QA notes\n\nAfter reopening the game the first level loads instead of the second.',
  lessons: '# Lessons\n\nTest persistence with a fresh process.',
  direction: '# Direction\n\nFocus on campaign progress.',
  hints: '# P16\n\nCheck the save path on startup.',
  tools: '# Tools\n\nGo and Git',
  checks: '# Checks\n\nRun `go test ./...` before submitting.',
  refs: '# References\n\nSee the acceptance checks for save semantics.',
  tickets: '# Tickets\n\nNo open tickets.',
  log: '10:31 Undo history verified\n10:39 QA failed P16\n10:42 Retrying campaign progression',
}
const proof = [
  {check:'Undo history',milestone:'M1',pass:true,ran:true,when:Math.floor(Date.now()/1000)-180,cmd:'go test -run TestUndo',tail:'PASS'},
  {check:'Campaign restart',milestone:'M2',pass:false,ran:true,when:Math.floor(Date.now()/1000)-180,cmd:'go test -run TestRestart',tail:'Expected level 2, got level 1',report:'restart.txt'},
  {check:'Campaign completion',milestone:'M2',pass:false,ran:false},
]
const items = [
  {id:'P14',text:'Undo history',state:'done',depth:0},
  {id:'P15',text:'Save migration',state:'blocked',depth:0},
  {id:'P16',text:'Campaign progression',state:'open',depth:0},
]
const project = {
  name:'sokoban',state:'running',done:14,open:5,blocked:1,uptime:'42m',ladder,
  stats:{greens:14,capAborts:1,medianCtx:'28k'},next:items.slice(2),tickets:[],goals:[],uses:[],usedBy:[],
  milestones:[{id:'M1',title:'Board engine',state:'done'},{id:'M2',title:'Campaign',state:'active'}],
  proof:proof[1],logTail:files.log.split('\n'),
  now:{model:'Qwen4',role:'builder',increment:'P16',tools:12,steps:6,started:Math.floor(Date.now()/1000)-120,
    ctx:32000,ctxCap:128000,calls:['Read campaign.go','Edit store.go']},
  timeline:[{time:'10:42',text:'Retrying campaign progression',kind:'attempt'},{time:'10:39',text:'QA rejected P16',kind:'failed'},{time:'10:31',text:'Undo history verified',kind:'green'}],
}

// DEMO=light npx vite -c vite.demo.ts: the same project in the light loop
const at = (min:number) => Math.floor(Date.now()/1000) - min*60
const mode = {mode:'light',by:'architect',why:'One page with its data, along patterns the game already has.'}
const light = {line:'light · round 3 of at most 4',round:2,max:4,part:0,steps:[
  {kind:'build',part:0,start:at(107),end:at(82),state:'done',faults:[],pics:[]},
  {kind:'round',n:1,part:0,start:at(82),end:at(64),state:'done',pics:['ux/r1/look-1-desktop-open.png','ux/r1/look-1-phone-open.png'],faults:[
    {state:'back',text:'CHANGELOG.md has no "Unreleased" section, and the goal asks for one.'},
    {state:'fixed',text:'Opened the list, pressed play, and watched the first house arrive: the entry appeared but had no "New" mark. Expected: marked new until the list is closed.'},
    {state:'fixed',text:'On a phone the button only says "8 of 9". Expected: the word Discoveries, as on a wide screen.'}]},
  {kind:'fix',part:0,start:at(64),end:at(41),state:'done',faults:[],pics:[]},
  {kind:'round',n:2,part:0,start:at(41),end:at(23),state:'done',pics:['ux/r2/look-1-phone-open.png'],faults:[
    {state:'fixing',text:'CHANGELOG.md has no "Unreleased" section, and the goal asks for one.'}]},
  {kind:'fix',part:0,start:at(23),end:at(16),state:'done',faults:[],pics:[]},
  {kind:'round',n:3,part:0,start:at(16),state:'running',faults:[],pics:[]}]}

// No proxy or disk writes. Every mutation is simulated.
export default defineConfig({
  plugins: [vue(), {
    name: 'operator-demo',
    transformIndexHtml(html) {
      return html.replace('<html', '<html data-demo').replace('</body>', '<div style="position:fixed;bottom:0;right:0;font:11px system-ui;color:#98d7c6;background:#142522;padding:2px 6px;pointer-events:none;z-index:9999">Demo · no changes saved</div></body>')
    },
    configureServer(server) {
      server.middlewares.use('/evidence', (_req,res) => (_req.url || '').includes('.png') ? (res.setHeader('Content-Type','image/svg+xml'), res.end('<svg xmlns="http://www.w3.org/2000/svg" width="160" height="110"><rect width="160" height="110" fill="#28503f"/></svg>')) : res.end('Sample QA report\nCleared level 1, closed the game, reopened.\nExpected level 2. Observed level 1.'))
      server.middlewares.use('/api', (req, res) => {
        const path = (req.url || '').split('?')[0]
        if (path.endsWith('/events')) {
          res.writeHead(200, {'Content-Type':'text/event-stream'})
          res.write(': demo\n\n')
          return
        }
        res.setHeader('Content-Type','application/json')
        const send = (value:unknown) => res.end(JSON.stringify(value))
        const modelsByProvider = {Codex:{model:'gpt-6.3-astra',effort:'low'},Claude:{model:'opus',effort:'medium'}}
        if (path === '/workspace/usage') {
          const at = Math.floor(Date.now()/1000)
          const quota = (used:number) => ({at,windows:[{windowDurationMins:300,usedPercent:used,resetsAt:at+7200},{windowDurationMins:10080,usedPercent:used+12,resetsAt:at+300000}]})
          return send({models:modelsByProvider,Codex:quota(28),Claude:quota(42)})
        }
        if (path.endsWith('/chat')) {
          let body = ''
          req.on('data', chunk => { body += chunk })
          req.on('end', () => {
            let input
            try { input = JSON.parse(body) } catch { res.statusCode = 400; return send({error:'Invalid request'}) }
            const idea = String(input.text).replace(/^(Help me plan a new project|Refine the goal)\.\s*/, '').trim()
            const answer = input.kind === 'goal'
              ? ['# Goal', idea || 'Build a local task manager for terminal users.', '## How a person uses it',
                'Open the app and complete the primary task.', '## Success looks like',
                'Complete the task, reopen the app and verify the result.', '## Done means',
                'A working local build with setup instructions.', '## Constraints', 'Sample draft. Review assumptions before creation.'].join('\n\n')
              : '**Sample response**\n\nQA rejected P16. Undo history passed, but campaign progression still needs a check after restart.'
            setTimeout(() => send({answer,today:3,usage:{input:1230,cached:380,output:87},model:input.provider==='Claude'?{model:'claude-opus-5-5'}:modelsByProvider.Codex}), 350)
          })
          return
        }
        if (req.method !== 'GET') return send({message:'Preview only. Nothing was saved or started.'})
        if (path === '/whoami') return send({role:'admin'})
        if (path === '/models') return send(models)
        if (path === '/projects') return send([{...project,now:'P16 Campaign progression'}])
        if (path === '/projects/sokoban') return send(process.env.DEMO === 'light' ? {...project, light, mode, milestones: null} : project)
        if (path.endsWith('/settings')) return send({path:'/demo/sokoban',rev:'demo',ladder,managed:true,
          endpoints:[{name:'Qwen4',up:true}],consult:{key:true,on:false,today:0,max:2,model:'Consultant'},
          operator:{demo:true,codex:true,token:true,today:2,max:10}})
        if (path.endsWith('/proof')) return send(proof)
        if (path === '/projects/sokoban/plan') return send({items,tickets:[]})
        if (path.endsWith('/stats')) return send([{role:'builder',model:'Qwen4',n:12,avgTime:'3m',totalTime:'36m',avgTok:32,avgCtx:'28k',avgOut:'2.8k',avgSteps:8,avgTools:13,toolErrs:1}])
        if (path.endsWith('/sessions')) return send([])
        if (path.endsWith('/metrics')) return send({startedAt:new Date(Date.now()-2520000).toISOString(),sessions:17,sessionMs:2520000,tokens:{output:38000},verifiedMilestones:1,budgetStops:1,endReasons:{complete:14},toolCallPct:{read:48,edit:52},milestones:{}})
        const key = path.split('/').pop() || ''
        if (Object.hasOwn(files,key)) {
          res.setHeader('Content-Type','text/plain')
          return res.end(files[key])
        }
        res.statusCode=404
        send({error:'Outside the operator demo'})
      })
    }
  }]
})
