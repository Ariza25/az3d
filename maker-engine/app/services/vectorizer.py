from __future__ import annotations

import math
import re
import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import vtracer
from lxml import etree
from shapely.geometry import MultiPolygon, Polygon
from shapely.geometry.base import BaseGeometry
from shapely.ops import unary_union
from shapely.validation import make_valid
from svgpathtools import parse_path

from app.schemas import ColorLayer
from app.services.image_prep import describe_color_pt, rgb_to_hex


@dataclass
class VectorizedLayer:
    layer: ColorLayer
    geometry: BaseGeometry  # Shapely Polygon or MultiPolygon in pixel/viewBox coords (Y-down)
    svg_paths: list[str]


@dataclass
class VectorizedArtwork:
    width: float
    height: float
    layers: list[VectorizedLayer]
    combined_svg: str


NAMED_CSS_COLORS: dict[str, str] = {
    "black": "#000000",
    "white": "#ffffff",
    "red": "#ff0000",
    "green": "#008000",
    "blue": "#0000ff",
    "yellow": "#ffff00",
    "orange": "#ffa500",
    "purple": "#800080",
    "cyan": "#00ffff",
    "magenta": "#ff00ff",
    "gray": "#808080",
    "grey": "#808080",
    "silver": "#c0c0c0",
    "navy": "#000080",
    "teal": "#008080",
    "gold": "#ffd700",
    "pink": "#ffc0cb",
    "brown": "#a52a2a",
}


def _normalize_css_color(raw: str | None) -> str | None:
    if not raw:
        return None
    val = raw.strip().lower()
    if val in {"none", "transparent"} or val.startswith("url("):
        return None
    if val in NAMED_CSS_COLORS:
        return NAMED_CSS_COLORS[val]
    if val.startswith("#"):
        h = val[1:]
        if len(h) == 3 and all(c in "0123456789abcdef" for c in h):
            return "#" + "".join(c * 2 for c in h)
        if len(h) >= 6 and all(c in "0123456789abcdef" for c in h[:6]):
            return "#" + h[:6]
        return None
    m = re.match(r"rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)", val)
    if m:
        r, g, b = (max(0, min(255, int(m.group(i)))) for i in (1, 2, 3))
        return f"#{r:02x}{g:02x}{b:02x}"
    return None


def _hex_to_rgb(hex_color: str) -> tuple[int, int, int]:
    h = hex_color.lstrip("#")
    return (int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16))


def _parse_svg_transform(transform_str: str | None) -> np.ndarray:
    mat = np.eye(3, dtype=np.float64)
    if not transform_str:
        return mat
    for fn, args_str in re.findall(r"([a-zA-Z]+)\s*\(([^)]*)\)", transform_str):
        nums = [float(x) for x in re.findall(r"[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?", args_str)]
        t = np.eye(3, dtype=np.float64)
        if fn == "translate" and len(nums) >= 1:
            tx = nums[0]
            ty = nums[1] if len(nums) >= 2 else 0.0
            t[0, 2] = tx
            t[1, 2] = ty
        elif fn == "scale" and len(nums) >= 1:
            sx = nums[0]
            sy = nums[1] if len(nums) >= 2 else sx
            t[0, 0] = sx
            t[1, 1] = sy
        elif fn == "rotate" and len(nums) >= 1:
            rad = math.radians(nums[0])
            c, s = math.cos(rad), math.sin(rad)
            rot = np.array([[c, -s, 0.0], [s, c, 0.0], [0.0, 0.0, 1.0]])
            if len(nums) >= 3:
                cx, cy = nums[1], nums[2]
                t1 = np.array([[1.0, 0.0, cx], [0.0, 1.0, cy], [0.0, 0.0, 1.0]])
                t2 = np.array([[1.0, 0.0, -cx], [0.0, 1.0, -cy], [0.0, 0.0, 1.0]])
                t = t1 @ rot @ t2
            else:
                t = rot
        elif fn == "matrix" and len(nums) == 6:
            a, b, c, d, e, f = nums
            t = np.array([[a, c, e], [b, d, f], [0.0, 0.0, 1.0]])
        mat = mat @ t
    return mat


def _apply_matrix(pts: list[tuple[float, float]], mat: np.ndarray) -> list[tuple[float, float]]:
    if np.allclose(mat, np.eye(3)):
        return pts
    arr = np.array(pts, dtype=np.float64)
    ones = np.ones((len(arr), 1), dtype=np.float64)
    hom = np.hstack([arr, ones])
    out = (mat @ hom.T).T
    return [(float(p[0]), float(p[1])) for p in out]


def _sample_svg_path_d(d_str: str, mat: np.ndarray, step_px: float = 1.5) -> list[list[tuple[float, float]]]:
    """Sample an SVG path string into closed 2D rings (preserving subpaths for holes)."""
    if not d_str or not d_str.strip():
        return []
    try:
        path = parse_path(d_str)
    except Exception:
        return []

    rings: list[list[tuple[float, float]]] = []
    for sub in path.continuous_subpaths():
        pts: list[tuple[float, float]] = []
        for seg in sub:
            seg_len = float(seg.length(error=1e-2))
            seg_name = type(seg).__name__
            if seg_name == "Line":
                n_steps = 1
            else:
                n_steps = max(4, min(64, int(math.ceil(seg_len / max(0.35, step_px)))))
            for i in range(n_steps):
                t = i / n_steps
                c = seg.point(t)
                pts.append((float(c.real), float(c.imag)))
        if len(pts) >= 3:
            rings.append(_apply_matrix(pts, mat))
    return rings


def _rings_to_shapely_evenodd(rings: list[list[tuple[float, float]]], min_area: float = 0.5) -> BaseGeometry | None:
    """Convert multiple subpath rings (outer + holes) into a valid Shapely geometry using Even-Odd XOR parity."""
    polys: list[Polygon] = []
    for ring in rings:
        if len(ring) < 3:
            continue
        p = Polygon(ring)
        if not p.is_valid:
            p = make_valid(p)
        if p.is_empty:
            continue
        if isinstance(p, Polygon) and p.area >= min_area:
            polys.append(p)
        elif isinstance(p, MultiPolygon):
            for sub in p.geoms:
                if sub.area >= min_area:
                    polys.append(sub)
        elif hasattr(p, "geoms"):
            for sub in p.geoms:
                if isinstance(sub, Polygon) and sub.area >= min_area:
                    polys.append(sub)

    if not polys:
        return None

    # Sort largest area first and apply symmetric difference (Even-Odd rule) cleanly!
    polys.sort(key=lambda g: g.area, reverse=True)
    acc: BaseGeometry = polys[0]
    for p in polys[1:]:
        acc = acc.symmetric_difference(p)
    if not acc.is_valid:
        acc = make_valid(acc)
    if acc.is_empty:
        return None
    return acc


def _trace_binary_mask_with_vtracer(
    mask_u8: np.ndarray,
    detail_preset: str = "balanced",
) -> tuple[BaseGeometry | None, list[str]]:
    """Trace a clean binary foreground mask (255=fg, 0=bg) using vtracer Rust spline engine."""
    h, w = mask_u8.shape[:2]
    pad = 8
    # vtracer binary mode traces DARK pixels on WHITE background!
    canvas = np.full((h + 2 * pad, w + 2 * pad), 255, dtype=np.uint8)
    canvas[pad : pad + h, pad : pad + w] = np.where(mask_u8 > 127, 0, 255).astype(np.uint8)

    if detail_preset == "smooth":
        filter_speckle = 8
        corner_threshold = 75
        length_threshold = 5.5
        step_px = 2.0
    elif detail_preset == "sharp":
        filter_speckle = 2
        corner_threshold = 45
        length_threshold = 3.0
        step_px = 0.9
    else:
        filter_speckle = 4
        corner_threshold = 60
        length_threshold = 4.0
        step_px = 1.3

    with tempfile.TemporaryDirectory() as tmpdir:
        in_png = Path(tmpdir) / "mask.png"
        out_svg = Path(tmpdir) / "traced.svg"
        cv2.imwrite(str(in_png), canvas)

        vtracer.convert_image_to_svg_py(
            str(in_png),
            str(out_svg),
            colormode="binary",
            mode="spline",
            filter_speckle=filter_speckle,
            corner_threshold=corner_threshold,
            length_threshold=length_threshold,
            max_iterations=12,
            splice_threshold=45,
            path_precision=3,
        )

        svg_bytes = out_svg.read_bytes()

    root = etree.fromstring(svg_bytes)
    geoms: list[BaseGeometry] = []
    svg_paths: list[str] = []

    shift_mat = np.array([[1.0, 0.0, -float(pad)], [0.0, 1.0, -float(pad)], [0.0, 0.0, 1.0]])

    for elem in root.iter():
        tag = etree.QName(elem).localname
        if tag != "path":
            continue
        d_str = elem.get("d", "").strip()
        if not d_str:
            continue
        transform = _parse_svg_transform(elem.get("transform"))
        mat = shift_mat @ transform
        rings = _sample_svg_path_d(d_str, mat, step_px=step_px)
        g = _rings_to_shapely_evenodd(rings, min_area=1.0)
        if g is not None and not g.is_empty:
            geoms.append(g)
            # Store shifted path transform for combined SVG preview
            svg_paths.append(f'<path d="{d_str}" transform="translate({-pad},{-pad}) {elem.get("transform", "")}" />')

    if not geoms:
        # Ultra-reliable fallback using OpenCV contours if vtracer emitted empty
        contours, hierarchy = cv2.findContours(mask_u8, cv2.RETR_CCOMP, cv2.CHAIN_APPROX_NONE)
        if hierarchy is not None:
            rings = []
            for cnt in contours:
                if len(cnt) >= 3:
                    eps = 0.7 if detail_preset == "sharp" else 1.2
                    approx = cv2.approxPolyDP(cnt, eps, True)
                    pts = [(float(p[0][0]), float(p[0][1])) for p in approx]
                    if len(pts) >= 3:
                        rings.append(pts)
            g = _rings_to_shapely_evenodd(rings, min_area=1.0)
            if g is not None:
                geoms.append(g)

    if not geoms:
        return None, []

    merged = unary_union(geoms)
    if not merged.is_valid:
        merged = make_valid(merged)
    return merged, svg_paths


def vectorize_raster_layers(
    width: int,
    height: int,
    layers: list[ColorLayer],
    layer_masks: dict[str, np.ndarray],
    detail_preset: str = "balanced",
    only_enabled: bool = False,
) -> VectorizedArtwork:
    """Vectorize each quantized color layer via vtracer and assemble combined SVG preview."""
    vec_layers: list[VectorizedLayer] = []
    svg_groups: list[str] = []

    for layer in layers:
        if only_enabled and not layer.enabled:
            continue
        mask = layer_masks.get(layer.id)
        if mask is None:
            continue
        geom, paths = _trace_binary_mask_with_vtracer(mask, detail_preset=detail_preset)
        if geom is None or geom.is_empty:
            continue
        vec_layers.append(VectorizedLayer(layer=layer, geometry=geom, svg_paths=paths))
        if layer.enabled and paths:
            inner = "\n    ".join(paths)
            svg_groups.append(
                f'  <g id="{layer.id}" fill="{layer.hex}" fill-rule="evenodd" stroke="none">\n    {inner}\n  </g>'
            )

    combined_svg = (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {width} {height}" '
        f'width="{width}" height="{height}">\n'
        + "\n".join(svg_groups)
        + "\n</svg>\n"
    )
    return VectorizedArtwork(
        width=float(width),
        height=float(height),
        layers=vec_layers,
        combined_svg=combined_svg,
    )


def _extract_fill_color(elem: Any, inherited_fill: str | None) -> str | None:
    style = elem.get("style", "")
    style_fill = None
    if style:
        for decl in style.split(";"):
            if ":" in decl:
                k, v = decl.split(":", 1)
                if k.strip().lower() == "fill":
                    style_fill = v.strip()
    raw = style_fill if style_fill is not None else elem.get("fill")
    if raw is not None:
        return _normalize_css_color(raw)
    return inherited_fill


def _parse_length(val: str | None, fallback: float) -> float:
    if not val:
        return fallback
    m = re.match(r"\s*([-+]?(?:\d*\.\d+|\d+))", val)
    return float(m.group(1)) if m else fallback


def parse_svg_artwork(svg_path: Path, detail_preset: str = "balanced") -> VectorizedArtwork:
    """Parse an uploaded SVG directly into Shapely polygons grouped by fill color."""
    svg_bytes = svg_path.read_bytes()
    parser = etree.XMLParser(resolve_entities=False, no_network=True, recover=True)
    root = etree.fromstring(svg_bytes, parser=parser)

    view_box = root.get("viewBox")
    min_x, min_y = 0.0, 0.0
    if view_box:
        nums = [float(x) for x in re.findall(r"[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?", view_box)]
        if len(nums) == 4:
            min_x, min_y, width, height = nums
        else:
            width = _parse_length(root.get("width"), 512.0)
            height = _parse_length(root.get("height"), 512.0)
    else:
        width = _parse_length(root.get("width"), 512.0)
        height = _parse_length(root.get("height"), 512.0)

    step_px = max(0.25, min(width, height) / (450.0 if detail_preset == "sharp" else 280.0))
    origin_shift = np.array([[1.0, 0.0, -min_x], [0.0, 1.0, -min_y], [0.0, 0.0, 1.0]])

    color_geoms: dict[str, list[BaseGeometry]] = {}

    def walk(elem: Any, parent_mat: np.ndarray, inherited_fill: str | None) -> None:
        tag = etree.QName(elem).localname
        if tag in {"defs", "clipPath", "mask", "title", "desc", "metadata", "style"}:
            return

        mat = parent_mat @ _parse_svg_transform(elem.get("transform"))
        fill = _extract_fill_color(elem, inherited_fill)

        if tag in {"svg", "g", "a", "switch"}:
            for child in elem:
                if isinstance(child.tag, str):
                    walk(child, mat, fill)
            return

        effective_fill = fill if fill is not None else "#111827"
        # Skip explicit fill="none"
        raw_fill = elem.get("fill")
        if raw_fill and raw_fill.strip().lower() in {"none", "transparent"}:
            return
        style = elem.get("style", "").lower()
        if "fill:none" in style.replace(" ", "") or "display:none" in style.replace(" ", ""):
            return

        rings: list[list[tuple[float, float]]] = []
        if tag == "path":
            rings = _sample_svg_path_d(elem.get("d", ""), mat, step_px=step_px)
        elif tag == "rect":
            x = _parse_length(elem.get("x"), 0.0)
            y = _parse_length(elem.get("y"), 0.0)
            rw = _parse_length(elem.get("width"), 0.0)
            rh = _parse_length(elem.get("height"), 0.0)
            if rw > 0 and rh > 0:
                rx = min(_parse_length(elem.get("rx"), 0.0), rw / 2.0)
                ry = min(_parse_length(elem.get("ry"), rx), rh / 2.0)
                if rx > 0 and ry > 0:
                    d_rect = (
                        f"M {x + rx} {y} H {x + rw - rx} A {rx} {ry} 0 0 1 {x + rw} {y + ry} "
                        f"V {y + rh - ry} A {rx} {ry} 0 0 1 {x + rw - rx} {y + rh} "
                        f"H {x + rx} A {rx} {ry} 0 0 1 {x} {y + rh - ry} "
                        f"V {y + ry} A {rx} {ry} 0 0 1 {x + rx} {y} Z"
                    )
                    rings = _sample_svg_path_d(d_rect, mat, step_px=step_px)
                else:
                    pts = [(x, y), (x + rw, y), (x + rw, y + rh), (x, y + rh)]
                    rings = [_apply_matrix(pts, mat)]
        elif tag == "circle":
            cx = _parse_length(elem.get("cx"), 0.0)
            cy = _parse_length(elem.get("cy"), 0.0)
            r = _parse_length(elem.get("r"), 0.0)
            if r > 0:
                n = max(24, min(96, int(2 * math.pi * r / max(0.5, step_px))))
                pts = [(cx + r * math.cos(2 * math.pi * i / n), cy + r * math.sin(2 * math.pi * i / n)) for i in range(n)]
                rings = [_apply_matrix(pts, mat)]
        elif tag == "ellipse":
            cx = _parse_length(elem.get("cx"), 0.0)
            cy = _parse_length(elem.get("cy"), 0.0)
            rx = _parse_length(elem.get("rx"), 0.0)
            ry = _parse_length(elem.get("ry"), 0.0)
            if rx > 0 and ry > 0:
                n = max(24, min(96, int(math.pi * (rx + ry) / max(0.5, step_px))))
                pts = [(cx + rx * math.cos(2 * math.pi * i / n), cy + ry * math.sin(2 * math.pi * i / n)) for i in range(n)]
                rings = [_apply_matrix(pts, mat)]
        elif tag in {"polygon", "polyline"}:
            nums = [float(x) for x in re.findall(r"[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?", elem.get("points", ""))]
            pts = [(nums[i], nums[i + 1]) for i in range(0, len(nums) - 1, 2)]
            if len(pts) >= 3:
                rings = [_apply_matrix(pts, mat)]

        if rings:
            g = _rings_to_shapely_evenodd(rings, min_area=1e-4)
            if g is not None and not g.is_empty:
                color_geoms.setdefault(effective_fill, []).append(g)

    walk(root, origin_shift, "#111827")

    if not color_geoms:
        raise ValueError("Nenhuma forma vetorial preenchida encontrada no arquivo SVG.")

    # Merge geometries per fill color and detect if a full-canvas white/background rect exists
    canvas_area = max(1.0, width * height)
    merged_items: list[tuple[str, BaseGeometry, float, bool]] = []
    total_area = 0.0

    for hex_c, g_list in color_geoms.items():
        u = unary_union(g_list)
        if not u.is_valid:
            u = make_valid(u)
        if u.is_empty:
            continue
        area = float(u.area)
        is_full_canvas_bg = (area / canvas_area) > 0.90 and hex_c in {"#ffffff", "#fefefe", "#f8f9fa"}
        merged_items.append((hex_c, u, area, is_full_canvas_bg))
        if not is_full_canvas_bg:
            total_area += area

    total_area = max(total_area, 1e-6)
    merged_items.sort(key=lambda item: (item[3], -item[2]))

    vec_layers: list[VectorizedLayer] = []
    used_names: dict[str, int] = {}
    enabled_rank = 0

    for idx, (hex_c, geom, area, is_bg) in enumerate(merged_items):
        layer_id = f"layer_{idx + 1}"
        rgb = _hex_to_rgb(hex_c)
        base_name = describe_color_pt(rgb)
        used_names[base_name] = used_names.get(base_name, 0) + 1
        label_name = base_name if used_names[base_name] == 1 else f"{base_name} {used_names[base_name]}"
        if is_bg:
            label_name = f"{label_name} (Fundo SVG)"

        enabled = not is_bg
        default_height = round(2.0 + enabled_rank * 0.6, 2) if enabled else 1.2
        if enabled:
            enabled_rank += 1

        layer = ColorLayer(
            id=layer_id,
            name=label_name,
            hex=hex_c,
            area_pct=round(min(100.0, 100.0 * area / total_area), 2),
            enabled=enabled,
            height_mm=min(default_height, 6.0),
            is_background_guess=is_bg,
        )
        vec_layers.append(VectorizedLayer(layer=layer, geometry=geom, svg_paths=[]))

    return VectorizedArtwork(
        width=width,
        height=height,
        layers=vec_layers,
        combined_svg=svg_bytes.decode("utf-8", errors="replace"),
    )
