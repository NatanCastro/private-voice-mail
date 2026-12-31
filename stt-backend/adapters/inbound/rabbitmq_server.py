import time
from loguru import logger
import pika
from threading import Thread
from pika import exceptions as pk_exceptions
from pika import spec as pk_spec
from pika.adapters.blocking_connection import BlockingChannel

from adapters.rabbitmq_config import STT_REQUEST_QUEUE, connection_parameters
from core.model.stt import stt_request_from_string
from core.services.stt_service import SttService


class RabbitMQServer:
    def __init__(self, stt_service: SttService):
        self._stt_service = stt_service

        self._connection_params = connection_parameters()
        self._server_thread = Thread(target=self._run_server)
        self._server_thread.start()
        logger.info("RabbitMQ server started")

    def _run_server(self) -> None:
        delay = 1
        while True:
            try:
                self._setup_connection()
                delay = 1
                self._channel.start_consuming()
            except pk_exceptions.AMQPChannelError as err:
                logger.error(f"Channel error: {err}, stopping server.")
                break
            except pk_exceptions.AMQPConnectionError as err:
                logger.warning(f"Connection error: {err!r}, retrying in {delay}s...")
                time.sleep(delay)
                delay = min(delay * 2, 16)

    def _setup_connection(self):
        self._connection = pika.BlockingConnection(self._connection_params)
        self._channel = self._connection.channel()
        self._channel.queue_declare(STT_REQUEST_QUEUE, durable=True)
        # Requests are processed one at a time, so leave the rest in the queue
        self._channel.basic_qos(prefetch_count=1)
        self._channel.basic_consume(
            queue=STT_REQUEST_QUEUE,
            on_message_callback=self._process_request,
        )

    def _process_request(
        self,
        ch: BlockingChannel,
        method: pk_spec.Basic.Deliver,
        properties: pk_spec.BasicProperties,
        body: bytes,
    ) -> None:
        try:
            request = stt_request_from_string(body.decode()).unwrap()
        except Exception as e:
            logger.error(f"Failed to process request: {e}")
            # It would fail again, so don't put it back in the queue
            ch.basic_reject(method.delivery_tag, requeue=False)
            return

        self._stt_service.add_task(
            request, lambda published: self._finish_request(ch, method, published)
        )
        logger.info("Task added to STT service")

    def _finish_request(
        self, ch: BlockingChannel, method: pk_spec.Basic.Deliver, published: bool
    ) -> None:
        def finish():
            if published:
                ch.basic_ack(method.delivery_tag)
            else:
                ch.basic_nack(method.delivery_tag, requeue=True)

        # Called from the processing thread, but a pika channel can only be
        # used from the thread that runs its connection
        try:
            ch.connection.add_callback_threadsafe(finish)
        except pk_exceptions.ConnectionWrongStateError:
            logger.warning("Connection lost, the broker will deliver the request again")
