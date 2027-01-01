import json

import pytest
from result import Err, Ok

from core.model.stt import (
    SttRequest,
    SttResult,
    SttResultFailure,
    SttResultSuccess,
    stt_request_from_string,
)

AUDIO_ID = "7f9c24e8-3b12-4fef-91e0-5a2d8c1b6f3a"
VALID = {
    "audio_id": AUDIO_ID,
    "audio_url": "http://localhost:8080/files/a.mp3",
    "language": "portuguese",
}


def test_valid_request():
    assert stt_request_from_string(json.dumps(VALID)) == Ok(SttRequest(**VALID))


@pytest.mark.parametrize(
    "data",
    [
        "not json",
        "[]",
        *(json.dumps({k: v for k, v in VALID.items() if k != name}) for name in VALID),
        json.dumps(VALID | {"language": 1}),
        json.dumps(VALID | {"audio_id": "1"}),
        json.dumps(VALID | {"audio_url": "file:///etc/passwd"}),
    ],
)
def test_invalid_request(data):
    assert isinstance(stt_request_from_string(data), Err)


def test_success_response():
    # Quotes and line breaks would break the message if it wasn't real JSON
    transcript = 'Olá, "mundo"\ntudo bem?'
    result = SttResult(AUDIO_ID, "Ok", SttResultSuccess(transcript))
    assert json.loads(str(result)) == {
        "audio_id": AUDIO_ID,
        "status": "Ok",
        "transcript": transcript,
    }


def test_failure_response():
    result = SttResult(AUDIO_ID, "Failure", SttResultFailure("no audio"))
    assert json.loads(str(result)) == {
        "audio_id": AUDIO_ID,
        "status": "Failure",
        "error": "no audio",
    }
