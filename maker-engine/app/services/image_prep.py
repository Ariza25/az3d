from __future__ import annotations

import colorsys
from dataclasses import dataclass
from pathlib import Path

import cv2
import numpy as np
from PIL import Image

from app.schemas import ColorLayer


@dataclass
class PreparedRaster:
    width: int
    height: int
    rgba: np.ndarray  # HxWx4 uint8 (cleaned foreground + quantized colors)
    foreground_mask: np.ndarray  # HxW bool
    layers: list[ColorLayer]
    layer_masks: dict[str, np.ndarray]  # layer_id -> HxW uint8 (0 or 255)
    bg_color_rgb: tuple[int, int, int] | None


def rgb_to_hex(rgb: tuple[int, int, int] | np.ndarray) -> str:
    r, g, b = int(rgb[0]), int(rgb[1]), int(rgb[2])
    return f"#{r:02x}{g:02x}{b:02x}"


def describe_color_pt(rgb: tuple[int, int, int]) -> str:
    r, g, b = rgb[0] / 255.0, rgb[1] / 255.0, rgb[2] / 255.0
    h, s, v = colorsys.rgb_to_hsv(r, g, b)
    hue = h * 360.0
    if v < 0.16:
        return "Preto"
    if s < 0.12:
        if v > 0.88:
            return "Branco"
        if v > 0.55:
            return "Cinza Claro"
        return "Cinza Escuro"
    if hue < 15 or hue >= 345:
        return "Vermelho"
    if hue < 42:
        return "Laranja" if v > 0.55 else "Marrom"
    if hue < 68:
        return "Amarelo"
    if hue < 160:
        return "Verde"
    if hue < 200:
        return "Ciano"
    if hue < 255:
        return "Azul"
    if hue < 295:
        return "Roxo"
    return "Rosa"


def _try_rembg(pil_img: Image.Image) -> Image.Image | None:
    try:
        from rembg import remove  # type: ignore

        out = remove(pil_img)
        if isinstance(out, Image.Image):
            return out.convert("RGBA")
    except Exception:
        return None
    return None


def _detect_border_background_mask(rgb: np.ndarray, tolerance: float = 28.0) -> tuple[np.ndarray, tuple[int, int, int]]:
    """Detect outer background connected to image borders using Lab color distance + flood fill."""
    h, w = rgb.shape[:2]
    border_pixels = np.concatenate(
        [
            rgb[0, :, :],
            rgb[-1, :, :],
            rgb[:, 0, :],
            rgb[:, -1, :],
        ],
        axis=0,
    )
    bg_rgb = np.median(border_pixels, axis=0).astype(np.uint8)
    bg_tuple = (int(bg_rgb[0]), int(bg_rgb[1]), int(bg_rgb[2]))

    lab = cv2.cvtColor(rgb, cv2.COLOR_RGB2LAB).astype(np.float32)
    bg_lab = cv2.cvtColor(bg_rgb.reshape(1, 1, 3), cv2.COLOR_RGB2LAB).astype(np.float32)[0, 0]
    dist = np.linalg.norm(lab - bg_lab, axis=2)

    candidate_bg = (dist <= tolerance).astype(np.uint8) * 255

    # Flood fill from all candidate border pixels to separate outer background from enclosed interior shapes
    flood_mask = np.zeros((h + 2, w + 2), np.uint8)
    work = candidate_bg.copy()
    outer_bg = np.zeros((h, w), dtype=bool)

    # Connected components on candidate_bg: any component touching the image border is outer background!
    num_labels, labels = cv2.connectedComponents(work, connectivity=4)
    if num_labels > 1:
        border_labels = set(np.unique(labels[0, :]).tolist())
        border_labels.update(np.unique(labels[-1, :]).tolist())
        border_labels.update(np.unique(labels[:, 0]).tolist())
        border_labels.update(np.unique(labels[:, -1]).tolist())
        border_labels.discard(0)
        if border_labels:
            outer_bg = np.isin(labels, list(border_labels))

    _ = flood_mask
    fg_mask = ~outer_bg
    return fg_mask, bg_tuple


def _merge_close_colors(
    centers_rgb: np.ndarray,
    pixel_labels: np.ndarray,
    lab_threshold: float = 18.0,
) -> tuple[np.ndarray, np.ndarray]:
    """Merge K-means centers that are perceptually too similar (e.g., JPEG artifacts or anti-aliased edges)."""
    k = len(centers_rgb)
    if k <= 1:
        return centers_rgb, pixel_labels

    counts = np.bincount(pixel_labels, minlength=k)
    order = np.argsort(-counts)  # largest cluster first

    centers_lab = cv2.cvtColor(
        centers_rgb.astype(np.uint8).reshape(1, k, 3),
        cv2.COLOR_RGB2LAB,
    ).astype(np.float32)[0]

    kept_indices: list[int] = []
    remap = np.zeros(k, dtype=np.int32)

    for idx in order:
        if counts[idx] == 0:
            continue
        merged_into: int | None = None
        for new_i, kept_idx in enumerate(kept_indices):
            d = float(np.linalg.norm(centers_lab[idx] - centers_lab[kept_idx]))
            if d < lab_threshold:
                merged_into = new_i
                break
        if merged_into is not None:
            remap[idx] = merged_into
        else:
            remap[idx] = len(kept_indices)
            kept_indices.append(int(idx))

    new_centers = centers_rgb[kept_indices]
    new_labels = remap[pixel_labels]
    return new_centers, new_labels


def prepare_raster_image(
    image_path: Path,
    max_colors: int = 4,
    remove_background: bool = True,
    use_rembg: bool = False,
    target_max_side: int = 1280,
) -> PreparedRaster:
    """Load PNG/JPG/WebP, clean background, quantize foreground into crisp layers."""
    pil_img = Image.open(image_path).convert("RGBA")

    # Normalize resolution: upscale tiny logos for crisper vectorization, cap huge photos for speed
    w, h = pil_img.size
    max_side = max(w, h)
    if max_side > target_max_side:
        scale = target_max_side / max_side
        pil_img = pil_img.resize((max(1, int(w * scale)), max(1, int(h * scale))), Image.Resampling.LANCZOS)
    elif max_side < 512:
        scale = min(3.0, 768.0 / max_side)
        pil_img = pil_img.resize((max(1, int(w * scale)), max(1, int(h * scale))), Image.Resampling.LANCZOS)

    w, h = pil_img.size
    arr = np.array(pil_img, dtype=np.uint8)
    rgb = arr[:, :, :3]
    alpha = arr[:, :, 3]

    transparent_ratio = float(np.mean(alpha < 128))
    has_meaningful_alpha = transparent_ratio > 0.015

    bg_color_rgb: tuple[int, int, int] | None = None
    if not remove_background:
        fg_mask = alpha >= 96 if has_meaningful_alpha else np.ones((h, w), dtype=bool)
    elif has_meaningful_alpha:
        fg_mask = alpha >= 110
    else:
        rembg_img = _try_rembg(pil_img) if use_rembg else None
        if rembg_img is not None:
            rembg_arr = np.array(rembg_img, dtype=np.uint8)
            fg_mask = rembg_arr[:, :, 3] >= 128
            rgb = rembg_arr[:, :, :3]
        else:
            fg_mask, bg_color_rgb = _detect_border_background_mask(rgb)

    # Fallback if everything got masked out
    if int(np.sum(fg_mask)) < 25:
        fg_mask = np.ones((h, w), dtype=bool)
        bg_color_rgb = None

    # Mild edge-preserving bilateral filter on RGB before clustering to kill JPEG noise while keeping crisp edges
    rgb_smooth = cv2.bilateralFilter(rgb, d=5, sigmaColor=35, sigmaSpace=35)

    # Sample foreground pixels for K-means clustering in LAB space
    fg_coords = np.argwhere(fg_mask)
    fg_rgb = rgb_smooth[fg_mask]
    fg_lab = cv2.cvtColor(fg_rgb.reshape(-1, 1, 3), cv2.COLOR_RGB2LAB).reshape(-1, 3).astype(np.float32)

    k = max(1, min(int(max_colors), 8, len(fg_lab)))
    # Subsample if huge for instant K-means (< 80ms)
    if len(fg_lab) > 60_000:
        rng = np.random.default_rng(42)
        sample_idx = rng.choice(len(fg_lab), size=60_000, replace=False)
        sample_lab = fg_lab[sample_idx]
    else:
        sample_lab = fg_lab

    criteria = (cv2.TERM_CRITERIA_EPS + cv2.TERM_CRITERIA_MAX_ITER, 25, 0.5)
    _, _, centers_lab = cv2.kmeans(
        sample_lab,
        k,
        None,
        criteria,
        attempts=3,
        flags=cv2.KMEANS_PP_CENTERS,
    )

    # Assign all foreground pixels to nearest center
    dists = np.linalg.norm(fg_lab[:, None, :] - centers_lab[None, :, :], axis=2)
    fg_labels = np.argmin(dists, axis=1).astype(np.int32)

    # Compute exact RGB center of each cluster from original sharp RGB pixels
    orig_fg_rgb = rgb[fg_mask].astype(np.float32)
    centers_rgb = np.zeros((k, 3), dtype=np.uint8)
    for i in range(k):
        sel = orig_fg_rgb[fg_labels == i]
        if len(sel) > 0:
            centers_rgb[i] = np.clip(np.median(sel, axis=0), 0, 255).astype(np.uint8)

    # Merge perceptually identical clusters (prevents splitting solid black into #050505 + #181818)
    centers_rgb, fg_labels = _merge_close_colors(centers_rgb, fg_labels, lab_threshold=20.0)

    # Build 2D label image (-1 for background, 0..M-1 for color clusters)
    label_map = np.full((h, w), -1, dtype=np.int16)
    label_map[fg_coords[:, 0], fg_coords[:, 1]] = fg_labels

    # Remove tiny 1-2px anti-aliased fringe noise via morphological mode cleanup on foreground
    if len(centers_rgb) > 1:
        shifted = (label_map + 1).astype(np.uint8)
        med = cv2.medianBlur(shifted, 3)
        # Only update pixels inside foreground where median is also a valid foreground cluster
        valid_update = fg_mask & (med > 0)
        label_map[valid_update] = med[valid_update].astype(np.int16) - 1

    total_fg_pixels = max(1, int(np.sum(fg_mask)))
    bg_lab_ref: np.ndarray | None = None
    if bg_color_rgb is not None:
        bg_lab_ref = cv2.cvtColor(
            np.array([[bg_color_rgb]], dtype=np.uint8),
            cv2.COLOR_RGB2LAB,
        ).astype(np.float32)[0, 0]

    # Build cleaned RGBA preview & per-layer masks sorted by area descending
    cleaned_rgba = np.zeros((h, w, 4), dtype=np.uint8)
    raw_layers: list[tuple[int, float, tuple[int, int, int], np.ndarray, bool]] = []

    min_area_px = max(16, int(total_fg_pixels * 0.0025))  # ignore < 0.25% micro-noise clusters

    for idx in range(len(centers_rgb)):
        mask_bool = label_map == idx
        area_px = int(np.sum(mask_bool))
        if area_px < min_area_px:
            continue
        color_rgb = (int(centers_rgb[idx, 0]), int(centers_rgb[idx, 1]), int(centers_rgb[idx, 2]))

        # Check if this enclosed region matches the detected outer background (e.g., interior of letter 'O')
        is_bg_guess = False
        if bg_lab_ref is not None and not has_meaningful_alpha:
            c_lab = cv2.cvtColor(
                np.array([[color_rgb]], dtype=np.uint8),
                cv2.COLOR_RGB2LAB,
            ).astype(np.float32)[0, 0]
            if float(np.linalg.norm(c_lab - bg_lab_ref)) < 18.0:
                is_bg_guess = True

        mask_u8 = (mask_bool.astype(np.uint8)) * 255
        # Remove tiny disconnected speckles inside this mask
        num_c, cc_labels, stats, _ = cv2.connectedComponentsWithStats(mask_u8, connectivity=8)
        if num_c > 1:
            min_cc = max(9, int(w * h * 0.00008))
            clean_mask = np.zeros_like(mask_u8)
            for c_id in range(1, num_c):
                if stats[c_id, cv2.CC_STAT_AREA] >= min_cc:
                    clean_mask[cc_labels == c_id] = 255
            if int(np.sum(clean_mask > 0)) > 0:
                mask_u8 = clean_mask

        area_pct = round(100.0 * float(np.sum(mask_u8 > 0)) / total_fg_pixels, 2)
        if area_pct <= 0:
            continue
        raw_layers.append((idx, area_pct, color_rgb, mask_u8, is_bg_guess))

    # Guarantee at least one layer exists
    if not raw_layers:
        fallback_rgb = (24, 24, 27)
        mask_u8 = (fg_mask.astype(np.uint8)) * 255
        raw_layers.append((0, 100.0, fallback_rgb, mask_u8, False))

    # Sort: non-background layers first (largest to smallest), background-guess layers last
    raw_layers.sort(key=lambda item: (item[4], -item[1]))

    layers: list[ColorLayer] = []
    layer_masks: dict[str, np.ndarray] = {}
    used_names: dict[str, int] = {}

    enabled_rank = 0
    for i, (_, area_pct, color_rgb, mask_u8, is_bg_guess) in enumerate(raw_layers):
        layer_id = f"layer_{i + 1}"
        base_name = describe_color_pt(color_rgb)
        used_names[base_name] = used_names.get(base_name, 0) + 1
        label_name = base_name if used_names[base_name] == 1 else f"{base_name} {used_names[base_name]}"
        if is_bg_guess:
            label_name = f"{label_name} (Fundo interno)"

        # If ALL layers were flagged as bg_guess, keep the first one enabled
        enabled = not is_bg_guess
        if i == 0 and all(item[4] for item in raw_layers):
            enabled = True
            is_bg_guess = False

        # Give subtle stepped heights by default so multi-color relief pops nicely right away!
        default_height = round(2.0 + enabled_rank * 0.6, 2) if enabled else 1.2
        if enabled:
            enabled_rank += 1

        layers.append(
            ColorLayer(
                id=layer_id,
                name=label_name,
                hex=rgb_to_hex(color_rgb),
                area_pct=area_pct,
                enabled=enabled,
                height_mm=min(default_height, 6.0),
                is_background_guess=is_bg_guess,
            )
        )
        layer_masks[layer_id] = mask_u8

        if enabled:
            sel = mask_u8 > 0
            cleaned_rgba[sel, 0] = color_rgb[0]
            cleaned_rgba[sel, 1] = color_rgb[1]
            cleaned_rgba[sel, 2] = color_rgb[2]
            cleaned_rgba[sel, 3] = 255

    return PreparedRaster(
        width=w,
        height=h,
        rgba=cleaned_rgba,
        foreground_mask=fg_mask,
        layers=layers,
        layer_masks=layer_masks,
        bg_color_rgb=bg_color_rgb,
    )
