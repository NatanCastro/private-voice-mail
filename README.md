# Private Voice Mail

Correio de voz com transcrição automática. A ideia é gravar um áudio no navegador, guardar o arquivo e receber o texto transcrito pelo Whisper.

> 🚧 **Em desenvolvimento.** O fluxo principal já funciona de ponta a ponta. Veja o [estado atual](#estado-atual).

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
| `frontend/` | Grava, reproduz e baixa o áudio no navegador, o envia à API e mostra a transcrição |
| `backend/` | API REST: envia o arquivo ao Nginx, grava os metadados no PostgreSQL, pede a transcrição e salva o resultado |
| `stt-backend/` | Lê pedidos da fila, baixa o áudio, transcreve e publica o resultado |
| `nginx/` | Servidor de arquivos, com upload protegido por usuário e senha |
| `postgres/` | PostgreSQL e pgAdmin em Docker Compose |

O `stt-backend` separa o núcleo (`core/`, com serviços e portas) dos adaptadores (`adapters/`, com RabbitMQ e Whisper).

A transcrição passa por uma fila porque é demorada: a API não precisa ficar esperando o resultado.

O pedido só sai da fila depois que a resposta é publicada. Se o `stt-backend` parar no meio, o pedido é processado de novo, então a mesma resposta pode chegar mais de uma vez.

Se o RabbitMQ estiver fora do ar no momento do upload, o áudio é salvo mesmo assim e a API responde `201`. Ela tenta de novo a cada 30 segundos e envia o pedido quando o RabbitMQ voltar.

A API salva a transcrição no banco e só então confirma a resposta na fila. Respostas repetidas não alteram uma transcrição já salva.

As mensagens são JSON. O pedido tem `audio_id`, `audio_url` e `language`; a resposta tem `audio_id`, `status` (`Ok` ou `Failure`) e `transcript` ou, em caso de falha, `error`.

## Tecnologias

- **API:** Go, `net/http`, PostgreSQL, sqlc e pgx
- **Transcrição:** Python, Whisper (`openai/whisper-large-v3-turbo`), Transformers, PyTorch e pika
- **Frontend:** Remix, React, TypeScript, Tailwind CSS e fp-ts
- **Infraestrutura:** RabbitMQ, Nginx e Docker Compose

## Como rodar

Para rodar tudo no Docker, você só precisa do Docker com Compose. Para rodar os serviços em terminais, também precisa de Go 1.23.1+, Python 3.10 a 3.12, Poetry, FFmpeg, Node.js 20+ e pnpm.

Se você já tinha o banco de uma versão anterior, atualize-o antes de iniciar a API. O comando mantém os dados e pode ser repetido:

```sh
docker compose up -d database
docker compose exec -T database psql -U user -d audio_mail < backend/sql/upgrade.sql
```

Os áudios antigos ficam pendentes, e a API pede a transcrição deles.

### Tudo no Docker

```sh
docker compose up -d --build
```

Abra `http://localhost:5173`. Na primeira vez, o serviço de transcrição baixa o modelo Whisper (cerca de 1,6 GB) para um volume do Docker; acompanhe com `docker compose logs -f stt`. A imagem usa só a CPU, então a transcrição é lenta: o áudio de exemplo, de 9 segundos, levou cerca de 7 minutos e meio em um teste.

### Serviços em terminais

O Docker sobe só a infraestrutura, e a API, a transcrição e o frontend rodam cada um em um terminal. Se eles já estiverem no Docker, pare-os antes com `docker compose stop api stt frontend`. Os comandos partem da raiz do projeto.

**1. Infraestrutura**

```sh
docker compose up -d --build nginx rabbitmq database pgadmin
```

A pasta `audio_files/` é criada automaticamente, e o Nginx passa a ser o dono dela e dos arquivos ao iniciar. Para apagar ou editar os arquivos direto no host, use `sudo`.

A tabela do banco é criada automaticamente quando o volume do PostgreSQL é novo.

**2. API**, em `http://localhost:8000`

```sh
cd backend
make run-server
```

**3. Transcrição**

```sh
cd stt-backend
make setup
make run
```

Na primeira execução, o modelo Whisper é baixado (cerca de 1,6 GB). Ele usa a GPU se houver CUDA; senão, usa a CPU.

Na CPU, o serviço inicia sem o `torch.compile` e sem o aquecimento, mas a transcrição é lenta: um áudio de 9 segundos levou cerca de 80 segundos em um teste com uma única temperatura. Com a configuração padrão, pode levar vários minutos.

**4. Frontend**

```sh
cd frontend
pnpm install
pnpm dev
```

### Endereços

| Serviço | Endereço |
| --- | --- |
| Frontend | `http://localhost:5173` |
| API | `http://localhost:8000` |
| Arquivos (Nginx) | `http://localhost:8080` |
| Painel do RabbitMQ | `http://localhost:15672` |
| pgAdmin | `http://localhost:8888` |
| PostgreSQL | `localhost:5432` |

## API

| Método | Rota | O que faz |
| --- | --- | --- |
| `POST` | `/audio` | Recebe `multipart/form-data` com o campo `audio`, devolve `201` com o `id` (UUID) e pede a transcrição. Responde `400` se o formulário for inválido e `500` se o áudio não puder ser salvo |
| `GET` | `/audio/{id}` | Devolve os metadados do áudio, o `status` da transcrição (`pending`, `done` ou `failed`), o `transcript` e o `error`. Responde `400` para id inválido e `404` se não existir |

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
| `LISTEN_ADDRESS` | `localhost:8000` |
| `FILE_SERVER` | `localhost:8080` |
| `FILE_SERVER_INTERNAL` | o valor de `FILE_SERVER` |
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

`FILE_SERVER` é o endereço salvo nas URLs dos áudios. `FILE_SERVER_INTERNAL` é o endereço que o serviço usa para acessar o Nginx, quando é diferente (no Docker Compose, `nginx:80`).

`CORS_ALLOWED_ORIGIN` é a origem do frontend que pode chamar a API pelo navegador. Aceita uma só, sem barra no final.

### `frontend`

| Variável | Padrão |
| --- | --- |
| `VITE_API_URL` | `http://localhost:8000` |

O Vite lê essa variável ao iniciar o `pnpm dev` ou ao gerar o build. Não coloque barra no final. No Docker Compose, ela é um argumento de build: depois de mudar, rode com `--build`. Se mudar a porta do frontend, mude também `CORS_ALLOWED_ORIGIN`.

### `stt-backend`

| Variável | Padrão |
| --- | --- |
| `RABBITMQ_SERVER` | `localhost:5672` |
| `RABBITMQ_USER` | `user` |
| `RABBITMQ_PASSWORD` | `password` |
| `STT_REQUEST_QUEUE` | `stt_request` |
| `STT_RESPONSE_QUEUE` | `stt_response` |
| `FILE_SERVER_INTERNAL` | vazio (usa o endereço da URL) |

Com exceção de `FILE_SERVER_INTERNAL`, que depende de onde cada serviço roda, use os mesmos valores do `backend`. No `stt-backend`, a porta em `RABBITMQ_SERVER` é opcional (padrão `5672`), e uma variável vazia usa o valor padrão.

## Testes

```sh
# API
cd backend
go test -race ./...

# Transcrição (não precisa do modelo Whisper)
cd stt-backend
poetry install --only dev
poetry run pytest

# Frontend (não tem testes, só verificações)
cd frontend
pnpm typecheck
pnpm lint
pnpm build
```

Se você já rodou `make setup`, rode `poetry install` de novo para instalar o `pytest`. Para rodar só os testes, o `poetry install --only dev` basta e não baixa o PyTorch.

Os testes de integração precisam de um RabbitMQ e são pulados se `TEST_RABBITMQ_SERVER` não estiver definida. Com a infraestrutura do Docker Compose no ar:

```sh
TEST_RABBITMQ_SERVER=localhost:5672 go test -race ./...
TEST_RABBITMQ_SERVER=localhost:5672 poetry run pytest
```

Eles usam `RABBITMQ_USER` e `RABBITMQ_PASSWORD` (padrão `user` e `password`) e filas próprias, apagadas no final.

O GitHub Actions roda tudo isso em cada pull request e em cada push para `development`.

## Estado atual

**Implementado**

- Gravar, ouvir, baixar e salvar o áudio pelo navegador
- Rotas para salvar um áudio e consultar seus metadados e sua transcrição
- Pedido de transcrição enviado à fila depois do upload (por enquanto, sempre em português)
- Reenvio dos pedidos de transcrição que falharam no upload
- Serviço que lê pedidos da fila, transcreve e publica a resposta
- Transcrição salva no banco e mostrada no navegador depois de salvar o áudio
- Todos os serviços no Docker Compose
- Testes automatizados da API e do stt-backend, executados no GitHub Actions junto com as verificações do frontend

**Ainda não funciona**

- Não há uma página com a lista de áudios salvos
- Não há login
- Quem acessa o servidor de arquivos consegue listar e baixar os áudios sem senha

## Próximos passos

- [ ] Proteger o acesso aos áudios e adicionar login
