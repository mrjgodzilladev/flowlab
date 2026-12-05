# Benchmarks V1 e V2

CachyOS Linux amd64, AMD Ryzen 7 5700G, Go 1.27.4, Node 26.13.1 e Vite 8.4.1. V1 é o commit `1e3eee318b25f9f168c89fac89634232fac47c13`. Os binários foram construídos com `-buildvcs=false -trimpath` e serviram seus respectivos frontends compilados. Cada processo usou um banco temporário novo.

| Medida | V1 | V2 |
| --- | ---: | ---: |
| Binário | 17.607.076 bytes | 17.660.200 bytes |
| JS e CSS iniciais gzip, relatório Vite | 168,74 kB | 171,28 kB |
| RSS ocioso | 16.064 KiB | 16.072 KiB |
| PSS ocioso | 13.999 KiB | 14.007 KiB |
| RSS após a carga | 26.148 KiB | 26.108 KiB |
| PSS após a carga | 24.083 KiB | 24.043 KiB |
| SQLite após a carga | 716.800 bytes | 3.076.096 bytes |
| WAL após a carga | 4.148.872 bytes | 4.148.872 bytes |
| CPU acumulada até a última amostra | 20 ticks | 72 ticks |

As colunas após carga incluem 20 execuções medidas na V1 e 30 na V2, além do par de execuções concorrentes. A V2 executou o grafo de 200 nós. O custo agregado de CPU, RSS, SQLite e WAL nessa amostra descreve cargas distintas. Cada tick equivale a 10 ms de CPU no host. As amostras de memória são do backend e incluem as páginas contabilizadas por smaps_rollup.

| Grafo | Validação V1 p50/p95 | Validação V2 p50/p95 | Evento terminal V1 p50/p95 | Evento terminal V2 p50/p95 |
| --- | ---: | ---: | ---: | ---: |
| 10 | 0,37 / 0,73 ms | 0,32 / 0,50 ms | 302,46 / 303,01 ms | 302,51 / 304,77 ms |
| 50 | 0,51 / 0,59 ms | 0,55 / 0,79 ms | 304,27 / 305,29 ms | 304,03 / 307,21 ms |
| 200 | 0,77 / 1,03 ms, rejeitado | 1,13 / 1,97 ms | — | 309,77 / 312,82 ms |

São dez amostras por tamanho. A latência terminal inclui HTTP, fila, banco e polling SSE de 300 ms. O benchmark Go da V2, que mede apenas o motor, registrou 81,8 µs, 449 µs e 2,74 ms por execução nos tamanhos 10, 50 e 200. Na V2, a sonda concorrente observou duas execuções e dois assinantes ativos com 15 goroutines. Antes e depois, havia zero assinantes e nove goroutines. O heap Go medido antes, durante e após foi de 655.064, 2.337.976 e 2.394.504 bytes, sem GC forçado. As duas execuções concorrentes, cada uma com um bloco Espera de 800 ms e dados fictícios, entregaram o terminal em 901,69 e 901,70 ms. Os testes de socket medem separadamente oito conexões ativas e o retorno das vagas.

```bash
go build -buildvcs=false -trimpath -o /tmp/flowlab-v2 ./cmd/flowlab
npm --prefix frontend run build
python3 scripts/benchmark.py /tmp/flowlab-v2
go test ./internal/engine -run '^$' -bench BenchmarkEngine -benchmem -benchtime=200ms
python3 scripts/verify_recovery.py /tmp/flowlab-v1 /tmp/flowlab-v2
```

Para a baseline, extraia a árvore histórica em um diretório temporário e rode o mesmo build com o lockfile histórico. Passe o caminho do frontend histórico por `--assets`. A compressão gzip de todos os arquivos no script usa a biblioteca Python e pode produzir números distintos do relatório Vite.

O build final indicou um chunk JavaScript acima de 500 kB minificado. O total gzip de JS/CSS permaneceu abaixo da meta de 220 kB.
