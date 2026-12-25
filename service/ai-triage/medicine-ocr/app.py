from io import BytesIO

from fastapi import FastAPI, HTTPException, UploadFile
import numpy as np
from PIL import Image, ImageOps, UnidentifiedImageError
from rapidocr_onnxruntime import RapidOCR

MAX_IMAGE_BYTES = 2 * 1024 * 1024
Image.MAX_IMAGE_PIXELS = 16_000_000

ocr = RapidOCR(intra_op_num_threads=2, inter_op_num_threads=1)
app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)


@app.get("/readyz")
def ready() -> dict[str, str]:
    return {"status": "ready"}


@app.post("/package-text")
def package_text(file: UploadFile) -> dict[str, list[str]]:
    image_bytes = file.file.read(MAX_IMAGE_BYTES + 1)
    if not image_bytes or len(image_bytes) > MAX_IMAGE_BYTES:
        raise HTTPException(status_code=400, detail="Invalid image size")

    try:
        with Image.open(BytesIO(image_bytes), formats=("JPEG", "PNG", "WEBP")) as source:
            if source.width * source.height > Image.MAX_IMAGE_PIXELS:
                raise HTTPException(status_code=400, detail="Invalid image dimensions")
            image = ImageOps.exif_transpose(source).convert("RGB")
            image.thumbnail((1600, 1600))
    except (Image.DecompressionBombError, UnidentifiedImageError, OSError) as error:
        raise HTTPException(status_code=400, detail="Invalid image") from error

    lines, _ = ocr(np.asarray(image)[:, :, ::-1].copy())
    return {"lines": [str(line[1])[:160] for line in (lines or []) if line[2] >= 0.72][:60]}
