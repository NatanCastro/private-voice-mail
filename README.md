# Private Voice Mail

Correio de voz com transcrição automática. A ideia é gravar um áudio no navegador, guardar o arquivo e receber o texto transcrito pelo Whisper.

> 🚧 **Em desenvolvimento.** O fluxo principal já funciona de ponta a ponta. Veja o [estado atual](#estado-atual).

## Arquitetura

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

| Pasta | Função |
| --- | --- |
| `frontend/` | Cadastro e login, grava, reproduz e baixa o áudio no navegador, o envia à API e lista os áudios salvos com a transcrição |
| `backend/` | API REST: contas e sessões, envia o arquivo ao Nginx, grava os metadados no PostgreSQL, pede a transcrição e salva o resultado |
| `stt-backend/` | Lê pedidos da fila, baixa o áudio, transcreve e publica o resultado |
| `nginx/` | Servidor de arquivos, com leitura e escrita protegidas por usuário e senha |
| `postgres/` | PostgreSQL e pgAdmin em Docker Compose |
| `caddy/` | HTTPS e endereço público, só em produção |

O `stt-backend` separa o núcleo (`core/`, com serviços e portas) dos adaptadores (`adapters/`, com RabbitMQ e Whisper).

A transcrição passa por uma fila porque é demorada: a API não precisa ficar esperando o resultado.

O pedido só sai da fila depois que a resposta é publicada. Se o `stt-backend` parar no meio, o pedido é processado de novo, então a mesma resposta pode chegar mais de uma vez.

Se o RabbitMQ estiver fora do ar no momento do upload, o áudio é salvo mesmo assim e a API responde `201`. Ela tenta de novo a cada 30 segundos e envia o pedido quando o RabbitMQ voltar.

A API salva a transcrição no banco e só então confirma a resposta na fila. Respostas repetidas não alteram uma transcrição já salva.

O navegador nunca acessa o Nginx: a API confere de quem é o áudio e repassa o arquivo. Ao apagar um áudio, ele some do banco na hora; se o arquivo não puder ser apagado, a API tenta de novo depois.

As mensagens são JSON. O pedido tem `audio_id`, `audio_url` e `language`; a resposta tem `audio_id`, `status` (`Ok` ou `Failure`) e `transcript` ou, em caso de falha, `error`.

## Tecnologias

- **API:** Go, `net/http`, PostgreSQL, sqlc e pgx
- **Transcrição:** Python, Whisper (`openai/whisper-large-v3-turbo`), Transformers, PyTorch e pika
- **Frontend:** Remix, React, TypeScript, Tailwind CSS e fp-ts
- **Infraestrutura:** RabbitMQ, Nginx e Docker Compose

## Como rodar

Para rodar tudo no Docker, você só precisa do Docker com Compose e do `make`. Para rodar os serviços em terminais, também precisa de Go 1.23.1+, Python 3.10 a 3.12, Poetry, FFmpeg, Node.js 20+ e pnpm.

O `Makefile` tem os comandos do projeto inteiro. Rode `make` para ver a lista.

### Desenvolvimento

```sh
make setup   # constrói as imagens e prepara o banco
make dev     # roda tudo neste terminal; Ctrl+C para
```

Abra `http://localhost:5173` e crie uma conta para começar a gravar. Use `localhost`, e não `127.0.0.1`, ou o login não funciona.

Com `make dev`, as mudanças no código são aplicadas sozinhas: o frontend atualiza a página, a API compila de novo e a transcrição reinicia, o que carrega o modelo outra vez. Para rodar em segundo plano, sem isso, use `make up`.

Na primeira vez, o serviço de transcrição baixa o modelo Whisper (cerca de 1,6 GB) para um volume do Docker; acompanhe com `make logs SERVICE=stt`. A imagem usa só a CPU, então a transcrição é lenta: o áudio de exemplo, de 9 segundos, levou cerca de 7 minutos e meio em um teste.

`docker compose up -d --build`, sem o `Makefile`, também sobe tudo, com as imagens finais em vez das de desenvolvimento.

### Produção

Você precisa de um servidor com Docker, com as portas 80 e 443 abertas, e de um domínio apontando para ele.

```sh
make setup ENV=prod DOMAIN=voz.exemplo.com
make up ENV=prod
```

O Caddy obtém o certificado HTTPS e atende o frontend em `https://voz.exemplo.com` e a API em `https://voz.exemplo.com/api`. Nenhum outro serviço fica exposto, e o pgAdmin não é iniciado.

O `make setup` cria o `.env.prod`, com o domínio e senhas aleatórias, e não o altera se ele já existir. **Guarde uma cópia dele:** os volumes do banco e do RabbitMQ só funcionam com as senhas com que foram criados. Esse arquivo também aceita `MAX_AUDIO_MB`, `ACCOUNT_STORAGE_MB`, `LOGIN_ATTEMPTS_PER_ACCOUNT`, `LOGIN_ATTEMPTS_PER_IP`, `SIGNUPS_PER_IP`, `HTTP_PORT` e `HTTPS_PORT`.

Os dados de produção ficam em volumes próprios (`private-voice-mail-prod_*`), inclusive os áudios. Configure um [backup](#backup) diário.

Qualquer pessoa que abrir a página pode criar uma conta, e os e-mails não são verificados. Há limites por conta, mas não há um limite para o total de contas, de disco ou de transcrições na fila. Os limites por IP valem para cada pessoa, com o IP que o Caddy informa à API. Dependendo da rede do Docker, quem acessa por IPv6 pode aparecer com um IP só.

### Atualizar uma versão anterior

Depois de baixar a versão nova, rode `make setup` de novo (com `ENV=prod` em produção) e inicie o projeto. Ele atualiza o banco e mantém os dados. Só o banco: `make upgrade`.

Os áudios de antes das contas ficam sem dono e não aparecem para ninguém. Crie sua conta no navegador e entregue-os a ela com `make claim-audios` (veja [Comandos do operador](#comandos-do-operador)). Os que não têm transcrição ficam pendentes, e a API pede a transcrição deles.

### Backup

```sh
make backup                                  # salva em backups/
make restore FILE=backups/<arquivo>.tar.gz   # troca os dados atuais pelos do backup
```

Em produção, acrescente `ENV=prod`. O backup tem as contas, os áudios e as transcrições em um arquivo só, e é feito com o projeto rodando.

O `make restore` pede uma confirmação, para a API e a transcrição e salva os dados atuais em outro backup antes de trocá-los. Depois dele, todos precisam entrar de novo, e as transcrições pendentes são pedidas outra vez. Um backup de uma versão anterior também funciona: o banco é atualizado. Os backups com `before-restore` no nome não são apagados pelo `KEEP`: apague-os quando não precisar mais deles.

Para um backup diário em produção, que mantém os 7 mais novos, adicione ao `crontab -e` do servidor:

```
0 3 * * * cd /caminho/do/projeto && mkdir -p backups && make backup ENV=prod KEEP=7 >> backups/backup.log 2>&1
```

**Copie os backups para outro lugar.** Se ficarem só no servidor, são perdidos junto com ele. Por exemplo, a partir de outro computador:

```sh
rsync -a servidor:/caminho/do/projeto/backups/ backups-do-servidor/
```

Os arquivos não são criptografados e têm áudios privados, então guarde-os em um lugar seguro. Guarde também o `.env.prod`, que não entra no backup. Para recuperar tudo em um servidor novo, copie os dois para lá e rode `make setup ENV=prod`, `make restore ENV=prod FILE=...` e `make up ENV=prod`.

### Serviços em terminais

O Docker sobe só a infraestrutura, e a API, a transcrição e o frontend rodam cada um em um terminal. Se eles já estiverem no Docker, pare-os antes com `make down`. Os comandos partem da raiz do projeto.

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

Esses são os endereços de desenvolvimento. Todas as portas aceitam conexões só deste computador. O Nginx pede usuário e senha.

### Comandos do operador

```sh
# Entrega os áudios sem dono a uma conta
make claim-audios EMAIL=voce@exemplo.com

# Troca a senha de uma conta e encerra as sessões dela
make reset-password EMAIL=voce@exemplo.com
```

Em produção, acrescente `ENV=prod`. Fora do Docker, dentro de `backend/`, use `go run ./cmd/server claim-audios voce@exemplo.com`. A senha nova aparece na tela enquanto é digitada. Como o projeto não envia e-mails, `reset-password` é a única forma de recuperar uma conta.

## API

| Método | Rota | O que faz |
| --- | --- | --- |
| `POST` | `/auth/register` | Recebe `{"email", "password"}` em JSON, com senha de 10 a 128 caracteres, cria a conta e entra. `201`, `400`, `409`, `429` |
| `POST` | `/auth/login` | Entra, com o mesmo JSON. `200`, `400`, `401`, `429` |
| `POST` | `/auth/logout` | Sai. `204` |
| `GET` | `/auth/me` | Devolve a conta atual. `200`, `401` |
| `POST` | `/audio` | Recebe `multipart/form-data` com o campo `audio`, devolve o `id` (UUID) e pede a transcrição. `201`, `400`, `401`, `413` (arquivo grande demais), `507` (conta sem espaço), `500` |
| `GET` | `/audio?page=1` | Lista os áudios da conta, 20 por página, do mais novo ao mais antigo. `200`, `400`, `401` |
| `GET` | `/audio/{id}` | Devolve os metadados do áudio, o `status` da transcrição (`pending`, `done` ou `failed`), o `transcript` e o `error`. `200`, `400`, `401`, `404` |
| `GET` | `/audio/{id}/file` | Devolve o arquivo. Aceita `Range`. `200`, `206`, `400`, `401`, `404` |
| `DELETE` | `/audio/{id}` | Apaga o áudio e o arquivo. `204`, `400`, `401`, `404` |

A sessão fica em um cookie e dura 30 dias. Um áudio de outra conta responde `404`. O `429` traz o cabeçalho `Retry-After`.

```sh
curl -c cookies.txt -H "Content-Type: application/json" -d '{"email":"voce@exemplo.com","password":"uma senha longa"}' http://localhost:8000/auth/register
curl -b cookies.txt -F "audio=@stt-backend/audio_samples/audio_sample.mp3;type=audio/mpeg" http://localhost:8000/audio
curl -b cookies.txt http://localhost:8000/audio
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
| `COOKIE_SECURE` | `false` |
| `TRUST_PROXY` | `false` |
| `MAX_AUDIO_MB` | `25` |
| `ACCOUNT_STORAGE_MB` | `500` |
| `MAX_JSON_BYTES` | `4096` |
| `LOGIN_ATTEMPTS_PER_ACCOUNT` | `10` |
| `LOGIN_ATTEMPTS_PER_IP` | `60` |
| `SIGNUPS_PER_IP` | `20` |

Use `COOKIE_SECURE=true` com HTTPS. Use `TRUST_PROXY=true` só se a API estiver atrás de um proxy reverso e ninguém puder acessá-la sem passar por ele: o IP de cada pessoa passa a vir do último endereço do cabeçalho `X-Forwarded-For`. `MAX_AUDIO_MB` pode ser no máximo 400, o limite do Nginx. `MAX_JSON_BYTES` é o tamanho máximo do JSON das rotas `/auth`.

As tentativas de login e cadastro voltam aos poucos: todas as de uma conta em 5 minutos (só os erros contam), as de um IP em 1 minuto e os cadastros de um IP em 1 hora. Em desenvolvimento, no Docker, todos podem ter o mesmo IP.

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
| `FILE_SERVER` | `localhost:8080` |
| `FILE_SERVER_INTERNAL` | vazio (usa o endereço da URL) |
| `FILE_SERVER_USER` | `upload_user` |
| `FILE_SERVER_PASSWORD` | `pass` |

Com exceção de `FILE_SERVER_INTERNAL`, que depende de onde cada serviço roda, use os mesmos valores do `backend`. No `stt-backend`, a porta em `RABBITMQ_SERVER` é opcional (padrão `5672`), e uma variável vazia usa o valor padrão.

A senha do servidor de arquivos só é enviada a `FILE_SERVER` ou, se definido, a `FILE_SERVER_INTERNAL`. Para trocá-la, mude também `nginx/.htpasswd`.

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

Os testes de integração precisam de um RabbitMQ e, na API, também de um PostgreSQL. Eles são pulados se `TEST_RABBITMQ_SERVER` e `TEST_DATABASE_URL` não estiverem definidas. Com a infraestrutura do Docker Compose no ar:

```sh
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/audio_mail TEST_RABBITMQ_SERVER=localhost:5672 go test -race ./...
TEST_RABBITMQ_SERVER=localhost:5672 poetry run pytest
```

Eles usam `RABBITMQ_USER` e `RABBITMQ_PASSWORD` (padrão `user` e `password`) e filas próprias, apagadas no final. Cada teste com banco cria e apaga o seu, então o usuário precisa poder criar bancos.

O GitHub Actions roda tudo isso em cada pull request e em cada push para `development`.

## Estado atual

**Implementado**

- Cadastro, login e logout com e-mail e senha; cada áudio pertence a uma conta
- Gravar, ouvir, baixar e salvar o áudio pelo navegador
- Página com os áudios salvos de cada pessoa: ouvir, ler a transcrição e apagar
- Limites de tamanho por áudio, de espaço por conta e de tentativas de login
- Pedido de transcrição enviado à fila depois do upload (por enquanto, sempre em português)
- Reenvio dos pedidos de transcrição que falharam no upload
- Serviço que lê pedidos da fila, transcreve e publica a resposta
- Transcrição salva no banco e mostrada no navegador depois de salvar o áudio
- Todos os serviços no Docker Compose, em desenvolvimento e em produção com HTTPS
- Testes automatizados da API e do stt-backend, executados no GitHub Actions junto com as verificações do frontend

**Ainda não funciona**

- Não há verificação de e-mail nem recuperação de senha pelo navegador
- Não há um limite global de contas, disco ou transcrições

## Próximos passos

- [ ] Enviar e-mails para verificar a conta e recuperar a senha
- [ ] Limitar o uso total do servidor
