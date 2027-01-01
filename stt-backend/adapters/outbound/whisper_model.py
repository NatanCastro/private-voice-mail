"""Choice of the Whisper model. It is apart from the service, which needs torch."""

DEFAULT_MODEL = "large-v3-turbo"
# Only the models that understand Portuguese: the ".en" ones don't
MODELS = ("tiny", "base", "small", "medium", "large-v3-turbo", "large-v3")


def whisper_model_id(name: str | None) -> str:
    """Return the Hugging Face id of a model. An empty name is the default one."""
    name = name or DEFAULT_MODEL
    if name not in MODELS:
        raise ValueError(
            f"WHISPER_MODEL must be one of {', '.join(MODELS)}, not {name!r}"
        )
    return f"openai/whisper-{name}"
