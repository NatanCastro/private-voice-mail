"""RequestService and AudioService against a local HTTP server."""

import socket
from base64 import b64encode
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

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


CREDENTIALS = ("uploader", "p@ss:/wórd")
AUTHORIZATION = "Basic " + b64encode(":".join(CREDENTIALS).encode()).decode()


@pytest.fixture
def start_server():
    """Start servers that record the requests, and return their address."""
    servers = []

    def start(location: str | None = None) -> tuple[str, list]:
        requests = []

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                requests.append((self.path, self.headers.get("Authorization")))
                self.send_response(302 if location else 200)
                if location:
                    self.send_header("Location", location)
                self.send_header("Content-Length", "5")
                self.end_headers()
                self.wfile.write(b"audio")

            def log_message(self, *args):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        Thread(target=server.serve_forever, args=(0.05,), daemon=True).start()
        servers.append(server)
        return f"127.0.0.1:{server.server_port}", requests

    yield start
    for server in servers:
        server.shutdown()
        server.server_close()


def test_audio_service(http_server):
    service = AudioService(RequestService(), "files:80", CREDENTIALS)
    assert service.get(http_server(200, b"audio")) == Ok(b"audio")
    # An error page must not be taken for the audio
    assert isinstance(service.get(http_server(404, b"not found")), Err)
    assert service.get("audio.mp3") == Err("Provided url is invalid")
    assert service.get("http://files:port/a.mp3") == Err("Provided url is invalid")


def test_credentials_for_the_file_server(start_server):
    server, requests = start_server()
    service = AudioService(RequestService(), server, CREDENTIALS)
    assert service.get(f"http://{server}/files/a.mp3") == Ok(b"audio")
    assert requests == [("/files/a.mp3", AUTHORIZATION)]


def test_no_credentials_for_other_servers(start_server):
    server, server_requests = start_server()
    other, requests = start_server()
    service = AudioService(RequestService(), server, CREDENTIALS)
    assert service.get(f"http://{other}/files/a.mp3") == Ok(b"audio")
    assert requests == [("/files/a.mp3", None)]

    # Ambiguous on purpose, to look like the file server
    for url in (
        f"http://{server}@{other}/a",
        f"http://{other}\\@{server}/a",
        f"http://{other}#@{server}/a",
        f"http://{other}?@{server}/a",
        f"http://{other}/@{server}/a",
    ):
        service.get(url)
    assert AUTHORIZATION not in [authorization for _, authorization in requests]


def test_internal_file_server(start_server):
    server, requests = start_server()
    other, other_requests = start_server()
    service = AudioService(RequestService(), "localhost:8080", CREDENTIALS, server)
    # It is the only server that gets requests, whatever the message says
    assert service.get("http://localhost:8080/files/a.mp3") == Ok(b"audio")
    assert service.get(f"http://{other}/files/b.mp3") == Ok(b"audio")
    assert requests == [
        ("/files/a.mp3", AUTHORIZATION),
        ("/files/b.mp3", AUTHORIZATION),
    ]
    assert other_requests == []


def test_credentials_do_not_follow_redirects(start_server):
    other, other_requests = start_server()
    server, _ = start_server(location=f"http://{other}/files/a.mp3")
    service = AudioService(RequestService(), server, CREDENTIALS)
    assert isinstance(service.get(f"http://{server}/files/a.mp3"), Err)
    assert other_requests == []


def test_credentials_do_not_go_through_proxies(start_server, monkeypatch):
    server, requests = start_server()
    proxy, proxy_requests = start_server()
    monkeypatch.setenv("NO_PROXY", "")
    monkeypatch.setenv("no_proxy", "")
    monkeypatch.setenv("http_proxy", f"http://{proxy}")
    service = AudioService(RequestService(), server, CREDENTIALS)
    assert service.get(f"http://{server}/files/a.mp3") == Ok(b"audio")
    assert len(requests) == 1
    assert proxy_requests == []
