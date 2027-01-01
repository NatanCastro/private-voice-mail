"""RequestService and AudioService against a local HTTP server."""

import socket

import pytest
from result import Err, Ok

from core.exceptions.request_exception import RequestErrorCode
from core.ports.request_service import ResponseKind
from core.services.audio_service import AudioService
from core.services.request_service import RequestService


@pytest.fixture(autouse=True)
def no_proxy(monkeypatch):
    # requests would send even local requests to a proxy set in the environment
    monkeypatch.setenv("NO_PROXY", "*")


@pytest.fixture
def unreachable_url():
    # Bound but not listening, so connections are refused and nobody else can
    # take the port during the test
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        yield f"http://127.0.0.1:{s.getsockname()[1]}/audio.mp3"


def test_raw_response(http_server):
    url = http_server(200, b"\x00\xffaudio")
    assert RequestService().get(url, ResponseKind.RAW) == Ok(b"\x00\xffaudio")


def test_json_response(http_server):
    url = http_server(200, b'{"a": 1}')
    assert RequestService().get(url, ResponseKind.JSON) == Ok({"a": 1})


def test_invalid_json_response(http_server):
    result = RequestService().get(http_server(200, b"audio"), ResponseKind.JSON)
    assert result.unwrap_err().error_code() == RequestErrorCode.PROCESSING_RESPONSE


@pytest.mark.parametrize("status", [404, 500])
def test_http_error(http_server, status):
    result = RequestService().get(http_server(status, b"error"), ResponseKind.RAW)
    assert result.unwrap_err().error_code() == RequestErrorCode.EXTERNAL_ERROR


def test_unreachable_server(unreachable_url):
    result = RequestService().get(unreachable_url, ResponseKind.RAW)
    assert result.unwrap_err().error_code() == RequestErrorCode.EXTERNAL_ERROR


def test_server_that_never_answers(monkeypatch):
    monkeypatch.setattr("core.services.request_service.REQUEST_TIMEOUT", 0.2)
    # Listening, so the connection is accepted, but nobody answers
    with socket.create_server(("127.0.0.1", 0)) as s:
        url = f"http://127.0.0.1:{s.getsockname()[1]}/audio.mp3"
        result = RequestService().get(url, ResponseKind.RAW)
    assert result.unwrap_err().error_code() == RequestErrorCode.EXTERNAL_ERROR


@pytest.mark.parametrize("url", ["audio.mp3", "ftp://localhost/audio.mp3", "http://"])
def test_invalid_url(url):
    result = RequestService().get(url, ResponseKind.RAW)
    assert result.unwrap_err().error_code() == RequestErrorCode.INVALID_URL


def test_audio_service(http_server):
    service = AudioService(RequestService())
    assert service.get(http_server(200, b"audio")) == Ok(b"audio")
    # An error page must not be taken for the audio
    assert isinstance(service.get(http_server(404, b"not found")), Err)
    assert service.get("audio.mp3") == Err("Provided url is invalid")
