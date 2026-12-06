from __future__ import annotations

import importlib.util
import os
import subprocess
from pathlib import Path
from typing import Any

from pydantic_settings import BaseSettings, SettingsConfigDict


BACKEND_DIR = Path(__file__).resolve().parent.parent
PROJECT_ROOT = BACKEND_DIR.parent
STORAGE_DIR = BACKEND_DIR / "storage"
DEFAULT_STL_DIR = PROJECT_ROOT / "stl"
ENV_FILE = BACKEND_DIR / ".env"
DEFAULT_HUNYUAN3D_REPO = Path.home() / ".cache" / "projetomaker" / "Hunyuan3D-2"


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file=str(ENV_FILE),
        env_file_encoding="utf-8",
        extra="ignore",
    )

    host: str = "127.0.0.1"
    port: int = 8000
    cors_origins: str = (
        "http://localhost:5173,http://127.0.0.1:5173,"
        "http://localhost:5181,http://127.0.0.1:5181,"
        "http://localhost,http://127.0.0.1,"
        "https://ariza25.github.io"
    )
    stl_output_dir: str = ""

    tripo_api_key: str = ""
    meshy_api_key: str = ""

    hunyuan3d_repo_path: str = ""
    hunyuan3d_model_id: str = "tencent/Hunyuan3D-2mini"


settings = Settings()

# Runtime overrides so users can configure keys directly from the Studio UI
_runtime_overrides: dict[str, str] = {}


def get_secret(key: str) -> str:
    if key in _runtime_overrides:
        return _runtime_overrides[key]
    return getattr(settings, key, "") or os.getenv(key.upper(), "")


def set_runtime_config(
    tripo_api_key: str | None = None,
    meshy_api_key: str | None = None,
    hunyuan3d_repo_path: str | None = None,
    persist_to_env: bool = False,
) -> None:
    updates: dict[str, str] = {}
    if tripo_api_key is not None:
        _runtime_overrides["tripo_api_key"] = tripo_api_key.strip()
        updates["TRIPO_API_KEY"] = tripo_api_key.strip()
    if meshy_api_key is not None:
        _runtime_overrides["meshy_api_key"] = meshy_api_key.strip()
        updates["MESHY_API_KEY"] = meshy_api_key.strip()
    if hunyuan3d_repo_path is not None:
        _runtime_overrides["hunyuan3d_repo_path"] = hunyuan3d_repo_path.strip()
        updates["HUNYUAN3D_REPO_PATH"] = hunyuan3d_repo_path.strip()

    if persist_to_env and updates:
        existing: dict[str, str] = {}
        if ENV_FILE.exists():
            for line in ENV_FILE.read_text(encoding="utf-8").splitlines():
                stripped = line.strip()
                if stripped and not stripped.startswith("#") and "=" in stripped:
                    k, v = stripped.split("=", 1)
                    existing[k.strip()] = v.strip()
        existing.update(updates)
        lines = [f"{k}={v}" for k, v in existing.items()]
        ENV_FILE.write_text("\n".join(lines) + "\n", encoding="utf-8")


def detect_hardware_and_providers() -> dict[str, Any]:
    gpu_name: str | None = None
    gpu_vram_mb: int | None = None
    try:
        out = subprocess.check_output(
            [
                "nvidia-smi",
                "--query-gpu=name,memory.total",
                "--format=csv,noheader,nounits",
            ],
            stderr=subprocess.DEVNULL,
            timeout=3,
            text=True,
        ).strip()
        if out:
            first_line = out.splitlines()[0]
            parts = [p.strip() for p in first_line.split(",")]
            if len(parts) >= 2:
                gpu_name = parts[0]
                gpu_vram_mb = int(float(parts[1]))
    except Exception:
        pass

    has_torch = importlib.util.find_spec("torch") is not None
    cuda_available = False
    if has_torch:
        try:
            import torch  # type: ignore

            cuda_available = bool(torch.cuda.is_available())
        except Exception:
            cuda_available = False

    has_hy3d = importlib.util.find_spec("hy3dgen") is not None
    repo_path = get_secret("hunyuan3d_repo_path")
    if not has_hy3d and repo_path and (Path(repo_path) / "hy3dgen").exists():
        has_hy3d = True
    if not has_hy3d and (DEFAULT_HUNYUAN3D_REPO / "hy3dgen").exists():
        has_hy3d = True

    has_triposr = importlib.util.find_spec("tsr") is not None
    has_rembg = importlib.util.find_spec("rembg") is not None

    tripo_configured = bool(get_secret("tripo_api_key"))
    meshy_configured = bool(get_secret("meshy_api_key"))

    return {
        "gpu_name": gpu_name,
        "gpu_vram_mb": gpu_vram_mb,
        "torch_cuda_ready": cuda_available,
        "rembg_available": has_rembg,
        "providers": {
            "sculpt_local": {
                "available": True,
                "label": "Escultura Volumétrica Local (Instantânea)",
                "description": "Infla qualquer silhueta/personagem 2D em relevo orgânico 3D estanque sem precisar de API ou download.",
            },
            "hunyuan3d_local": {
                "available": bool(cuda_available and has_hy3d),
                "label": "Hunyuan3D-2mini (GPU Local)",
                "description": (
                    "Pronto para inferência 360° local na GPU."
                    if (cuda_available and has_hy3d)
                    else "Requer PyTorch CUDA + pacote hy3dgen (Hunyuan3D-2mini) instalados localmente."
                ),
            },
            "triposr_local": {
                "available": bool(cuda_available and has_triposr),
                "label": "TripoSR (GPU Local)",
                "description": (
                    "Pronto para inferência 360° local na GPU."
                    if (cuda_available and has_triposr)
                    else "Requer PyTorch CUDA + pacote tsr (TripoSR) instalados localmente."
                ),
            },
            "tripo3d": {
                "available": tripo_configured,
                "label": "Tripo3D Cloud API (360° Alta Qualidade)",
                "description": (
                    "Chave TRIPO_API_KEY configurada."
                    if tripo_configured
                    else "Adicione sua TRIPO_API_KEY em Configurações para gerar modelos 360° na nuvem."
                ),
            },
            "meshy": {
                "available": meshy_configured,
                "label": "Meshy Cloud API (360° Alta Qualidade)",
                "description": (
                    "Chave MESHY_API_KEY configurada."
                    if meshy_configured
                    else "Adicione sua MESHY_API_KEY em Configurações para gerar modelos 360° na nuvem."
                ),
            },
        },
    }
