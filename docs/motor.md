# Motor e dados

A API recebe um workflow de esquema 1 com até 100 nós, 200 conexões e exatamente um gatilho. O compilador ordena o DAG e sinaliza problemas com os IDs dos blocos. Nós inalcançáveis geram avisos e são ignorados em execução. Cada entrada tem uma única ligação, salvo a junção. As saídas aceitam JSON e a condição tem portas `true` e `false`.

O servidor guarda uma cópia da revisão no momento de enfileirar a execução. O agendador atende até duas execuções simultâneas, com 20 lugares na fila e até quatro blocos ativos por execução. O timeout de 60 segundos começa quando uma execução sai da fila. Qualquer bloco aceita `timeoutMs` entre 1 e 60.000. Uma execução cancelada ou expirada não inicia novos blocos. Uma falha bloqueia descendentes e permite que ramos independentes terminem.

A junção aguarda todas as dependências e devolve um array de saídas selecionadas na ordem das conexões. Ignora ramos não selecionados e é ignorada se todas as entradas forem ignoradas ou se uma dependência direta tiver falhado, expirado ou sido cancelada. Uma saída maior que o limite agregado de 256 KiB gera falha. O estado, a entrada, a saída, a configuração da revisão e o tempo de processamento podem ser inspecionados depois da execução.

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

SQLite mantém a revisão mais recente de cada workflow e os snapshots de execuções retidas. Uma conexão de banco serializa escritas. As transações aglutinam cada evento e a atualização de estado correspondente. SSE fornece IDs monotônicos e retoma pelo cabeçalho `Last-Event-ID`. Valores de entrada e saída são lidos pelo endpoint autenticado de inspeção.

Ao iniciar, o serviço marca execuções pendentes ou em andamento como interrompidas. O MVP não oferece garantia de execução exatamente uma vez. O histórico retido preserva os dados do workflow mesmo quando o workflow é removido.

## Modelos e cenários

- **Triagem de pedidos** recebe `{"approved":true,"order":"A-042"}` e devolve o pedido na saída verdadeira. Com `approved:false`, o log e a saída falsa executam, e a saída verdadeira aparece como ignorada.
- **Validação de formulário** recebe `{"email":"ana@example.test","name":"Ana"}` e preserva o objeto. Ao omitir `email`, o bloco de validação falha e o resultado é ignorado.
- **Normalização de webhook** recebe `{"event":{"id":"E-01","action":"created"}}` e devolve `{"id":"E-01","type":"created"}`.
- **Catálogo ativo** recebe `[{"id":"P-01","active":true},{"id":"P-02","active":false}]` e devolve `[{"sku":"P-01"}]`.
- **Processamento paralelo** recebe `{}` e devolve `[{"source":"local"},{"status":200}]` após a junção.
