# Contratos de blocos

Os doze identificadores da V1 continuam no contrato 1. Todo bloco recebe JSON. O DAG usa a porta out, com as exceções abaixo. Uma configuração aceita até 32 KiB. Entrada e saída aceitam até 256 KiB, 10.000 valores e profundidade 32. timeoutMs opcional aceita 1–60.000 ms. Os blocos computacionais fazem trabalho síncrono limitado e seu resultado é descartado se o contexto expirar. Espera observa cancelamento durante o temporizador.

| ID | Configuração | Entrada → saída | Erro específico e exemplo fictício |
| --- | --- | --- | --- |
| manual | Objeto vazio | JSON do editor → mesmo JSON | JSON inválido é rejeitado antes de executar. Exemplo `{"order":"A-042"}`. |
| webhook | Objeto vazio. Token administrado pela API | JSON do webhook local → mesmo JSON | Token ausente ou incorreto, payload inválido ou fila cheia. Exemplo `{"event":{"id":"E-01"}}`. |
| constant | value | JSON → value | value inválido ou ausente. Exemplo `{"value":{"source":"local"}}`. |
| transform | fields, mapa de chaves de saída para caminhos | JSON → objeto, omite caminhos ausentes | Configuração ou resultado inválido. Exemplo `{"fields":{"id":"event.id"}}`. |
| condition | predicate | Mesmo JSON pela porta true ou false | Predicado inválido. Exemplo `{"predicate":{"path":"approved","op":"eq","value":true}}`. |
| filter | predicate, fields opcional | Array → array filtrado e opcionalmente projetado | Entrada fora de array. Exemplo `{"predicate":{"path":"active","op":"eq","value":true}}`. |
| validate | required, mapa de caminhos para tipos | JSON → mesmo JSON | Campo ausente ou tipo incorreto. Exemplo `{"required":{"order":"string"}}`. |
| join | Objeto vazio | Saídas elegíveis → array na ordem das arestas | Agregado grande demais. Exemplo `[{"id":"A"},{"id":"B"}]`. |
| wait | milliseconds, de 0 a 30.000 | JSON → mesmo JSON após o prazo | Cancelamento ou expiração. Exemplo `{"milliseconds":250}`. |
| http | value | JSON → resposta simulada | value inválido ou ausente. Exemplo `{"value":{"status":200}}`. |
| log | message, até 512 bytes | JSON → mesmo JSON e mensagem sem controles ASCII | Limite da mensagem ou do JSON. Exemplo `{"message":"Pedido conferido"}`. |
| result | Objeto vazio | JSON → mesmo JSON no inspetor, sem conexão de saída | Limites globais de JSON. Exemplo `{"status":"validado"}`. |

O predicado aceita exists, eq, ne, gt e lt. Caminhos com pontos percorrem propriedades de objetos. Um caminho vazio seleciona o valor inteiro. O tipo de validate pode ser null, string, number, boolean, object ou array. Comparações numéricas em Go usam números racionais de até 128 caracteres e expoentes de −1000 a 1000. A edição no navegador usa a precisão numérica de JavaScript.
