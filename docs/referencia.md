# Referência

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
| `WHISPER_MODEL` | `large-v3-turbo` (ou `tiny`, `base`, `small`, `medium`, `large-v3`) |
| `STT_REQUEST_QUEUE` | `stt_request` |
| `STT_RESPONSE_QUEUE` | `stt_response` |
| `FILE_SERVER` | `localhost:8080` |
| `FILE_SERVER_INTERNAL` | vazio (usa o endereço da URL) |
| `FILE_SERVER_USER` | `upload_user` |
| `FILE_SERVER_PASSWORD` | `pass` |

Com exceção de `WHISPER_MODEL`, que só existe aqui, e de `FILE_SERVER_INTERNAL`, que depende de onde cada serviço roda, use os mesmos valores do `backend`. No `stt-backend`, a porta em `RABBITMQ_SERVER` é opcional (padrão `5672`), e uma variável vazia usa o valor padrão.

A senha do servidor de arquivos só é enviada a `FILE_SERVER` ou, se definido, a `FILE_SERVER_INTERNAL`. Para trocá-la, mude também `nginx/.htpasswd`.
