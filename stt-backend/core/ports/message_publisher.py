class IMessagePublisher:
    def send_message(self, message: str) -> None:
        raise NotImplementedError()
