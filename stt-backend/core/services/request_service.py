from loguru import logger
import requests
from requests.exceptions import InvalidSchema, InvalidURL, MissingSchema
from result import Err, Ok, Result

from core.exceptions.request_exception import RequestError, RequestErrorCode
from core.ports.request_service import IRequestService, ResponseKind, T

# Seconds to connect, and to wait for more data
REQUEST_TIMEOUT = 30


class RequestService(IRequestService):
    def __init__(self):
        logger.info("RequestService started")

    def get(
        self,
        url: str,
        response_kind: ResponseKind,
        credentials: tuple[str, str] | None = None,
    ) -> Result[T, RequestError]:
        """credentials are the user and password for the server in url. They
        are sent to no other: not to a proxy, and not across redirects."""
        try:
            if credentials is None:
                response = requests.get(url, timeout=REQUEST_TIMEOUT)
            else:
                response = self._get_with_credentials(url, credentials)
            response.raise_for_status()

            match response_kind:
                case ResponseKind.JSON:
                    json_data = response.json()  # Expect dict
                    return Ok(json_data)  # Return Ok with dict type
                case ResponseKind.RAW:
                    return Ok(bytes(response.content))  # Return Ok with bytes type
                case _:
                    raise ValueError("Unsupported ResponseKind")

        except Exception as e:
            match e:
                case InvalidURL() | InvalidSchema() | MissingSchema():
                    return Err(RequestError(str(e), RequestErrorCode.INVALID_URL))
                case requests.JSONDecodeError():
                    return Err(
                        RequestError(str(e), RequestErrorCode.PROCESSING_RESPONSE)
                    )
                case _:
                    return Err(RequestError(str(e), RequestErrorCode.EXTERNAL_ERROR))

    def _get_with_credentials(
        self, url: str, credentials: tuple[str, str]
    ) -> requests.Response:
        user, password = credentials
        with requests.Session() as session:
            # Ignore the proxies set in the environment
            session.trust_env = False
            response = session.get(
                url,
                timeout=REQUEST_TIMEOUT,
                # As bytes, because requests can only encode Latin-1
                auth=(user.encode(), password.encode()),
                allow_redirects=False,
            )
        if response.is_redirect:
            raise requests.TooManyRedirects("Unexpected redirect", response=response)
        return response
