FROM python:3.12-slim-bookworm AS build
RUN pip install --no-cache-dir poetry==1.8.3 poetry-plugin-export==1.8.0
WORKDIR /src
COPY pyproject.toml poetry.lock ./
RUN poetry export --without-hashes -o locked.txt

# The locked torch comes with several GB of CUDA libraries, so install the same
# version from the CPU index and leave out the packages that only CUDA needs.
ARG TORCH_INDEX_URL=https://download.pytorch.org/whl/cpu
RUN python -m venv /venv && \
  grep '^torch==' locked.txt > torch.txt && \
  grep -vE '^(torch|triton|nvidia-[a-z0-9-]+)==' locked.txt > others.txt && \
  /venv/bin/pip install --no-cache-dir -r others.txt && \
  /venv/bin/pip install --no-cache-dir -r torch.txt --index-url "$TORCH_INDEX_URL"

FROM python:3.12-slim-bookworm
RUN apt-get update && \
  apt-get install -y --no-install-recommends ffmpeg && \
  rm -rf /var/lib/apt/lists/*
# The cache folder must exist with this owner: a new volume copies it
RUN useradd --create-home app && \
  install -d -o app -g app /home/app/.cache/huggingface
COPY --from=build /venv /venv
WORKDIR /app
COPY main.py ./
COPY adapters ./adapters
COPY core ./core
COPY audio_samples ./audio_samples
ENV PATH=/venv/bin:$PATH \
  PYTHONUNBUFFERED=1 \
  HF_HOME=/home/app/.cache/huggingface
USER app
CMD ["python", "main.py"]
