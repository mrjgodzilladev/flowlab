import {useState} from 'react'

const MAX_PREVIEW = 8192
const MAX_ITEMS = 40
const MAX_DEPTH = 8

function preview(value: unknown, budget: {remaining: number; truncated: boolean}, depth = 0): unknown {
  if (budget.remaining <= 0 || depth > MAX_DEPTH) {
    budget.truncated = true
    return '…'
  }
  budget.remaining -= 6
  if (typeof value === 'string') {
    const allowed = Math.min(2048, Math.max(0, budget.remaining))
    budget.remaining -= Math.min(allowed, value.length)
    if (value.length <= allowed) return value
    budget.truncated = true
    return value.slice(0, allowed) + '…'
  }
  if (Array.isArray(value)) {
    if (value.length > MAX_ITEMS) budget.truncated = true
    return value.slice(0, MAX_ITEMS).map(item=>preview(item,budget,depth+1))
  }
  if (value && typeof value === 'object') {
    const entries = Object.entries(value)
    if (entries.length > MAX_ITEMS) budget.truncated = true
    return Object.fromEntries(entries.slice(0, MAX_ITEMS).map(([key,item])=>{
      const allowed = Math.min(128, Math.max(0,budget.remaining))
      budget.remaining -= Math.min(allowed,key.length)
      if (key.length > allowed) budget.truncated = true
      return [key.slice(0,allowed),preview(item,budget,depth+1)]
    }))
  }
  return value
}

export function DataValue({label,value,open=false}: {label:string;value:unknown;open?:boolean}) {
  const [plain,setPlain]=useState(false)
  const raw=JSON.stringify(value)
  const size=raw===undefined?undefined:new TextEncoder().encode(raw).byteLength
  const type=value===null?'null':Array.isArray(value)?'array':typeof value
  const budget={remaining:MAX_PREVIEW,truncated:false}
  const bounded=preview(value,budget)
  const text=plain&&typeof bounded==='string'?bounded:JSON.stringify(bounded,null,plain?0:2)
  const clipped=(text?.length??0)>MAX_PREVIEW
  return <details open={open}>
    <summary>{label}</summary>
    {size!==undefined&&<div className="data-meta">
      <small>{type} · {size.toLocaleString('pt-BR')} bytes JSON</small>
      <button aria-pressed={plain} onClick={()=>setPlain(!plain)}>{plain?'Ver JSON':'Ver texto'}</button>
    </div>}
    {(budget.truncated||clipped)&&<small>Prévia truncada</small>}
    <pre>{text?.slice(0,MAX_PREVIEW)??'—'}</pre>
  </details>
}
