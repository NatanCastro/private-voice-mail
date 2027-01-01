"""The service from main.py with a fake transcriber, run by test_acknowledgement.

It prints a line when a transcription starts, and ends it when it reads a line.
"""

import sys

from adapters.inbound.rabbitmq_server import RabbitMQServer
from adapters.outbound.rabbitmq_client import RabbitMQClient
from core.services.audio_service import AudioService
from core.services.request_service import RequestService
from core.services.stt_service import SttService


class FakeTranscriber:
    def process_audio(self, audio_data: bytes, language: str) -> str:
        print("transcribing", flush=True)
        sys.stdin.readline()
        return audio_data.decode()


if __name__ == "__main__":
    audio_service = AudioService(RequestService(), "localhost:8080", ("user", "pass"))
    RabbitMQServer(SttService(audio_service, FakeTranscriber(), RabbitMQClient()))
