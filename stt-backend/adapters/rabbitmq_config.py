import os

import pika

# These names must match the STT_*_QUEUE variables of the Go backend
STT_REQUEST_QUEUE = "stt_request"
STT_RESPONSE_QUEUE = "stt_response"


def connection_parameters() -> pika.ConnectionParameters:
    username = os.environ.get("RABBITMQ_USERNAME") or "user"
    password = os.environ.get("RABBITMQ_PASSWORD") or "password"
    credentials = pika.PlainCredentials(username, password)
    return pika.ConnectionParameters(host="localhost", credentials=credentials)
