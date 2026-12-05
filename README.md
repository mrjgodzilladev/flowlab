# FlowLab · Workflow Intelligence Studio

Oficina local para criar, executar e depurar automações JSON. Monte um fluxo no canvas, forneça a entrada do gatilho e acompanhe cada bloco pelo console e pelo inspetor.

## CachyOS

Requisitos de desenvolvimento: Go 1.27.4, Node 26.13.1 com npm e Git. O detector de corridas precisa de CGO e GCC. O Chromium é necessário para os testes no navegador.

```bash
go version
gcc --version
node --version
npm --version
chromium --version
git --version
go env GOBIN GOPATH
```

Para instalar ferramentas do sistema, use o gerenciador do CachyOS. O comando `sudo pacman -Syu --needed go base-devel nodejs npm chromium git` também atualiza o sistema. Instale o scanner Go com `go install golang.org/x/vuln/cmd/govulncheck@latest` e rode o executável pelo diretório indicado por `go env GOBIN` ou por `$(go env GOPATH)/bin` se `GOBIN` estiver vazio. No Fish, `fish_add_path ~/go/bin` inclui o caminho padrão.

## Instalação Linux

O ZIP Linux amd64 contém o binário e o frontend compilado. Valide o arquivo e execute a partir do diretório extraído.

```bash
sha256sum -c flowlab-v0.2.0-linux-amd64.sha256
unzip flowlab-v0.2.0-linux-amd64.zip
cd flowlab-v0.2.0
./bin/flowlab
```

## Compilar e executar

```bash
./scripts/build.sh
./bin/flowlab
```

Abra `http://127.0.0.1:8077`. O frontend compilado é servido pelo Go na mesma origem. Mantenha `bin/flowlab` e `frontend/dist` juntos ou indique onde o frontend foi instalado usando `-frontend`.

A aplicação abre a triagem de pedidos quando o banco está vazio. Execute com `{"approved":true}` e depois com `{"approved":false}`. Clique num evento de bloco para inspecionar os dados. Em **Blocos e conexões**, selecione origem, porta e destino para criar conexões usando o teclado. Use Ctrl+S para salvar e Ctrl+Z ou Ctrl+Shift+Z para desfazer ou refazer fora dos campos de edição.

## Workspace e debug

No painel Workflows, busque por nome ou descrição, duplique ou arquive um fluxo salvo. O menu Abrir alterna entre ativos e arquivados. As abas Revisões e Histórico consultam versões salvas e execuções com filtros. O JSON de intercâmbio tem schema 1 e é validado pelo servidor.

Clique em Depurar para iniciar uma execução pausada antes do primeiro bloco elegível. Próximo bloco executa um passo. Continuar retoma o fluxo e Pausar solicita uma pausa no próximo ponto seguro. O inspetor mostra prévias em JSON ou texto.

## Webhook

Selecione o modelo de normalização, salve o workflow e ative **Webhook local** no inspetor. Use os valores exibidos ali como `FLOWLAB_WEBHOOK_PATH` e `FLOWLAB_WEBHOOK_TOKEN`.

```bash
curl --fail-with-body "http://127.0.0.1:8077${FLOWLAB_WEBHOOK_PATH}" \
  -H "X-FlowLab-Token: ${FLOWLAB_WEBHOOK_TOKEN}" \
  -H 'Content-Type: application/json' \
  --data '{"event":{"id":"E-01","action":"created"}}'
```

O servidor aceita o evento com HTTP 202 e um ID de execução. Reativar o webhook gira seu token e associa o endpoint à revisão salva naquele momento. O token aparece na ativação. A configuração e o hash do token persistem após reiniciar. Arquivar, desativar ou excluir revoga o token.

## Dados e backup

O banco padrão é `flowlab.db`. Use `-data` para trocar o caminho e `-retention` para configurar de 1 a 100 execuções terminadas no histórico global. Use `-workers`, `-parallel`, `-queue` e `-timeout` para reduzir os limites do agendador. Para gerar uma cópia consistente, encerre a aplicação e execute:

```bash
./bin/flowlab -data flowlab.db -backup flowlab-backup.db
```

Para abrir a cópia, use `./bin/flowlab -data flowlab-backup.db`. Trate o banco e os backups como dados privados, pois incluem entradas e saídas da execução.

## Testes

```bash
go test ./...
go test -race ./...
go vet ./...
go mod verify
govulncheck ./...
go test -run '^$' -bench BenchmarkEngine ./internal/engine
npm --prefix frontend ci
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend audit --audit-level=high
CHROMIUM=/usr/bin/chromium ./scripts/e2e.sh
```

Consulte o [motor](docs/motor.md), os [contratos de blocos](docs/blocos.md), o [relatório FL-01](docs/FL-01.md) e o [modelo de ameaças](SECURITY.md).

## Capturas

![Editor FlowLab em desktop com o workflow de triagem de pedidos](docs/screenshots/1440x900.png)

[Desktop 1920×1080](docs/screenshots/1920x1080.png) · [Tablet 768×1024](docs/screenshots/768x1024.png) · [Celular 375×812](docs/screenshots/375x812.png)
