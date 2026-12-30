import os
from loguru import logger
import pika


class RabbitMQClient:
    def __init__(self):
        username = os.environ.get("RABBITMQ_USERNAME") or "user"
        password = os.environ.get("RABBITMQ_PASSWORD") or "password"
        credentials = pika.PlainCredentials(username, password)
        self._connection_params = pika.ConnectionParameters(
            host="localhost", credentials=credentials
        )

        # Connect once at startup to fail fast and declare the queue
        with pika.BlockingConnection(self._connection_params) as connection:
            connection.channel().queue_declare(queue="stt_response", durable=True)
        logger.info("RabbitMQ client has started")

    def send_message(self, message: str):
        # A BlockingConnection only answers heartbeats while it is being used,
        # so a connection kept open during a long transcription is dropped by
        # the broker. Opening one per message avoids that.
        logger.info(message)
        with pika.BlockingConnection(self._connection_params) as connection:
            connection.channel().basic_publish(
                exchange="", routing_key="stt_response", body=message
            )
