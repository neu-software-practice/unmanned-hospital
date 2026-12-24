from io import BytesIO

from av.error import FFmpegError
from fastapi import FastAPI, HTTPException, UploadFile
from faster_whisper import WhisperModel
from opencc import OpenCC

MAX_RECORDING_BYTES = 2 * 1024 * 1024
TRANSCRIPTION_PROMPT = "简体中文普通话。患者描述身体不舒服的部位、症状和持续时间。"
SYMPTOM_HOTWORDS = "发热、咳嗽、咽痛、胸闷、头晕、腹痛、腹泻、恶心、皮疹、长痘、瘙痒、鼻塞、乏力。"

model = WhisperModel("/models/whisper-base", device="cpu", compute_type="int8", cpu_threads=4)
simplified_chinese = OpenCC("t2s")
app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)


@app.get("/readyz")
def ready() -> dict[str, str]:
    return {"status": "ready"}


@app.post("/v1/audio/transcriptions")
def transcribe(file: UploadFile) -> dict[str, str]:
    recording = file.file.read(MAX_RECORDING_BYTES + 1)
    if not recording or len(recording) > MAX_RECORDING_BYTES:
        raise HTTPException(status_code=400, detail="Recording must be between 1 byte and 2 MiB")

    try:
        segments, _ = model.transcribe(
            BytesIO(recording),
            language="zh",
            beam_size=5,
            initial_prompt=TRANSCRIPTION_PROMPT,
            hotwords=SYMPTOM_HOTWORDS,
        )
        text = "".join(segment.text for segment in segments).strip()
    except (FFmpegError, ValueError) as error:
        raise HTTPException(status_code=400, detail="Invalid recording") from error
    return {"text": simplified_chinese.convert(text)}
