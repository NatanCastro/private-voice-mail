import importlib

import pytest

from adapters import rabbitmq_config

VARIABLES = [
    "RABBITMQ_SERVER",
    "RABBITMQ_USER",
    "RABBITMQ_PASSWORD",
    "STT_REQUEST_QUEUE",
    "STT_RESPONSE_QUEUE",
]


@pytest.fixture
def load(monkeypatch):
    """Load the module again with other variables, which it reads on import."""

    def load(**variables):
        for name in VARIABLES:
            monkeypatch.delenv(name, raising=False)
        for name, value in variables.items():
            monkeypatch.setenv(name, value)
        return importlib.reload(rabbitmq_config)

    yield load
    monkeypatch.undo()
    importlib.reload(rabbitmq_config)


@pytest.mark.parametrize("variables", [{}, dict.fromkeys(VARIABLES, "")])
def test_defaults(load, variables):
    config = load(**variables)
    parameters = config.connection_parameters()
    assert (parameters.host, parameters.port) == ("localhost", 5672)
    assert parameters.credentials.username == "user"
    assert parameters.credentials.password == "password"
    assert config.STT_REQUEST_QUEUE == "stt_request"
    assert config.STT_RESPONSE_QUEUE == "stt_response"


def test_variables(load):
    config = load(
        RABBITMQ_SERVER="broker:1234",
        RABBITMQ_USER="me",
        RABBITMQ_PASSWORD="p@ss:/word",
        STT_REQUEST_QUEUE="requests",
        STT_RESPONSE_QUEUE="responses",
    )
    parameters = config.connection_parameters()
    assert (parameters.host, parameters.port) == ("broker", 1234)
    assert parameters.credentials.username == "me"
    assert parameters.credentials.password == "p@ss:/word"
    assert config.STT_REQUEST_QUEUE == "requests"
    assert config.STT_RESPONSE_QUEUE == "responses"


@pytest.mark.parametrize(
    "server, expected",
    [("broker", ("broker", 5672)), ("[::1]:1234", ("::1", 1234))],
)
def test_server(load, server, expected):
    parameters = load(RABBITMQ_SERVER=server).connection_parameters()
    assert (parameters.host, parameters.port) == expected


@pytest.mark.parametrize(
    "server", ["amqp://broker", "broker:port", "broker:0", "broker:70000", ":5672"]
)
def test_invalid_server(load, server):
    with pytest.raises(ValueError, match="Invalid RABBITMQ_SERVER"):
        load(RABBITMQ_SERVER=server)
