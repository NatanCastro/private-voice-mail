import json
from dataclasses import dataclass
from typing import Literal
from uuid import UUID

from result import Err, Ok, Result


@dataclass
class SttRequest:
    audio_id: str
    audio_url: str
    language: str


def stt_request_from_string(data: str) -> Result[SttRequest, str]:
    try:
        fields = json.loads(data)
    except ValueError as e:
        return Err(f"Invalid JSON: {e}")
    if not isinstance(fields, dict):
        return Err("Request is not a JSON object")

    for name in ("audio_id", "audio_url", "language"):
        if not isinstance(fields.get(name), str):
            return Err(f"Missing or non-string field: {name}")

    try:
        UUID(fields["audio_id"])
    except ValueError:
        return Err("Invalid audio id")
    if not fields["audio_url"].startswith(("https://", "http://")):
        return Err("Invalid audio url")

    return Ok(SttRequest(fields["audio_id"], fields["audio_url"], fields["language"]))


@dataclass
class SttResultSuccess:
    transcript: str


@dataclass
class SttResultFailure:
    message: str


@dataclass
class SttResult:
    audio_id: str
    status: Literal["Ok"] | Literal["Failure"]
    data: SttResultSuccess | SttResultFailure

    def __str__(self) -> str:
        message = {"audio_id": self.audio_id, "status": self.status}
        match self.data:
            case SttResultSuccess():
                message["transcript"] = self.data.transcript
            case SttResultFailure():
                message["error"] = self.data.message

        return json.dumps(message, ensure_ascii=False)
