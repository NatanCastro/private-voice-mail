# Private Voice Mail

Correio de voz com transcrição automática. A ideia é gravar um áudio no navegador, guardar o arquivo e receber o texto transcrito pelo Whisper.

> 🚧 **Em desenvolvimento.** As partes existem, mas ainda não estão ligadas de ponta a ponta. Veja o [estado atual](#estado-atual).

## Arquitetura

```mermaid
flowchart LR
    F["Frontend<br/>Remix"] -->|"áudio (HTTP POST)"| A["API REST<br/>Go"]
    A -->|metadados| P[(PostgreSQL)]
    A -->|"arquivo (HTTP PUT)"| N["Nginx<br/>arquivos"]
    A -->|stt_request| R{{RabbitMQ}}
    R -->|stt_request| S["stt-backend<br/>Python + Whisper"]
    S -->|baixa o áudio| N
    S -->|stt_response| R
    R -->|stt_response| A
```

| Pasta | Função |
| --- | --- |
| `frontend/` | Grava, reproduz e baixa o áudio no navegador, e o envia à API |
| `backend/` | API REST: envia o arquivo ao Nginx, grava os metadados no PostgreSQL e pede a transcrição |
| `stt-backend/` | Lê pedidos da fila, baixa o áudio, transcreve e publica o resultado |
| `nginx/` | Servidor de arquivos, com upload protegido por usuário e senha |
| `postgres/` | PostgreSQL e pgAdmin em Docker Compose |

O `stt-backend` separa o núcleo (`core/`, com serviços e portas) dos adaptadores (`adapters/`, com RabbitMQ e Whisper).

A transcrição passa por uma fila porque é demorada: a API não precisa ficar esperando o resultado.

O pedido só sai da fila depois que a resposta é publicada. Se o `stt-backend` parar no meio, o pedido é processado de novo, então a mesma resposta pode chegar mais de uma vez.

Se o RabbitMQ estiver fora do ar no momento do upload, o áudio é salvo mesmo assim e a API responde `201`, mas o pedido de transcrição se perde: o erro só aparece no log.

As mensagens são JSON. O pedido tem `audio_id`, `audio_url` e `language`; a resposta tem `audio_id`, `status` (`Ok` ou `Failure`) e `transcript` ou, em caso de falha, `error`.

## Tecnologias

- **API:** Go, `net/http`, PostgreSQL, sqlc e pgx
- **Transcrição:** Python, Whisper (`openai/whisper-large-v3-turbo`), Transformers, PyTorch e pika
- **Frontend:** Remix, React, TypeScript, Tailwind CSS e fp-ts
- **Infraestrutura:** RabbitMQ, Nginx e Docker Compose

## Como rodar

Você precisa de Docker com Compose, Go 1.23.1+, Python 3.10 a 3.12, Poetry, FFmpeg, Node.js 20+ e pnpm.

O Docker Compose sobe só a infraestrutura. A API, a transcrição e o frontend rodam à parte, cada um em um terminal. Os comandos partem da raiz do projeto.

**1. Infraestrutura**

```sh
docker compose up -d --build
```

A pasta `audio_files/` é criada automaticamente, e o Nginx passa a ser o dono dela e dos arquivos ao iniciar. Para apagar ou editar os arquivos direto no host, use `sudo`.

**2. Tabela do banco** (só na primeira vez)

```sh
docker compose exec -T database psql -U user -d audio_mail < backend/sql/schema/schema.sql
```

**3. API**, em `http://localhost:8000`

```sh
cd backend
make run-server
```

**4. Transcrição**

```sh
cd stt-backend
make setup
make run
```

Na primeira execução, o modelo Whisper é baixado (cerca de 1,6 GB). Ele usa a GPU se houver CUDA; senão, usa a CPU.

Na CPU, o serviço inicia sem o `torch.compile` e sem o aquecimento, mas a transcrição é lenta: um áudio de 9 segundos levou cerca de 80 segundos em um teste com uma única temperatura. Com a configuração padrão, pode levar vários minutos.

**5. Frontend**

```sh
cd frontend
pnpm install
pnpm dev
```

### Endereços da infraestrutura

| Serviço | Endereço |
| --- | --- |
| Arquivos (Nginx) | `http://localhost:8080` |
| Painel do RabbitMQ | `http://localhost:15672` |
| pgAdmin | `http://localhost:8888` |
| PostgreSQL | `localhost:5432` |

## API

| Método | Rota | O que faz |
| --- | --- | --- |
| `POST` | `/audio` | Recebe `multipart/form-data` com o campo `audio`, devolve `201` com o `id` (UUID) e pede a transcrição. Responde `400` se o formulário for inválido e `500` se o áudio não puder ser salvo |
| `GET` | `/audio/{id}` | Devolve os metadados do áudio. Responde `400` para id inválido e `404` se não existir |

```sh
curl -F "audio=@stt-backend/audio_samples/audio_sample.mp3" http://localhost:8000/audio
curl http://localhost:8000/audio/<id>
```

## Variáveis de ambiente

Todas são opcionais. Os valores padrão combinam com o Docker Compose e servem **apenas para desenvolvimento local**. A API e o `stt-backend` não carregam arquivos `.env` sozinhos: exporte as variáveis no terminal.

### `backend`

| Variável | Padrão |
| --- | --- |
| `DATABASE_URL` | `postgres://user:pass@localhost:5432/audio_mail` |
| `CORS_ALLOWED_ORIGIN` | `http://localhost:5173` |
| `FILE_SERVER` | `localhost:8080` |
| `FILE_SERVER_USER` | `upload_user` |
| `FILE_SERVER_PASSWORD` | `pass` |
| `RABBITMQ_SERVER` | `localhost:5672` |
| `RABBITMQ_USER` | `user` |
| `RABBITMQ_PASSWORD` | `password` |
| `STT_REQUEST_EXCHANGE` | `stt_request_exchange` |
| `STT_REQUEST_ROUTINGKEY` | `request` |
| `STT_REQUEST_QUEUE` | `stt_request` |
| `STT_RESPONSE_EXCHANGE` | `stt_reponse_exchange` |
| `STT_RESPONSE_ROUTINGKEY` | `response` |
| `STT_RESPONSE_QUEUE` | `stt_response` |

`CORS_ALLOWED_ORIGIN` é a origem do frontend que pode chamar a API pelo navegador. Aceita uma só, sem barra no final.

### `frontend`

| Variável | Padrão |
| --- | --- |
| `VITE_API_URL` | `http://localhost:8000` |

O Vite lê essa variável ao iniciar o `pnpm dev` ou ao gerar o build. Não coloque barra no final.

### `stt-backend`

| Variável | Padrão |
| --- | --- |
| `RABBITMQ_SERVER` | `localhost:5672` |
| `RABBITMQ_USER` | `user` |
| `RABBITMQ_PASSWORD` | `password` |
| `STT_REQUEST_QUEUE` | `stt_request` |
| `STT_RESPONSE_QUEUE` | `stt_response` |

São as mesmas variáveis do `backend`: use os mesmos valores nos dois serviços. No `stt-backend`, a porta em `RABBITMQ_SERVER` é opcional (padrão `5672`), e uma variável vazia usa o valor padrão.

## Estado atual

**Implementado**

- Gravar, ouvir, baixar e salvar o áudio pelo navegador
- Rotas para salvar um áudio e consultar seus metadados
- Pedido de transcrição enviado à fila depois do upload (por enquanto, sempre em português)
- Serviço que lê pedidos da fila, transcreve e publica a resposta

**Ainda não funciona**

- A API recebe as transcrições, mas só as mostra no terminal; elas não são salvas
- Não há login nem testes automatizados
- Quem acessa o servidor de arquivos consegue listar e baixar os áudios sem senha

## Próximos passos

- [ ] Salvar a transcrição no banco e mostrá-la no frontend
- [ ] Proteger o acesso aos áudios e adicionar login
- [ ] Escrever testes automatizados e configurar CI
- [ ] Incluir a API, a transcrição e o frontend no Docker Compose
