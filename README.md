# Private Voice Mail

[![CI](https://github.com/NatanCastro/private-voice-mail/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/NatanCastro/private-voice-mail/actions/workflows/ci.yml)

**Português** | [English](README.en.md)

Correio de voz com transcrição automática: grave um áudio no navegador e receba o texto, transcrito pelo Whisper no seu próprio computador. Cada pessoa tem uma conta e só acessa os próprios áudios.

![Gravação de um áudio, que é salvo, transcrito e aparece na lista](docs/images/demo.gif)

*Transcrição real do Whisper. A gravação e a espera foram encurtadas: sem GPU, a transcrição leva cerca de um minuto.*

| Gravador | Meus áudios |
| --- | --- |
| ![Página do gravador com a transcrição de um áudio](docs/images/recorder.png) | ![Lista de áudios salvos, com player e transcrição](docs/images/audios.png) |

## Como funciona

```mermaid
flowchart LR
    F["Frontend<br/>Remix"] -->|"conta e áudios (HTTP)"| A["API REST<br/>Go"]
    A -->|metadados| P[(PostgreSQL)]
    A -->|"arquivos (HTTP, com senha)"| N["Nginx<br/>arquivos"]
    A -->|stt_request| R{{RabbitMQ}}
    R -->|stt_request| S["stt-backend<br/>Python + Whisper"]
    S -->|baixa o áudio| N
    S -->|stt_response| R
    R -->|stt_response| A
```

| Pasta | Função | Tecnologias |
| --- | --- | --- |
| `frontend/` | Cadastro, gravador e lista de áudios | Remix, React, TypeScript, Tailwind CSS, fp-ts |
| `backend/` | API REST: contas, áudios e transcrições | Go, `net/http`, PostgreSQL, sqlc, pgx |
| `stt-backend/` | Lê os pedidos da fila e transcreve | Python, Whisper, Transformers, PyTorch, pika |
| `nginx/` | Guarda os arquivos de áudio | Nginx (WebDAV) |
| `caddy/` | HTTPS, só na configuração de produção | Caddy |

## Decisões técnicas

**Uma fila entre a API e a transcrição.** Transcrever pode levar minutos. Com o RabbitMQ, o upload responde na hora, e o serviço de transcrição processa um áudio por vez, no ritmo dele.

**Nenhum pedido se perde.** O `stt-backend` só confirma um pedido depois de publicar a resposta, e a API só confirma a resposta depois de salvá-la no banco. Se um deles parar no meio, o RabbitMQ entrega a mensagem de novo. Por isso ela pode chegar repetida, e salvar duas vezes não muda uma transcrição pronta.

**O upload não depende da fila.** Se o RabbitMQ estiver fora do ar, o áudio é salvo mesmo assim. O pedido fica pendente no banco, e a API o envia quando a fila voltar.

**Os áudios são privados.** O navegador nunca acessa o Nginx. A API confere de quem é o áudio na própria consulta SQL e repassa o arquivo; o áudio de outra pessoa responde `404`, como se não existisse.

**Sessões no servidor.** O navegador guarda um token aleatório em um cookie que os scripts da página não leem, e o banco guarda só o hash dele. Assim, sair ou trocar a senha encerra a sessão de verdade. As senhas usam argon2id.

**Arquivos e banco não se desencontram.** Não há transação entre os dois, então a exclusão de um arquivo é registrada no banco junto com a da linha e repetida até dar certo. Um upload interrompido também não deixa arquivo esquecido.

**Núcleo separado dos detalhes no `stt-backend`.** O `core/` define as regras e as interfaces; o RabbitMQ e o Whisper são adaptadores. Os testes rodam sem baixar o modelo.

### Um bug que valeu a investigação

A transcrição de um áudio de 9 segundos levava cerca de 5 minutos, e o texto mudava a cada vez. Isso era estranho, porque a primeira tentativa do Whisper não é aleatória: ele só sorteia palavras quando rejeita uma tentativa e repete.

Registrei a nota de confiança de cada tentativa, e todas eram menos infinito. A versão da biblioteca `transformers` em uso removia o marcador de fim do texto antes de calcular a nota, então comparava cada palavra com a posição errada. Até uma transcrição perfeita era rejeitada, e o resultado era sempre o da sexta tentativa, a mais aleatória.

Uma versão mais nova já corrigia o erro. Com ela, o mesmo áudio leva cerca de 1 minuto, e o texto não muda mais entre as execuções. As medições estão no [PR #17](https://github.com/NatanCastro/private-voice-mail/pull/17).

## Rodar no seu computador

Você precisa do Docker com Compose e do `make`.

```sh
make setup
make dev
```

Abra `http://localhost:5173` e crie uma conta. Na primeira vez, o modelo Whisper é baixado (cerca de 1,6 GB). A imagem usa só a CPU, e um áudio de 9 segundos levou cerca de um minuto em um teste.

Para um teste mais rápido, use um modelo menor. Com o `small` (cerca de 1 GB), o mesmo áudio levou 11 segundos, com um texto quase igual:

```sh
make dev WHISPER_MODEL=small
```

- [Como rodar](docs/como-rodar.md): desenvolvimento, serviços em terminais, testes, produção e backup
- [Referência](docs/referencia.md): rotas da API e variáveis de ambiente

## Testes

A API e o `stt-backend` têm testes unitários e de integração, com PostgreSQL e RabbitMQ de verdade. Eles cobrem, por exemplo, um serviço encerrado no meio de uma transcrição e uma conexão perdida antes da confirmação de uma mensagem. Os do frontend usam as páginas de verdade com uma API simulada: gravar e salvar, não perder a gravação quando o envio falha ou a sessão termina, entrar na conta e apagar um áudio. O GitHub Actions roda todos em cada pull request.

## Limitações

- A transcrição é sempre em português.
- Não há verificação de e-mail nem recuperação de senha pelo navegador.
- Há limites por conta, mas não para o total de contas, de disco ou de transcrições.
