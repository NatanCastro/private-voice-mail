# Private Voice Mail

Correio de voz com transcrição automática. A ideia é gravar um áudio no navegador, guardar o arquivo e receber o texto transcrito pelo Whisper.

> 🚧 **Em desenvolvimento.** As partes existem, mas ainda não estão ligadas de ponta a ponta. Veja o [estado atual](#estado-atual).

## Arquitetura

```mermaid
flowchart LR
    F["Frontend<br/>Remix"] -. "ainda não ligado" .-> A["API REST<br/>Go"]
    A -->|metadados| P[(PostgreSQL)]
    A -->|"arquivo (HTTP PUT)"| N["Nginx<br/>arquivos"]
    A -. "stt_request<br/>ainda não chamado" .-> R{{RabbitMQ}}
    R -->|stt_request| S["stt-backend<br/>Python + Whisper"]
    S -->|baixa o áudio| N
    S -->|stt_response| R
    R -->|stt_response| A
```

| Pasta | Função |
| --- | --- |
| `frontend/` | Grava, reproduz e baixa o áudio no navegador |
| `backend/` | API REST: envia o arquivo ao Nginx e grava os metadados no PostgreSQL |
| `stt-backend/` | Lê pedidos da fila, baixa o áudio, transcreve e publica o resultado |
| `nginx/` | Servidor de arquivos, com upload protegido por usuário e senha |
| `postgres/` | PostgreSQL e pgAdmin em Docker Compose |

O `stt-backend` separa o núcleo (`core/`, com serviços e portas) dos adaptadores (`adapters/`, com RabbitMQ e Whisper).

A transcrição passa por uma fila porque é demorada: a API não precisa ficar esperando o resultado.

O pedido só sai da fila depois que a resposta é publicada. Se o `stt-backend` parar no meio, o pedido é processado de novo, então a mesma resposta pode chegar mais de uma vez.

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

Em um clone novo, o Docker cria a pasta `audio_files/` como `root`, e o Nginx não consegue gravar nela. Libere a escrita (só em desenvolvimento):

```sh
docker exec file_server chmod 777 /usr/share/nginx/html/audio_files
```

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

Na CPU, o `torch.compile(fullgraph=True)` falha ao iniciar, e cada transcrição pode levar vários minutos. O aquecimento, com duas transcrições, levou cerca de 19 minutos em um teste.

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
| `POST` | `/audio` | Recebe `multipart/form-data` com o campo `audio` e devolve `201` com o `id` (UUID). Responde `400` se o formulário for inválido |
| `GET` | `/audio/{id}` | Devolve os metadados do áudio. Responde `400` para id inválido e `404` se não existir |

```sh
curl -F "audio=@stt-backend/audio_samples/audio_sample.mp3" http://localhost:8000/audio
curl http://localhost:8000/audio/<id>
```

## Variáveis de ambiente

Todas são opcionais. Os valores padrão combinam com o Docker Compose e servem **apenas para desenvolvimento local**. Os programas não carregam arquivos `.env` sozinhos: exporte as variáveis no terminal.

### `backend`

| Variável | Padrão |
| --- | --- |
| `DATABASE_URL` | `postgres://user:pass@localhost:5432/audio_mail` |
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

### `stt-backend`

| Variável | Padrão |
| --- | --- |
| `RABBITMQ_USERNAME` | `user` |
| `RABBITMQ_PASSWORD` | `password` |

No `stt-backend`, o endereço do RabbitMQ (`localhost`) e os nomes das filas (`stt_request` e `stt_response`) são fixos no código. Se mudar as filas no `backend`, mude lá também.

## Estado atual

**Implementado**

- Gravar, ouvir e baixar o áudio no navegador
- Rotas para salvar um áudio e consultar seus metadados
- Serviço que lê pedidos da fila, transcreve e publica a resposta

**Ainda não funciona**

- O botão "save audio" do frontend só mostra um aviso; nada é enviado à API
- A API tem a função que envia o áudio para transcrição (`SendAudioToStt`), mas nenhuma rota a chama
- A API recebe as transcrições, mas só as mostra no terminal; elas não são salvas
- Não há login nem testes automatizados
- Quem acessa o servidor de arquivos consegue listar e baixar os áudios sem senha
- Se o Nginx recusar o upload, a API salva o áudio no banco e responde sucesso mesmo assim
- O `stt-backend` não roda na CPU sem desligar o `torch.compile`

## Próximos passos

- [ ] Ligar o botão de salvar à API (inclui configurar CORS)
- [ ] Enviar o áudio para transcrição depois do upload
- [ ] Salvar a transcrição no banco e mostrá-la no frontend
- [ ] Verificar o status HTTP do Nginx no upload; hoje uma recusa não é tratada como erro
- [ ] Criar `audio_files/` com a permissão certa, sem passo manual
- [ ] Usar o `torch.compile` só quando houver GPU
- [ ] Adicionar o `requests` ao `pyproject.toml`; hoje ele só vem como dependência de outro pacote
- [ ] Usar um pool de conexões (`pgxpool`) na API
- [ ] Proteger o acesso aos áudios e adicionar login
- [ ] Usar as mesmas variáveis do RabbitMQ nos dois serviços
- [ ] Trocar as mensagens separadas por vírgula por JSON
- [ ] Escrever testes automatizados e configurar CI
- [ ] Incluir a API, a transcrição e o frontend no Docker Compose
