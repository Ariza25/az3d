from __future__ import annotations

from contextlib import asynccontextmanager
from pathlib import Path
from typing import Any, AsyncIterator

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import FileResponse
from PIL import Image

from app.config import detect_hardware_and_providers, set_runtime_config, settings
from app.schemas import (
    AnalyzeLogoResponse,
    CozyPlanterRequest,
    GenerateModelResponse,
    LithophaneGenerateRequest,
    LogoGenerateRequest,
    SettingsUpdateRequest,
    VolumetricGenerateRequest,
    VolumetricJobStatus,
)
from app.services.cad_extruder import build_logo_3d_model
from app.services.cozy_planter_sdf import build_cozy_planter_model
from app.services.image_prep import prepare_raster_image
from app.services.lithophane import build_lithophane_model
from app.services.storage import (
    allocate_stl_path,
    create_job_dir,
    ensure_storage_dirs,
    get_job_file,
    get_stl_output_dir,
    get_upload_dir,
    get_upload_source,
    list_stl_files,
    save_upload,
)
from app.services.vectorizer import parse_svg_artwork, vectorize_raster_layers
from app.services.volumetric_ai import get_job_status, start_volumetric_job


@asynccontextmanager
async def lifespan(_app: FastAPI) -> AsyncIterator[None]:
    ensure_storage_dirs()
    yield


app = FastAPI(
    title="AZ3D Maker Engine API",
    version="0.2.0",
    description="Conversão 2D para 3D (STL & 3MF multi-cor) com vtracer, manifold3d, Vasinhos Cozy SDF, DFM e IA 360°.",
    lifespan=lifespan,
)

origins = [o.strip() for o in settings.cors_origins.split(",") if o.strip()]
app.add_middleware(
    CORSMiddleware,
    allow_origins=origins or ["*"],
    allow_origin_regex=r"^https?://(localhost|127\.0\.0\.1)(:\d+)?$",
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
    allow_private_network=True,
)


@app.get("/api/health")
def health() -> dict[str, Any]:
    return {
        "status": "ok",
        "stl_output_dir": str(get_stl_output_dir().resolve()),
        "system": detect_hardware_and_providers(),
    }


@app.get("/api/stl")
def list_saved_stls() -> dict[str, Any]:
    return {
        "stl_output_dir": str(get_stl_output_dir().resolve()),
        "files": list_stl_files(),
    }


@app.post("/api/settings")
def update_settings(req: SettingsUpdateRequest) -> dict[str, Any]:
    set_runtime_config(
        tripo_api_key=req.tripo_api_key,
        meshy_api_key=req.meshy_api_key,
        hunyuan3d_repo_path=req.hunyuan3d_repo_path,
        persist_to_env=req.persist_to_env,
    )
    return {
        "status": "updated",
        "system": detect_hardware_and_providers(),
    }


@app.post("/api/logo/analyze", response_model=AnalyzeLogoResponse)
async def analyze_logo(
    file: UploadFile | None = File(default=None),
    image_id: str | None = Form(default=None),
    max_colors: int = Form(default=4),
    remove_background: bool = Form(default=True),
) -> AnalyzeLogoResponse:
    """Upload or re-analyze an image/SVG to extract clean color layers & vector preview."""
    if file is not None:
        raw_bytes = await file.read()
        if not raw_bytes:
            raise HTTPException(status_code=400, detail="Arquivo enviado está vazio.")
        if len(raw_bytes) > 25 * 1024 * 1024:
            raise HTTPException(status_code=400, detail="Arquivo excede o limite de 25 MB.")
        image_id, source_path = save_upload(file.filename or "logo.png", raw_bytes)
        meta = {"filename": file.filename or "logo.png", "ext": source_path.suffix.lower()}
    elif image_id:
        try:
            source_path, meta = get_upload_source(image_id)
        except (ValueError, FileNotFoundError) as exc:
            raise HTTPException(status_code=404, detail=str(exc)) from exc
    else:
        raise HTTPException(status_code=400, detail="Envie um arquivo de imagem ou forneça image_id.")

    upload_dir = get_upload_dir(image_id)
    is_svg = meta["ext"] == ".svg"

    try:
        if is_svg:
            artwork = parse_svg_artwork(source_path, detail_preset="balanced")
            (upload_dir / "preview.svg").write_text(artwork.combined_svg, encoding="utf-8")
            # For SVG, preview image URL points directly to the SVG
            w_px, h_px = int(round(artwork.width)), int(round(artwork.height))
            layers = [vl.layer for vl in artwork.layers]
            cleaned_url = f"/api/uploads/{image_id}/preview.svg"
        else:
            prepared = prepare_raster_image(
                source_path,
                max_colors=max(1, min(8, max_colors)),
                remove_background=remove_background,
            )
            cleaned_png = upload_dir / "cleaned.png"
            Image.fromarray(prepared.rgba, mode="RGBA").save(str(cleaned_png))

            artwork = vectorize_raster_layers(
                width=prepared.width,
                height=prepared.height,
                layers=prepared.layers,
                layer_masks=prepared.layer_masks,
                detail_preset="balanced",
                only_enabled=False,
            )
            (upload_dir / "preview.svg").write_text(artwork.combined_svg, encoding="utf-8")
            w_px, h_px = prepared.width, prepared.height
            layers = prepared.layers
            cleaned_url = f"/api/uploads/{image_id}/cleaned.png"
    except Exception as exc:
        raise HTTPException(status_code=422, detail=f"Erro ao analisar imagem: {exc}") from exc

    return AnalyzeLogoResponse(
        image_id=image_id,
        filename=meta["filename"],
        is_svg=is_svg,
        width_px=w_px,
        height_px=h_px,
        aspect_ratio=round(w_px / max(1, h_px), 4),
        layers=layers,
        preview_svg_url=f"/api/uploads/{image_id}/preview.svg",
        cleaned_image_url=cleaned_url,
    )


@app.post("/api/logo/generate", response_model=GenerateModelResponse)
def generate_logo_3d(req: LogoGenerateRequest) -> GenerateModelResponse:
    """Vectorize and extrude logo/artwork into watertight STL, multi-color 3MF, and GLB."""
    try:
        source_path, meta = get_upload_source(req.image_id)
    except (ValueError, FileNotFoundError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc

    job_id, job_dir = create_job_dir(prefix="logo")
    stl_path = allocate_stl_path(
        job_dir=job_dir,
        source_name=meta.get("filename", "logo"),
        tag=req.extrusion_mode,
    )
    is_svg = meta["ext"] == ".svg"

    try:
        if is_svg:
            artwork = parse_svg_artwork(source_path, detail_preset=req.detail_preset)
        else:
            prepared = prepare_raster_image(
                source_path,
                max_colors=req.max_colors,
                remove_background=req.remove_background,
            )
            # Apply user toggles before tracing so disabled layers don't waste trace time
            user_map = {l.id: l for l in req.layers}
            merged_layers = [user_map.get(l.id, l) for l in prepared.layers]
            artwork = vectorize_raster_layers(
                width=prepared.width,
                height=prepared.height,
                layers=merged_layers,
                layer_masks=prepared.layer_masks,
                detail_preset=req.detail_preset,
                only_enabled=True,
            )

        stats, parts = build_logo_3d_model(
            artwork=artwork,
            req=req,
            output_dir=job_dir,
            stl_output_path=stl_path,
        )
    except ValueError as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"Erro ao gerar geometria 3D: {exc}") from exc

    return GenerateModelResponse(
        job_id=job_id,
        mode="logo",
        provider="vtracer + manifold3d",
        stl_url=f"/api/jobs/{job_id}/model.stl",
        stl_filename=stl_path.name,
        stl_local_path=str(stl_path.resolve()),
        threemf_url=f"/api/jobs/{job_id}/model.3mf",
        glb_url=f"/api/jobs/{job_id}/preview.glb",
        svg_url=f"/api/jobs/{job_id}/traced.svg",
        stats=stats,
        parts=parts,
    )


@app.post("/api/lithophane/generate", response_model=GenerateModelResponse)
def generate_lithophane_3d(req: LithophaneGenerateRequest) -> GenerateModelResponse:
    """Convert any uploaded photo/image into a watertight 3D-printable lithophane (flat, curved arc, or cylinder)."""
    try:
        source_path, meta = get_upload_source(req.image_id)
    except (ValueError, FileNotFoundError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc

    if meta["ext"] == ".svg":
        raise HTTPException(
            status_code=422,
            detail="Litofania requer imagem raster (PNG, JPG ou WebP). Para SVG, use a aba Logos & CAD.",
        )

    job_id, job_dir = create_job_dir(prefix="litho")
    stl_path = allocate_stl_path(
        job_dir=job_dir,
        source_name=meta.get("filename", "foto"),
        tag=f"litofania_{req.shape}",
    )
    try:
        stats, parts = build_lithophane_model(
            image_path=source_path,
            req=req,
            output_dir=job_dir,
            stl_output_path=stl_path,
        )
    except ValueError as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"Erro ao gerar litofania 3D: {exc}") from exc

    return GenerateModelResponse(
        job_id=job_id,
        mode="lithophane",
        provider=f"lithophane ({req.shape})",
        stl_url=f"/api/jobs/{job_id}/model.stl",
        stl_filename=stl_path.name,
        stl_local_path=str(stl_path.resolve()),
        threemf_url=f"/api/jobs/{job_id}/model.3mf",
        glb_url=f"/api/jobs/{job_id}/preview.glb",
        svg_url=None,
        stats=stats,
        parts=parts,
    )


@app.post("/api/cozy-planter/generate", response_model=GenerateModelResponse)
def generate_cozy_planter_3d(req: CozyPlanterRequest) -> GenerateModelResponse:
    """Generate a porcelain-smooth parametric Cozy-style themed planter using GPU analytical SDF + manifold3d."""
    job_id, job_dir = create_job_dir(prefix="cozy")
    stl_path = allocate_stl_path(
        job_dir=job_dir,
        source_name=f"vasinho_cozy_{req.theme}",
        tag=f"{int(round(req.target_height_mm))}mm",
    )
    try:
        stats, parts = build_cozy_planter_model(
            req=req,
            output_dir=job_dir,
            stl_output_path=stl_path,
        )
    except ValueError as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"Erro ao gerar vasinho Cozy 3D: {exc}") from exc

    return GenerateModelResponse(
        job_id=job_id,
        mode="cozy_planter",
        provider=f"cozy_sdf_gpu ({req.theme})",
        stl_url=f"/api/jobs/{job_id}/model.stl",
        stl_filename=stl_path.name,
        stl_local_path=str(stl_path.resolve()),
        threemf_url=f"/api/jobs/{job_id}/model.3mf",
        glb_url=f"/api/jobs/{job_id}/preview.glb",
        svg_url=None,
        stats=stats,
        parts=parts,
    )


@app.post("/api/volumetric/generate", response_model=VolumetricJobStatus)
def generate_volumetric_3d(req: VolumetricGenerateRequest) -> VolumetricJobStatus:
    """Start async 360° volumetric 3D generation from an uploaded image."""
    try:
        return start_volumetric_job(req)
    except (ValueError, FileNotFoundError) as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc


@app.get("/api/volumetric/jobs/{job_id}", response_model=VolumetricJobStatus)
def volumetric_job_status(job_id: str) -> VolumetricJobStatus:
    job = get_job_status(job_id)
    if job is None:
        raise HTTPException(status_code=404, detail="Job não encontrado.")
    return job


@app.get("/api/uploads/{image_id}/{filename}")
def serve_upload_artifact(image_id: str, filename: str) -> FileResponse:
    if filename not in {"preview.svg", "cleaned.png"}:
        raise HTTPException(status_code=404, detail="Arquivo não permitido.")
    try:
        d = get_upload_dir(image_id)
    except (ValueError, FileNotFoundError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    path = d / filename
    if not path.exists():
        raise HTTPException(status_code=404, detail="Preview não encontrado.")
    media_type = "image/svg+xml" if filename.endswith(".svg") else "image/png"
    return FileResponse(path, media_type=media_type)


@app.get("/api/jobs/{job_id}/{filename}")
def serve_job_artifact(job_id: str, filename: str) -> FileResponse:
    allowed = {
        "model.stl": "application/octet-stream",
        "model.3mf": "model/3mf",
        "preview.glb": "model/gltf-binary",
        "traced.svg": "image/svg+xml",
    }
    if filename not in allowed:
        raise HTTPException(status_code=404, detail="Artefato não encontrado.")
    try:
        path = get_job_file(job_id, filename)
    except (ValueError, FileNotFoundError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc

    headers = {}
    if filename == "model.stl":
        headers["Content-Disposition"] = f'attachment; filename="{path.name}"'
    elif filename in {"model.3mf", "traced.svg"}:
        headers["Content-Disposition"] = f'attachment; filename="projetomaker_{job_id}_{filename}"'
    return FileResponse(path, media_type=allowed[filename], headers=headers)
