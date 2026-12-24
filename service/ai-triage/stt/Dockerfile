FROM python:3.12-slim

WORKDIR /app
RUN pip install --no-cache-dir faster-whisper==1.2.1 av==16.1.0 \
    fastapi==0.135.1 uvicorn==0.41.0 python-multipart==0.0.22

ADD --chmod=644 https://modelscope.cn/models/Systran/faster-whisper-base/resolve/master/config.json /models/whisper-base/config.json
ADD --chmod=644 --checksum=sha256:d01c3014881c9c6f3133c182f3d2887eb6ca1c789a7538c5c007196857a0a6a9 https://modelscope.cn/models/Systran/faster-whisper-base/resolve/master/model.bin /models/whisper-base/model.bin
ADD --chmod=644 https://modelscope.cn/models/Systran/faster-whisper-base/resolve/master/tokenizer.json /models/whisper-base/tokenizer.json
ADD --chmod=644 https://modelscope.cn/models/Systran/faster-whisper-base/resolve/master/vocabulary.txt /models/whisper-base/vocabulary.txt
RUN chmod 755 /models /models/whisper-base

RUN pip install --no-cache-dir opencc-python-reimplemented==0.1.7
COPY app.py .
ENV HF_HUB_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1
USER 65532
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000", "--no-access-log", "--limit-concurrency", "8"]
