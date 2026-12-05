import {StrictMode, useEffect, useRef, useState} from 'react'
import {createRoot} from 'react-dom/client'
import {Background, Controls, Handle, MiniMap, Position, ReactFlow, useNodesInitialized, useReactFlow, ReactFlowProvider} from '@xyflow/react'
import type {Connection, NodeProps} from '@xyflow/react'
import {Activity, Braces, Cable, ChevronDown, CirclePlay, Clock3, Copy, Download, Filter, GitBranch, Layers3, ListChecks, Logs, Play, Plus, Redo2, Save, Search, Settings2, Square, Trash2, Undo2, Upload, Webhook, Workflow as WorkflowIcon} from 'lucide-react'
import type {LucideIcon} from 'lucide-react'
import {appendEvent, block, empty, isActive, labels, request, session, status} from './model'
import type {Block, Issue, Kind, Link, Result, Run, RunEvent, Workflow} from './model'
import {DataValue} from './inspection'
import {templates} from './templates'
import '@xyflow/react/dist/style.css'
import './style.css'

const icons:Record<Kind,LucideIcon>={manual:CirclePlay,webhook:Webhook,constant:Braces,transform:Settings2,condition:GitBranch,filter:Filter,validate:ListChecks,join:Layers3,wait:Clock3,http:Cable,log:Logs,result:Square}
const trigger=(type:Kind)=>type==='manual'||type==='webhook'

function GraphBlock({data,selected}:NodeProps) {
  const item=data.block as Block
  const state=data.state as string | undefined
  const Icon=icons[item.type]
  return <div className={`graph-block ${selected?'selected':''} ${data.invalid?'invalid':''}`}>
    {!trigger(item.type)&&<Handle type="target" position={Position.Left}/>}
    <span className={`node-icon ${item.type}`}><Icon size={18}/></span>
    <span><strong>{labels[item.type]}</strong><small>{state?status[state]:trigger(item.type)?'Gatilho':item.type==='result'?'Saída':'Operação JSON'}</small></span>
    {item.type==='condition'?<>
      <Handle id="true" title="Verdadeiro" type="source" position={Position.Right} style={{top:'32%'}}/>
      <Handle id="false" title="Falso" type="source" position={Position.Right} style={{top:'72%'}}/>
    </>:item.type!=='result'&&<Handle id="out" type="source" position={Position.Right}/>}
  </div>
}
const nodeTypes={block:GraphBlock}
const json=(value:unknown)=>JSON.stringify(value,null,2)??'—'

function App() {
  const [flow,setFlow]=useState(()=>empty())
  const [list,setList]=useState<Workflow[]>([])
  const [ready,setReady]=useState(false)
  const [selected,setSelected]=useState<string[]>([])
  const [measured,setMeasured]=useState<ReadonlyMap<string,{width:number;height:number}>>(()=>new Map())
  const [issues,setIssues]=useState<Issue[]>([])
  const [message,setMessage]=useState('')
  const [saved,setSaved]=useState('Rascunho')
  const [query,setQuery]=useState('')
  const [workflowQuery,setWorkflowQuery]=useState('')
  const [showArchived,setShowArchived]=useState(false)
  const [revisions,setRevisions]=useState<Workflow[]>([])
  const [previewRevision,setPreviewRevision]=useState<Workflow>()
  const [previewTemplate,setPreviewTemplate]=useState<string>()
  const templatePreview=templates.find(item=>item.name===previewTemplate)
  const [input,setInput]=useState('{}')
  const [config,setConfig]=useState('')
  const [run,setRun]=useState<Run>()
  const [history,setHistory]=useState<Run[]>([])
  const [historyState,setHistoryState]=useState('')
  const [historyFrom,setHistoryFrom]=useState('')
  const [historyTo,setHistoryTo]=useState('')
  const [historyPage,setHistoryPage]=useState(0)
  const [historyRefresh,setHistoryRefresh]=useState(0)
  const [events,setEvents]=useState<readonly RunEvent[]>([])
  const [results,setResults]=useState<Result[]>([])
  const [tab,setTab]=useState('console')
  const [theme,setTheme]=useState(()=>localStorage.getItem('flowlab-theme')??'auto')
  const [hook,setHook]=useState<{path:string;token:string}>()
  const [pane,setPane]=useState('canvas')
  const [past,setPast]=useState<Workflow[]>([])
  const [future,setFuture]=useState<Workflow[]>([])
  const [source,setSource]=useState('')
  const [target,setTarget]=useState('')
  const [port,setPort]=useState('out')
  const importFile=useRef<HTMLInputElement>(null)
  const revision=useRef(flow)
  const generation=useRef(0)
  const saving=useRef<Promise<Workflow|undefined> | undefined>(undefined)
  const dirty=useRef(false)
  const graph=useReactFlow()
  const nodesInitialized=useNodesInitialized()
  const fitPending=useRef(false)
  useEffect(()=>{
    if(!fitPending.current||!nodesInitialized||pane!=='canvas')return
    const frame=requestAnimationFrame(()=>{
      if(flow.nodes.some(node=>!graph.getInternalNode(node.id)?.measured.width))return
      fitPending.current=false
      void graph.fitView({padding:0.25,maxZoom:1.15})
    })
    return ()=>cancelAnimationFrame(frame)
  },[flow.nodes,graph,nodesInitialized,pane])
  const active=flow.nodes.find(node=>node.id===selected[0])
  const saveKey=flow.id
  const activeConfig=active?.config
  const execution=results.find(item=>item.node===selected[0])
  const snapshotBlock=run?.version.nodes.find(node=>node.id===selected[0])
  const [snapshotState,setSnapshotState]=useState<string>()
  const [streamFeedback,setStreamFeedback]=useState('')
  const runState=snapshotState??run?.state
  const runStarted=run?.started??events.find(event=>!event.node&&event.state==='running')?.time
  const runFinished=run?.finished??events.findLast(event=>!event.node&&!isActive(event.state))?.time
  const wallTime=runStarted&&runFinished?Math.max(0,Date.parse(runFinished)-Date.parse(runStarted)):undefined
  const queueTime=run&&runStarted?Math.max(0,Date.parse(runStarted)-Date.parse(run.created)):undefined
  const completedBlocks=results.filter(item=>item.started&&!item.started.startsWith('0001'))
  const blockTime=completedBlocks.reduce((total,item)=>total+item.duration,0)/1e6
  const skippedBlocks=results.filter(item=>item.state==='skipped').length
  const error=(err:unknown)=>setMessage(err instanceof Error?err.message:String(err))

  useEffect(()=>{
    void session().then(()=>request<Workflow[]>('/workflows')).then(items=>{
      setList(items)
      const first=items.find(item=>!item.archived)
      if(first) open(first)
      else {open(templates[0].create());setInput(json(templates[0].input))}
      setReady(true)
    }).catch(error)
  },[])
  useEffect(()=>{setConfig(activeConfig===undefined?'':json(activeConfig))},[active?.id,activeConfig])
  useEffect(()=>{ document.documentElement.dataset.theme=theme;localStorage.setItem('flowlab-theme',theme) },[theme])
  useEffect(()=>{
    if(!saveKey) {setHistory([]);return}
    let live=true
    const params=new URLSearchParams({limit:'10',offset:String(historyPage*10),state:historyState,from:historyFrom,to:historyTo})
    void request<Run[]>(`/workflows/${saveKey}/runs?${params}`).then(items=>{if(live)setHistory(items)}).catch(error)
    return ()=>{live=false}
  },[saveKey,runState,historyPage,historyState,historyFrom,historyTo,historyRefresh])
  useEffect(()=>{
    setRevisions([])
    setPreviewRevision(undefined)
    if(!saveKey||tab!=='revisions')return
    let live=true
    void request<Workflow[]>(`/workflows/${saveKey}/revisions`).then(items=>{if(live)setRevisions(items)}).catch(error)
    return ()=>{live=false}
  },[saveKey,flow.revision,tab])
  useEffect(()=>{
    setSnapshotState(undefined)
    setStreamFeedback('')
    if(!run) return
    const stream=new EventSource(`/api/runs/${run.id}/events`)
    let live=true
    const update=()=>void request<Result[]>(`/runs/${run.id}/results`).then(items=>{if(live)setResults(items)}).catch(error)
    let refresh:ReturnType<typeof setTimeout>|undefined
    stream.onopen=()=>setStreamFeedback(text=>text==='Reconectando ao fluxo de eventos…'?'':text)
    stream.onerror=()=>setStreamFeedback(stream.readyState===EventSource.CLOSED?'Conexão de eventos encerrada.':'Reconectando ao fluxo de eventos…')
    stream.addEventListener('snapshot',message=>{
      const snapshot=JSON.parse(message.data) as {state:string;gap:boolean;nodes:RunEvent[]}
      if(snapshot.gap){
        setEvents(snapshot.nodes)
        setStreamFeedback('Alguns eventos expiraram. Estado atual recuperado.')
      }
      setSnapshotState(snapshot.state)
      update()
      if(!isActive(snapshot.state)) stream.close()
    })
    stream.onmessage=message=>{
      const event=JSON.parse(message.data) as RunEvent
      setEvents(items=>appendEvent(items,event))
      if(refresh) clearTimeout(refresh)
      refresh=setTimeout(update,150)
      if(!event.node){
        setSnapshotState(event.state)
        if(!isActive(event.state)) stream.close()
      }
    }
    if(!isActive(run.state)) update()
    return ()=>{live=false;stream.close();clearTimeout(refresh)}
  },[run])
  useEffect(()=>{
    if(!ready||!dirty.current) return
    const timer=setTimeout(()=>void save(),950)
    return ()=>clearTimeout(timer)
  },[flow,ready])
  useEffect(()=>{
    if(!ready) return
    const controller=new AbortController()
    const timer=setTimeout(()=>{
      const draft=flow
      void request<Issue[]>('/validate','POST',draft).then(items=>{
        if(!controller.signal.aborted) setIssues(items)
      }).catch(error)
    },400)
    return ()=>{clearTimeout(timer);controller.abort()}
  },[flow,ready])

  function assign(next:Workflow) {revision.current=next;setFlow(next)}
  function open(next:Workflow) {
    generation.current++;dirty.current=false;assign(next);setSaved(next.id?'Salvo':'Rascunho')
    setMeasured(new Map())
    setPast([]);setFuture([]);setHistoryPage(0);setSelected([]);setRun(undefined);setEvents([]);setResults([]);setHook(undefined)
    fitPending.current=true
  }
  function change(next:Workflow, record=true) {
    if(record){setPast(items=>[...items.slice(-39),revision.current]);setFuture([])}
    dirty.current=true;assign(next);setSaved('Alterado')
  }
  function restore(target:Workflow) {
    const current=revision.current
    change({...target,id:current.id,revision:current.revision},false)
  }
  function undo() {
    const previous=past.at(-1)
    if(previous){setFuture(items=>[revision.current,...items]);setPast(items=>items.slice(0,-1));restore(previous)}
  }
  function redo() {
    const next=future[0]
    if(next){setPast(items=>[...items,revision.current]);setFuture(items=>items.slice(1));restore(next)}
  }
  async function save():Promise<Workflow|undefined> {
    if(saving.current) {
      const currentGeneration=generation.current
      await saving.current
      if(currentGeneration!==generation.current) return
      return dirty.current?save():revision.current
    }
    const original=revision.current
    const currentGeneration=generation.current
    setSaved('Salvando…')
    const write=async()=>{
      try{
        const validation=await request<Issue[]>('/validate','POST',original)
        if(revision.current===original)setIssues(validation)
        if(validation.some(item=>!item.warning)) {
          if(currentGeneration===generation.current)setSaved('Validação pendente')
          return
        }
        const stored=await request<Workflow>(original.id?`/workflows/${original.id}`:'/workflows',original.id?'PUT':'POST',original)
        setList(items=>[stored,...items.filter(item=>item.id!==stored.id)])
        if(currentGeneration!==generation.current) return
        const current=revision.current
        if(current===original){dirty.current=false;assign(stored);setSaved('Salvo')}
        else {
          assign({...current,id:stored.id,revision:stored.revision})
          setSaved('Alterado')
        }
        return stored
      }catch(err){
        if(currentGeneration===generation.current){error(err);setSaved('Falha ao salvar')}
      }
    }
    const operation=write()
    saving.current=operation
    try{return await operation}
    finally{saving.current=undefined}
  }
  function remove() {
    const current=revision.current
    const ids=new Set(selected)
    change({...current,nodes:current.nodes.filter(node=>!ids.has(node.id)),edges:current.edges.filter(edge=>!ids.has(edge.source)&&!ids.has(edge.target))})
    setSelected([])
  }
  function add(type:Kind,x?:number,y?:number) {
    const current=revision.current
    const node=block(type,x??current.nodes.length*34,y??(current.nodes.length%4)*112)
    change({...current,nodes:[...current.nodes,node]})
    setSelected([node.id])
  }
  function canConnect(connection: Pick<Connection,'source'|'target'|'sourceHandle'>) {
    const from=flow.nodes.find(node=>node.id===connection.source)
    const to=flow.nodes.find(node=>node.id===connection.target)
    if(!from||!to||from.id===to.id||trigger(to.type)||from.type==='result')return false
    if(to.type!=='join'&&flow.edges.some(edge=>edge.target===to.id))return false
    return from.type==='condition'?['true','false'].includes(connection.sourceHandle??''):connection.sourceHandle==='out'
  }
  function connect(connection:Connection) {
    const current=revision.current
    const edge:Link={source:connection.source,target:connection.target,port:connection.sourceHandle??'out'}
    if(current.edges.some(item=>item.source===edge.source&&item.target===edge.target&&item.port===edge.port))return
    change({...current,edges:[...current.edges,edge]})
  }
  function inspect(next:Run){setRun(next);setEvents([]);setResults([]);setTab('console')}
  async function execute(debug=false) {
    try{
      JSON.parse(input)
      let current=dirty.current||!flow.id?await save():flow
      if(current&&dirty.current) current=await save()
      if(current) inspect(await request<Run>(`/workflows/${current.id}/runs${debug?'?mode=debug':''}`,'POST',input,true))
    }catch(err){error(err)}
  }
  useEffect(()=>{
    const listener=(event:KeyboardEvent)=>{
      if(event.target instanceof HTMLElement && event.target.closest('input,textarea,select,[contenteditable=true]'))return
      if((event.ctrlKey||event.metaKey)&&event.key.toLowerCase()==='z'){event.preventDefault();if(event.shiftKey)redo();else undo()}
      if((event.ctrlKey||event.metaKey)&&event.key.toLowerCase()==='s'){event.preventDefault();void save()}
      if((event.key==='Delete'||event.key==='Backspace')&&selected.length){event.preventDefault();remove()}
    }
    window.addEventListener('keydown',listener)
    return ()=>window.removeEventListener('keydown',listener)
  })
  async function archiveWorkflow() {
    const current=revision.current
    if(!current.id||dirty.current)return
    const currentGeneration=generation.current
    try{
      const stored=await request<Workflow>(`/workflows/${current.id}`,'PUT',{...current,archived:!current.archived})
      setList(items=>[stored,...items.filter(item=>item.id!==stored.id)])
      if(currentGeneration!==generation.current)return
      const draft=revision.current
      const newerEdit=draft!==current
      assign(newerEdit?{...draft,archived:stored.archived,revision:stored.revision}:stored)
      if(!newerEdit)setSaved(stored.archived?'Arquivado':'Salvo')
    }catch(err){error(err)}
  }
  function duplicateWorkflow() {
    if(dirty.current&&!confirm('Duplicar o rascunho e abrir a cópia?'))return
    const copy={...revision.current,id:'',revision:0,archived:false,name:'Cópia de '+revision.current.name}
    open(copy)
    change(copy)
  }
  function exportFlow() {
    const text=json({...flow,id:'',revision:0,archived:false})
    const url=URL.createObjectURL(new Blob([text],{type:'application/json'}))
    const link=document.createElement('a');link.href=url;link.download='workflow.json';link.click()
    setTimeout(()=>URL.revokeObjectURL(url),1000)
  }
  async function importFlow(file:File) {
    try{
      if(file.size>262144)throw new Error('Arquivo excede 256 KiB')
      const item=JSON.parse(await file.text()) as Workflow
      const issues=await request<Issue[]>('/validate','POST',item)
      if(issues.some(issue=>!issue.warning))throw new Error(issues.map(issue=>issue.message).join(' · '))
      open({...item,id:'',revision:0,archived:false});setIssues(issues)
    }catch(err){error(err)}
  }
  const states=new Map(events.filter(event=>event.node).map(event=>[event.node,event.state]))
  for(const result of results) if(!states.has(result.node)) states.set(result.node,result.state)
  const nodes=flow.nodes.map(item=>({
    id:item.id,type:'block',position:{x:item.x,y:item.y},selected:selected.includes(item.id),
    measured:measured.get(item.id),
    data:{block:item,state:states.get(item.id),invalid:issues.some(issue=>!issue.warning&&issue.node===item.id)},
    ariaLabel:labels[item.type],
  }))
  const edges=flow.edges.map(edge=>({
    id:`${edge.source}:${edge.port}:${edge.target}`,source:edge.source,target:edge.target,sourceHandle:edge.port,
    label:edge.port==='true'?'Sim':edge.port==='false'?'Não':undefined,
    labelStyle:{fill:'var(--muted)',fontSize:10},labelBgStyle:{fill:'var(--canvas)'},
    className:results.some(result=>result.node===edge.source&&result.port===edge.port)&&states.get(edge.target)!=='skipped'?'travelled':'',
  }))

  return <>
    <header className="top">
      <a className="brand" href="/"><span><WorkflowIcon size={21}/></span>FlowLab</a>
      <div className="project"><small>WORKFLOW</small><input aria-label="Nome do workflow" value={flow.name} onChange={event=>change({...flow,name:event.target.value})}/></div>
      <label className="picker"><span className="sr">Abrir workflow</span><select value="" onChange={event=>{const item=list.find(workflow=>workflow.id===event.target.value);if(item&&(!dirty.current||confirm('Descartar alterações deste workflow?')))open(item)}}><option value="">Abrir</option>{list.filter(item=>Boolean(item.archived)===showArchived&&`${item.name} ${item.description}`.toLocaleLowerCase().includes(workflowQuery.toLocaleLowerCase())).map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select><ChevronDown size={14}/></label>
      <div className="head-actions">
        <span className="save-state" role="status">{saved}</span>
        <button title="Salvar" aria-label="Salvar" disabled={!ready} onClick={()=>void save()}><Save size={16}/></button>
        <button className="primary" disabled={!ready||flow.archived||flow.nodes.some(item=>item.type==='webhook')} onClick={()=>void execute()}><Play size={16}/> Executar</button>
        <button disabled={!ready||flow.archived||flow.nodes.some(item=>item.type==='webhook')} onClick={()=>void execute(true)}>Depurar</button>
      </div>
    </header>
    <nav className="mobile" aria-label="Painéis">{[['library','Blocos'],['canvas','Canvas'],['inspect','Inspetor']].map(([key,title])=><button key={key} aria-pressed={pane===key} onClick={()=>setPane(key)}>{title}</button>)}</nav>
    <main className="workbench" data-pane={pane}>
      <aside className="library" aria-label="Biblioteca">
        <div className="panel-title"><strong>Biblioteca</strong><button title="Novo workflow" aria-label="Novo workflow" onClick={()=>{if(!dirty.current||confirm('Descartar alterações deste workflow?'))open(empty())}}><Plus size={17}/></button></div>
        <details className="workspace-options">
          <summary>Workflows</summary>
          <label className="search"><Search size={16}/><input placeholder="Buscar workflow" aria-label="Buscar workflow" value={workflowQuery} onChange={event=>setWorkflowQuery(event.target.value)}/></label>
          <label><input type="checkbox" checked={showArchived} onChange={event=>setShowArchived(event.target.checked)}/> Mostrar arquivados em Abrir</label>
          <button onClick={duplicateWorkflow}>Duplicar workflow</button>
          <button disabled={!flow.id||dirty.current} onClick={()=>void archiveWorkflow()}>{flow.archived?'Restaurar workflow':'Arquivar workflow'}</button>
        </details>
        <label className="search"><Search size={16}/><input placeholder="Buscar bloco" aria-label="Buscar bloco" value={query} onChange={event=>setQuery(event.target.value)}/></label>
        <div className="catalog">{(Object.keys(labels) as Kind[]).filter(type=>labels[type].toLowerCase().includes(query.toLowerCase())).map(type=>{
          const Icon=icons[type]
          return <button key={type} draggable onDragStart={event=>event.dataTransfer.setData('application/flowlab',type)} onClick={()=>add(type)}>
            <span className={`node-icon ${type}`}><Icon size={16}/></span>{labels[type]}<Plus className="add" size={13}/></button>
        })}</div>
        <details><summary>Modelos de workflow</summary>
          {templates.map(template=><div className="template-row" key={template.name}>
            <button className="template" title={template.description} onClick={()=>{if(dirty.current&&!confirm('Descartar alterações deste workflow?'))return;open(template.create());setInput(json(template.input))}}>{template.name}</button>
            <button aria-label={`Prévia de ${template.name}`} aria-pressed={previewTemplate===template.name} onClick={()=>setPreviewTemplate(previewTemplate===template.name?undefined:template.name)}><Braces size={14}/></button>
          </div>)}
          {templatePreview&&<section aria-label={`Prévia de ${templatePreview.name}`} className="template-preview">
            <p>{templatePreview.description}</p>
            <DataValue label="Entrada de exemplo" value={templatePreview.input}/>
            <DataValue label="Saída esperada" value={templatePreview.expected}/>
          </section>}
        </details>
      </aside>
      <section className="center" aria-label="Editor visual">
        <div className="toolbar">
          <strong>Editor</strong>
          <button title="Desfazer" aria-label="Desfazer" disabled={!past.length} onClick={undo}><Undo2 size={16}/></button>
          <button title="Refazer" aria-label="Refazer" disabled={!future.length} onClick={redo}><Redo2 size={16}/></button>
          <i/>
          <button title="Duplicar bloco" aria-label="Duplicar bloco" disabled={!active} onClick={()=>{if(!active)return;const item={...active,id:crypto.randomUUID(),x:active.x+24,y:active.y+90};change({...flow,nodes:[...flow.nodes,item]});setSelected([item.id])}}><Copy size={16}/></button>
          <button title="Excluir seleção" aria-label="Excluir seleção" disabled={!selected.length} onClick={remove}><Trash2 size={16}/></button>
          <div className="spacer"/>
          <button title="Importar" aria-label="Importar" onClick={()=>importFile.current?.click()}><Upload size={16}/></button>
          <input hidden ref={importFile} type="file" accept=".json,application/json" onChange={event=>{const file=event.target.files?.[0];if(file)void importFlow(file);event.target.value=''}}/>
          <button title="Exportar" aria-label="Exportar" onClick={exportFlow}><Download size={16}/></button>
        </div>
        <div className="canvas" onDragOver={event=>event.preventDefault()} onDrop={event=>{
          event.preventDefault();const type=event.dataTransfer.getData('application/flowlab') as Kind
          if(Object.hasOwn(labels,type)){const point=graph.screenToFlowPosition({x:event.clientX,y:event.clientY});add(type,point.x,point.y)}
        }}>
          <ReactFlow nodes={nodes} edges={edges} nodeTypes={nodeTypes} fitView snapToGrid snapGrid={[16,16]} minZoom={0.2}
            deleteKeyCode={null} isValidConnection={canConnect} onConnect={connect} onPaneClick={()=>setSelected([])}
            onNodesChange={changes=>{
              const current=revision.current
              const selectedNow=new Set(selected)
              const positions=new Map<string,{x:number;y:number}>()
              const dimensions=new Map<string,{width:number;height:number}>()
              for(const item of changes){
                if(item.type==='select'){if(item.selected)selectedNow.add(item.id);else selectedNow.delete(item.id)}
                if(item.type==='position'&&item.position)positions.set(item.id,item.position)
                if(item.type==='dimensions'&&item.dimensions)dimensions.set(item.id,item.dimensions)
              }
              if(dimensions.size){
                setMeasured(previous=>{
                  const next=new Map<string,{width:number;height:number}>()
                  let changed=false
                  for(const node of revision.current.nodes){
                    const before=previous.get(node.id)
                    const size=dimensions.get(node.id)??before
                    if(size)next.set(node.id,size)
                    if(size?.width!==before?.width||size?.height!==before?.height)changed=true
                  }
                  return changed||next.size!==previous.size?next:previous
                })
              }
              if(Array.from(changes).some(item=>item.type==='select'))setSelected([...selectedNow])
              if(positions.size){dirty.current=true;assign({...current,nodes:current.nodes.map(node=>({...node,...positions.get(node.id)}))})}
            }}
            onNodeDragStart={()=>{setPast(items=>[...items.slice(-39),revision.current]);setFuture([])}}
            onEdgesChange={changes=>{const removed=new Set(Array.from(changes).filter(change=>change.type==='remove').map(change=>change.id));if(removed.size)change({...flow,edges:flow.edges.filter(edge=>!removed.has(`${edge.source}:${edge.port}:${edge.target}`))})}}>
            <Background gap={24} size={1.3}/><Controls position="bottom-left" showInteractive={false}/>
            <MiniMap style={{width:136,height:91}} position="bottom-right" nodeColor="var(--accent)" pannable zoomable/>
          </ReactFlow>
          <span className="canvas-count">{flow.nodes.length} blocos · {flow.edges.length} conexões</span>
        </div>
        <section className="console" aria-label="Execuções">
          <div className="console-bar"><Activity size={16}/><button aria-pressed={tab==='console'} onClick={()=>setTab('console')}>Console</button><button aria-pressed={tab==='history'} onClick={()=>setTab('history')}>Histórico</button><button aria-pressed={tab==='revisions'} onClick={()=>setTab('revisions')}>Revisões</button><div className="spacer"/>{tab==='history'&&history.length>0&&<button onClick={()=>{if(confirm('Excluir o histórico concluído deste workflow?'))void request(`/workflows/${flow.id}/runs`,'DELETE').then(()=>{setHistoryPage(0);setHistoryRefresh(value=>value+1)}).catch(error)}}>Limpar histórico</button>}{streamFeedback&&<small role="status">{streamFeedback}</small>}{runState&&<span className="status">{status[runState]}</span>}
            {run?.debug&&isActive(runState)&&<>
              <button disabled={runState!=='paused'} onClick={()=>void request(`/runs/${run.id}/debug/step`,'POST').catch(error)}>Próximo bloco</button>
              <button disabled={runState!=='paused'} onClick={()=>void request(`/runs/${run.id}/debug/continue`,'POST').catch(error)}>Continuar</button>
              <button disabled={runState!=='running'} onClick={()=>void request(`/runs/${run.id}/debug/pause`,'POST').catch(error)}>Pausar</button>
            </>}
            {run&&isActive(runState)&&<button onClick={()=>void request(`/runs/${run.id}/cancel`,'POST').catch(error)}>Cancelar</button>}</div>
          <div className="console-body">
            {tab==='history'&&<div className="history-controls">
              <label>Estado<select value={historyState} onChange={event=>{setHistoryState(event.target.value);setHistoryPage(0)}}><option value="">Todos</option>{Object.entries(status).filter(([key])=>!['ready','skipped'].includes(key)).map(([key,label])=><option key={key} value={key}>{label}</option>)}</select></label>
              <label>Desde (UTC)<input type="date" value={historyFrom} onChange={event=>{setHistoryFrom(event.target.value);setHistoryPage(0)}}/></label>
              <label>Antes de (UTC)<input type="date" value={historyTo} onChange={event=>{setHistoryTo(event.target.value);setHistoryPage(0)}}/></label>
              <button disabled={historyPage===0} onClick={()=>setHistoryPage(page=>page-1)}>Anterior</button>
              <small>Página {historyPage+1}</small>
              <button disabled={history.length<10||historyPage>=9} onClick={()=>setHistoryPage(page=>page+1)}>Próxima</button>
            </div>}
            {tab==='console'&&run&&<dl className="run-metrics">
              <div><dt>Blocos iniciados</dt><dd>{completedBlocks.length}/{run.version.nodes.length}</dd></div>
              <div><dt>Ignorados</dt><dd>{skippedBlocks}</dd></div>
              <div><dt>Tempo de parede</dt><dd>{wallTime===undefined?'—':`${wallTime} ms`}</dd></div>
              <div><dt>Tempo dos blocos</dt><dd>{completedBlocks.length?`${blockTime.toFixed(2)} ms`:'—'}</dd></div>
              <div><dt>Fila</dt><dd>{queueTime===undefined?'—':`${queueTime} ms`}</dd></div>
            </dl>}
            {tab==='revisions'?<>
              {revisions.length?revisions.map(item=><button className="event" key={item.revision} onClick={()=>setPreviewRevision(item)}><small>rev. {item.revision}</small><span>{item.name}</span><small>{item.nodes.length} blocos</small></button>):<p>Sem revisões registradas.</p>}
              {previewRevision&&<pre>{json({name:previewRevision.name,description:previewRevision.description,nodes:previewRevision.nodes.map(node=>({id:node.id,type:node.type})),edges:previewRevision.edges})}</pre>}
            </>:tab==='history'?history.length?history.map(item=><button className="event" key={item.id} onClick={()=>inspect(item)}><time>{new Date(item.created).toLocaleString()}</time><span>{status[item.state]}</span><small>rev. {item.version.revision}{item.started&&item.finished?` · ${Date.parse(item.finished)-Date.parse(item.started)} ms`:null}</small></button>):<p>Sem execuções registradas.</p>:
              events.length?[...events].reverse().map(item=><button className="event" key={item.sequence} onClick={()=>item.node&&setSelected([item.node])}><time>{new Date(item.time).toLocaleTimeString()}</time><span>{item.node?labels[(run?.version.nodes.find(node=>node.id===item.node)?.type??'result') as Kind]:'Workflow'}</span><small>{status[item.state]}</small></button>):<p>{run?'Aguardando eventos…':'Execute o workflow para acompanhar os blocos.'}</p>}
          </div>
        </section>
      </section>
      <aside className="inspector" aria-label="Inspetor">
        <div className="panel-title"><strong>Inspetor</strong><Settings2 size={16}/></div>
        <div className="inspection">
          {message&&<div role="alert" className="notice">{message}<button onClick={()=>setMessage('')} aria-label="Dispensar aviso">×</button></div>}
          {active||snapshotBlock?<section>
            <h2>{labels[(active??snapshotBlock)!.type]}</h2>{active&&<><label>Configuração JSON<textarea value={config} onChange={event=>setConfig(event.target.value)} spellCheck={false}/></label>
            <button onClick={()=>{try{const value=JSON.parse(config);change({...flow,nodes:flow.nodes.map(node=>node.id===active.id?{...node,config:value}:node)})}catch(err){error(err)}}}>Aplicar configuração</button></>}
            {execution&&<div className="result">
              <h3>{status[execution.state]} · {(execution.duration/1e6).toFixed(2)} ms</h3>
              {execution.queueDelay!==undefined&&<p>Espera por vaga: {(execution.queueDelay/1e6).toFixed(2)} ms</p>}
              {execution.started&&!execution.started.startsWith('0001')&&<p><time dateTime={execution.started}>{new Date(execution.started).toLocaleTimeString()}</time></p>}
              {execution.error&&<p role="alert">{execution.error}</p>}
              {execution.log&&<pre>{execution.log}</pre>}
              <DataValue label="Saída" value={execution.output} open/>
              <DataValue label="Entrada" value={execution.input}/>
              <DataValue label="Configuração executada" value={snapshotBlock?.config}/>
            </div>}
          </section>:<section><h2>Entrada da execução</h2><label>JSON do gatilho<textarea value={input} onChange={event=>setInput(event.target.value)} spellCheck={false}/></label></section>}
          {issues.length>0&&<section><h3>Validação</h3>{issues.map((item,index)=><button className="issue" key={index} onClick={()=>item.node&&setSelected([item.node])}>{item.warning?'Aviso':'Erro'} · {item.message}</button>)}</section>}
          <details><summary>Blocos e conexões</summary>
            {flow.nodes.map(node=><button key={node.id} className="template" onClick={()=>setSelected([node.id])}>{labels[node.type]}</button>)}
            {flow.edges.map(edge=><div className="link-row" key={`${edge.source}/${edge.port}/${edge.target}`}><span>{labels[flow.nodes.find(node=>node.id===edge.source)?.type??'result']} → {labels[flow.nodes.find(node=>node.id===edge.target)?.type??'result']}</span><button aria-label="Remover conexão" onClick={()=>change({...flow,edges:flow.edges.filter(item=>item!==edge)})}>×</button></div>)}
            <label>Origem<select value={source} onChange={event=>{setSource(event.target.value);setPort(flow.nodes.find(node=>node.id===event.target.value)?.type==='condition'?'true':'out')}}><option value="">Selecionar</option>{flow.nodes.filter(node=>node.type!=='result').map(node=><option key={node.id} value={node.id}>{labels[node.type]}</option>)}</select></label>
            {flow.nodes.find(node=>node.id===source)?.type==='condition'&&<label>Saída<select value={port} onChange={event=>setPort(event.target.value)}><option value="true">Verdadeiro</option><option value="false">Falso</option></select></label>}
            <label>Destino<select value={target} onChange={event=>setTarget(event.target.value)}><option value="">Selecionar</option>{flow.nodes.filter(node=>!trigger(node.type)).map(node=><option key={node.id} value={node.id}>{labels[node.type]}</option>)}</select></label>
            <button disabled={!source||!target} onClick={()=>connect({source,target,sourceHandle:port,targetHandle:null})}>Conectar</button>
          </details>
          <details><summary>Preferências e workflow</summary>
            <label>Tema<select value={theme} onChange={event=>setTheme(event.target.value)}><option value="auto">Automático</option><option value="light">Claro</option><option value="dark">Escuro</option></select></label>
            <label>Descrição<textarea value={flow.description} onChange={event=>change({...flow,description:event.target.value})}/></label>

            {flow.id&&<button onClick={()=>{if(confirm('Excluir este workflow?'))void request(`/workflows/${flow.id}`,'DELETE').then(()=>{setList(items=>items.filter(item=>item.id!==flow.id));open(empty())}).catch(error)}}>Excluir workflow</button>}
          </details>
          {flow.id&&flow.nodes.some(node=>node.type==='webhook')&&<details><summary>Webhook local</summary><button onClick={()=>void request<{path:string;token:string}>(`/workflows/${flow.id}/webhook`,'POST').then(setHook).catch(error)}>{hook?'Girar token':'Ativar / girar token'}</button><button onClick={()=>void request(`/workflows/${flow.id}/webhook`,'DELETE').then(()=>setHook(undefined)).catch(error)}>Desativar</button>{hook&&<pre>{hook.path}{'\n'}X-FlowLab-Token: {hook.token}</pre>}</details>}
        </div>
      </aside>
    </main>
    <footer><span><i/> Ambiente local</span><span>FlowLab V2</span></footer>
  </>
}

createRoot(document.getElementById('root')!).render(<StrictMode><ReactFlowProvider><App/></ReactFlowProvider></StrictMode>)
