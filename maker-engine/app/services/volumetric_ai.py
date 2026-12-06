from __future__ import annotations

import asyncio
import base64
import gc
import sys
import threading
import time
from pathlib import Path

import cv2
import httpx
import numpy as np
import trimesh
from PIL import Image
from scipy.ndimage import distance_transform_edt, gaussian_filter

from app.config import DEFAULT_HUNYUAN3D_REPO, detect_hardware_and_providers, get_secret
from app.schemas import GenerateModelResponse, VolumetricGenerateRequest, VolumetricJobStatus
from app.services.image_prep import _detect_border_background_mask
from app.services.mesh_repair import prepare_volumetric_mesh_for_printing
from app.services.storage import allocate_stl_path, create_job_dir, get_upload_source


# In-memory job registry & cached GPU pipeline
_jobs: dict[str, VolumetricJobStatus] = {}
_jobs_lock = threading.Lock()
_hy3d_pipeline_cache: object | None = None
_hy3d_lock = threading.Lock()


def get_job_status(job_id: str) -> VolumetricJobStatus | None:
    with _jobs_lock:
        return _jobs.get(job_id)


def _update_job(job_id: str, **kwargs: object) -> None:
    with _jobs_lock:
        cur = _jobs.get(job_id)
        if cur is not None:
            _jobs[job_id] = cur.model_copy(update=kwargs)


def _resolve_provider(requested: str) -> str:
    if requested != "auto":
        return requested
    hw = detect_hardware_and_providers()["providers"]
    for candidate in ("hunyuan3d_local", "tripo3d", "meshy", "triposr_local", "sculpt_local"):
        if hw[candidate]["available"]:
            return candidate
    return "sculpt_local"


def _build_local_sculpt_mesh(
    image_path: Path,
    remove_background: bool,
    depth_scale: float,
    double_sided: bool,
    smoothing: int,
) -> trimesh.Trimesh:
    """
    Generate a smooth, 100% watertight, organic 3D pillowed/sculpted solid mesh from any 2D character/object
    image using Euclidean Distance Transform inflation + subtle luminance surface relief.
    Zero API keys, zero VRAM download, runs in < 1.5s!
    """
    pil_img = Image.open(image_path).convert("RGBA")
    # Working resolution for crisp organic mesh (~60k–120k triangles)
    grid_max = 220
    w0, h0 = pil_img.size
    scale = grid_max / max(w0, h0)
    w = max(32, int(round(w0 * scale)))
    h = max(32, int(round(h0 * scale)))
    pil_img = pil_img.resize((w, h), Image.Resampling.LANCZOS)

    arr = np.array(pil_img, dtype=np.uint8)
    rgb = arr[:, :, :3]
    alpha = arr[:, :, 3]

    has_alpha = float(np.mean(alpha < 128)) > 0.02
    if not remove_background:
        mask = alpha >= 100 if has_alpha else np.ones((h, w), dtype=bool)
    elif has_alpha:
        mask = alpha >= 115
    else:
        mask, _ = _detect_border_background_mask(rgb, tolerance=30.0)

    # Pad 2px border with False so silhouette boundary closes cleanly along every edge!
    pad = 2
    padded_mask = np.pad(mask, pad_width=pad, mode="constant", constant_values=False)
    padded_rgb = np.pad(rgb, ((pad, pad), (pad, pad), (0, 0)), mode="edge")
    ph, pw = padded_mask.shape

    if int(np.sum(padded_mask)) < 25:
        padded_mask[pad:-pad, pad:-pad] = True

    # Distance transform gives organic pillowed thickness (zero at edges, maximum at body core)
    edt = distance_transform_edt(padded_mask).astype(np.float64)
    max_edt = float(np.max(edt))
    if max_edt < 1e-4:
        raise ValueError("Não foi possível identificar o objeto na imagem.")

    norm_edt = edt / max_edt
    # Elliptical/pillow cross-section profile: sqrt(1 - (1 - d)^2) gives smooth rounded limbs & body!
    base_volume = np.sqrt(np.clip(2.0 * norm_edt - norm_edt * norm_edt, 0.0, 1.0))

    # Add subtle high-frequency luminance sculptural detail from the artwork itself
    gray = cv2.cvtColor(padded_rgb, cv2.COLOR_RGB2GRAY).astype(np.float64) / 255.0
    detail = gray - gaussian_filter(gray, sigma=4.0)
    detail = np.clip(detail, -0.25, 0.25)

    sigma = max(0.6, float(smoothing) * 0.9)
    half_thickness = (base_volume * 0.88 + detail * 0.22 * base_volume) * (max_edt * 0.42 * float(depth_scale))
    half_thickness = gaussian_filter(half_thickness, sigma=sigma)
    half_thickness = np.where(padded_mask, np.maximum(half_thickness, 0.35), 0.0)

    # Construct a watertight closed mesh over the active mask pixels:
    # Each pixel (r, c) inside padded_mask gets a top vertex (+half_t) and bottom vertex (-half_t or 0.0).
    # Build pixel grid coordinates in 3D: X = col, Z = (ph - row) [standing upright!], Y = depth!
    # Wait: standing upright (Z = vertical height of character, Y = front/back thickness) is MUCH better for figurines!
    ys, xs = np.mgrid[0:ph, 0:pw]
    x_coord = xs.astype(np.float64)
    z_coord = (ph - 1 - ys).astype(np.float64)  # flip Y so character stands upright (+Z = up)

    top_y = half_thickness
    bot_y = -half_thickness if double_sided else np.zeros_like(half_thickness)

    # Map active cell corners (nodes on (ph+1)x(pw+1) dual or vertex grid on ph x pw)
    # Build top & bottom surface triangles ONLY over quads whose 4 corners are active,
    # then stitch every boundary edge between top and bottom surfaces -> GUARANTEED WATERTIGHT!
    active_quad = (
        padded_mask[:-1, :-1]
        & padded_mask[:-1, 1:]
        & padded_mask[1:, :-1]
        & padded_mask[1:, 1:]
    )
    if not np.any(active_quad):
        raise ValueError("Objeto muito pequeno para escultura volumétrica.")

    # Assign vertex indices to vertices belonging to at least one active quad
    used_vert = np.zeros((ph, pw), dtype=bool)
    used_vert[:-1, :-1] |= active_quad
    used_vert[:-1, 1:] |= active_quad
    used_vert[1:, :-1] |= active_quad
    used_vert[1:, 1:] |= active_quad

    v_idx = np.full((ph, pw), -1, dtype=np.int64)
    n_surf = int(np.sum(used_vert))
    v_idx[used_vert] = np.arange(n_surf, dtype=np.int64)

    # Top vertices: [0 .. n_surf-1], Bottom vertices: [n_surf .. 2*n_surf-1]
    ux = x_coord[used_vert]
    uz = z_coord[used_vert]
    ut = top_y[used_vert]
    ub = bot_y[used_vert]

    verts_top = np.column_stack([ux, ut, uz])
    verts_bot = np.column_stack([ux, ub, uz])
    vertices = np.vstack([verts_top, verts_bot])

    qr, qc = np.nonzero(active_quad)
    v00 = v_idx[qr, qc]
    v01 = v_idx[qr, qc + 1]
    v10 = v_idx[qr + 1, qc]
    v11 = v_idx[qr + 1, qc + 1]

    # Front (+Y) surface faces (outward normal points toward +Y)
    f_top1 = np.column_stack([v00, v01, v11])
    f_top2 = np.column_stack([v00, v11, v10])

    # Back (-Y) surface faces (opposite winding so outward normal points toward -Y)
    b00 = v00 + n_surf
    b01 = v01 + n_surf
    b10 = v10 + n_surf
    b11 = v11 + n_surf
    f_bot1 = np.column_stack([b00, b11, b01])
    f_bot2 = np.column_stack([b00, b10, b11])

    # Stitch boundary edges between front (+Y) and back (-Y) to seal the solid!
    # A directed edge (u -> v) on the front surface is a boundary edge iff (v -> u) does NOT appear in front faces.
    side_faces: list[np.ndarray] = []

    def add_side_wall(u_arr: np.ndarray, v_arr: np.ndarray) -> None:
        if len(u_arr) == 0:
            return
        # Front edge goes u -> v; side quad goes (v -> u -> u+n -> v+n)
        side_faces.append(np.column_stack([v_arr, u_arr, u_arr + n_surf]))
        side_faces.append(np.column_stack([v_arr, u_arr + n_surf, v_arr + n_surf]))

    # Top edge of quad (r, c): (v00 -> v01), exposed if r == 0 or not active_quad[r-1, c]
    exp_n = (qr == 0) | (~active_quad[np.maximum(qr - 1, 0), qc])
    add_side_wall(v00[exp_n], v01[exp_n])

    # Right edge of quad: (v01 -> v11), exposed if c == pw-2 or not active_quad[r, c+1]
    exp_e = (qc == pw - 2) | (~active_quad[qr, np.minimum(qc + 1, pw - 2)])
    add_side_wall(v01[exp_e], v11[exp_e])

    # Bottom edge of quad: (v11 -> v10), exposed if r == ph-2 or not active_quad[r+1, c]
    exp_s = (qr == ph - 2) | (~active_quad[np.minimum(qr + 1, ph - 2), qc])
    add_side_wall(v11[exp_s], v10[exp_s])

    # Left edge of quad: (v10 -> v00), exposed if c == 0 or not active_quad[r, c-1]
    exp_w = (qc == 0) | (~active_quad[qr, np.maximum(qc - 1, 0)])
    add_side_wall(v10[exp_w], v00[exp_w])

    all_faces = np.vstack([f_top1, f_top2, f_bot1, f_bot2, *side_faces])
    mesh = trimesh.Trimesh(vertices=vertices, faces=all_faces, process=True)
    trimesh.repair.fix_winding(mesh)
    trimesh.repair.fix_normals(mesh)
    return mesh


async def _run_tripo3d_cloud(
    job_id: str,
    image_path: Path | None,
    prompt: str | None,
    out_glb: Path,
) -> Path:
    api_key = get_secret("tripo_api_key")
    if not api_key:
        raise ValueError("Chave TRIPO_API_KEY não configurada. Adicione-a em Configurações.")

    headers = {"Authorization": f"Bearer {api_key}"}
    base_url = "https://api.tripo3d.ai/v2/openapi"

    async with httpx.AsyncClient(timeout=120.0) as client:
        if image_path is not None:
            _update_job(job_id, progress=15, message="Enviando imagem para Tripo3D Cloud...")
            mime = "image/png" if image_path.suffix.lower() == ".png" else "image/jpeg"
            files = {"file": (image_path.name, image_path.read_bytes(), mime)}
            up_resp = await client.post(f"{base_url}/upload", headers=headers, files=files)
            up_resp.raise_for_status()
            up_data = up_resp.json()
            image_token = up_data.get("data", {}).get("image_token")
            if not image_token:
                raise RuntimeError(f"Resposta inesperada no upload Tripo3D: {up_data}")

            _update_job(job_id, progress=28, message="Iniciando reconstrução 3D 360° no Tripo3D...")
            ext_type = image_path.suffix.lstrip(".").lower()
            if ext_type == "jpeg":
                ext_type = "jpg"
            task_payload: dict[str, object] = {
                "type": "image_to_model",
                "file": {"type": ext_type, "file_token": image_token},
            }
        elif prompt and prompt.strip():
            _update_job(job_id, progress=22, message="Enviando prompt de texto 3D para Tripo3D Cloud...")
            task_payload = {
                "type": "text_to_model",
                "prompt": prompt.strip(),
            }
        else:
            raise ValueError("Envie uma imagem ou digite um prompt de texto para gerar em 360°.")

        t_resp = await client.post(f"{base_url}/task", headers=headers, json=task_payload)
        t_resp.raise_for_status()
        task_id = t_resp.json().get("data", {}).get("task_id")
        if not task_id:
            raise RuntimeError(f"Falha ao criar task Tripo3D: {t_resp.text}")

        for _ in range(180):
            await asyncio.sleep(2.5)
            poll = await client.get(f"{base_url}/task/{task_id}", headers=headers)
            poll.raise_for_status()
            tdata = poll.json().get("data", {})
            st = tdata.get("status", "")
            pct = int(tdata.get("progress", 35))
            _update_job(job_id, progress=min(85, max(30, pct)), message=f"Tripo3D gerando malha 360° ({pct}%)...")

            if st == "success":
                output = tdata.get("output", {})
                model_url = output.get("pbr_model") or output.get("model") or output.get("base_model")
                if not model_url:
                    raise RuntimeError("Tripo3D concluiu sem URL de modelo 3D.")
                _update_job(job_id, progress=88, message="Baixando modelo GLB do Tripo3D...")
                dl = await client.get(model_url)
                dl.raise_for_status()
                out_glb.write_bytes(dl.content)
                return out_glb
            if st in {"failed", "cancelled", "banned", "expired"}:
                raise RuntimeError(f"Task Tripo3D falhou com status: {st}")

    raise TimeoutError("Tempo limite excedido aguardando geração no Tripo3D.")


async def _run_meshy_cloud(
    job_id: str,
    image_path: Path | None,
    prompt: str | None,
    out_glb: Path,
) -> Path:
    api_key = get_secret("meshy_api_key")
    if not api_key:
        raise ValueError("Chave MESHY_API_KEY não configurada. Adicione-a em Configurações.")

    headers = {"Authorization": f"Bearer {api_key}"}

    async with httpx.AsyncClient(timeout=120.0) as client:
        if image_path is not None:
            mime = "image/png" if image_path.suffix.lower() == ".png" else "image/jpeg"
            b64 = base64.b64encode(image_path.read_bytes()).decode("ascii")
            data_uri = f"data:{mime};base64,{b64}"
            _update_job(job_id, progress=18, message="Enviando imagem para Meshy Cloud API...")
            endpoint = "https://api.meshy.ai/openapi/v1/image-to-3d"
            resp = await client.post(
                endpoint,
                headers=headers,
                json={
                    "image_url": data_uri,
                    "enable_pbr": False,
                    "should_remesh": True,
                    "should_texture": False,
                },
            )
            poll_base = endpoint
        elif prompt and prompt.strip():
            _update_job(job_id, progress=18, message="Enviando prompt de texto 3D para Meshy Cloud API...")
            endpoint = "https://api.meshy.ai/openapi/v2/text-to-3d"
            resp = await client.post(
                endpoint,
                headers=headers,
                json={
                    "mode": "preview",
                    "prompt": prompt.strip(),
                    "art_style": "sculpture",
                    "should_remesh": True,
                },
            )
            poll_base = endpoint
        else:
            raise ValueError("Envie uma imagem ou digite um prompt de texto para gerar em 360°.")

        resp.raise_for_status()
        task_id = resp.json().get("result")
        if not task_id:
            raise RuntimeError(f"Resposta inesperada do Meshy: {resp.text}")

        for _ in range(180):
            await asyncio.sleep(3.0)
            poll = await client.get(f"{poll_base}/{task_id}", headers=headers)
            poll.raise_for_status()
            tdata = poll.json()
            st = tdata.get("status", "")
            pct = int(tdata.get("progress", 30))
            _update_job(job_id, progress=min(85, max(25, pct)), message=f"Meshy reconstruindo modelo 360° ({pct}%)...")

            if st == "SUCCEEDED":
                glb_url = tdata.get("model_urls", {}).get("glb")
                if not glb_url:
                    raise RuntimeError("Meshy concluiu sem URL GLB.")
                _update_job(job_id, progress=88, message="Baixando malha GLB do Meshy...")
                dl = await client.get(glb_url)
                dl.raise_for_status()
                out_glb.write_bytes(dl.content)
                return out_glb
            if st in {"FAILED", "EXPIRED", "CANCELED"}:
                err_msg = tdata.get("task_error", {}).get("message", st)
                raise RuntimeError(f"Meshy falhou: {err_msg}")

    raise TimeoutError("Tempo limite excedido aguardando geração no Meshy.")


def _run_hunyuan3d_staged(
    pipeline: object,
    image: Image.Image,
    steps: int,
    guidance: float,
    octree_res: int,
    num_chunks: int,
    seed: int = 12345,
) -> trimesh.Trimesh:
    """
    Execute Hunyuan3D-2 FlowMatching pipeline stage-by-stage on GPU (conditioner -> model -> vae),
    keeping only one large submodule in VRAM at a time so the full 1.1B model + octree 400
    runs comfortably and at full CUDA speed on 8 GB GPUs without accelerate device-mismatch bugs.
    """
    import torch  # type: ignore

    p: object = pipeline
    device = torch.device("cuda")
    dtype = p.dtype  # type: ignore[attr-defined]
    p.device = device  # type: ignore[attr-defined]

    with torch.inference_mode():
        # Stage 1: Image encoder (DINOv2 conditioner) on CUDA
        p.model.to("cpu")  # type: ignore[attr-defined]
        p.vae.to("cpu")  # type: ignore[attr-defined]
        torch.cuda.empty_cache()
        p.conditioner.to(device, dtype=dtype)  # type: ignore[attr-defined]

        do_cfg = guidance >= 0 and not (
            hasattr(p.model, "guidance_embed") and p.model.guidance_embed is True  # type: ignore[attr-defined]
        )
        cond_inputs = p.prepare_image(image)  # type: ignore[attr-defined]
        img_tensor = cond_inputs.pop("image")
        cond = p.encode_cond(  # type: ignore[attr-defined]
            image=img_tensor,
            additional_cond_inputs=cond_inputs,
            do_classifier_free_guidance=do_cfg,
            dual_guidance=False,
        )
        batch_size = img_tensor.shape[0]
        p.conditioner.to("cpu")  # type: ignore[attr-defined]
        torch.cuda.empty_cache()

        # Stage 2: DiT Flow-Matching Diffusion on CUDA
        p.model.to(device, dtype=dtype)  # type: ignore[attr-defined]
        from hy3dgen.shapegen.pipelines import retrieve_timesteps  # type: ignore

        sigmas = np.linspace(0, 1, steps)
        timesteps, _ = retrieve_timesteps(p.scheduler, steps, device, sigmas=sigmas)  # type: ignore[attr-defined]
        latents = p.prepare_latents(batch_size, dtype, device, torch.manual_seed(seed))  # type: ignore[attr-defined]

        guidance_tensor = None
        if hasattr(p.model, "guidance_embed") and p.model.guidance_embed is True:  # type: ignore[attr-defined]
            guidance_tensor = torch.tensor([guidance] * batch_size, device=device, dtype=dtype)

        for t in timesteps:
            latent_input = torch.cat([latents] * 2) if do_cfg else latents
            t_norm = t.expand(latent_input.shape[0]).to(latents.dtype) / p.scheduler.config.num_train_timesteps  # type: ignore[attr-defined]
            noise_pred = p.model(latent_input, t_norm, cond, guidance=guidance_tensor)  # type: ignore[attr-defined]
            if do_cfg:
                n_cond, n_uncond = noise_pred.chunk(2)
                noise_pred = n_uncond + guidance * (n_cond - n_uncond)
            latents = p.scheduler.step(noise_pred, t, latents).prev_sample  # type: ignore[attr-defined]

        p.model.to("cpu")  # type: ignore[attr-defined]
        del cond
        torch.cuda.empty_cache()

        # Stage 3: Full-resolution ShapeVAE decoding on CUDA
        p.vae.to(device, dtype=dtype)  # type: ignore[attr-defined]
        meshes = p._export(  # type: ignore[attr-defined]
            latents,
            output_type="trimesh",
            box_v=1.01,
            mc_level=0.0,
            num_chunks=num_chunks,
            octree_resolution=octree_res,
            mc_algo="mc",
            enable_pbar=False,
        )
        p.vae.to("cpu")  # type: ignore[attr-defined]
        torch.cuda.empty_cache()

    return meshes[0]


def _run_hunyuan3d_local(
    job_id: str,
    image_path: Path,
    out_glb: Path,
    remove_background: bool = True,
    quality_preset: str = "turbo",
) -> Path:
    global _hy3d_pipeline_cache

    repo_path = get_secret("hunyuan3d_repo_path") or (
        str(DEFAULT_HUNYUAN3D_REPO) if (DEFAULT_HUNYUAN3D_REPO / "hy3dgen").exists() else ""
    )
    if repo_path and repo_path not in sys.path:
        sys.path.insert(0, repo_path)

    try:
        import torch  # type: ignore
        from hy3dgen.shapegen import Hunyuan3DDiTFlowMatchingPipeline  # type: ignore
    except ImportError as exc:
        raise RuntimeError(
            "Hunyuan3D-2mini não está instalado neste ambiente Python. "
            "Consulte as instruções de instalação GPU na janela de Configurações."
        ) from exc

    if not torch.cuda.is_available():
        raise RuntimeError("PyTorch sem CUDA disponível. Instale PyTorch com suporte CUDA para rodar na RTX 4060.")

    img = Image.open(image_path).convert("RGBA")
    arr_alpha = np.array(img, dtype=np.uint8)[:, :, 3]
    has_alpha = float(np.mean(arr_alpha < 128)) > 0.02

    if remove_background and not has_alpha:
        _update_job(job_id, progress=16, message="Recortando fundo do objeto com rembg...")
        try:
            from hy3dgen.rembg import BackgroundRemover  # type: ignore

            rembg_fn = BackgroundRemover()
            img = rembg_fn(img.convert("RGB")).convert("RGBA")
        except Exception:
            rgb_np = np.array(img.convert("RGB"), dtype=np.uint8)
            fg_mask, _ = _detect_border_background_mask(rgb_np, tolerance=30.0)
            rgba_np = np.array(img, dtype=np.uint8)
            rgba_np[:, :, 3] = np.where(fg_mask, 255, 0).astype(np.uint8)
            img = Image.fromarray(rgba_np, mode="RGBA")

    preset = quality_preset if quality_preset in {"turbo", "high", "ultra"} else "turbo"
    default_mini_id = get_secret("hunyuan3d_model_id") or "tencent/Hunyuan3D-2mini"

    # Preset configuration: trade compute time for higher DiT capacity, full flow-matching steps, and exact VAE decoding
    if preset == "ultra":
        target_repo = "tencent/Hunyuan3D-2"
        target_sub = "hunyuan3d-dit-v2-0"
        use_flash = False
        steps = 50
        octree_res = 400
        guidance = 5.5
        num_chunks = 20000
    elif preset == "high":
        target_repo = default_mini_id
        target_sub = "hunyuan3d-dit-v2-mini"
        use_flash = False
        steps = 35
        octree_res = 384
        guidance = 5.5
        num_chunks = 20000
    else:
        target_repo = default_mini_id
        target_sub = "hunyuan3d-dit-v2-mini-turbo"
        use_flash = True
        steps = 5
        octree_res = 300
        guidance = 5.0
        num_chunks = 16000

    cache_key = f"{preset}:{target_repo}:{target_sub}"
    vram_gb = torch.cuda.get_device_properties(0).total_memory / (1024**3)

    with _hy3d_lock:
        if _hy3d_pipeline_cache is None or _hy3d_pipeline_cache[0] != cache_key:  # type: ignore[index]
            # Free any previously cached model before loading a new preset on 8 GB GPUs
            if _hy3d_pipeline_cache is not None:
                _hy3d_pipeline_cache = None
                gc.collect()
                torch.cuda.empty_cache()

            _update_job(
                job_id,
                progress=26,
                message=f"Carregando {target_repo} ({target_sub}, modo {preset}) na GPU... (1ª execução baixa os pesos)",
            )
            use_staged = bool(preset in {"high", "ultra"} and vram_gb <= 10.5)
            load_device = "cpu" if use_staged else "cuda"

            try:
                pipe = Hunyuan3DDiTFlowMatchingPipeline.from_pretrained(
                    target_repo,
                    subfolder=target_sub,
                    variant="fp16",
                    use_safetensors=True,
                    dtype=torch.float16,
                    device=load_device,
                )
            except Exception:
                pipe = Hunyuan3DDiTFlowMatchingPipeline.from_pretrained(
                    target_repo,
                    subfolder=target_sub,
                    use_safetensors=False,
                    dtype=torch.float16,
                    device=load_device,
                )

            if use_flash:
                pipe.enable_flashvdm(topk_mode="merge")

            _hy3d_pipeline_cache = (cache_key, pipe, use_staged)

        _, pipeline, is_staged = _hy3d_pipeline_cache  # type: ignore[misc]
        _update_job(
            job_id,
            progress=52,
            message=f"Gerando malha 360° ({preset}: {steps} passos, octree {octree_res}) na GPU...",
        )
        if is_staged:
            mesh = _run_hunyuan3d_staged(
                pipeline=pipeline,
                image=img,
                steps=steps,
                guidance=guidance,
                octree_res=octree_res,
                num_chunks=num_chunks,
                seed=12345,
            )
        else:
            mesh = pipeline(
                image=img,
                num_inference_steps=steps,
                guidance_scale=guidance,
                octree_resolution=octree_res,
                num_chunks=num_chunks,
                generator=torch.manual_seed(12345),
                output_type="trimesh",
            )[0]
        _update_job(job_id, progress=85, message="Exportando malha 360° da GPU...")
        mesh.export(str(out_glb))
        torch.cuda.empty_cache()

    return out_glb


def _run_triposr_local(job_id: str, image_path: Path, out_glb: Path) -> Path:
    try:
        import torch  # type: ignore
        from tsr.system import TSR  # type: ignore
    except ImportError as exc:
        raise RuntimeError("TripoSR (pacote `tsr`) não está instalado neste ambiente Python.") from exc

    device = "cuda:0" if torch.cuda.is_available() else "cpu"
    _update_job(job_id, progress=25, message=f"Carregando TripoSR em {device}...")
    model = TSR.from_pretrained("stabilityai/TripoSR", config_name="config.yaml", weight_name="model.ckpt")
    model.renderer.set_chunk_size(8192)
    model.to(device)

    img = Image.open(image_path).convert("RGB")
    _update_job(job_id, progress=55, message="Reconstruindo objeto 360° com TripoSR...")
    with torch.no_grad():
        scene_codes = model([img], device=device)
        meshes = model.extract_mesh(scene_codes, has_vertex_color=False, resolution=256)
    meshes[0].export(str(out_glb))
    if torch.cuda.is_available():
        torch.cuda.empty_cache()
    return out_glb


def start_volumetric_job(req: VolumetricGenerateRequest) -> VolumetricJobStatus:
    source_path: Path | None = None
    source_name = (req.prompt or "objeto_3d")[:36]
    if req.image_id:
        source_path, meta = get_upload_source(req.image_id)
        source_name = meta.get("filename", source_name)
        if meta["ext"] == ".svg":
            raise ValueError("Modo 360° Volumétrico requer imagem raster (PNG, JPG ou WebP). Para SVG, use o modo Logo/CAD.")

    has_prompt = bool(req.prompt and req.prompt.strip())
    if source_path is None and not has_prompt:
        raise ValueError("Envie uma imagem 2D ou digite um prompt de texto (ex.: para Tripo3D/Meshy).")

    provider = _resolve_provider(req.provider)
    if source_path is None and provider not in {"tripo3d", "meshy"}:
        raise ValueError(
            "Geração 3D apenas por texto requer Tripo3D Cloud API ou Meshy Cloud API configurada em Configurações. "
            "Para usar GPU local (Hunyuan3D-2mini) ou Escultura Local, envie uma imagem 2D do personagem."
        )

    job_id, job_dir = create_job_dir(prefix="vol")
    tag = f"vasinho_{provider}" if req.planter.enabled else f"360_{provider}"
    stl_path = allocate_stl_path(job_dir=job_dir, source_name=source_name, tag=tag)

    status = VolumetricJobStatus(
        job_id=job_id,
        status="queued",
        progress=5,
        message=f"Job criado ({provider})...",
        provider=provider,
    )
    with _jobs_lock:
        _jobs[job_id] = status

    def worker() -> None:
        try:
            _update_job(job_id, status="running", progress=10, message="Preparando entrada 3D...")
            raw_glb = job_dir / "raw_ai.glb"
            rotate_yup = False

            if provider == "sculpt_local":
                assert source_path is not None
                _update_job(job_id, progress=35, message="Calculando volume orgânico e relevo 3D local...")
                raw_mesh = _build_local_sculpt_mesh(
                    image_path=source_path,
                    remove_background=req.remove_background,
                    depth_scale=req.depth_scale,
                    double_sided=req.double_sided,
                    smoothing=req.smoothing,
                )
                _update_job(
                    job_id,
                    progress=75,
                    message=(
                        "Escavando cavidade do vasinho, nivelando base e validando DFM..."
                        if req.planter.enabled
                        else "Normalizando escala (mm), base plana, DFM e STL/3MF..."
                    ),
                )
                stats, parts = prepare_volumetric_mesh_for_printing(
                    raw_mesh=raw_mesh,
                    output_dir=job_dir,
                    target_height_mm=req.target_height_mm,
                    add_flat_base=req.add_flat_base,
                    base_pedestal_mm=req.base_pedestal_mm,
                    rotate_yup_to_zup=False,
                    nozzle_mm=req.nozzle_mm,
                    stl_output_path=stl_path,
                    planter=req.planter,
                    surface_polish=req.surface_polish,
                )
            else:
                if provider == "tripo3d":
                    asyncio.run(_run_tripo3d_cloud(job_id, source_path, req.prompt, raw_glb))
                    rotate_yup = True
                elif provider == "meshy":
                    asyncio.run(_run_meshy_cloud(job_id, source_path, req.prompt, raw_glb))
                    rotate_yup = True
                elif provider == "hunyuan3d_local":
                    assert source_path is not None
                    _run_hunyuan3d_local(
                        job_id,
                        source_path,
                        raw_glb,
                        remove_background=req.remove_background,
                        quality_preset=req.quality_preset,
                    )
                    rotate_yup = True
                elif provider == "triposr_local":
                    assert source_path is not None
                    _run_triposr_local(job_id, source_path, raw_glb)
                    rotate_yup = False
                else:
                    raise ValueError(f"Provedor desconhecido: {provider}")

                _update_job(
                    job_id,
                    progress=92,
                    message=(
                        "Polindo superfície, escavando cavidade CAD do vasinho e rodando DFM..."
                        if req.planter.enabled
                        else "Polindo malha, reparando, rodando DFM e exportando STL/3MF..."
                    ),
                )
                stats, parts = prepare_volumetric_mesh_for_printing(
                    raw_mesh=raw_glb,
                    output_dir=job_dir,
                    target_height_mm=req.target_height_mm,
                    add_flat_base=req.add_flat_base,
                    base_pedestal_mm=req.base_pedestal_mm,
                    rotate_yup_to_zup=rotate_yup,
                    nozzle_mm=req.nozzle_mm,
                    stl_output_path=stl_path,
                    planter=req.planter,
                    surface_polish=req.surface_polish,
                )

            result = GenerateModelResponse(
                job_id=job_id,
                mode="volumetric",
                provider=provider,
                stl_url=f"/api/jobs/{job_id}/model.stl",
                stl_filename=stl_path.name,
                stl_local_path=str(stl_path.resolve()),
                threemf_url=f"/api/jobs/{job_id}/model.3mf",
                glb_url=f"/api/jobs/{job_id}/preview.glb",
                svg_url=None,
                stats=stats,
                parts=parts,
            )
            _update_job(
                job_id,
                status="completed",
                progress=100,
                message="Modelo 3D pronto para download!",
                result=result,
            )
        except Exception as exc:
            _update_job(
                job_id,
                status="failed",
                progress=100,
                message="Falha na geração 3D.",
                error=str(exc),
            )

    t = threading.Thread(target=worker, daemon=True)
    t.start()
    time.sleep(0.01)
    return get_job_status(job_id) or status
