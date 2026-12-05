import {block, empty} from './model.ts'
import type {Kind, Workflow} from './model.ts'

function template(name:string, description:string, input:unknown, expected:unknown, kinds:Kind[], links:[number,number,string?][], configs:Record<number,unknown>={}, positions?:[number,number][]) {
  return {name,description,input,expected, create():Workflow {
    const flow=empty(name)
    flow.description=description
    flow.nodes=kinds.map((kind,index)=>{
      const position = positions?.[index] ?? (kinds[3] === 'join' ? [[0,0],[1,-1],[1,1],[2,0],[3,0]][index] : kinds[1] === 'condition' ? [[0,0],[1,0],[2,-1],[2,1],[3,1]][index] : [index,0])
      const node=block(kind,position[0]*208,position[1]*106)
      if(index in configs) node.config=configs[index]
      return node
    })
    flow.edges=links.map(([source,target,port='out'])=>({source:flow.nodes[source].id,target:flow.nodes[target].id,port}))
    return flow
  }}
}

export const templates = [
  template('Triagem de pedidos','Encaminha cada pedido conforme a aprovação.',{approved:true,order:'A-042'},{approved:true,order:'A-042'},
    ['manual','condition','result','log','result'],[[0,1],[1,2,'true'],[1,3,'false'],[3,4]],{}),
  template('Validação de formulário','Confere os tipos de email e nome. Remova email para reproduzir uma falha.',{email:'ana@example.test',name:'Ana'},{email:'ana@example.test',name:'Ana'},
    ['manual','validate','result'],[[0,1],[1,2]],{1:{required:{email:'string',name:'string'}}}),
  template('Normalização de webhook','Extrai campos de um evento HTTP local autenticado.',{event:{id:'E-01',action:'created'}},{id:'E-01',type:'created'},
    ['webhook','transform','result'],[[0,1],[1,2]],{1:{fields:{id:'event.id',type:'event.action'}}}),
  template('Catálogo ativo','Filtra os itens ativos e renomeia o identificador.',[{id:'P-01',active:true},{id:'P-02',active:false}],[{sku:'P-01'}],
    ['manual','filter','result'],[[0,1],[1,2]],{1:{predicate:{path:'active',op:'eq',value:true},fields:{sku:'id'}}}),
  template('Processamento paralelo','Combina uma constante e uma resposta HTTP simulada em uma junção.',{},[{source:'local'},{status:200}],
    ['manual','constant','http','join','result'],[[0,1],[0,2],[1,3],[2,3],[3,4]],{1:{value:{source:'local'}}}),
  template('Conferência de pedidos','Valida, seleciona um caminho e consolida o resultado.',
    {approved:true,order:'A-042'},[{id:'A-042'}],
    ['manual','validate','condition','transform','constant','join','result'],
    [[0,1],[1,2],[2,3,'true'],[2,4,'false'],[3,5],[4,5],[5,6]],
    {1:{required:{approved:'boolean',order:'string'}},3:{fields:{id:'order'}},4:{value:{status:'review'}}},
    [[0,0],[1,0],[2,0],[3,-1],[3,1],[4,0],[5,0]]),
]
