# Estado da implementação · FlowLab V2

Branch local `feature/flowlab-v2`, iniciada na baseline V1 `1e3eee318b25f9f168c89fac89634232fac47c13`. A árvore inicial estava limpa.

| Área | Resultado |
| --- | --- |
| Onda 1 | Baseline, arquitetura e investigação FL-01 documentadas. Replay, snapshot, EOF e liberação validados via TCP. |
| Onda 2 | Revisões, concorrência otimista, busca, duplicação, arquivamento e validação no backend. Builder V1 preservado. |
| Onda 3 | Estados terminais protegidos, cancelamento arbitrado no scheduler, DAG de 200 blocos e 500 arestas e orçamento agregado de dados. Doze contratos preservados. |
| Onda 4 | Debug cooperativo, inspeção em JSON/texto, reconexão SSE e consulta paginada de histórico por workflow, estado e datas. |
| Onda 5 | Templates originais preservados, prévias, cenário de conferência, métricas de execução, webhooks persistentes e migração. |
| Onda 6 | Relatórios, benchmarks comparativos, capturas do Chromium, backup e restauração. CI fixada por SHA. |

Os arquivos de implementação ficam em `internal/api`, `internal/domain`, `internal/graph`, `internal/engine`, `internal/scheduler`, `internal/storage` e `frontend/src`. Os testes Go ficam ao lado de cada módulo. Os cenários Chromium ficam em `frontend/tests/workshop.spec.ts`. A CI foi alterada em `.github/workflows/ci.yml`. As capturas ficam em `docs/screenshots`.

## Evidências

- `go test ./...`, `go test -race ./...`, `go vet ./...` e `go mod verify` passaram nas rodadas locais.
- `govulncheck ./...` e `npm audit --audit-level=high` retornaram zero vulnerabilidades.
- Typecheck, teste frontend e build passaram com o lockfile existente. O Chromium validou oito cenários, incluindo o fluxo integrado e 200 blocos.
- `scripts/verify_recovery.py` validou a migração com um banco gerado pelo binário V1, a recuperação de uma execução interrompida, o backup e a abertura isolada.
- [FL-01](FL-01.md), [motor](motor.md), [contratos](blocos.md), [segurança](../SECURITY.md) e [benchmarks](benchmarks.md).

## Riscos residuais e backlog V3

- Instrumentar o canvas. O Chromium importou, renderizou, enquadrou e salvou 200 blocos. FPS e latência de interação permanecem sem medição contínua.
- Versionar o cursor do histórico para navegação estável em face de inserções paralelas. A V2 usa páginas por deslocamento.
- Expandir paginação de workflows além da lista de 100 registros da V1 e oferecer busca indexada.
- Melhorar o feedback de erros e de lotação, consolidar métricas de instância na interface e medir volumes com a serialização persistida.
- Criar políticas de retenção por idade e tamanho físico, com compactação explícita do SQLite.
- Fazer auditoria WCAG 2.2 AA formal e validar CI remota na primeira execução autorizada.

Próximo passo: colher a primeira execução da CI remota quando a publicação for autorizada. Versão sugerida `0.2.0`. Repositório `flowlab` com a descrição “Estúdio local para criar, validar, executar e depurar workflows JSON em um canvas visual”. Commit sugerido `feat: evolve FlowLab into Workflow Intelligence Studio`.

## FL-02 · Enquadramento após selecionar a Junção

A falha foi reproduzida em CachyOS com Chromium 158 e capturas habilitadas. A suíte anterior à correção terminou em 7/8. O `error-context.md` mostrou a Junção selecionada, com saída correta no inspetor e razão de interseção zero. O trace confirmou que a posição da Junção no grafo continuou em (832, 0), enquanto a transformação do canvas permaneceu em `translate(225px, 140px) scale(2)` após o clique. Nessa transformação, a borda esquerda da Junção fica a 1.889 px da origem do canvas de 778 px de largura. A seleção e o resultado da execução estavam corretos. O viewport conservou a transformação do enquadramento anterior.

Era um defeito da interface. Atualizações do editor, como execução e seleção, recriavam os objetos dos nós controlados sem reenviar `measured`. O React Flow 13.0.3 invalidava as medidas e ocultava o nó até medir de novo. O editor descartava as mudanças `dimensions` de `onNodesChange`. Assim, o Fit View enfileirado podia encontrar medidas incompletas, deixar a transformação anterior aplicada e manter a Junção fora do recorte normal do canvas. O trace aponta para a transformação e a medição dos nós, com a posição persistida do bloco intacta.

A interface agora devolve ao React Flow as dimensões medidas por nó, guardadas apenas no estado visual e reiniciadas ao abrir outro fluxo. O mesmo controle Fit View e a asserção `toBeInViewport` continuam em uso, com o fluxo de captura e os timeouts originais. A alteração se limita ao editor e não modifica o esquema dos workflows. Referências do React Flow. [Inicialização dos nós](https://reactflow.dev/api-reference/hooks/use-nodes-initialized) · [API de viewport](https://reactflow.dev/api-reference/types/react-flow-instance)

Validação local do FL-02 em CachyOS com Chromium 158.0.8127.107. `npm --prefix frontend run check`, `npm --prefix frontend test`, `npm --prefix frontend run build` e `npm --prefix frontend audit` passaram. O audit reportou zero vulnerabilidades. Cinco rodadas consecutivas de `env CHROMIUM=/usr/bin/chromium FLOWLAB_SCREENSHOTS=1 ./scripts/e2e.sh` terminaram em 8/8 cada. As cinco capturas do cenário foram geradas em 1280 × 720, e a captura final foi conferida visualmente com a Junção selecionada e enquadrada. A evidência cobre o Chromium local nas configurações da suíte. [Captura final](screenshots/studio-execution.png)
