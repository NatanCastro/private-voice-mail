import pytest

from adapters.outbound.whisper_model import whisper_model_id


@pytest.mark.parametrize("name", [None, "", "large-v3-turbo"])
def test_default_model(name):
    assert whisper_model_id(name) == "openai/whisper-large-v3-turbo"


def test_smaller_model():
    assert whisper_model_id("small") == "openai/whisper-small"


@pytest.mark.parametrize("name", ["smal", "small.en", "openai/whisper-small", " "])
def test_unknown_model(name):
    with pytest.raises(ValueError, match="WHISPER_MODEL must be one of tiny, base"):
        whisper_model_id(name)
