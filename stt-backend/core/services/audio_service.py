from urllib.parse import SplitResult, urlsplit

from loguru import logger
from result import Err, Ok, Result
from core.exceptions.request_exception import RequestErrorCode
from core.ports.audio_service import IAudioService
from core.ports.request_service import IRequestService, ResponseKind


def _address(url: SplitResult) -> tuple[str | None, int | None]:
    default_port = {"http": 80, "https": 443}.get(url.scheme)
    return url.hostname, default_port if url.port is None else url.port


class AudioService(IAudioService):
    def __init__(
        self,
        request_service: IRequestService,
        file_server: str,
        credentials: tuple[str, str],
        internal_file_server: str | None = None,
    ):
        """credentials are the user and password of the file server.

        file_server ("host:port") is its address in the audio URLs, and only
        those URLs get the credentials. internal_file_server, if set, replaces
        the address in every URL, for when it can't be reached from here, as in
        a container."""
        self.request_service = request_service
        self._file_server = file_server
        self._credentials = credentials
        self._internal_file_server = internal_file_server
        logger.info("AudioService started")

    def _resolve(self, url: str) -> tuple[str, tuple[str, str] | None]:
        """Return the URL to request, and the credentials if they can be sent
        to it. Raise ValueError if the URL is invalid."""
        parts = urlsplit(url)
        server = self._internal_file_server
        if not server and _address(parts) == _address(
            urlsplit(f"{parts.scheme}://{self._file_server}")
        ):
            server = self._file_server
        if not server:
            return url, None
        # The address is always replaced, even by an equal one: URLs made to be
        # understood differently by each library can't choose who gets the
        # credentials.
        return parts._replace(netloc=server).geturl(), self._credentials

    def get(self, url: str) -> Result[bytes, str]:
        try:
            url, credentials = self._resolve(url)
        except ValueError as e:
            logger.error(f"Invalid audio url {url!r}: {e}")
            return Err("Provided url is invalid")

        result = self.request_service.get(url, ResponseKind.RAW, credentials)

        match result:
            case Ok(audio_bytes):
                return Ok(audio_bytes)
            case Err(err):
                logger.error(err)
                match err.error_code():
                    case RequestErrorCode.INVALID_URL:
                        return Err("Provided url is invalid")
                    case (
                        RequestErrorCode.PROCESSING_RESPONSE
                        | RequestErrorCode.EXTERNAL_ERROR
                    ):
                        return Err("Something went wrong while fetching the audio file")
                    case _:
                        return Err("Something went wrong")
