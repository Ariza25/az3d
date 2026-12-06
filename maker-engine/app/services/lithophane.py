from __future__ import annotations

import math
from pathlib import Path

import cv2
import numpy as np
import trimesh
from PIL import Image

from app.schemas import LithophaneGenerateRequest, MeshStats, PartSummary
from app.services.cad_extruder import export_multicolor_3mf
from app.services.dfm_analyzer import analyze_dfm


def _prepare_thickness_grid(
    image_path: Path,
    req: LithophaneGenerateRequest,
) -> tuple[np.ndarray, float, float]:
    """
    Load photo/image, apply optional CLAHE contrast enhancement, frame border,
    and convert luminance into exact physical thickness grid (mm) of shape (rows, cols).
    Returns (thickness_mm_grid, width_mm, height_mm).
    """
    pil_img = Image.open(image_path).convert("RGB")
    w0, h0 = pil_img.size
    aspect = max(0.2, min(5.0, w0 / max(1, h0)))

    target_w_mm = float(req.width_mm)
    target_h_mm = round(target_w_mm / aspect, 2)

    if req.resolution == "draft":
        max_cells = 140
    elif req.resolution == "high":
        max_cells = 320
    else:
        max_cells = 220

    if target_w_mm >= target_h_mm:
        cols = max_cells
        rows = max(40, int(round(max_cells / aspect)))
    else:
        rows = max_cells
        cols = max(40, int(round(max_cells * aspect)))

    pil_resized = pil_img.resize((cols, rows), Image.Resampling.LANCZOS)
    gray = cv2.cvtColor(np.array(pil_resized, dtype=np.uint8), cv2.COLOR_RGB2GRAY)

    if req.auto_contrast:
        clahe = cv2.createCLAHE(clipLimit=2.2, tileGridSize=(8, 8))
        gray = clahe.apply(gray)

    # Mild Gaussian blur reduces pixel stair-stepping on 0.4mm nozzles
    gray_f = cv2.GaussianBlur(gray.astype(np.float64) / 255.0, (3, 3), 0.6)

    # Standard lithophane: dark pixels (0) = thick (blocks light), bright pixels (1) = thin (glows)
    lum = (1.0 - gray_f) if req.invert_luminance else gray_f
    min_t = float(req.min_thickness_mm)
    max_t = max(min_t + 0.4, float(req.max_thickness_mm))
    thickness = max_t - lum * (max_t - min_t)

    # Add solid framing border around outer edges so lithophane doesn't warp
    frame_mm = float(req.frame_mm)
    if frame_mm >= 0.4:
        px_per_mm_x = cols / target_w_mm
        px_per_mm_y = rows / target_h_mm
        bx = max(2, int(round(frame_mm * px_per_mm_x)))
        by = max(2, int(round(frame_mm * px_per_mm_y)))
        frame_t = max_t + 0.4
        thickness[:by, :] = frame_t
        thickness[-by:, :] = frame_t
        if req.shape != "cylinder":
            thickness[:, :bx] = frame_t
            thickness[:, -bx:] = frame_t

    return thickness, target_w_mm, target_h_mm


def _build_watertight_grid_solid(
    front_pts: np.ndarray,
    back_pts: np.ndarray,
    wrap_u: bool = False,
) -> trimesh.Trimesh:
    """
    Build a guaranteed watertight closed mesh from two matched 2D grids of 3D points:
    front_pts and back_pts of shape (R, C, 3).
    If wrap_u=True, column C-1 connects seamlessly back to column 0 (360° closed cylinder!).
    """
    R, C, _ = front_pts.shape
    n_surf = R * C

    verts = np.vstack([front_pts.reshape(-1, 3), back_pts.reshape(-1, 3)])

    def f_idx(r: np.ndarray, c: np.ndarray) -> np.ndarray:
        return r * C + (c % C)

    # Vectorized quad indices for front and back surfaces
    rr, cc = np.mgrid[0 : R - 1, 0 : (C if wrap_u else C - 1)]
    r0 = rr.ravel()
    c0 = cc.ravel()
    r1 = r0 + 1
    c1 = (c0 + 1) % C

    a = f_idx(r0, c0)
    b = f_idx(r0, c1)
    c = f_idx(r1, c1)
    d = f_idx(r1, c0)

    # Front surface
    f_front1 = np.column_stack([a, b, c])
    f_front2 = np.column_stack([a, c, d])

    # Back surface (reversed winding)
    ba, bb, bc, bd = a + n_surf, b + n_surf, c + n_surf, d + n_surf
    f_back1 = np.column_stack([ba, bc, bb])
    f_back2 = np.column_stack([ba, bd, bc])

    walls: list[np.ndarray] = []

    # Top edge (r = 0, u goes c -> c+1)
    c_range = np.arange(C if wrap_u else C - 1)
    t0 = f_idx(np.zeros_like(c_range), c_range)
    t1 = f_idx(np.zeros_like(c_range), (c_range + 1) % C)
    walls.append(np.column_stack([t0, t0 + n_surf, t1 + n_surf]))
    walls.append(np.column_stack([t0, t1 + n_surf, t1]))

    # Bottom edge (r = R-1, u goes c+1 -> c)
    b0 = f_idx(np.full_like(c_range, R - 1), c_range)
    b1 = f_idx(np.full_like(c_range, R - 1), (c_range + 1) % C)
    walls.append(np.column_stack([b0, b1, b1 + n_surf]))
    walls.append(np.column_stack([b0, b1 + n_surf, b0 + n_surf]))

    if not wrap_u:
        # Left edge (c = 0)
        r_range = np.arange(R - 1)
        l0 = f_idx(r_range, np.zeros_like(r_range))
        l1 = f_idx(r_range + 1, np.zeros_like(r_range))
        walls.append(np.column_stack([l0, l1, l1 + n_surf]))
        walls.append(np.column_stack([l0, l1 + n_surf, l0 + n_surf]))

        # Right edge (c = C-1)
        ri0 = f_idx(r_range, np.full_like(r_range, C - 1))
        ri1 = f_idx(r_range + 1, np.full_like(r_range, C - 1))
        walls.append(np.column_stack([ri0, ri0 + n_surf, ri1 + n_surf]))
        walls.append(np.column_stack([ri0, ri1 + n_surf, ri1]))

    faces = np.vstack([f_front1, f_front2, f_back1, f_back2, *walls])
    mesh = trimesh.Trimesh(vertices=verts, faces=faces, process=True)
    trimesh.repair.fix_winding(mesh)
    trimesh.repair.fix_normals(mesh)
    if mesh.is_watertight and mesh.volume < 0:
        mesh.invert()
    return mesh


def build_lithophane_model(
    image_path: Path,
    req: LithophaneGenerateRequest,
    output_dir: Path,
    stl_output_path: Path | None = None,
) -> tuple[MeshStats, list[PartSummary]]:
    """Build a watertight 3D-printable lithophane (flat, self-standing curved arc, or 360° lamp cylinder)."""
    thickness, width_mm, height_mm = _prepare_thickness_grid(image_path, req)
    rows, cols = thickness.shape

    # Row 0 is TOP of photo -> highest Y (flat) or highest Z (curved/cylinder)
    u = np.linspace(0.0, 1.0, cols, endpoint=(req.shape != "cylinder"))
    v = np.linspace(1.0, 0.0, rows)  # top of image = 1, bottom = 0
    uu, vv = np.meshgrid(u, v)

    if req.shape == "flat":
        # Flat plaque resting at z = 0 with relief facing +Z
        x = (uu - 0.5) * width_mm
        y = (vv - 0.5) * height_mm
        front_pts = np.stack([x, y, thickness], axis=-1)
        back_pts = np.stack([x, y, np.zeros_like(thickness)], axis=-1)
        mesh = _build_watertight_grid_solid(front_pts, back_pts, wrap_u=False)

    elif req.shape == "curved":
        # Self-standing vertical curved arc: stands on Z = 0, photo width wraps along arc!
        arc_rad = math.radians(float(req.curve_angle_deg))
        radius_inner = width_mm / arc_rad
        theta = (uu - 0.5) * arc_rad  # -arc/2 .. +arc/2
        z = vv * height_mm

        r_out = radius_inner + thickness
        front_pts = np.stack([r_out * np.sin(theta), r_out * np.cos(theta), z], axis=-1)
        back_pts = np.stack([radius_inner * np.sin(theta), radius_inner * np.cos(theta), z], axis=-1)
        mesh = _build_watertight_grid_solid(front_pts, back_pts, wrap_u=False)

    else:  # cylinder (360° lamp shade)
        radius_inner = width_mm / (2.0 * math.pi)
        theta = uu * (2.0 * math.pi)
        z = vv * height_mm

        r_out = radius_inner + thickness
        front_pts = np.stack([r_out * np.sin(theta), r_out * np.cos(theta), z], axis=-1)
        back_pts = np.stack([radius_inner * np.sin(theta), radius_inner * np.cos(theta), z], axis=-1)
        mesh = _build_watertight_grid_solid(front_pts, back_pts, wrap_u=True)

    # Center X/Y around (0, 0) and rest bottom cleanly at Z = 0.0
    b = mesh.bounds
    cx = float((b[0][0] + b[1][0]) / 2.0)
    cy = float((b[0][1] + b[1][1]) / 2.0)
    min_z = float(b[0][2])
    mesh.apply_translation([-cx, -cy, -min_z])

    # Export STL (into dedicated stl/ folder when provided) + 3MF + warm ivory PLA GLB preview
    stl_path = stl_output_path or (output_dir / "model.stl")
    stl_path.parent.mkdir(parents=True, exist_ok=True)
    mesh.export(str(stl_path), file_type="stl")

    threemf_path = output_dir / "model.3mf"
    export_multicolor_3mf([("Litofania", "#f8f4e8", mesh)], threemf_path)

    preview_mesh = mesh.copy()
    preview_mesh.visual = trimesh.visual.TextureVisuals(
        material=trimesh.visual.material.PBRMaterial(
            baseColorFactor=[0.96, 0.94, 0.88, 1.0],
            metallicFactor=0.02,
            roughnessFactor=0.55,
        )
    )
    glb_scene = trimesh.Scene()
    glb_scene.add_geometry(preview_mesh, geom_name="Litofania", node_name="node_litofania")
    glb_scene.export(str(output_dir / "preview.glb"), file_type="glb")

    b = mesh.bounds
    dims = (
        round(float(b[1][0] - b[0][0]), 2),
        round(float(b[1][1] - b[0][1]), 2),
        round(float(b[1][2] - b[0][2]), 2),
    )
    vol_cm3 = round(abs(float(mesh.volume)) / 1000.0, 3) if mesh.is_watertight else 0.0
    # Lithophanes are always printed at 100% infill / all walls -> exact solid PLA weight!
    est_g = round(vol_cm3 * 1.24, 2)

    dfm = analyze_dfm(mesh=mesh, is_manifold=bool(mesh.is_watertight), nozzle_mm=req.nozzle_mm)
    warnings: list[str] = [
        "Dica Litofania: imprima em PLA branco/marfim com 100% de preenchimento (ou 99 paredes) e altura de camada 0.12–0.16 mm."
    ]
    if req.shape in {"curved", "cylinder"}:
        warnings.append("Recomendado usar Brim (5–8 mm) na mesa para estabilidade vertical da litofania.")

    stats = MeshStats(
        is_watertight=bool(mesh.is_watertight),
        is_manifold=bool(mesh.is_watertight),
        triangles=int(len(mesh.faces)),
        vertices=int(len(mesh.vertices)),
        dimensions_mm=dims,
        volume_cm3=vol_cm3,
        estimated_filament_g=est_g,
        part_count=1,
        warnings=warnings,
        dfm=dfm,
    )
    parts = [
        PartSummary(
            name=f"Litofania ({req.shape})",
            color_hex="#f8f4e8",
            triangles=int(len(mesh.faces)),
            volume_cm3=vol_cm3,
        )
    ]
    return stats, parts
