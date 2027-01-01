# Como rodar

Para rodar tudo no Docker, você só precisa do Docker com Compose e do `make`. Para rodar os serviços em terminais, também precisa de Go 1.23.1+, Python 3.10 a 3.12, Poetry, FFmpeg, Node.js 20+ e pnpm.

O `Makefile` tem os comandos do projeto inteiro. Rode `make` para ver a lista.

## Desenvolvimento

```sh
make setup   # constrói as imagens e prepara o banco
make dev     # roda tudo neste terminal; Ctrl+C para
```

Abra `http://localhost:5173` e crie uma conta para começar a gravar. Use `localhost`, e não `127.0.0.1`, ou o login não funciona.

Com `make dev`, as mudanças no código são aplicadas sozinhas: o frontend atualiza a página, a API compila de novo e a transcrição reinicia, o que carrega o modelo outra vez. Para rodar em segundo plano, sem isso, use `make up`.

Na primeira vez, o serviço de transcrição baixa o modelo Whisper (cerca de 1,6 GB) para um volume do Docker; acompanhe com `make logs SERVICE=stt`. A imagem usa só a CPU, então a transcrição é lenta; um [modelo menor](#modelo-do-whisper) é mais rápido.

`docker compose up -d --build`, sem o `Makefile`, também sobe tudo, com as imagens finais em vez das de desenvolvimento.

### Modelo do Whisper

`WHISPER_MODEL` escolhe o modelo. Por exemplo, `make dev WHISPER_MODEL=small`. Para não repetir a opção, coloque `WHISPER_MODEL=small` em um arquivo `.env` na raiz do projeto ou, em produção, no `.env.prod`.

| Modelo | Download | Memória | Tempo na CPU | Resultado |
| --- | --- | --- | --- | --- |
| `tiny` | 151 MB | 0,7 GB | 2 a 3 s | Erra palavras em português |
| `base` | 290 MB | 1,1 GB | 3 a 46 s | Erra palavras em português |
| `small` | 967 MB | 1,7 GB | 10 a 11 s | Bom; indicado para testar |
| `large-v3-turbo` (padrão) | 1,6 GB | 4,6 GB | 44 a 71 s | Bom |

Os tempos são de dois áudios curtos, de 9 segundos em português e 11 em inglês, em um processador de 8 threads. O `base` demorou mais no áudio em português porque o Whisper rejeitou as primeiras tentativas. `medium` e `large-v3` também são aceitos, mas não foram medidos.

## Produção

Você precisa de um servidor com Docker, com as portas 80 e 443 abertas, e de um domínio apontando para ele.

```sh
make setup ENV=prod DOMAIN=voz.exemplo.com
make up ENV=prod
```

O Caddy obtém o certificado HTTPS e atende o frontend em `https://voz.exemplo.com` e a API em `https://voz.exemplo.com/api`. Nenhum outro serviço fica exposto, e o pgAdmin não é iniciado.

O `make setup` cria o `.env.prod`, com o domínio e senhas aleatórias, e não o altera se ele já existir. **Guarde uma cópia dele:** os volumes do banco e do RabbitMQ só funcionam com as senhas com que foram criados. Esse arquivo também aceita `WHISPER_MODEL`, `MAX_AUDIO_MB`, `ACCOUNT_STORAGE_MB`, `LOGIN_ATTEMPTS_PER_ACCOUNT`, `LOGIN_ATTEMPTS_PER_IP`, `SIGNUPS_PER_IP`, `HTTP_PORT` e `HTTPS_PORT`.

Os dados de produção ficam em volumes próprios (`private-voice-mail-prod_*`), inclusive os áudios. Configure um [backup](#backup) diário.

Qualquer pessoa que abrir a página pode criar uma conta, e os e-mails não são verificados. Há limites por conta, mas não há um limite para o total de contas, de disco ou de transcrições na fila. Os limites por IP valem para cada pessoa, com o IP que o Caddy informa à API. Dependendo da rede do Docker, quem acessa por IPv6 pode aparecer com um IP só.

## Atualizar uma versão anterior

Depois de baixar a versão nova, rode `make setup` de novo (com `ENV=prod` em produção) e inicie o projeto. Ele atualiza o banco e mantém os dados. Só o banco: `make upgrade`.

Os áudios de antes das contas ficam sem dono e não aparecem para ninguém. Crie sua conta no navegador e entregue-os a ela com `make claim-audios` (veja [Comandos do operador](#comandos-do-operador)). Os que não têm transcrição ficam pendentes, e a API pede a transcrição deles.

## Backup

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

## Serviços em terminais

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

Na CPU, o serviço inicia sem o `torch.compile` e sem o aquecimento, mas a transcrição é lenta. Para usar um [modelo menor](#modelo-do-whisper), rode `WHISPER_MODEL=small make run`.

**4. Frontend**

```sh
cd frontend
pnpm install
pnpm dev
```

## Endereços

| Serviço | Endereço |
| --- | --- |
| Frontend | `http://localhost:5173` |
| API | `http://localhost:8000` |
| Arquivos (Nginx) | `http://localhost:8080` |
| Painel do RabbitMQ | `http://localhost:15672` |
| pgAdmin | `http://localhost:8888` |
| PostgreSQL | `localhost:5432` |

Esses são os endereços de desenvolvimento. Todas as portas aceitam conexões só deste computador. O Nginx pede usuário e senha.

## Comandos do operador

```sh
# Entrega os áudios sem dono a uma conta
make claim-audios EMAIL=voce@exemplo.com

# Troca a senha de uma conta e encerra as sessões dela
make reset-password EMAIL=voce@exemplo.com
```

Em produção, acrescente `ENV=prod`. Fora do Docker, dentro de `backend/`, use `go run ./cmd/server claim-audios voce@exemplo.com`. A senha nova aparece na tela enquanto é digitada. Como o projeto não envia e-mails, `reset-password` é a única forma de recuperar uma conta.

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

O GitHub Actions roda tudo isso em cada pull request e em cada push para `main` ou `development`.
