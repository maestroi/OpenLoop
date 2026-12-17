import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Standalone fixture server. Never proxy requests to a running OpenLoop instance.
export default defineConfig({
  plugins: [vue(), {
    name: 'operator-demo',
    configureServer(server) {
      server.middlewares.use('/api', (req, res) => {
        const path = req.url || ''
        if (path.endsWith('/events')) {
          res.writeHead(200, {'Content-Type':'text/event-stream'})
          res.write(': demo\n\n')
          return
        }
        const project = {name:'sokoban',state:'running',done:14,open:5,blocked:1,uptime:'42m',
          now:{model:'Qwen4',role:'Builder',increment:'P16',tools:12},
          timeline:[{time:'10:42',text:'Retrying campaign progression'},{time:'10:39',text:'QA rejected P16'},{time:'10:31',text:'Undo history verified'}]}
        res.setHeader('Content-Type','application/json')
        const send = (value:unknown) => res.end(JSON.stringify(value))
        if (path === '/whoami') return send({role:'admin'})
        if (path === '/projects') return send([project])
        if (path.endsWith('/settings')) return send({operator:{demo:true,codex:true,token:true,today:2,max:10}})
        if (path.endsWith('/chat')) return setTimeout(()=>send({answer:'**Sample response**\n\nQA rejected P16. Undo history passed, but campaign progression still needs a check after restart.\n\nTry comparing the saved level before and after reopening the game.',today:3}),500)
        if (path === '/projects/sokoban') return send(project)
        res.statusCode=404
        send({error:'Outside the operator demo'})
      })
    }
  }]
})
