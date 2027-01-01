from loguru import logger
import pika

from adapters.rabbitmq_config import STT_RESPONSE_QUEUE, connection_parameters
from core.ports.message_publisher import IMessagePublisher


class RabbitMQClient(IMessagePublisher):
    def __init__(self):
        self._connection_params = connection_parameters()

        # Connect once at startup to fail fast and declare the queue
        with pika.BlockingConnection(self._connection_params) as connection:
            connection.channel().queue_declare(
                queue=STT_RESPONSE_QUEUE, durable=True
            )
        logger.info("RabbitMQ client has started")

    def send_message(self, message: str) -> None:
        # A BlockingConnection only answers heartbeats while it is being used,
        # so a connection kept open during a long transcription is dropped by
        # the broker. Opening one per message avoids that.
        logger.info(message)
        with pika.BlockingConnection(self._connection_params) as connection:
            channel = connection.channel()
            # Raise if the broker doesn't accept the message, because the
            # request is only acknowledged after its response is published
            channel.confirm_delivery()
            channel.basic_publish(
                exchange="",
                routing_key=STT_RESPONSE_QUEUE,
                body=message,
                # Survive a RabbitMQ restart
                properties=pika.BasicProperties(
                    delivery_mode=pika.DeliveryMode.Persistent
                ),
                mandatory=True,
            )
