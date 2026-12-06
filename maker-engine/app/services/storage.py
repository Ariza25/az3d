from __future__ import annotations

import json
import re
import unicodedata
import uuid
from datetime import datetime
from pathlib import Path
from typing import Any

from app.config import DEFAULT_STL_DIR, STORAGE_DIR, settings


UPLOADS_DIR = STORAGE_DIR / "uploads"
JOBS_DIR = STORAGE_DIR / "jobs"
STL_OUTPUT_DIR = Path(settings.stl_output_dir) if settings.stl_output_dir else DEFAULT_STL_DIR


def get_stl_output_dir() -> Path:
    STL_OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
    return STL_OUTPUT_DIR


def ensure_storage_dirs() -> None:
    UPLOADS_DIR.mkdir(parents=True, exist_ok=True)
    JOBS_DIR.mkdir(parents=True, exist_ok=True)
    get_stl_output_dir()


def _slugify(name: str, fallback: str = "modelo") -> str:
    stem = Path(name).stem if name else fallback
    norm = unicodedata.normalize("NFKD", stem).encode("ascii", "ignore").decode("ascii")
    slug = re.sub(r"[^a-zA-Z0-9_-]+", "_", norm).strip("_").lower()
    return (slug[:48] or fallback)


def allocate_stl_path(job_dir: Path, source_name: str, tag: str) -> Path:
    """
    Reserve a clean, human-readable .stl file inside the dedicated `stl/` folder
    and record its location in `job_dir/stl_file.txt` so downloads serve it directly.
    """
    stl_dir = get_stl_output_dir()
    base = _slugify(source_name, fallback="modelo")
    clean_tag = _slugify(tag, fallback="3d")
    stamp = datetime.now().strftime("%Y%m%d_%H%M%S")

    candidate = stl_dir / f"{base}_{clean_tag}_{stamp}.stl"
    counter = 2
    while candidate.exists():
        candidate = stl_dir / f"{base}_{clean_tag}_{stamp}_{counter}.stl"
        counter += 1

    (job_dir / "stl_file.txt").write_text(str(candidate.resolve()), encoding="utf-8")
    return candidate


def save_upload(filename: str, content: bytes) -> tuple[str, Path]:
    ensure_storage_dirs()
    image_id = uuid.uuid4().hex[:12]
    safe_ext = Path(filename).suffix.lower()
    if safe_ext not in {".png", ".jpg", ".jpeg", ".webp", ".bmp", ".svg"}:
        safe_ext = ".png"
    target_dir = UPLOADS_DIR / image_id
    target_dir.mkdir(parents=True, exist_ok=True)
    file_path = target_dir / f"source{safe_ext}"
    file_path.write_bytes(content)

    meta = {"image_id": image_id, "filename": filename, "ext": safe_ext}
    (target_dir / "meta.json").write_text(json.dumps(meta, ensure_ascii=False), encoding="utf-8")
    return image_id, file_path


def get_upload_dir(image_id: str) -> Path:
    if not image_id.isalnum():
        raise ValueError("Invalid image_id")
    d = UPLOADS_DIR / image_id
    if not d.exists():
        raise FileNotFoundError(f"Upload {image_id} not found")
    return d


def get_upload_source(image_id: str) -> tuple[Path, dict[str, Any]]:
    d = get_upload_dir(image_id)
    meta = json.loads((d / "meta.json").read_text(encoding="utf-8"))
    source = d / f"source{meta['ext']}"
    if not source.exists():
        raise FileNotFoundError(f"Source file for {image_id} not found")
    return source, meta


def create_job_dir(prefix: str = "job") -> tuple[str, Path]:
    ensure_storage_dirs()
    job_id = f"{prefix}_{uuid.uuid4().hex[:10]}"
    d = JOBS_DIR / job_id
    d.mkdir(parents=True, exist_ok=True)
    return job_id, d


def get_job_file(job_id: str, filename: str) -> Path:
    if not all(c.isalnum() or c in {"_", "-"} for c in job_id):
        raise ValueError("Invalid job_id")
    if "/" in filename or "\\" in filename or ".." in filename:
        raise ValueError("Invalid filename")

    job_dir = JOBS_DIR / job_id
    if filename == "model.stl":
        pointer = job_dir / "stl_file.txt"
        if pointer.exists():
            resolved = Path(pointer.read_text(encoding="utf-8").strip())
            if resolved.exists():
                return resolved

    path = job_dir / filename
    if not path.exists():
        raise FileNotFoundError(f"Artifact {filename} not found for job {job_id}")
    return path


def list_stl_files() -> list[dict[str, Any]]:
    stl_dir = get_stl_output_dir()
    items: list[dict[str, Any]] = []
    for p in sorted(stl_dir.glob("*.stl"), key=lambda x: x.stat().st_mtime, reverse=True):
        st = p.stat()
        items.append(
            {
                "filename": p.name,
                "path": str(p.resolve()),
                "size_bytes": st.st_size,
                "modified_at": datetime.fromtimestamp(st.st_mtime).isoformat(timespec="seconds"),
            }
        )
    return items
