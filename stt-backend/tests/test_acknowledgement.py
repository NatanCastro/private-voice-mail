"""Needs a real RabbitMQ, given as host:port in TEST_RABBITMQ_SERVER. The
credentials come from RABBITMQ_USER and RABBITMQ_PASSWORD, as in the service."""

import json
import os
import subprocess
import sys
import time
from pathlib import Path
from queue import Queue
from threading import Thread
from uuid import uuid4

import pika
import pytest

SERVER = os.environ.get("TEST_RABBITMQ_SERVER")
pytestmark = pytest.mark.skipif(not SERVER, reason="TEST_RABBITMQ_SERVER is not set")

TIMEOUT = 20


class Worker:
    """The service in its own process, since its threads never end."""

    def __init__(self, env: dict[str, str]):
        self._process = subprocess.Popen(
            [sys.executable, "-m", "tests.worker"],
            cwd=Path(__file__).parent.parent,
            env=env,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
        )
        self._lines = Queue()
        Thread(target=self._read, daemon=True).start()

    def _read(self):
        for line in self._process.stdout:
            self._lines.put(line)

    def wait_for_transcription(self):
        assert self._lines.get(timeout=TIMEOUT) == "transcribing\n"

    def finish_transcription(self):
        self._process.stdin.write("\n")
        self._process.stdin.flush()

    def kill(self):
        self._process.kill()
        self._process.wait()


@pytest.fixture
def queues():
    suffix = uuid4()
    return f"test_request_{suffix}", f"test_response_{suffix}"


@pytest.fixture
def channel(queues):
    host, port = SERVER.rsplit(":", 1)
    credentials = pika.PlainCredentials(
        os.environ.get("RABBITMQ_USER") or "user",
        os.environ.get("RABBITMQ_PASSWORD") or "password",
    )
    parameters = pika.ConnectionParameters(host, int(port), credentials=credentials)
    with pika.BlockingConnection(parameters) as connection:
        channel = connection.channel()
        for queue in queues:
            channel.queue_declare(queue, durable=True)
        yield channel
        for queue in queues:
            channel.queue_delete(queue)


@pytest.fixture
def start_worker(channel, queues):
    env = os.environ | {
        "RABBITMQ_SERVER": SERVER,
        "STT_REQUEST_QUEUE": queues[0],
        "STT_RESPONSE_QUEUE": queues[1],
        "NO_PROXY": "*",
    }
    workers = []

    def start() -> Worker:
        workers.append(Worker(env))
        return workers[-1]

    yield start
    for worker in workers:
        worker.kill()


def wait_for_response(channel, queue: str) -> dict:
    deadline = time.monotonic() + TIMEOUT
    while time.monotonic() < deadline:
        method, _, body = channel.basic_get(queue, auto_ack=True)
        if method:
            return json.loads(body)
        time.sleep(0.05)
    pytest.fail(f"no message in {queue}")


def test_request_is_kept_until_the_response_is_published(
    channel, queues, start_worker, http_server
):
    request_queue, response_queue = queues
    audio_id, last_id = str(uuid4()), str(uuid4())
    request = {
        "audio_id": audio_id,
        "audio_url": http_server(200, b"hello"),
        "language": "portuguese",
    }
    channel.basic_publish("", request_queue, json.dumps(request))

    # Killed before the response: the request goes to the next worker
    first = start_worker()
    first.wait_for_transcription()
    first.kill()

    second = start_worker()
    second.wait_for_transcription()
    second.finish_transcription()
    assert wait_for_response(channel, response_queue) == {
        "audio_id": audio_id,
        "status": "Ok",
        "transcript": "hello",
    }

    # The worker takes one request at a time, so it only gets another one after
    # acknowledging the first
    channel.basic_publish(
        "", request_queue, json.dumps(request | {"audio_id": last_id})
    )
    second.wait_for_transcription()
    second.finish_transcription()
    assert wait_for_response(channel, response_queue)["audio_id"] == last_id


def test_invalid_request_is_discarded(channel, queues, start_worker, http_server):
    request_queue, response_queue = queues
    audio_id = str(uuid4())
    request = {
        "audio_id": audio_id,
        "audio_url": http_server(200, b"hello"),
        "language": "portuguese",
    }
    channel.basic_publish("", request_queue, "not json")
    channel.basic_publish("", request_queue, json.dumps(request))

    worker = start_worker()
    worker.wait_for_transcription()
    worker.finish_transcription()
    assert wait_for_response(channel, response_queue)["audio_id"] == audio_id
