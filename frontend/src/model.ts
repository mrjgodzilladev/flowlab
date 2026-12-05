export const labels = {
  manual: 'Gatilho manual', webhook: 'Webhook', constant: 'Constante JSON',
  transform: 'Transformação', condition: 'Condição', filter: 'Filtro',
  validate: 'Validação', join: 'Junção', wait: 'Espera', http: 'HTTP simulado',
  log: 'Log', result: 'Resultado',
}
export type Kind = keyof typeof labels
export type Block = { id: string; type: Kind; config: unknown; x: number; y: number }
export type Link = { source: string; target: string; port: string }
export type Workflow = { id: string; name: string; description: string; archived?: boolean; schema: number; revision: number; nodes: Block[]; edges: Link[] }
export type Run = { debug?: boolean; id: string; state: string; created: string; started?: string; finished?: string; version: Workflow }
export type RunEvent = { sequence: number; run: string; node?: string; state: string; time: string }
export type Result = { node: string; state: string; input?: unknown; output?: unknown; started: string; duration: number; queueDelay?: number; error?: string; log?: string; port?: string }
export type Issue = { node?: string; message: string; warning: boolean }

const configs: Partial<Record<Kind, unknown>> = {
  constant: {value: {}}, http: {value: {status: 200}}, condition: {predicate: {path:'approved', op:'eq', value:true}},
  filter: {predicate:{path:'active',op:'eq',value:true}},
  validate: {required:{email:'string'}}, transform: {fields:{email:'email'}},
  wait:{milliseconds:1500}, log:{message:'Processamento concluído'},
}
export function block(type: Kind, x: number, y: number): Block {
  return {id:crypto.randomUUID(),type,config:structuredClone(configs[type] ?? {}),x,y}
}
export function empty(name = 'Novo workflow'): Workflow {
  return {id:'',name,description:'',schema:1,revision:0,nodes:[block('manual',0,0)],edges:[]}
}
export function appendEvent(events: readonly RunEvent[], event: RunEvent): readonly RunEvent[] {
  if (events.some(item => item.sequence === event.sequence)) return events
  return [...events,event].sort((a,b)=>a.sequence-b.sequence).slice(-400)
}
export const status: Record<string,string> = {
  pending:'Pendente',paused:'Pausado',ready:'Pronto',running:'Executando',completed:'Concluído',
  failed:'Falhou',skipped:'Ignorado',cancelled:'Cancelado',expired:'Expirado',interrupted:'Interrompido',
}
export const isActive=(state?:string)=>state==='pending'||state==='running'||state==='paused'
let csrf = ''
export async function request<T>(path:string, method = 'GET', body?:unknown, rawJSON = false): Promise<T> {
  const response = await fetch('/api'+path,{
    method, headers:{'X-FlowLab-CSRF':csrf,...(body===undefined?{}:{'Content-Type':'application/json'})},
    body:body===undefined?undefined:rawJSON?String(body):JSON.stringify(body),
  })
  const json = await response.json()
  if (!response.ok) throw new Error(json.error ?? 'Falha na solicitação')
  return json as T
}
export async function session() {
  csrf=(await request<{csrf:string}>('/session')).csrf
}
