import {test} from 'node:test'
import {deepEqual,equal} from 'node:assert/strict'
import {appendEvent} from '../src/model.ts'
import {templates} from '../src/templates.ts'

test('events are ordered and deduplicated after reconnecting',()=>{
  const event={run:'run',node:'node',state:'running',time:'2026-12-01T00:00:00Z'}
  const later={...event,sequence:3}
  const earlier={...event,sequence:1}
  const ordered=appendEvent(appendEvent([],later),earlier)
  deepEqual(ordered,[earlier,later])
  equal(appendEvent(ordered,later),ordered)
})

test('templates generate isolated drafts with valid references',()=>{
  deepEqual(templates.map(template=>template.name),[
    'Triagem de pedidos','Validação de formulário','Normalização de webhook',
    'Catálogo ativo','Processamento paralelo','Conferência de pedidos',
  ])
  for(const template of templates){
    const first=template.create()
    const second=template.create()
    const ids=new Set(first.nodes.map(node=>node.id))
    equal(second.nodes.some(node=>ids.has(node.id)),false)
    equal(first.edges.every(edge=>ids.has(edge.source)&&ids.has(edge.target)),true)
    equal(first.nodes.filter(node=>['manual','webhook'].includes(node.type)).length,1)
  }
})
