FROM python:3.12-slim

WORKDIR /app
RUN pip install --no-cache-dir --no-deps rapidocr-onnxruntime==1.4.4 \
    && pip install --no-cache-dir onnxruntime opencv-python-headless numpy pyclipper six shapely pyyaml pillow tqdm \
    fastapi==0.135.1 uvicorn==0.41.0 python-multipart==0.0.22

COPY app.py .
ENV PYTHONDONTWRITEBYTECODE=1
USER 65532
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000", "--no-access-log", "--limit-concurrency", "8"]
