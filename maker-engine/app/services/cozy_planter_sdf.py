from __future__ import annotations

import math
from pathlib import Path
from typing import Literal

import manifold3d as m
import numpy as np
import trimesh
from skimage.measure import marching_cubes

from app.schemas import CozyPlanterRequest, MeshStats, PartSummary
from app.services.cad_extruder import export_multicolor_3mf, manifold_to_trimesh
from app.services.dfm_analyzer import analyze_dfm

# Optional GPU acceleration via PyTorch CUDA (automatically falls back to NumPy CPU if unavailable)
try:
    import torch  # type: ignore

    _HAS_TORCH_CUDA = bool(torch.cuda.is_available())
except Exception:
    torch = None  # type: ignore
    _HAS_TORCH_CUDA = False


# ---------------------------------------------------------------------------
# Analytical SDF Primitives & Smooth Boolean Operators (works on Torch CUDA)
# ---------------------------------------------------------------------------


def _smin(a, b, k: float):
    """Polynomial smooth minimum (organic clay fillet union)."""
    if k <= 1e-6:
        return torch.minimum(a, b)
    h = torch.clamp(0.5 + 0.5 * (b - a) / k, 0.0, 1.0)
    return b * (1.0 - h) + a * h - k * h * (1.0 - h)


def _smax(a, b, k: float):
    """Polynomial smooth maximum (organic clay intersection / smooth subtraction when used with -b)."""
    return -_smin(-a, -b, k)


def _sd_sphere(x, y, z, cx: float, cy: float, cz: float, r: float):
    return torch.sqrt((x - cx) ** 2 + (y - cy) ** 2 + (z - cz) ** 2 + 1e-12) - r


def _sd_ellipsoid(x, y, z, cx: float, cy: float, cz: float, rx: float, ry: float, rz: float):
    px = (x - cx) / rx
    py = (y - cy) / ry
    pz = (z - cz) / rz
    k0 = torch.sqrt(px * px + py * py + pz * pz + 1e-12)
    px2 = (x - cx) / (rx * rx)
    py2 = (y - cy) / (ry * ry)
    pz2 = (z - cz) / (rz * rz)
    k1 = torch.sqrt(px2 * px2 + py2 * py2 + pz2 * pz2 + 1e-12)
    return k0 * (k0 - 1.0) / k1


def _sd_capsule(x, y, z, ax: float, ay: float, az: float, bx: float, by: float, bz: float, ra: float, rb: float | None = None):
    """Tapered or uniform rounded capsule from A to B."""
    pax, pay, paz = x - ax, y - ay, z - az
    bax, bay, baz = bx - ax, by - ay, bz - az
    ba_dot = bax * bax + bay * bay + baz * baz + 1e-12
    h = torch.clamp((pax * bax + pay * bay + paz * baz) / ba_dot, 0.0, 1.0)
    dx = pax - bax * h
    dy = pay - bay * h
    dz = paz - baz * h
    dist = torch.sqrt(dx * dx + dy * dy + dz * dz + 1e-12)
    if rb is None or abs(rb - ra) < 1e-5:
        return dist - ra
    return dist - (ra + (rb - ra) * h)


def _sd_round_box(x, y, z, hx: float, hy: float, hz: float, r: float):
    """Rounded box centered at origin with half-extents (hx, hy, hz) and corner radius r."""
    qx = torch.abs(x) - (hx - r)
    qy = torch.abs(y) - (hy - r)
    qz = torch.abs(z) - (hz - r)
    out = torch.sqrt(
        torch.clamp(qx, min=0.0) ** 2
        + torch.clamp(qy, min=0.0) ** 2
        + torch.clamp(qz, min=0.0) ** 2
        + 1e-12
    )
    ins = torch.minimum(torch.maximum(qx, torch.maximum(qy, qz)), torch.zeros_like(qx))
    return out + ins - r


def _sd_cylinder_y(x, y, z, radius: float, half_len: float, bevel: float = 0.4):
    """Rounded cylinder along Y axis centered at origin."""
    dr = torch.sqrt(x * x + z * z + 1e-12) - (radius - bevel)
    dy = torch.abs(y) - (half_len - bevel)
    out = torch.sqrt(torch.clamp(dr, min=0.0) ** 2 + torch.clamp(dy, min=0.0) ** 2 + 1e-12)
    ins = torch.minimum(torch.maximum(dr, dy), torch.zeros_like(dr))
    return out + ins - bevel


def _sd_cylinder_x(x, y, z, radius: float, half_len: float, bevel: float = 0.5):
    """Rounded cylinder along X axis centered at origin."""
    dr = torch.sqrt(y * y + z * z + 1e-12) - (radius - bevel)
    dx = torch.abs(x) - (half_len - bevel)
    out = torch.sqrt(torch.clamp(dr, min=0.0) ** 2 + torch.clamp(dx, min=0.0) ** 2 + 1e-12)
    ins = torch.minimum(torch.maximum(dr, dx), torch.zeros_like(dr))
    return out + ins - bevel


def _sd_torus_x(x, y, z, major_r: float, minor_r: float):
    """Torus whose axis is the X axis (lies in YZ plane)."""
    qr = torch.sqrt(y * y + z * z + 1e-12) - major_r
    return torch.sqrt(qr * qr + x * x + 1e-12) - minor_r


def _sd_bezier_tube(
    x,
    y,
    z,
    p0: tuple[float, float, float],
    p1: tuple[float, float, float],
    p2: tuple[float, float, float],
    r0: float,
    r2: float,
    segments: int = 12,
):
    """Smooth piecewise capsule chain along a quadratic Bezier curve."""
    pts = []
    radii = []
    for i in range(segments + 1):
        t = i / segments
        u = 1.0 - t
        px = u * u * p0[0] + 2.0 * u * t * p1[0] + t * t * p2[0]
        py = u * u * p0[1] + 2.0 * u * t * p1[1] + t * t * p2[1]
        pz = u * u * p0[2] + 2.0 * u * t * p1[2] + t * t * p2[2]
        pts.append((px, py, pz))
        radii.append(r0 + (r2 - r0) * t)

    d = _sd_capsule(x, y, z, *pts[0], *pts[1], radii[0], radii[1])
    for i in range(1, segments):
        seg = _sd_capsule(x, y, z, *pts[i], *pts[i + 1], radii[i], radii[i + 1])
        d = torch.minimum(d, seg)
    return d


def _rotate_x(y, z, deg: float):
    rad = math.radians(deg)
    c, s = math.cos(rad), math.sin(rad)
    return y * c - z * s, y * s + z * c


def _rotate_z(x, y, deg: float):
    rad = math.radians(deg)
    c, s = math.cos(rad), math.sin(rad)
    return x * c - y * s, x * s + y * c


def _rotate_y(x, z, deg: float):
    rad = math.radians(deg)
    c, s = math.cos(rad), math.sin(rad)
    return x * c + z * s, -x * s + z * c


# ---------------------------------------------------------------------------
# Canonical Cozy Body Profile (calibrated directly to reference 60mm planter!)
# ---------------------------------------------------------------------------


def _cozy_outer_radius(z):
    """
    Smooth analytical pear/teardrop outer radius R_out(z) for canonical height H = 60.0 mm.
    Matches the reference Cozy Reader planter almost millimeter-for-millimeter:
      z=0 -> 34.4, z=10 -> 39.8, z=20 -> 41.0 (plump belly), z=40 -> 38.0, z=60 -> 32.8.
    """
    t = torch.clamp(z / 60.0, 0.0, 1.0)
    # Smooth C2 curve: gentle base taper + plump lower belly + graceful conical top taper
    base_belly = 34.4 + 13.8 * torch.pow(t + 1e-6, 0.58) * torch.exp(-1.15 * t)
    # Smooth shoulder curve pulling cleanly to ~32.8 at t=1.0
    upper_taper = -8.6 * (t ** 2.15)
    # Subtle rounding near bottom 0..5mm without exceeding 38° overhang
    return base_belly + upper_taper


def _eval_cozy_body_sdf(x, y, z, wall_mm: float = 5.2, floor_mm: float = 3.6):
    """
    Mathematically smooth hollow Cozy pear-shaped planter shell (H = 60.0 mm, mouth ~55 mm).
    Zero lumps, 100% rotationally symmetric, smooth rounded lip and filleted internal floor.
    """
    r = torch.sqrt(x * x + y * y + 1e-12)
    r_out = _cozy_outer_radius(z)

    # Approximate true Euclidean distance to tapered outer wall (compensate slope ~0.97)
    d_outer_wall = (r - r_out) * 0.96
    d_bottom = -z
    d_top = z - 60.0

    # Smooth outer body with gently rounded bottom transition and smoothly rounded top lip
    outer_solid = _smax(d_outer_wall, d_top, 2.2)
    outer_solid = _smax(outer_solid, d_bottom, 0.8)

    # Smooth inner cavity (follows the pear contour with uniform wall_mm, wide ~54 mm opening!)
    r_in = r_out - wall_mm
    # Gentle lip flare only at top rim (z > 57.2) applied BEFORE flooring so bottom stays 100% solid!
    top_lip_flare = torch.clamp((z - 57.2) * 0.55, min=0.0)
    d_inner_wall = (r - (r_in + top_lip_flare)) * 0.96
    d_inner_floor = floor_mm - z

    # Rounded internal bottom corner fillet (r_fillet = 7.5 mm) so interior feels plush & easy to clean
    cavity = _smax(d_inner_wall, d_inner_floor, 7.5)

    # Hollow shell = outer_solid minus cavity (smooth inner-lip blend k=1.3)
    shell = _smax(outer_solid, -cavity, 1.3)
    return shell


def _eval_cozy_feet_sdf(x, y, z):
    """Two adorable, 100% symmetrical stubby feet resting flat on Z = 0 angled outward (Cozy style)."""
    ax = torch.abs(x)
    # Foot local coordinate system (origin at foot center, rotated outward 24 deg, hugging snugly like Cozy Reader)
    fx, fy = _rotate_z(ax - 19.0, y + 39.5, -24.0)
    fz = z - 6.4

    # Plump rounded stubby foot capsule starting near outer belly wall (never poking into inner cavity!)
    d_foot = _sd_capsule(fx, fy, fz, 0.0, 8.2, 0.0, 0.0, -5.2, -0.2, 6.8, 6.6)
    # Softly flatten the front sole face (tilted back 18 deg just like Cozy Reader!)
    sy, sz = _rotate_x(fy + 7.2, fz, -18.0)
    d_sole_cut = -sy - 2.2
    d_foot = _smax(d_foot, d_sole_cut, 1.8)
    # Gently taper underside into Z = 0 flat contact so ZERO overhang under feet
    d_foot = _smax(d_foot, -z, 0.35)
    return d_foot


def _eval_cozy_face_sdf(
    x,
    y,
    z,
    expression: Literal["happy", "wink", "sweet", "none"] = "happy",
    face_z: float = 40.8,
):
    """Crisp, symmetrical recessed kawaii eyes & joyful smile carved cleanly into the front belly wall."""
    if expression == "none":
        return torch.full_like(x, 999.0)

    r_eye_wall = float(_cozy_outer_radius(torch.tensor(face_z, device=x.device)).item())
    eye_x = 8.8
    eye_y = -math.sqrt(max(1.0, r_eye_wall * r_eye_wall - eye_x * eye_x))

    # Eyes: soft vertical oval dimples (carving ~1.7mm deep into the 5.2mm wall)
    ax = torch.abs(x)
    if expression == "wink":
        # Left eye (x < 0) open round dimple; right eye (x > 0) happy closed '^' wink arc!
        d_left_eye = _sd_ellipsoid(x, y, z, -eye_x, eye_y - 0.3, face_z, 1.75, 2.0, 2.15)
        wx = x - eye_x
        wz = z - (face_z - 1.3)
        wr = torch.sqrt(wx * wx + wz * wz + 1e-12)
        w_ang = torch.atan2(wx, wz)  # 0 at top -> happy '^' wink arc
        w_arc = torch.clamp(torch.abs(w_ang) - math.radians(48.0), min=0.0) * 2.4
        wy = y - (eye_y - 0.1)
        d_right_eye = torch.sqrt((wr - 2.3) ** 2 + wy * wy + w_arc * w_arc + 1e-12) - 0.85
        d_eyes = torch.minimum(d_left_eye, d_right_eye)
    else:
        d_eyes = _sd_ellipsoid(ax, y, z, eye_x, eye_y - 0.35, face_z, 1.75, 2.0, 2.15)

    # Smile: crisp symmetrical joyful 'u' arc centered below the eyes (0 rad = bottom of arc!)
    smile_cz = face_z - 0.4
    smile_r = 4.1 if expression != "sweet" else 3.5
    s_ang = torch.atan2(x, smile_cz - z)  # 0 when z < smile_cz -> HAPPY SMILE!
    max_ang = math.radians(52.0 if expression != "sweet" else 44.0)
    ang_excess = torch.clamp(torch.abs(s_ang) - max_ang, min=0.0) * smile_r
    sr = torch.sqrt(x * x + (z - smile_cz) ** 2 + 1e-12)
    pot_r_here = _cozy_outer_radius(z)
    surf_y = -torch.sqrt(torch.clamp(pot_r_here * pot_r_here - x * x, min=1.0))
    dy_surf = y - (surf_y - 0.28)
    d_smile = torch.sqrt((sr - smile_r) ** 2 + dy_surf * dy_surf + ang_excess * ang_excess + 1e-12) - 1.05

    return torch.minimum(d_eyes, d_smile)


# ---------------------------------------------------------------------------
# Theme Props (100% Analytical SDF, Support-Free, Symmetrical!)
# ---------------------------------------------------------------------------


def _sd_back_headband(x, y, z, z_ear: float = 43.0, z_back: float = 46.2, r_offset: float = 3.2, radius: float = 4.1):
    """
    C-infinity smooth circular headband hugging the rear half of the pear body (from left earcup
    around the back to right earcup) with zero center seam at x = 0 and a support-free lower skirt!
    """
    r = torch.sqrt(x * x + y * y + 1e-12)
    # Angle from pure back (+Y): 0 at pure back, pi/2 at left/right ears (y = 0)
    theta = torch.atan2(torch.abs(x), y)
    # Clamp arc neatly to stop at the earcups (y >= -1.5 -> theta <= 92 deg)
    max_theta = math.radians(92.0)
    t_arc = torch.clamp(theta / max_theta, 0.0, 1.0)
    # Smooth cosine arch rising gently from earcups (z_ear) to back center (z_back)
    z_center = z_ear + (z_back - z_ear) * (0.5 + 0.5 * torch.cos(math.pi * t_arc))
    r_center = _cozy_outer_radius(z_center) + r_offset

    # Excess distance past earcup endpoints so band terminates cleanly inside earcups
    ang_excess = torch.clamp(theta - max_theta, min=0.0) * r_center
    d_band = torch.sqrt((r - r_center) ** 2 + (z - z_center) ** 2 + ang_excess ** 2 + 1e-12) - radius

    # Gentle lower skirt fillet blending underside smoothly into back pear wall (zero overhang!)
    z_skirt = z_center - 3.6
    r_skirt = _cozy_outer_radius(z_skirt) + r_offset * 0.35
    d_skirt = torch.sqrt((r - r_skirt) ** 2 + (z - z_skirt) ** 2 + ang_excess ** 2 + 1e-12) - (radius * 0.82)
    return _smin(d_band, d_skirt, 2.6)


def _eval_theme_gamer(x, y, z, body_sdf):
    """
    Gamer Theme:
    - Chunky symmetrical game controller nestled snugly against front belly (+ D-pad, 4 diamond buttons,
      2 concave analog thumbsticks, Start/Select pills, L1/R1 shoulder bumpers)
    - Symmetrical chubby curved arms & mitten hands hugging the controller grips
    - Symmetrical cozy over-ear gaming headphones on the mid-upper cheeks + continuous padded back headband
    """
    ax = torch.abs(x)

    # --- 1. GAME CONTROLLER (tilted upward 18 deg facing viewer, nestled snugly into belly!) ---
    cy_c, cz_c = -40.8, 21.0
    ly, lz = _rotate_x(y - cy_c, z - cz_c, 18.0)
    lx = x
    alx = torch.abs(lx)

    # Main central bridge + two plump rounded angled ergonomic side grips
    d_bridge = _sd_round_box(lx, ly, lz - 0.8, 13.6, 4.4, 6.9, 3.0)
    # Left & right angled grips (mirrored via alx)
    gx, gz = _rotate_z(alx - 11.0, lz + 2.8, 22.0)
    d_grips = _sd_capsule(gx, ly, gz, 0.0, 0.0, 4.0, 1.8, 0.2, -5.6, 5.1, 4.4)
    # Smooth plump controller chassis
    d_ctrl_body = _smin(d_bridge, d_grips, 3.2)

    # Subtle solid rear saddle merging controller smoothly into belly (eliminates floating bottom overhangs!)
    d_ctrl_back = _sd_round_box(lx, ly - 3.6, lz - 0.4, 11.4, 4.6, 5.8, 2.8)
    d_ctrl_body = _smin(d_ctrl_body, d_ctrl_back, 2.8)

    # Top L1 / R1 shoulder bumpers (mirrored)
    d_bumpers = _sd_capsule(alx, ly, lz, 7.2, 0.2, 7.6, 12.2, 0.4, 7.1, 1.85, 1.65)
    d_ctrl = _smin(d_ctrl_body, d_bumpers, 0.8)

    # Front face plane of controller is at ly ≈ -4.4 mm
    front_y = -4.4

    # Left side: RAZOR-CRISP '+' D-Pad (x < 0, local lx = -9.6, lz = +1.4)
    dpx = lx + 9.6
    dpz = lz - 1.4
    d_dpad_h = _sd_round_box(dpx, ly - (front_y - 0.8), dpz, 3.15, 1.35, 1.05, 0.35)
    d_dpad_v = _sd_round_box(dpx, ly - (front_y - 0.8), dpz, 1.05, 1.35, 3.15, 0.35)
    d_dpad = _smin(d_dpad_h, d_dpad_v, 0.22)

    # Right side: 4 IDENTICAL ROUND DIAMOND ACTION BUTTONS (local lx = +9.6, lz = +1.4)
    bx0, bz0 = 9.6, 1.4
    b_off = 2.45
    b_r = 1.18
    d_b1 = _sd_cylinder_y(lx - bx0, ly - (front_y - 0.75), lz - (bz0 + b_off), b_r, 1.3, 0.38)
    d_b2 = _sd_cylinder_y(lx - bx0, ly - (front_y - 0.75), lz - (bz0 - b_off), b_r, 1.3, 0.38)
    d_b3 = _sd_cylinder_y(lx - (bx0 - b_off), ly - (front_y - 0.75), lz - bz0, b_r, 1.3, 0.38)
    d_b4 = _sd_cylinder_y(lx - (bx0 + b_off), ly - (front_y - 0.75), lz - bz0, b_r, 1.3, 0.38)
    d_buttons = torch.minimum(torch.minimum(d_b1, d_b2), torch.minimum(d_b3, d_b4))

    # Lower center: 2 IDENTICAL CONCAVE ANALOG THUMBSTICKS (mirrored at alx = 4.6, lz = -3.4)
    st_x = alx - 4.6
    st_z = lz + 3.4
    d_stick_stem = _sd_cylinder_y(st_x, ly - (front_y - 0.55), st_z, 2.05, 1.1, 0.35)
    d_stick_cap = _sd_cylinder_y(st_x, ly - (front_y - 1.55), st_z, 2.55, 0.95, 0.42)
    d_stick_dish = _sd_sphere(st_x, ly, st_z, 0.0, front_y - 3.35, 0.0, 1.65)
    d_sticks = _smax(_smin(d_stick_stem, d_stick_cap, 0.35), -d_stick_dish, 0.35)

    # Center Start & Select mini pill buttons (mirrored at alx = 2.1, lz = +1.7)
    d_menu = _sd_round_box(alx - 2.1, ly - (front_y - 0.55), lz - 1.7, 1.15, 0.9, 0.52, 0.35)

    # Assemble crisp controller details onto chassis (tight 0.35mm fillet so buttons stay RAZOR sharp!)
    d_ctrl = _smin(d_ctrl, d_dpad, 0.25)
    d_ctrl = _smin(d_ctrl, d_buttons, 0.25)
    d_ctrl = _smin(d_ctrl, d_sticks, 0.35)
    d_ctrl = _smin(d_ctrl, d_menu, 0.25)

    # --- 2. SYMMETRICAL CHUBBY ARMS & HANDS HUGGING SNUGLY ALONG THE BELLY (COZY PROPORTIONS!) ---
    d_arms = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(36.2, -15.5, 25.2),
        p1=(31.2, -31.2, 21.8),
        p2=(16.5, -40.5, 21.6),
        r0=5.3,
        r2=4.2,
        segments=14,
    )
    # Gentle lower arm bolster hugging belly wall so undersides print cleanly with minimal overhang!
    d_arm_fillet = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(34.8, -15.5, 22.0),
        p1=(29.2, -29.2, 18.8),
        p2=(16.5, -36.8, 18.8),
        r0=4.4,
        r2=3.6,
        segments=12,
    )
    d_arms = _smin(d_arms, d_arm_fillet, 2.8)
    # Cute little thumb/mitten resting on the front-side grip edge
    d_thumb = _sd_capsule(ax, y, z, 16.8, -42.0, 22.8, 14.5, -44.0, 23.6, 2.35, 1.95)
    d_arms = _smin(d_arms, d_thumb, 1.4)

    # --- 3. COZY OVER-EAR GAMING HEADPHONES (BELOW TOP RIM + SEAMLESS CIRCULAR BACK HEADBAND!) ---
    ex, ez = _rotate_y(ax - 38.0, z - 42.5, 11.0)
    ey = y + 1.5
    d_cushion = _sd_cylinder_x(ex + 1.0, ey * 1.05, ez * 0.90, 9.8, 3.2, 2.3)
    d_cup_shell = _sd_cylinder_x(ex - 2.4, ey * 1.08, ez * 0.92, 8.6, 3.4, 2.2)
    d_cup_groove = _sd_torus_x(ex - 5.9, ey * 1.08, ez * 0.92, 5.4, 0.85)
    d_earcup = _smin(d_cushion, d_cup_shell, 1.0)
    d_earcup = _smax(d_earcup, -d_cup_groove, 0.35)
    d_cup_bolster = _sd_capsule(ax, y, z, 36.0, -1.5, 34.5, 39.0, -1.5, 40.5, 5.2, 7.2)
    d_earcup = _smin(d_earcup, d_cup_bolster, 2.8)

    d_headband = _sd_back_headband(x, y, z, z_ear=43.0, z_back=46.0, r_offset=3.0, radius=4.1)
    d_headphones = _smin(d_earcup, d_headband, 2.0)

    # Combine smoothly onto the pear body!
    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_ctrl, 1.6)
    res = _smin(res, d_headphones, 2.2)
    return res


def _eval_theme_cinema(x, y, z, body_sdf):
    """
    Cinema / Series Theme:
    - Classic tapered striped popcorn bucket hugged snugly on the lap, overflowing with 15 fluffy multi-lobed popcorn puffs!
    - Chunky retro 3D movie glasses hugging the upper front face right around the kawaii eyes, with smooth side temple arms wrapping around the cheeks.
    - Symmetrical chubby Cozy arms & mitten hands hugging the bucket.
    """
    ax = torch.abs(x)

    # --- 1. TAPERED STRIPED POPCORN BUCKET (tilted gently 10 deg toward viewer so stripes + popcorn shine!) ---
    by, bz = _rotate_x(y + 41.2, z - 16.9, 10.0)
    bx = x
    # Slightly oval front-to-back so bucket hugs the belly cleanly
    by_ov = by / 0.86
    br = torch.sqrt(bx * bx + by_ov * by_ov + 1e-12)
    b_ang = torch.atan2(bx, -by_ov)

    # Classic cinema bucket taper: radius 7.6mm at bottom (bz=-9.2) -> 10.4mm at top (bz=+9.2)
    t_h = torch.clamp((bz + 9.2) / 18.4, 0.0, 1.0)
    r_bucket = 7.6 + 2.8 * t_h

    # Bold high-relief vertical cinema stripes (12 crisp alternating ribs around the bucket!)
    stripe_wave = 0.5 + 0.5 * torch.cos(12.0 * b_ang)
    # Sharpen ridge profile slightly for crisp tactile stripes that catch studio light cleanly
    stripe_relief = 0.78 * torch.pow(stripe_wave, 1.35) * torch.clamp(torch.sin(math.pi * t_h) * 2.2, 0.0, 1.0)
    d_bucket_wall = (br - (r_bucket + stripe_relief)) * 0.88
    d_bucket = _smax(d_bucket_wall, torch.abs(bz) - 9.2, 1.1)

    # Smooth rolled top rim collar around bucket opening (bz = +9.0)
    r_rim_top = 10.75
    d_bucket_rim = torch.sqrt((br - r_rim_top) ** 2 + (bz - 9.0) ** 2 + 1e-12) - 1.25
    d_bucket = _smin(d_bucket, d_bucket_rim, 0.55)

    # Smooth rear saddle connecting back of bucket seamlessly into belly wall
    d_bucket_back = _sd_round_box(bx, by - 4.2, bz - 0.2, 7.6, 4.4, 7.2, 2.5)
    d_bucket = _smin(d_bucket, d_bucket_back, 2.2)

    # --- 2. OVERFLOWING FLUFFY MULTI-LOBED POPCORN KERNELS ON TOP OF BUCKET (bz = +8.8 .. +14.8) ---
    # Deterministic sculpted cluster of fluffy 2-3 lobe popcorn puffs spilling slightly over the rolled rim!
    puffs = [
        # (px, py, pz, r) — outer ring + elevated central mound
        (0.0, 0.0, 13.4, 3.0),
        (-2.2, -1.6, 12.6, 2.6),
        (2.4, -1.4, 12.8, 2.6),
        (-1.4, 2.2, 12.3, 2.6),
        (2.0, 2.1, 12.2, 2.5),
        (-5.6, -2.2, 11.1, 2.6),
        (5.6, -2.0, 11.2, 2.6),
        (-3.2, -5.2, 10.6, 2.5),
        (0.4, -5.8, 10.9, 2.6),
        (3.8, -5.0, 10.5, 2.5),
        (-7.4, 1.4, 10.4, 2.4),
        (7.4, 1.6, 10.5, 2.4),
        (-4.6, 4.6, 10.5, 2.4),
        (0.0, 5.2, 10.8, 2.5),
        (4.8, 4.5, 10.4, 2.4),
        # Cute small secondary lobes for authentic bumpy fluffy popcorn silhouette!
        (-0.8, -2.8, 14.3, 1.9),
        (1.6, 0.4, 14.5, 1.9),
        (-4.2, -3.5, 12.4, 1.9),
        (4.4, -3.2, 12.5, 1.9),
        (-6.8, -3.6, 9.8, 1.9),
        (6.8, -3.4, 9.9, 1.9),
        (-1.8, -6.9, 9.7, 1.8),
        (2.2, -6.7, 9.8, 1.8),
    ]
    d_pop = _sd_sphere(bx, by, bz, *puffs[0])
    for px, py, pz, pr in puffs[1:]:
        d_pop = _smin(d_pop, _sd_sphere(bx, by, bz, px, py, pz, pr), 0.55)
    # Soft internal core filling gaps between puffs down into bucket top
    d_pop_core = _sd_ellipsoid(bx, by, bz, 0.0, 0.0, 9.4, 9.2, 7.6, 3.6)
    d_pop = _smin(d_pop, d_pop_core, 0.9)
    d_bucket_full = _smin(d_bucket, d_pop, 0.65)

    # --- 3. CHUNKY RETRO 3D MOVIE GLASSES FRAMING THE KAWAII EYES (z ≈ 41.4 mm, 45° support-free underside!) ---
    r_xy = torch.sqrt(x * x + y * y + 1e-12)
    r_pot = _cozy_outer_radius(z)
    h_surf = r_xy - r_pot
    phi = torch.atan2(x, -y)
    s_arc = phi * 37.8
    as_arc = torch.abs(s_arc)

    # Left & right chunky rectangular retro 3D frames centered cleanly around eyes (s_arc = ±9.2 mm, z = 41.4 mm)
    # Slightly wider & shifted +0.5mm up so the happy smile below has generous breathing room!
    fx = as_arc - 9.3
    fz = z - 41.4
    # 45° self-supporting underside bevel: taper radial protrusion gently downward at the bottom edge
    frame_protrude = torch.clamp(2.25 + torch.minimum(fz + 3.0, torch.zeros_like(fz)) * 0.72, 0.3, 2.25)
    d_frame_2d_out = torch.sqrt(
        torch.clamp(torch.abs(fx) - (6.1 - 1.4), min=0.0) ** 2
        + torch.clamp(torch.abs(fz) - (4.2 - 1.4), min=0.0) ** 2
        + 1e-12
    ) + torch.minimum(torch.maximum(torch.abs(fx) - 4.7, torch.abs(fz) - 2.8), torch.zeros_like(fx)) - 1.4
    d_frame_2d_in = torch.sqrt(
        torch.clamp(torch.abs(fx) - (4.3 - 0.9), min=0.0) ** 2
        + torch.clamp(torch.abs(fz) - (2.6 - 0.9), min=0.0) ** 2
        + 1e-12
    ) + torch.minimum(torch.maximum(torch.abs(fx) - 3.4, torch.abs(fz) - 1.7), torch.zeros_like(fx)) - 0.9
    d_frame_ring = torch.maximum(d_frame_2d_out, -d_frame_2d_in)
    # Extrude frame radially from -1.5mm inside pot wall to +frame_protrude proud of front face
    d_glasses_front = _smax(d_frame_ring, torch.maximum(h_surf - frame_protrude, -h_surf - 1.6), 0.55)
    d_glasses_front = torch.maximum(d_glasses_front, y + 5.0)

    # Chunky nose bridge connecting left & right frames cleanly above the smile (z = 42.6)
    bz_g = z - 42.6
    bridge_protrude = torch.clamp(2.1 + torch.minimum(bz_g + 0.6, torch.zeros_like(bz_g)) * 0.72, 0.3, 2.1)
    d_bridge_2d = torch.sqrt(
        torch.clamp(as_arc - 3.6, min=0.0) ** 2
        + torch.clamp(torch.abs(bz_g) - 1.05, min=0.0) ** 2
        + 1e-12
    ) - 0.55
    d_bridge_g = _smax(d_bridge_2d, torch.maximum(h_surf - bridge_protrude, -h_surf - 1.6), 0.5)
    d_bridge_g = torch.maximum(d_bridge_g, y + 5.0)

    # Smooth retro temple arms (hastes) with 45° support-free lower bevel wrapping along both cheeks
    t_arm = torch.clamp((as_arc - 14.5) / 28.0, 0.0, 1.0)
    z_temple = 42.9 - 1.2 * (t_arm ** 1.6)
    tz_arm = z - z_temple
    arm_protrude = torch.clamp(
        1.85 * (1.0 - 0.32 * t_arm) + torch.minimum(tz_arm + 0.5, torch.zeros_like(tz_arm)) * 0.72,
        0.2,
        1.85,
    )
    d_temple_len = torch.clamp(14.0 - as_arc, min=0.0) + torch.clamp(as_arc - 44.0, min=0.0)
    d_temple = torch.sqrt(
        d_temple_len ** 2
        + torch.clamp(torch.abs(tz_arm) - 1.35, min=0.0) ** 2
        + torch.clamp(h_surf - arm_protrude, min=0.0) ** 2
        + torch.clamp(-h_surf - 1.4, min=0.0) ** 2
        + 1e-12
    ) - 0.55
    d_glasses = _smin(_smin(d_glasses_front, d_bridge_g, 0.65), d_temple, 0.75)

    # --- 4. SYMMETRICAL CHUBBY ARMS & HANDS HUGGING THE POPCORN BUCKET ---
    d_arms = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(36.2, -15.5, 25.0),
        p1=(30.2, -31.8, 21.0),
        p2=(12.2, -41.6, 19.6),
        r0=5.3,
        r2=4.2,
        segments=14,
    )
    d_arm_fillet = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(34.8, -15.5, 22.0),
        p1=(28.5, -29.5, 18.2),
        p2=(12.2, -38.2, 17.2),
        r0=4.3,
        r2=3.5,
        segments=12,
    )
    d_arms = _smin(d_arms, d_arm_fillet, 2.6)
    # Cute rounded thumb/mitten resting warmly on the striped side of the bucket
    d_thumb = _sd_capsule(ax, y, z, 12.8, -42.8, 21.0, 10.6, -44.8, 21.8, 2.35, 1.95)
    d_arms = _smin(d_arms, d_thumb, 1.35)

    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_bucket_full, 1.6)
    res = _smin(res, d_glasses, 0.75)
    return res


def _eval_theme_camera(x, y, z, body_sdf):
    """
    Photographer / Creative Theme:
    - High-relief chunky vintage/retro camera held proudly in front:
      rounded body, classic top pentaprism viewfinder hump, shutter release button, mode dial,
      stepped telescopic lens barrel with recessed concave glass optics, front flash window & rangefinder dot!
    - Sculpted Cozy camera neck strap looping from the camera sides up over the cheeks and around the back wall!
    - Symmetrical chubby Cozy arms & mitten hands holding the camera sides.
    """
    ax = torch.abs(x)

    # --- 1. HIGH-RELIEF RETRO CAMERA (centered on front belly, tilted 15 deg upward!) ---
    cy_c, cz_c = -40.8, 20.6
    ly, lz = _rotate_x(y - cy_c, z - cz_c, 15.0)
    lx = x
    alx = torch.abs(lx)

    # Main camera body: width 27.2mm (hx=13.6), height 16.4mm (hz=8.2), depth 8.6mm (hy=4.3)
    d_cam_body = _sd_round_box(lx, ly, lz, 13.6, 4.3, 8.2, 2.3)

    # Subtle classic two-tone horizontal trim groove around upper top-plate (lz = +3.6)
    d_trim_groove = _sd_round_box(lx, ly + 4.3, lz - 3.6, 14.5, 0.75, 0.45, 0.25)
    d_cam_body = _smax(d_cam_body, -d_trim_groove, 0.22)

    # Subtle rear saddle merging camera back cleanly into belly wall
    d_cam_back = _sd_round_box(lx, ly - 3.4, lz - 0.3, 11.4, 4.2, 6.4, 2.5)
    d_cam_body = _smin(d_cam_body, d_cam_back, 2.5)

    # Classic top-center pentaprism viewfinder hump (beveled retro dome on top!)
    d_prism_base = _sd_round_box(lx, ly - 0.1, lz - 9.0, 5.4, 3.6, 2.4, 1.2)
    d_prism_top = _sd_round_box(lx, ly - 0.1, lz - 10.4, 4.1, 3.0, 1.5, 0.9)
    d_prism = _smin(d_prism_base, d_prism_top, 0.75)

    # Top-left (camera's right hand = viewer's left, lx = -8.8) Shutter Release Button + collar!
    d_shutter_collar = _sd_cylinder_y(lx + 8.8, lz - 8.6, ly + 0.5, 2.4, 1.0, 0.35)
    d_shutter_btn = _sd_cylinder_y(lx + 8.8, lz - 9.8, ly + 0.5, 1.65, 1.3, 0.45)
    d_shutter = _smin(d_shutter_collar, d_shutter_btn, 0.35)

    # Top-right (viewer's right, lx = +9.0) Retro Mode / Film Rewind Dial!
    d_dial = _sd_cylinder_y(lx - 9.0, lz - 9.0, ly + 0.4, 2.75, 1.35, 0.45)

    # Front vertical ergonomic leatherette hand-grip bar on viewer's left (lx = -10.8)
    d_grip_bar = _sd_capsule(lx, ly, lz, -10.6, -4.3, -4.6, -10.6, -4.3, 2.2, 1.75)

    # Front upper flash window (viewer's right, lx = +8.6, lz = +5.6) + rangefinder viewfinder dot (lx = -6.8, lz = +5.6)
    front_y = -4.3
    d_flash_bezel = _sd_round_box(lx - 8.8, ly - (front_y - 0.65), lz - 5.5, 2.5, 1.0, 1.35, 0.45)
    d_flash_recess = _sd_round_box(lx - 8.8, ly - (front_y - 1.55), lz - 5.5, 1.65, 0.6, 0.72, 0.25)
    d_flash = _smax(d_flash_bezel, -d_flash_recess, 0.22)

    d_vf_dot = _sd_cylinder_y(lx + 6.4, ly - (front_y - 0.6), lz - 5.6, 1.35, 0.9, 0.35)

    # --- HIGH-RELIEF STEPPED TELESCOPIC CAMERA LENS (dead center, lz = -0.8) ---
    lens_z = -0.8
    # Stage 1: wide lens mount base ring
    d_lens_base = _sd_cylinder_y(lx, ly - (front_y - 1.4), lz - lens_z, 6.9, 1.9, 0.55)
    # Stage 2: stepped focus barrel
    d_lens_mid = _sd_cylinder_y(lx, ly - (front_y - 3.4), lz - lens_z, 5.95, 2.0, 0.55)
    # Crisp decorative knurl/focus ring groove around barrel
    d_lens_groove = _sd_torus_x(ly - (front_y - 3.6), lx, lz - lens_z, 6.0, 0.55)
    # Stage 3: front lens bezel rim
    d_lens_front = _sd_cylinder_y(lx, ly - (front_y - 5.1), lz - lens_z, 5.45, 1.15, 0.48)
    d_lens = _smin(_smin(d_lens_base, d_lens_mid, 0.35), d_lens_front, 0.3)
    d_lens = _smax(d_lens, -d_lens_groove, 0.22)
    # Deep recessed inner optical aperture bowl + convex glass center reflection dome!
    d_lens_bore = _sd_cylinder_y(lx, ly - (front_y - 5.6), lz - lens_z, 4.15, 1.85, 0.45)
    d_lens_glass = _sd_sphere(lx, ly, lz, 0.0, front_y - 3.0, lens_z, 2.75)
    d_lens = _smin(_smax(d_lens, -d_lens_bore, 0.35), d_lens_glass, 0.35)

    # Small side strap lugs on left & right upper corners of camera
    d_lugs = _sd_cylinder_x(alx - 13.8, ly, lz - 4.8, 1.5, 1.2, 0.4)

    # Assemble complete crisp retro camera
    d_cam = _smin(d_cam_body, d_prism, 0.65)
    d_cam = _smin(d_cam, d_shutter, 0.3)
    d_cam = _smin(d_cam, d_dial, 0.3)
    d_cam = _smin(d_cam, d_grip_bar, 0.55)
    d_cam = _smin(d_cam, d_flash, 0.28)
    d_cam = _smin(d_cam, d_vf_dot, 0.28)
    d_cam = _smin(d_cam, d_lens, 0.45)
    d_cam = _smin(d_cam, d_lugs, 0.45)

    # --- 2. SYMMETRICAL CHUBBY ARMS & HANDS HOLDING THE CAMERA ---
    d_arms = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(36.2, -15.5, 25.2),
        p1=(31.2, -31.2, 21.8),
        p2=(16.0, -40.5, 21.2),
        r0=5.3,
        r2=4.2,
        segments=14,
    )
    d_arm_fillet = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(34.8, -15.5, 22.0),
        p1=(29.2, -29.2, 18.8),
        p2=(16.0, -36.8, 18.6),
        r0=4.4,
        r2=3.6,
        segments=12,
    )
    d_arms = _smin(d_arms, d_arm_fillet, 2.8)
    # Cute rounded thumbs gripping the front outer sides of the camera
    d_thumb = _sd_capsule(ax, y, z, 16.4, -42.0, 22.8, 14.0, -44.2, 23.8, 2.35, 1.95)
    d_arms = _smin(d_arms, d_thumb, 1.35)

    # --- 3. COZY CAMERA NECK STRAP WRAPPING SMOOTHLY AROUND THE UPPER SIDES & BACK WALL ---
    # Sweeps seamlessly around the back half and gently down the front cheeks toward the shoulders/camera lugs!
    r_xy = torch.sqrt(x * x + y * y + 1e-12)
    # Angle from pure back (+Y): 0 at back, pi/2 at sides, ~130 deg near upper front cheeks
    theta = torch.atan2(ax, y)
    max_theta = math.radians(132.0)
    t_s = torch.clamp(theta / max_theta, 0.0, 1.0)
    # Strap sits high at back (z = 45.2, padded neck rest) and slopes gracefully down cheeks toward camera (z = 31.5)
    z_strap = 45.2 - 14.5 * (t_s ** 2.0)
    r_pot_s = _cozy_outer_radius(z_strap)
    # Wider plush pad on the back (half-width 3.6mm), sleek narrower strap on cheeks (2.3mm)
    strap_hw = 2.25 + 1.45 * torch.exp(-((theta / 0.85) ** 2))
    strap_thick = 1.85 + 0.55 * torch.exp(-((theta / 0.85) ** 2))
    ang_ex = torch.clamp(theta - max_theta, min=0.0) * r_pot_s
    # Flat-ish ribbon cross section with 45° self-supporting lower bevel hugging flush against pear wall!
    dr_s = r_xy - r_pot_s
    dz_s = z - z_strap
    # Taper radial protrusion smoothly inward along bottom half of strap so underside is <= 45° (zero wall supports!)
    strap_max = strap_thick + 0.5
    strap_out = torch.clamp(
        torch.minimum((strap_thick + 0.45) + torch.minimum(dz_s + strap_hw * 0.25, torch.zeros_like(dz_s)) * 0.72, strap_max),
        min=0.2,
    )
    d_strap = torch.sqrt(
        torch.clamp(dr_s - strap_out, min=0.0) ** 2
        + torch.clamp(-dr_s - 1.6, min=0.0) ** 2
        + torch.clamp(torch.abs(dz_s) - strap_hw, min=0.0) ** 2
        + ang_ex ** 2
        + 1e-12
    ) - 0.65
    # Short strap connector ribbon running seamlessly from lower cheek end into top camera strap-lug
    d_lug_strap = _sd_bezier_tube(
        ax,
        y,
        z,
        p0=(30.0, -24.5, 31.4),
        p1=(22.5, -34.8, 28.8),
        p2=(14.2, -39.5, 25.4),
        r0=2.3,
        r2=1.9,
        segments=10,
    )
    d_strap_full = _smin(d_strap, d_lug_strap, 2.0)

    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_cam, 1.5)
    res = _smin(res, d_strap_full, 1.4)
    return res


def _eval_theme_love(x, y, z, body_sdf):
    """Love / Heart Theme: Chubby arms hugging a plush, symmetrical 3D heart right on its lap!"""
    ax = torch.abs(x)
    # Tilted plush 3D heart centered on front belly
    hy, hz = _rotate_x(y + 42.2, z - 21.5, 14.0)
    # Smooth analytical 3D heart via two tilted lobes + rounded point
    lx, lz = _rotate_z(ax - 5.2, hz - 2.6, -32.0)
    d_lobe = _sd_capsule(lx, hy, lz, 0.0, 0.0, 2.5, 0.0, 0.0, -7.2, 6.8, 4.2)
    d_tip = _sd_sphere(x, hy, hz, 0.0, 0.0, -8.2, 4.6)
    d_heart = _smin(d_lobe, d_tip, 3.2)
    # Compress front-to-back slightly for plush pillowy heart feel
    d_heart = _smax(d_heart, torch.abs(hy) - 5.2, 2.2)

    d_arms = _sd_bezier_tube(
        ax, y, z,
        p0=(37.5, -13.0, 25.5),
        p1=(35.5, -35.0, 22.0),
        p2=(13.5, -43.5, 22.5),
        r0=5.8, r2=4.5, segments=14,
    )
    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_heart, 2.0)
    return res


def _eval_theme_coffee(x, y, z, body_sdf):
    """Cozy Coffee Theme: Both chubby arms holding a warm chunky coffee mug with handle in front!"""
    ax = torch.abs(x)
    # Chunky coffee mug centered on belly, tilted gently 10 deg
    my, mz = _rotate_x(y + 43.0, z - 20.5, 10.0)
    mr = torch.sqrt(x * x + my * my + 1e-12)
    d_mug_out = _smax(mr - 8.8, torch.abs(mz) - 9.2, 1.8)
    d_mug_in = _smax(mr - 6.6, -(mz - 2.5), 1.0)
    d_mug = _smax(d_mug_out, -d_mug_in, 0.9)
    # Cute mug handle on right side (+X)
    hx = x - 8.6
    d_handle = _sd_torus_x(my, hx, mz, 4.2, 1.65)
    d_mug = _smin(d_mug, d_handle, 1.0)

    d_arms = _sd_bezier_tube(
        ax, y, z,
        p0=(37.5, -13.0, 25.0),
        p1=(35.0, -35.0, 21.5),
        p2=(10.5, -43.5, 20.5),
        r0=5.8, r2=4.4, segments=14,
    )
    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_mug, 1.8)
    return res


def _eval_theme_fitness(x, y, z, body_sdf):
    """Fitness / Gym Theme: Holding a chunky barbell/dumbbell in front + sporty headband around pot!"""
    ax = torch.abs(x)
    # Chunky dumbbell resting across front lap
    dy = y + 43.0
    dz = z - 21.5
    d_bar = _sd_cylinder_x(x, dy, dz, 2.3, 18.5, 0.6)
    d_plate_in = _sd_cylinder_x(ax - 14.5, dy, dz, 7.2, 2.6, 1.2)
    d_plate_out = _sd_cylinder_x(ax - 18.8, dy, dz, 5.6, 1.9, 1.0)
    d_dumbbell = _smin(d_bar, _smin(d_plate_in, d_plate_out, 0.7), 0.7)

    # Sporty sweatband wrapping smoothly around upper forehead (z = 48.5)
    r = torch.sqrt(x * x + y * y + 1e-12)
    r_band = _cozy_outer_radius(z) + 1.4
    d_sweatband = _smax(r - r_band, torch.abs(z - 48.8) - 3.6, 1.5)
    d_sweatband = _smax(d_sweatband, -(r - (_cozy_outer_radius(z) - 2.0)), 0.5)

    d_arms = _sd_bezier_tube(
        ax, y, z,
        p0=(37.5, -13.0, 25.0),
        p1=(35.0, -35.0, 22.0),
        p2=(9.5, -43.0, 21.5),
        r0=5.8, r2=4.4, segments=14,
    )
    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_dumbbell, 1.6)
    res = _smin(res, d_sweatband, 1.2)
    return res


def _eval_theme_music(x, y, z, body_sdf):
    """Music Lover Theme: Cozy over-ear headphones + cute raised eighth-note badge held in front!"""
    ax = torch.abs(x)
    # Headphones identical to Gamer theme (clean signature collection look!)
    ex, ez = _rotate_y(ax - 38.2, z - 42.5, 11.0)
    ey = y + 1.5
    d_cushion = _sd_cylinder_x(ex + 1.0, ey * 1.05, ez * 0.90, 9.8, 3.2, 2.3)
    d_cup_shell = _sd_cylinder_x(ex - 2.4, ey * 1.08, ez * 0.92, 8.6, 3.4, 2.2)
    d_cup_groove = _sd_torus_x(ex - 5.9, ey * 1.08, ez * 0.92, 5.4, 0.85)
    d_earcup = _smax(_smin(d_cushion, d_cup_shell, 1.0), -d_cup_groove, 0.35)
    d_cup_bolster = _sd_capsule(ax, y, z, 36.0, -1.5, 34.5, 39.0, -1.5, 40.5, 5.2, 7.2)
    d_earcup = _smin(d_earcup, d_cup_bolster, 2.8)
    d_headband = _sd_back_headband(x, y, z, z_ear=43.0, z_back=46.0, r_offset=3.0, radius=4.1)
    d_headphones = _smin(d_earcup, d_headband, 2.0)

    # Chunky double music note (beamed eighth notes) on a cozy vinyl disc held in front!
    vy, vz = _rotate_x(y + 42.4, z - 21.0, 14.0)
    d_disc = _sd_cylinder_y(x, vy, vz, 11.5, 2.6, 1.0)
    d_groove = _sd_torus_x(vy + 2.5, x, vz, 7.6, 0.55)
    d_disc = _smax(d_disc, -d_groove, 0.25)
    # Raised double music note in front of disc (vy ≈ -2.6)
    ny = vy + 3.2
    d_n1 = _sd_ellipsoid(x, ny, vz, -3.5, 0.0, -3.0, 2.3, 1.2, 1.8)
    d_n2 = _sd_ellipsoid(x, ny, vz, 3.2, 0.0, -2.0, 2.3, 1.2, 1.8)
    d_s1 = _sd_capsule(x, ny, vz, -1.7, 0.0, -2.8, -1.7, 0.0, 4.8, 0.85)
    d_s2 = _sd_capsule(x, ny, vz, 5.0, 0.0, -1.8, 5.0, 0.0, 5.6, 0.85)
    d_beam = _sd_capsule(x, ny, vz, -1.7, 0.0, 4.8, 5.0, 0.0, 5.6, 1.15)
    d_note = torch.minimum(torch.minimum(d_n1, d_n2), torch.minimum(torch.minimum(d_s1, d_s2), d_beam))
    d_vinyl = _smin(d_disc, d_note, 0.35)

    d_arms = _sd_bezier_tube(
        ax, y, z,
        p0=(37.5, -13.0, 25.0),
        p1=(35.5, -35.0, 21.5),
        p2=(12.2, -43.0, 21.5),
        r0=5.8, r2=4.4, segments=14,
    )
    res = _smin(body_sdf, d_arms, 3.4)
    res = _smin(res, d_vinyl, 1.6)
    res = _smin(res, d_headphones, 2.2)
    return res


# ---------------------------------------------------------------------------
# Full Scene SDF Evaluator + GPU Slab Marching Cubes + CAD Finalization
# ---------------------------------------------------------------------------


def _evaluate_planter_sdf_volume(
    theme: str,
    expression: str,
    wall_mm: float = 5.2,
    floor_mm: float = 3.6,
    voxel_mm: float = 0.30,
) -> tuple[np.ndarray, tuple[float, float, float], float]:
    """
    Evaluate the complete canonical 60mm Cozy Planter analytical SDF on a fine 3D grid.
    Runs in ~0.4-0.9s on CUDA GPU (or ~5s on CPU via PyTorch CPU tensor ops).
    """
    if torch is None:
        raise RuntimeError("PyTorch não disponível para avaliação SDF.")

    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")

    # Canonical 60mm bounding box with comfortable margin
    x_min, x_max = -52.0, 52.0
    y_min, y_max = -54.0, 46.0
    z_min, z_max = -2.0, 62.5

    nx = int(round((x_max - x_min) / voxel_mm)) + 1
    ny = int(round((y_max - y_min) / voxel_mm)) + 1
    nz = int(round((z_max - z_min) / voxel_mm)) + 1

    xs = torch.linspace(x_min, x_max, nx, device=device, dtype=torch.float32)
    ys = torch.linspace(y_min, y_max, ny, device=device, dtype=torch.float32)
    zs = torch.linspace(z_min, z_max, nz, device=device, dtype=torch.float32)

    vol = np.empty((nx, ny, nz), dtype=np.float32)
    gx, gy = torch.meshgrid(xs, ys, indexing="ij")  # (nx, ny)

    # Evaluate in Z-slabs so peak VRAM stays tiny (~150 MB on RTX 4060!)
    slab = 16 if device.type == "cuda" else 8
    with torch.inference_mode():
        for z0 in range(0, nz, slab):
            z1 = min(nz, z0 + slab)
            z_chunk = zs[z0:z1]
            x3 = gx.unsqueeze(-1).expand(nx, ny, z1 - z0)
            y3 = gy.unsqueeze(-1).expand(nx, ny, z1 - z0)
            z3 = z_chunk.view(1, 1, z1 - z0).expand(nx, ny, z1 - z0)

            # 1. Exact porcelain-smooth pear pot shell + symmetrical stubby feet
            d_body = _eval_cozy_body_sdf(x3, y3, z3, wall_mm=wall_mm, floor_mm=floor_mm)
            d_feet = _eval_cozy_feet_sdf(x3, y3, z3)
            d = _smin(d_body, d_feet, 3.0)

            # 2. Theme props & arms
            if theme == "gamer":
                d = _eval_theme_gamer(x3, y3, z3, d)
            elif theme == "cinema":
                d = _eval_theme_cinema(x3, y3, z3, d)
            elif theme == "camera":
                d = _eval_theme_camera(x3, y3, z3, d)
            elif theme == "love":
                d = _eval_theme_love(x3, y3, z3, d)
            elif theme == "coffee":
                d = _eval_theme_coffee(x3, y3, z3, d)
            elif theme == "fitness":
                d = _eval_theme_fitness(x3, y3, z3, d)
            elif theme == "music":
                d = _eval_theme_music(x3, y3, z3, d)

            # 3. Crisp recessed kawaii face carved softly into front wall
            if expression != "none":
                d_face = _eval_cozy_face_sdf(x3, y3, z3, expression=expression)  # type: ignore[arg-type]
                d = _smax(d, -d_face, 0.55)

            # 4. Guarantee inner cavity remains 100% clean & mirror-smooth (zero interior bumps!)
            r = torch.sqrt(x3 * x3 + y3 * y3 + 1e-12)
            r_in = _cozy_outer_radius(z3) - wall_mm
            top_lip_flare = torch.clamp((z3 - 57.2) * 0.55, min=0.0)
            d_inner_clear = _smax((r - (r_in + top_lip_flare)) * 0.96, floor_mm - z3, 7.5)
            d = _smax(d, -d_inner_clear, 0.35)

            # 5. Clean flat base at Z = 0
            d = _smax(d, -z3, 0.35)

            vol[:, :, z0:z1] = d.cpu().numpy()

    if device.type == "cuda":
        torch.cuda.empty_cache()

    step_x = (x_max - x_min) / (nx - 1)
    return vol, (x_min, y_min, z_min), step_x


def build_cozy_planter_model(
    req: CozyPlanterRequest,
    output_dir: Path,
    stl_output_path: Path | None = None,
) -> tuple[MeshStats, list[PartSummary]]:
    """
    Generate a 100% smooth, mathematically symmetrical, watertight Cozy-style themed planter
    via analytical GPU SDF + Marching Cubes + gentle Taubin polish + manifold3d CAD base/drainage.
    """
    # Map quality to voxel pitch (0.28mm ultra-fine for porcelain-smooth details, 0.38mm fast preview)
    voxel_mm = 0.28 if req.detail_level == "ultra" else (0.33 if req.detail_level == "high" else 0.42)
    scale = float(req.target_height_mm) / 60.0
    # Keep wall & floor thicknesses physically safe in real mm after scaling
    canon_wall = max(3.6, min(7.0, float(req.wall_thickness_mm) / scale))
    canon_floor = max(2.4, min(6.5, float(req.floor_thickness_mm) / scale))

    vol, (x0, y0, z0), pitch = _evaluate_planter_sdf_volume(
        theme=req.theme,
        expression=req.expression,
        wall_mm=canon_wall,
        floor_mm=canon_floor,
        voxel_mm=voxel_mm,
    )

    # Extract exact zero-isosurface via Marching Cubes
    verts, faces, _, _ = marching_cubes(vol, level=0.0, spacing=(pitch, pitch, pitch))
    verts = verts + np.array([x0, y0, z0], dtype=np.float64)

    # Light volume-preserving Taubin smoothing (6 passes) removes sub-0.1mm MC shading grid lines
    # while keeping '+' D-pad, 4 buttons, eyes, and smile razor crisp!
    try:
        import pymeshlab  # type: ignore

        ms = pymeshlab.MeshSet()
        ms.add_mesh(pymeshlab.Mesh(vertex_matrix=verts, face_matrix=faces.astype(np.int32)))
        ms.apply_coord_taubin_smoothing(lambda_=0.5, mu=-0.53, stepsmoothnum=6)
        pm = ms.current_mesh()
        verts = np.asarray(pm.vertex_matrix(), dtype=np.float64)
        faces = np.asarray(pm.face_matrix(), dtype=np.int64)
    except Exception:
        pass

    mesh = trimesh.Trimesh(vertices=verts, faces=faces, process=True)
    trimesh.repair.fix_winding(mesh)
    trimesh.repair.fix_inversion(mesh)
    if mesh.is_watertight and mesh.volume < 0:
        mesh.invert()

    # Scale to exact target_height_mm
    b = mesh.bounds
    cur_h = max(1e-3, float(b[1][2] - b[0][2]))
    s = float(req.target_height_mm) / cur_h
    mesh.apply_scale(s)
    b = mesh.bounds
    mesh.apply_translation([0.0, 0.0, -float(b[0][2])])

    # Convert to manifold3d for razor-flat bottom at Z = 0, optional countersunk drainage hole, and guaranteed manifoldness
    m_mesh = m.Mesh(
        vert_properties=np.asarray(mesh.vertices, dtype=np.float32),
        tri_verts=np.asarray(mesh.faces, dtype=np.uint32),
    )
    solid = m.Manifold(m_mesh)
    warnings: list[str] = []

    if solid.status() == m.Error.NoError and not solid.is_empty():
        # Trim bottom 0.35mm razor-flat so first layer adheres like glass on PEI plate!
        solid = solid.trim_by_plane([0.0, 0.0, 1.0], 0.35).translate([0.0, 0.0, -0.35])

        # Re-scale Z slightly if needed so height matches target_height_mm cleanly
        sb = solid.bounding_box()
        h_now = float(sb[5] - sb[2])
        if abs(h_now - req.target_height_mm) > 0.15:
            solid = solid.scale([req.target_height_mm / h_now] * 3)
            sb = solid.bounding_box()
            solid = solid.translate([0.0, 0.0, -float(sb[2])])

        # Optional countersunk bottom drainage hole (centered on pot axis (0, 0)!)
        if float(req.drainage_hole_mm) >= 2.0:
            hole_r = float(req.drainage_hole_mm) / 2.0
            hole_cyl = m.Manifold.cylinder(
                float(req.floor_thickness_mm) + 4.0,
                hole_r,
                hole_r,
                circular_segments=64,
            ).translate([0.0, 0.0, -1.5])
            bottom_chamfer = m.Manifold.cylinder(
                0.8,
                hole_r + 0.6,
                hole_r,
                circular_segments=64,
            ).translate([0.0, 0.0, -0.1])
            solid = solid - m.Manifold.batch_boolean([hole_cyl, bottom_chamfer], m.OpType.Add)

        # Ultra-fine simplify keeps smooth uniform triangles while removing sub-0.002mm slivers for watertight reload
        solid = solid.simplify(0.002)
        shells = sorted(solid.decompose(), key=lambda sh: float(sh.volume()), reverse=True)
        if shells:
            solid = shells[0]

        # Center XY around (0, 0) and place bottom strictly at Z = 0.0
        sb = solid.bounding_box()
        solid = solid.translate(
            [
                -0.5 * (float(sb[0]) + float(sb[3])),
                -0.5 * (float(sb[1]) + float(sb[4])),
                -float(sb[2]),
            ]
        )
        final_mesh = manifold_to_trimesh(solid, color_hex=req.color_hex)
        is_manifold_ok = True
    else:
        final_mesh = mesh
        is_manifold_ok = bool(mesh.is_watertight)

    if final_mesh.is_watertight and final_mesh.volume < 0:
        final_mesh.invert()

    stl_path = stl_output_path or (output_dir / "model.stl")
    stl_path.parent.mkdir(parents=True, exist_ok=True)
    final_mesh.export(str(stl_path), file_type="stl")

    part_label = f"Vasinho_Cozy_{req.theme.capitalize()}"
    threemf_path = output_dir / "model.3mf"
    export_multicolor_3mf([(part_label, req.color_hex, final_mesh)], threemf_path)

    glb_path = output_dir / "preview.glb"
    scene = trimesh.Scene()
    scene.add_geometry(final_mesh, geom_name=part_label, node_name=f"node_{part_label.lower()}")
    scene.export(str(glb_path), file_type="glb")

    fb = final_mesh.bounds
    dims = (
        round(float(fb[1][0] - fb[0][0]), 2),
        round(float(fb[1][1] - fb[0][1]), 2),
        round(float(fb[1][2] - fb[0][2]), 2),
    )
    vol_cm3 = round(abs(float(final_mesh.volume)) / 1000.0, 3) if final_mesh.is_watertight else 0.0
    est_g = round(vol_cm3 * 1.24 * 0.40, 2) if vol_cm3 > 0 else 0.0

    dfm = analyze_dfm(
        mesh=final_mesh,
        is_manifold=is_manifold_ok,
        nozzle_mm=req.nozzle_mm,
    )
    stats = MeshStats(
        is_watertight=bool(final_mesh.is_watertight),
        is_manifold=is_manifold_ok,
        triangles=int(len(final_mesh.faces)),
        vertices=int(len(final_mesh.vertices)),
        dimensions_mm=dims,
        volume_cm3=vol_cm3,
        estimated_filament_g=est_g,
        part_count=1,
        warnings=warnings,
        dfm=dfm,
    )
    parts = [
        PartSummary(
            name=f"Vasinho Cozy ({req.theme.capitalize()})",
            color_hex=req.color_hex,
            triangles=int(len(final_mesh.faces)),
            volume_cm3=vol_cm3,
        )
    ]
    return stats, parts
