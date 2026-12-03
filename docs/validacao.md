# Validação local do FlowLab v0.1.0

## Ambiente

CachyOS Linux amd64, Go 1.27.4, GCC 16, Node 26.13.1, npm 12.2.3, Chromium 158.0.8127.107 e govulncheck 1.10.0. O scanner foi executado pelo caminho absoluto em `~/go/bin`.

## Resultados

- Go: testes, detector de corridas, vet e integridade dos módulos passaram. Os casos cobrem validação de grafos, ramos, junção, timeout, cancelamento, fila cheia, encerramento, revisão, reinício, replay de SSE e controles básicos da API.
- Frontend: instalação com lockfile, TypeScript, testes de eventos/modelos e build passaram. O Chromium passou nos cinco testes, que incluem as quatro capturas e exercícios de teclado, mouse, ciclo, importação/exportação, tema e execução.
- `govulncheck ./...` e `npm audit --audit-level=high` retornaram zero vulnerabilidades.
- O teste local de backup produziu uma cópia SQLite. Com o servidor ocioso, a amostra de RSS foi 17.876 KiB (cerca de 17,5 MiB).
- HTML, CSS e JavaScript iniciais totalizaram 169,04 kB em gzip, conforme o relatório do Vite. O Vite emitiu avisos de diretivas de módulos das dependências.
- Após 500 execuções do grafo de triagem sob o detector de corridas, o processo de teste manteve duas goroutines. O heap em uso após GC foi de 958.464 para 1.163.264 bytes.

## Benchmark do motor

Amostra de aproximadamente 100 ms por caso em um AMD Ryzen 7 5700G. Grafos lineares com blocos locais e sem SQLite, SSE ou I/O externo.

| Nós | Tempo por execução | Bytes alocados por execução |
| --- | ---: | ---: |
| 4 | 35,2 µs | 9.677 |
| 30 | 282 µs | 73.824 |
| 100 | 1,08 ms | 235.332 |

## Limites da validação

A análise de 100 nós mediu o motor Go, sem medir a fluidez do editor nesse tamanho. A inspeção visual e os testes de teclado não constituem auditoria completa WCAG. A CI está configurada para rodar quando o repositório for publicado. O HTTP opera em modo simulado e os webhooks precisam ser reativados após reiniciar. O salvamento automático persiste grafos válidos. Rascunhos inválidos ficam na sessão do editor.
