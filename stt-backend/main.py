import os
import sys

from adapters.outbound.rabbitmq_client import RabbitMQClient
from adapters.outbound.stt_service_whisper import WhisperSttService
from adapters.outbound.whisper_model import whisper_model_id
from core.services.audio_service import AudioService
from core.services.request_service import RequestService
from core.services.stt_service import SttService
from adapters.inbound.rabbitmq_server import RabbitMQServer


def create_audio_service() -> AudioService:
    # Same variables and defaults as the Go backend (internal/config/env.go).
    # An empty variable counts as unset.
    return AudioService(
        RequestService(),
        os.environ.get("FILE_SERVER") or "localhost:8080",
        (
            os.environ.get("FILE_SERVER_USER") or "upload_user",
            os.environ.get("FILE_SERVER_PASSWORD") or "pass",
        ),
        os.environ.get("FILE_SERVER_INTERNAL"),
    )


def main():
    try:
        model_id = whisper_model_id(os.environ.get("WHISPER_MODEL"))
    except ValueError as error:
        sys.exit(str(error))

    audio_service = create_audio_service()
    stt_whisper_service = WhisperSttService(model_id)
    rabbitmq_client = RabbitMQClient()
    stt_service = SttService(audio_service, stt_whisper_service, rabbitmq_client)
    RabbitMQServer(stt_service)


if __name__ == "__main__":
    main()
