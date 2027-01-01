from queue import Queue
from threading import Thread
from typing import Callable

from loguru import logger
from result import Err, Ok, Result

from core.model.stt import SttRequest, SttResult, SttResultFailure, SttResultSuccess
from core.ports.audio_service import IAudioService
from core.ports.message_publisher import IMessagePublisher
from core.ports.stt_service import ISttService
from core.ports.transcriber import ITranscriber


class SttService(ISttService):
    def __init__(
        self,
        audio_service: IAudioService,
        transcriber: ITranscriber,
        message_publisher: IMessagePublisher,
    ) -> None:
        self._audio_service = audio_service
        self._transcriber = transcriber
        self._message_publisher = message_publisher
        self._task_queue = Queue[tuple[SttRequest, Callable[[bool], None]]]()
        self._processing_thread = Thread(target=self._process_tasks)
        self._processing_thread.start()
        logger.info("SttService started")

    def add_task(self, task: SttRequest, on_done: Callable[[bool], None]) -> None:
        """Queue a task. on_done is called from the processing thread, with
        whether the response was published."""
        self._task_queue.put((task, on_done))

    def _process_tasks(self):
        while True:
            task, on_done = self._task_queue.get()
            published = False

            try:
                transcript_result = self._process_stt(task.audio_url, task.language)
                match transcript_result:
                    case Ok(transcript):
                        response = SttResult(
                            task.audio_id,
                            "Ok",
                            SttResultSuccess(transcript),
                        )
                    case Err(err):
                        response = SttResult(
                            task.audio_id, "Failure", SttResultFailure(err)
                        )
                self._message_publisher.send_message(response.__str__())
                published = True
            except Exception as e:
                logger.error(f"Failed to process task: {e}")
            finally:
                on_done(published)
                self._task_queue.task_done()

    def _process_stt(self, url: str, language: str) -> Result[str, str]:
        audio_data = self._audio_service.get(url)
        match audio_data:
            case Ok(data):
                try:
                    return Ok(self._transcriber.process_audio(data, language))
                except Exception as e:
                    logger.error(f"Failed to transcribe audio: {e}")
                    return Err("Something went wrong while transcribing the audio")
            case Err(err):
                return Err(err)
