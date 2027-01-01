import os
from urllib.parse import urlsplit

import pika


def _parse_server(server: str) -> tuple[str, int]:
    """Split "host" or "host:port". The port defaults to 5672."""
    try:
        parts = urlsplit(f"//{server}")
        port = 5672 if parts.port is None else parts.port
        if parts.netloc != server or not parts.hostname or port == 0:
            raise ValueError("expected host or host:port")
    except ValueError as e:
        raise ValueError(f"Invalid RABBITMQ_SERVER {server!r}: {e}") from e
    return parts.hostname, port


# Same variables and defaults as the Go backend (internal/config/env.go).
# An empty variable counts as unset. They are read on import, so a mistake
# shows up before the Whisper model is loaded.
_HOST, _PORT = _parse_server(os.environ.get("RABBITMQ_SERVER") or "localhost:5672")
_USER = os.environ.get("RABBITMQ_USER") or "user"
_PASSWORD = os.environ.get("RABBITMQ_PASSWORD") or "password"
STT_REQUEST_QUEUE = os.environ.get("STT_REQUEST_QUEUE") or "stt_request"
STT_RESPONSE_QUEUE = os.environ.get("STT_RESPONSE_QUEUE") or "stt_response"


def connection_parameters() -> pika.ConnectionParameters:
    credentials = pika.PlainCredentials(_USER, _PASSWORD)
    return pika.ConnectionParameters(host=_HOST, port=_PORT, credentials=credentials)
