# stt-backend

Lê pedidos de transcrição do RabbitMQ, baixa o áudio, transcreve com o Whisper e publica o resultado.

- `core/`: regras, modelos e interfaces (`ports/`)
- `adapters/inbound/`: recebe os pedidos do RabbitMQ
- `adapters/outbound/`: publica as respostas e chama o Whisper
- `tests/`: rodam sem o modelo

Veja [como rodar](../docs/como-rodar.md#serviços-em-terminais) e as [variáveis de ambiente](../docs/referencia.md#stt-backend).
