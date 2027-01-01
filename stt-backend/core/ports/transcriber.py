class ITranscriber:
    def process_audio(self, audio_data: bytes, language: str) -> str:
        raise NotImplementedError()
