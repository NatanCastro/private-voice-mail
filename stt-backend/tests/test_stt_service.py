import json
from functools import partial
from queue import Queue
from threading import Thread

import pytest
from result import Err, Ok

from core.model.stt import SttRequest
from core.services import stt_service
from core.services.stt_service import SttService

REQUEST = SttRequest(
    "7f9c24e8-3b12-4fef-91e0-5a2d8c1b6f3a", "http://files/a.mp3", "portuguese"
)


class FakeAudioService:
    result = Ok(b"audio")

    def get(self, url):
        assert url == REQUEST.audio_url
        return self.result


class FakeTranscriber:
    error = None

    def process_audio(self, audio_data, language):
        assert (audio_data, language) == (b"audio", REQUEST.language)
        if self.error:
            raise self.error
        return "olá"


class FakePublisher:
    error = None

    def __init__(self):
        self.messages = []

    def send_message(self, message):
        if self.error:
            raise self.error
        self.messages.append(json.loads(message))


class Env:
    def __init__(self):
        self.audio = FakeAudioService()
        self.transcriber = FakeTranscriber()
        self.publisher = FakePublisher()
        self.service = SttService(self.audio, self.transcriber, self.publisher)

    def process(self) -> tuple[bool, list[dict]]:
        """Process REQUEST. Return the on_done argument, and the messages that
        were already published when it was called."""
        done = Queue()
        self.service.add_task(
            REQUEST, lambda published: done.put((published, [*self.publisher.messages]))
        )
        return done.get(timeout=5)


@pytest.fixture
def env(monkeypatch):
    # The service's thread never ends, so pytest can only exit if it's a daemon
    monkeypatch.setattr(stt_service, "Thread", partial(Thread, daemon=True))
    return Env()


def failure(error: str) -> dict:
    return {"audio_id": REQUEST.audio_id, "status": "Failure", "error": error}


SUCCESS = {"audio_id": REQUEST.audio_id, "status": "Ok", "transcript": "olá"}


def test_success(env):
    assert env.process() == (True, [SUCCESS])


def test_download_failure(env):
    env.audio.result = Err("no audio")
    assert env.process() == (True, [failure("no audio")])


def test_transcriber_exception(env):
    env.transcriber.error = RuntimeError("out of memory")
    error = "Something went wrong while transcribing the audio"
    assert env.process() == (True, [failure(error)])


def test_publish_failure(env):
    env.publisher.error = ConnectionError("no broker")
    assert env.process() == (False, [])

    # And the next request is still processed
    env.publisher.error = None
    assert env.process() == (True, [SUCCESS])
