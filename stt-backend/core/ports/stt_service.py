from queue import Queue
from threading import Thread
from typing import NoReturn

from result import Result

from core.model.stt import SttRequest
from core.ports.audio_service import IAudioService
from core.ports.message_publisher import IMessagePublisher
from core.ports.transcriber import ITranscriber


class ISttService:
    _task_queue: Queue[SttRequest]
    _audio_service: IAudioService
    _transcriber: ITranscriber
    _message_publisher: IMessagePublisher
    _processing_thread: Thread

    def __init__(
        self,
        audio_service: IAudioService,
        transcriber: ITranscriber,
        message_publisher: IMessagePublisher,
    ) -> None:
        raise NotImplementedError()

    def add_task(self, task: SttRequest) -> None:
        raise NotImplementedError()

    def _process_tasks(self) -> NoReturn:
        raise NotImplementedError()

    def _process_stt(self, url: str, language: str) -> Result[str, str]:
        raise NotImplementedError()
