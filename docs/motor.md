# Motor e dados

A API recebe um workflow de esquema 1 com até 200 nós, 500 conexões e exatamente um gatilho. O compilador ordena o DAG e sinaliza problemas com os IDs dos blocos. Nós inalcançáveis geram avisos e são ignorados em execução. Cada entrada tem uma única ligação, salvo a junção. As saídas aceitam JSON e a condição tem portas `true` e `false`.

O servidor guarda uma cópia da revisão no momento de enfileirar a execução. O agendador atende até duas execuções simultâneas, com 20 lugares na fila e até quatro blocos ativos por execução. O timeout de 60 segundos começa quando uma execução sai da fila. Qualquer bloco aceita `timeoutMs` entre 1 e 60.000. Uma execução cancelada ou expirada não inicia novos blocos. Uma falha bloqueia descendentes e permite que ramos independentes terminem.

A junção aguarda todas as dependências e devolve um array de saídas selecionadas na ordem das conexões. Ignora ramos não selecionados e é ignorada se todas as entradas forem ignoradas ou se uma dependência direta tiver falhado, expirado ou sido cancelada. Uma entrada agregada ou saída acima de 256 KiB gera falha. A soma de entradas e saídas retidas por execução tem orçamento de 8 MiB. O estado, a entrada, a saída, a configuração da revisão e o tempo de processamento podem ser inspecionados depois da execução.

## Blocos

| Bloco | Configuração e comportamento |
| --- | --- |
| Gatilho manual | Passa o JSON enviado pelo editor. |
| Webhook | Passa o JSON de um endpoint local autenticado. |
| Constante JSON | Entrega `value`. |
| Transformação | `fields` mapeia chaves de saída para caminhos na entrada. Omite campos ausentes. |
| Condição | Encaminha a entrada para a saída indicada por `predicate`. |
| Filtro | Aplica `predicate` a cada item de um array e mantém os itens que passam. Se `fields` estiver presente, projeta cada item com a mesma regra de Transformação. |
| Validação | `required` mapeia caminhos para `null`, `string`, `number`, `boolean`, `object` ou `array`. |
| Junção | Agrega saídas na ordem das conexões. |
| Espera | Aguarda `milliseconds`, de 0 a 30.000, e passa a entrada. |
| HTTP | Entrega a resposta simulada definida em `value`. |
| Log | Passa a entrada e registra a mensagem de configuração, limitada a 512 bytes e sem caracteres de controle ASCII. |
| Resultado | Disponibiliza a entrada como saída no inspetor. |

Um predicado recebe `path`, `op` e `value`. Os operadores são `exists`, `eq`, `ne`, `gt` e `lt`. O caminho vazio representa o valor inteiro. Pontos percorrem propriedades de objetos. Um campo ausente é distinto de `null`, `false`, zero e string vazia. A ordenação é numérica, sem coerção de strings. Números JSON são preservados no Go e a comparação racional aceita até 128 caracteres por número e expoentes entre −1000 e 1000. A edição e a visualização no navegador seguem a precisão de JavaScript. O JSON tem profundidade máxima de 32, até 10.000 valores e 256 KiB por payload.

## Persistência e eventos

SQLite mantém revisões recentes e snapshots independentes nas execuções retidas. Uma conexão de banco serializa escritas. As transações aglutinam cada evento e a atualização de estado correspondente. SSE fornece IDs monotônicos e retoma pelo cabeçalho `Last-Event-ID`. Valores de entrada e saída são lidos pelo endpoint autenticado de inspeção.

Ao iniciar, o serviço marca execuções pendentes, em andamento ou pausadas como interrompidas. O transporte SSE permite replay. O consumidor deduplica por ID. O histórico retido preserva os dados do workflow mesmo quando o workflow é removido.

## Modelos e cenários

- **Triagem de pedidos** recebe `{"approved":true,"order":"A-042"}` e devolve o pedido na saída verdadeira. Com `approved:false`, o log e a saída falsa executam, e a saída verdadeira aparece como ignorada.
- **Validação de formulário** recebe `{"email":"ana@example.test","name":"Ana"}` e preserva o objeto. Ao omitir `email`, o bloco de validação falha e o resultado é ignorado.
- **Normalização de webhook** recebe `{"event":{"id":"E-01","action":"created"}}` e devolve `{"id":"E-01","type":"created"}`.
- **Catálogo ativo** recebe `[{"id":"P-01","active":true},{"id":"P-02","active":false}]` e devolve `[{"sku":"P-01"}]`.
- **Processamento paralelo** recebe `{}` e devolve `[{"source":"local"},{"status":200}]` após a junção.

## Controle de execução V2

As transições persistidas são pending → running, running ↔ paused e qualquer estado ativo → completed, failed, cancelled, expired ou interrupted. A transação SQLite registra o evento global junto ao novo estado e rejeita transições saindo de um estado terminal. O scheduler arbitra o cancelamento e a finalização sob o mesmo mutex. O timeout global começa ao obter um worker.

O scheduler é proprietário do canal da fila, dos workers e dos contextos por execução. Close impede novas inscrições, cancela os contextos, fecha a fila e espera os workers. O coordenador do motor cria e drena um canal de resultados com capacidade igual ao limite de blocos em voo. Cada goroutine de bloco entrega um resultado e termina. O motor libera o canal com o fim da execução. A sessão de debug pertence ao worker, ocupa uma vaga e só pausa entre blocos. A instância admite uma sessão, que expira após 20 segundos sem comando em uma pausa, limitada também pelo timeout global. A pausa não mantém transação SQLite.

A migração 2 recupera a revisão atual e revisões ainda disponíveis nos snapshots da V1. Novas revisões são gravadas na mesma transação da atualização otimista. O workspace mostra as 30 revisões mais recentes. O histórico retém snapshots independentes. Arquivar impede novas execuções manuais e revoga o webhook. Excluir remove a definição, revisões e webhook, preservando o histórico retido da execução.
