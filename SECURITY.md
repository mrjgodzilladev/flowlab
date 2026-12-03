# Segurança

O FlowLab v0.1.0 é uma aplicação de usuário único para uso local. O processo ou usuário com acesso ao mesmo sistema e ao banco SQLite faz parte do perímetro de confiança.

| Ameaça | Controle |
| --- | --- |
| Acesso de sites externos e DNS rebinding | Bind em loopback, Host e Origin explícitos, verificação de contexto cross-site e política de origem única. |
| Alteração de estado via navegador | Cookie HttpOnly SameSite Strict e cabeçalho CSRF, junto à origem esperada. |
| Abuso de webhook | Token aleatório validado em tempo constante, tráfego local e rate limit. |
| Exaustão de memória ou filas | Limites de grafo, payload, corpo HTTP, concorrência, fila, histórico e assinaturas SSE. |
| Destinos HTTP maliciosos | O bloco HTTP opera exclusivamente em modo simulado. |
| Injeção de código e SQL | Operações declarativas, queries parametrizadas e CSP para scripts. |
| Exposição de dados | Banco local, tokens de webhook em memória, eventos sem payload e ausência de telemetria. |

O processo usa HTTP de loopback. Guarde o arquivo SQLite com permissões restritas, exclua bancos e tokens de relatórios e evite publicar a porta com um proxy ou túnel. O rate limit é global e reinicia por minuto. A interface depende de estilos inline do canvas, permitidos pela CSP.

Ao reportar um possível problema, forneça a versão, os passos observados e uma fixture fictícia que demonstre o comportamento. Remova credenciais e valores privados.
