# Private Voice Mail

[![CI](https://github.com/NatanCastro/private-voice-mail/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/NatanCastro/private-voice-mail/actions/workflows/ci.yml)

[Português](README.md) | **English**

Voicemail with automatic transcription: record an audio in the browser and get the text, transcribed by Whisper on your own computer. Each person has an account and can only reach their own audios.

![An audio is recorded, saved, transcribed and shown in the list](docs/images/demo.gif)

*A real Whisper transcription, in Portuguese. The recording and the wait were shortened: without a GPU, transcribing takes about a minute.*

| Recorder | My audios |
| --- | --- |
| ![Recorder page with the transcript of an audio](docs/images/recorder.png) | ![List of saved audios, with a player and the transcript](docs/images/audios.png) |

## How it works

```mermaid
flowchart LR
    F["Frontend<br/>Remix"] -->|"account and audios (HTTP)"| A["REST API<br/>Go"]
    A -->|metadata| P[(PostgreSQL)]
    A -->|"files (HTTP, with a password)"| N["Nginx<br/>files"]
    A -->|stt_request| R{{RabbitMQ}}
    R -->|stt_request| S["stt-backend<br/>Python + Whisper"]
    S -->|downloads the audio| N
    S -->|stt_response| R
    R -->|stt_response| A
```

| Folder | What it does | Technologies |
| --- | --- | --- |
| `frontend/` | Sign-up, recorder and list of audios | Remix, React, TypeScript, Tailwind CSS, fp-ts |
| `backend/` | REST API: accounts, audios and transcripts | Go, `net/http`, PostgreSQL, sqlc, pgx |
| `stt-backend/` | Reads requests from the queue and transcribes | Python, Whisper, Transformers, PyTorch, pika |
| `nginx/` | Stores the audio files | Nginx (WebDAV) |
| `caddy/` | HTTPS, only in the production setup | Caddy |

## Technical decisions

**A queue between the API and the transcription.** Transcribing can take minutes. With RabbitMQ, the upload gets its answer right away, and the transcription service handles one audio at a time, at its own pace.

**No request is lost.** `stt-backend` only acknowledges a request after publishing the response, and the API only acknowledges the response after saving it in the database. If either stops halfway, RabbitMQ delivers the message again. That means a message can arrive twice, so saving one again doesn't change a finished transcript.

**Uploads don't depend on the queue.** If RabbitMQ is down, the audio is saved anyway. The request stays pending in the database, and the API sends it when the queue is back.

**Audios are private.** The browser never reaches Nginx. The API checks who owns the audio in the SQL query itself and passes the file on; someone else's audio answers `404`, as if it didn't exist.

**Sessions live on the server.** The browser keeps a random token in a cookie that page scripts can't read, and the database keeps only its hash. Signing out or resetting the password therefore really ends the session. Passwords use argon2id.

**Files and database stay in step.** No transaction covers both, so deleting a file is recorded in the database together with deleting its row, and retried until it works. An interrupted upload doesn't leave a forgotten file either.

**The core of `stt-backend` is separate from the details.** `core/` has the rules and the interfaces; RabbitMQ and Whisper are adapters. The tests run without downloading the model.

### A bug worth investigating

Transcribing a 9-second audio took about 5 minutes, and the text changed every time. That was odd, because Whisper's first attempt isn't random: it only picks words at random after rejecting an attempt and trying again.

I logged the confidence score of each attempt, and all of them were minus infinity. The version of the `transformers` library in use removed the end marker from the text before computing the score, so it compared each word with the wrong position. Even a perfect transcript was rejected, and the result always came from the sixth attempt, the most random one.

A newer version already had the fix. With it, the same audio takes about 1 minute, and the text no longer changes between runs. The measurements are in [PR #17](https://github.com/NatanCastro/private-voice-mail/pull/17).

## Run it on your computer

You need Docker with Compose, and `make`.

```sh
make setup
make dev
```

Open `http://localhost:5173` and create an account. The first time, it downloads the Whisper model (about 1.6 GB). The image only uses the CPU, and a 9-second audio took about a minute in one test.

To try it faster, use a smaller model. With `small` (about 1 GB), the same audio took 11 seconds, with almost the same text:

```sh
make dev WHISPER_MODEL=small
```

More details, in Portuguese:

- [How to run](docs/como-rodar.md): development, services in terminals, tests, production and backups
- [Reference](docs/referencia.md): API routes and environment variables

## Tests

The API and `stt-backend` have unit and integration tests, with a real PostgreSQL and RabbitMQ. They cover, for example, a service killed in the middle of a transcription, and a connection lost before a message is confirmed. The frontend ones use the real pages with a fake API: recording and saving, not losing the recording when the upload fails or the session ends, signing in and deleting an audio. GitHub Actions runs all of them on every pull request.

## Limitations

- Audios are always transcribed as Portuguese.
- There is no email verification, and no password recovery in the browser.
- There are limits per account, but not on the total number of accounts, disk use or transcriptions.
