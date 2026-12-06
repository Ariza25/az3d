from __future__ import annotations

import html
import io
import math
import zipfile
from dataclasses import dataclass
from pathlib import Path

import manifold3d as m
import numpy as np
import trimesh
from shapely.geometry import MultiPolygon, Polygon
from shapely.geometry.base import BaseGeometry
from shapely.geometry.polygon import orient

from app.schemas import (
    BasePlateConfig,
    ColorLayer,
    KeychainConfig,
    LogoGenerateRequest,
    MeshStats,
    PartSummary,
)
from app.services.dfm_analyzer import analyze_dfm
from app.services.vectorizer import VectorizedArtwork


@dataclass
class SolidPart:
    name: str
    color_hex: str
    manifold: m.Manifold


def _hex_to_rgba(hex_color: str, alpha: int = 255) -> list[int]:
    h = hex_color.lstrip("#")
    return [int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16), alpha]


def _extract_polygons(geom: BaseGeometry) -> list[Polygon]:
    if geom.is_empty:
        return []
    if isinstance(geom, Polygon):
        return [geom]
    if isinstance(geom, MultiPolygon):
        return list(geom.geoms)
    if hasattr(geom, "geoms"):
        out: list[Polygon] = []
        for g in geom.geoms:
            out.extend(_extract_polygons(g))
        return out
    return []


def _shapely_to_cross_section(
    geom: BaseGeometry,
    scale: float,
    center_x: float,
    center_y: float,
    img_height: float,
    min_area_mm2: float = 0.04,
) -> m.CrossSection:
    """
    Convert a Shapely 2D geometry (Y-down image coords) to a manifold3d CrossSection
    in real-world millimeters (Y-up print-bed coords, centered at X=0, Y=0).
    """
    rings: list[np.ndarray] = []

    def transform_ring(coords: list[tuple[float, float]]) -> np.ndarray | None:
        if len(coords) < 4:  # closed ring has >= 4 points (first == last)
            return None
        pts = np.array(coords[:-1], dtype=np.float64)
        # Flip Y so logos are NEVER mirrored when extruded along +Z!
        x_mm = (pts[:, 0] - center_x) * scale
        y_mm = ((img_height - pts[:, 1]) - (img_height - center_y)) * scale
        out = np.column_stack([x_mm, y_mm])
        if len(out) < 3:
            return None
        return out

    for poly in _extract_polygons(geom):
        if poly.area * (scale * scale) < min_area_mm2:
            continue
        # Note: after flipping Y, orientation reverses!
        # In Y-down coords, sign=-1.0 gives CW exterior -> becomes CCW exterior after Y-flip!
        oriented = orient(poly, sign=-1.0)
        ext = transform_ring(list(oriented.exterior.coords))
        if ext is not None:
            rings.append(ext)
        for interior in oriented.interiors:
            hole_poly = Polygon(interior)
            if hole_poly.area * (scale * scale) < min_area_mm2 * 0.5:
                continue
            hole = transform_ring(list(interior.coords))
            if hole is not None:
                rings.append(hole)

    if not rings:
        return m.CrossSection()

    cs = m.CrossSection(rings, m.FillRule.Positive)
    if cs.is_empty():
        # Fallback to EvenOdd in case an SVG had inconsistent winding
        cs = m.CrossSection(rings, m.FillRule.EvenOdd)
    return cs.simplify(0.015)


def _extrude_with_bevel(cs: m.CrossSection, height_mm: float, bevel_mm: float) -> m.Manifold:
    """Extrude a CrossSection along +Z with optional smooth multi-step top chamfer/bevel."""
    if cs.is_empty() or height_mm <= 0.0:
        return m.Manifold()

    eff_bevel = min(bevel_mm, height_mm * 0.45)
    if eff_bevel < 0.05:
        return m.Manifold.extrude(cs, float(height_mm))

    base_h = height_mm - eff_bevel
    slices: list[m.Manifold] = []
    if base_h > 0.02:
        slices.append(m.Manifold.extrude(cs, float(base_h)))

    steps = 4
    dz = eff_bevel / steps
    for i in range(steps):
        frac = (i + 1) / steps
        inset = eff_bevel * frac
        shrunk = cs.offset(-inset, m.JoinType.Round, circular_segments=16)
        if shrunk.is_empty():
            break
        # Overlap slightly by 0.01mm so boolean union is 100% sealed
        z0 = base_h + i * dz - 0.01
        part = m.Manifold.extrude(shrunk, float(dz + 0.015)).translate([0.0, 0.0, float(z0)])
        slices.append(part)

    if not slices:
        return m.Manifold.extrude(cs, float(height_mm))
    if len(slices) == 1:
        return slices[0]
    return m.Manifold.batch_boolean(slices, m.OpType.Add)


def _build_base_cross_section(
    union_logo_cs: m.CrossSection,
    cfg: BasePlateConfig,
) -> m.CrossSection:
    if cfg.shape == "none" or union_logo_cs.is_empty():
        return m.CrossSection()

    min_x, min_y, max_x, max_y = union_logo_cs.bounds()
    w = max_x - min_x
    h = max_y - min_y
    cx = (min_x + max_x) / 2.0
    cy = (min_y + max_y) / 2.0
    margin = float(cfg.margin_mm)

    if cfg.shape == "outline":
        # Expand silhouette smoothly with rounded corners, then close small internal gaps
        expanded = union_logo_cs.offset(max(0.8, margin), m.JoinType.Round, circular_segments=32)
        # Morphological closing removes tiny internal pinholes in a keychain backing
        close_r = min(4.0, max(1.0, margin * 0.8))
        closed = expanded.offset(close_r, m.JoinType.Round, circular_segments=24).offset(
            -close_r, m.JoinType.Round, circular_segments=24
        )
        return closed if not closed.is_empty() else expanded

    if cfg.shape == "rect":
        return m.CrossSection.square([w + 2 * margin, h + 2 * margin], center=True).translate([cx, cy])

    if cfg.shape == "rounded_rect":
        rw = w + 2 * margin
        rh = h + 2 * margin
        r = min(float(cfg.corner_radius_mm), rw * 0.45, rh * 0.45)
        if r <= 0.1:
            return m.CrossSection.square([rw, rh], center=True).translate([cx, cy])
        inner = m.CrossSection.square([rw - 2 * r, rh - 2 * r], center=True).translate([cx, cy])
        return inner.offset(r, m.JoinType.Round, circular_segments=28)

    if cfg.shape == "circle":
        radius = math.hypot(w / 2.0, h / 2.0) + margin
        return m.CrossSection.circle(radius, circular_segments=96).translate([cx, cy])

    return m.CrossSection()


def _apply_keychain_loop(
    base_cs: m.CrossSection,
    ref_cs: m.CrossSection,
    kc: KeychainConfig,
) -> tuple[m.CrossSection, m.CrossSection]:
    """Return (updated_base_cs, hole_cs_to_subtract_from_all_parts)."""
    if not kc.enabled:
        return base_cs, m.CrossSection()

    target = base_cs if not base_cs.is_empty() else ref_cs
    if target.is_empty():
        return base_cs, m.CrossSection()

    min_x, min_y, max_x, max_y = target.bounds()
    cx = (min_x + max_x) / 2.0
    cy = (min_y + max_y) / 2.0

    outer_r = float(kc.outer_diameter_mm) / 2.0
    hole_r = min(float(kc.hole_diameter_mm) / 2.0, outer_r - 1.0)
    hole_r = max(0.75, hole_r)

    # Overlap the ring center slightly inward so the tab welds solidly into the base/logo
    overlap = outer_r * 0.35
    if kc.position == "top":
        lx, ly = cx, max_y + outer_r - overlap
    elif kc.position == "top_left":
        lx, ly = min_x + outer_r * 0.4, max_y + outer_r - overlap
    elif kc.position == "top_right":
        lx, ly = max_x - outer_r * 0.4, max_y + outer_r - overlap
    elif kc.position == "left":
        lx, ly = min_x - outer_r + overlap, cy
    else:  # right
        lx, ly = max_x + outer_r - overlap, cy

    outer_disk = m.CrossSection.circle(outer_r, circular_segments=48).translate([lx, ly])
    hole_disk = m.CrossSection.circle(hole_r, circular_segments=48).translate([lx, ly])

    # Add a small bridge connecting the loop to the nearest logo/base mass so it can't float
    bridge_w = outer_r * 1.4
    bridge_h = outer_r * 1.4
    if kc.position in {"top", "top_left", "top_right"}:
        bridge = m.CrossSection.square([bridge_w, bridge_h], center=True).translate([lx, ly - outer_r * 0.7])
    elif kc.position == "left":
        bridge = m.CrossSection.square([bridge_w, bridge_h], center=True).translate([lx + outer_r * 0.7, ly])
    else:
        bridge = m.CrossSection.square([bridge_w, bridge_h], center=True).translate([lx - outer_r * 0.7, ly])

    loop_body = (outer_disk + bridge) - hole_disk
    new_base = (base_cs + loop_body - hole_disk) if not base_cs.is_empty() else loop_body
    return new_base, hole_disk


def manifold_to_trimesh(solid: m.Manifold, color_hex: str | None = None) -> trimesh.Trimesh:
    mesh_data = solid.to_mesh()
    verts = np.array(mesh_data.vert_properties[:, :3], dtype=np.float64)
    faces = np.array(mesh_data.tri_verts, dtype=np.int64)
    tm = trimesh.Trimesh(vertices=verts, faces=faces, process=False)
    if color_hex:
        rgba = _hex_to_rgba(color_hex)
        material = trimesh.visual.material.PBRMaterial(
            baseColorFactor=[rgba[0] / 255.0, rgba[1] / 255.0, rgba[2] / 255.0, 1.0],
            metallicFactor=0.05,
            roughnessFactor=0.42,
        )
        tm.visual = trimesh.visual.TextureVisuals(material=material)
    return tm


def export_multicolor_3mf(parts: list[tuple[str, str, trimesh.Trimesh]], output_path: Path) -> None:
    """
    Write a spec-compliant multi-part 3MF archive with <basematerials> colors and a
    single <components> assembly so Bambu Studio, OrcaSlicer, and PrusaSlicer preserve
    exact layer alignment and color assignments.
    """
    content_types = (
        '<?xml version="1.0" encoding="UTF-8"?>\n'
        '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">\n'
        '  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml" />\n'
        '  <Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml" />\n'
        "</Types>\n"
    )
    rels = (
        '<?xml version="1.0" encoding="UTF-8"?>\n'
        '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">\n'
        '  <Relationship Target="/3D/3dmodel.model" Id="rel0" '
        'Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel" />\n'
        "</Relationships>\n"
    )

    lines: list[str] = [
        '<?xml version="1.0" encoding="UTF-8"?>',
        '<model unit="millimeter" xml:lang="pt-BR" '
        'xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" '
        'xmlns:m="http://schemas.microsoft.com/3dmanufacturing/material/2015/02">',
        '  <metadata name="Application">ProjetoMaker 3D</metadata>',
        "  <resources>",
        '    <m:basematerials id="1">',
    ]

    for idx, (name, hex_c, _) in enumerate(parts):
        safe_name = html.escape(name, quote=True)
        disp_color = hex_c.upper() + "FF"
        lines.append(f'      <m:base name="{safe_name}" displaycolor="{disp_color}" />')
    lines.append("    </m:basematerials>")

    obj_ids: list[int] = []
    next_id = 2
    for idx, (name, _, mesh) in enumerate(parts):
        obj_id = next_id
        next_id += 1
        obj_ids.append(obj_id)
        safe_name = html.escape(name, quote=True)
        lines.append(f'    <object id="{obj_id}" name="{safe_name}" type="model" pid="1" pindex="{idx}">')
        lines.append("      <mesh>")
        lines.append("        <vertices>")
        for v in mesh.vertices:
            lines.append(f'          <vertex x="{v[0]:.5f}" y="{v[1]:.5f}" z="{v[2]:.5f}" />')
        lines.append("        </vertices>")
        lines.append("        <triangles>")
        for f in mesh.faces:
            lines.append(f'          <triangle v1="{int(f[0])}" v2="{int(f[1])}" v3="{int(f[2])}" />')
        lines.append("        </triangles>")
        lines.append("      </mesh>")
        lines.append("    </object>")

    asm_id = next_id
    lines.append(f'    <object id="{asm_id}" name="ProjetoMaker_Model" type="model">')
    lines.append("      <components>")
    for oid in obj_ids:
        lines.append(f'        <component objectid="{oid}" />')
    lines.append("      </components>")
    lines.append("    </object>")
    lines.append("  </resources>")
    lines.append("  <build>")
    lines.append(f'    <item objectid="{asm_id}" />')
    lines.append("  </build>")
    lines.append("</model>")

    model_xml = "\n".join(lines).encode("utf-8")

    with zipfile.ZipFile(output_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("[Content_Types].xml", content_types)
        zf.writestr("_rels/.rels", rels)
        zf.writestr("3D/3dmodel.model", model_xml)


def build_logo_3d_model(
    artwork: VectorizedArtwork,
    req: LogoGenerateRequest,
    output_dir: Path,
    stl_output_path: Path | None = None,
) -> tuple[MeshStats, list[PartSummary]]:
    """Extrude vectorized logo layers into guaranteed-watertight STL, multi-color 3MF, and GLB."""
    # Map user overrides onto vectorized layers
    overrides: dict[str, ColorLayer] = {l.id: l for l in req.layers}

    active_items: list[tuple[ColorLayer, BaseGeometry]] = []
    for vl in artwork.layers:
        cfg = overrides.get(vl.layer.id, vl.layer)
        if cfg.enabled and not vl.geometry.is_empty:
            active_items.append((cfg, vl.geometry))

    if not active_items:
        raise ValueError("Nenhuma camada de cor está ativada. Ative pelo menos uma camada para gerar o 3D.")

    # Compute overall bounding box of active geometry so target_width_mm scales the ACTUAL logo cleanly
    all_bounds = [g.bounds for _, g in active_items]
    min_x = min(b[0] for b in all_bounds)
    min_y = min(b[1] for b in all_bounds)
    max_x = max(b[2] for b in all_bounds)
    max_y = max(b[3] for b in all_bounds)

    span_x = max(1e-3, max_x - min_x)
    span_y = max(1e-3, max_y - min_y)
    max_span = max(span_x, span_y)
    scale = float(req.target_width_mm) / max_span
    cx = (min_x + max_x) / 2.0
    cy = (min_y + max_y) / 2.0

    # Convert each active layer to manifold3d.CrossSection (millimeters, Y-up, centered)
    layer_sections: list[tuple[ColorLayer, m.CrossSection]] = []
    for cfg, geom in active_items:
        cs = _shapely_to_cross_section(geom, scale=scale, center_x=cx, center_y=cy, img_height=artwork.height)
        if not cs.is_empty():
            layer_sections.append((cfg, cs))

    if not layer_sections:
        raise ValueError("As formas vetorizadas resultaram em geometria vazia nessa escala. Aumente o tamanho (mm).")

    # Mirror horizontally for mirrored_stamp mode so text/logos stamp right-reading!
    if req.extrusion_mode == "mirrored_stamp":
        layer_sections = [(cfg, cs.mirror([1.0, 0.0])) for cfg, cs in layer_sections]

    # Union of all enabled logo shapes (for base plate outline & inlay cutting)
    union_logo_cs = m.CrossSection.batch_boolean([cs for _, cs in layer_sections], m.OpType.Add)

    base_cfg = req.base_plate
    # Modes that structurally require a base plate
    if req.extrusion_mode == "flush_inlay" and base_cfg.shape == "none":
        base_cfg = BasePlateConfig(
            shape="outline",
            thickness_mm=max(2.4, req.inlay_depth_mm + 1.4),
            margin_mm=3.0,
            color_hex=base_cfg.color_hex,
        )
    elif req.extrusion_mode in {"stamp", "mirrored_stamp"} and base_cfg.shape == "none":
        base_cfg = BasePlateConfig(
            shape="rounded_rect",
            thickness_mm=max(3.2, base_cfg.thickness_mm),
            margin_mm=4.0,
            color_hex=base_cfg.color_hex,
        )

    base_cs = (
        m.CrossSection()
        if req.extrusion_mode == "cookie_cutter"
        else _build_base_cross_section(union_logo_cs, base_cfg)
    )
    if req.extrusion_mode != "cookie_cutter":
        base_cs, keychain_hole_cs = _apply_keychain_loop(base_cs, union_logo_cs, req.keychain)
    else:
        keychain_hole_cs = m.CrossSection()

    # Ensure keychain hole cuts cleanly through logo layers too if overlapping
    if not keychain_hole_cs.is_empty():
        layer_sections = [(cfg, cs - keychain_hole_cs) for cfg, cs in layer_sections]
        layer_sections = [(cfg, cs) for cfg, cs in layer_sections if not cs.is_empty()]

    parts_3mf: list[SolidPart] = []
    parts_stl: list[m.Manifold] = []
    warnings: list[str] = []
    dfm_cross_sections: list[m.CrossSection] = [cs for _, cs in layer_sections]

    base_h = float(base_cfg.thickness_mm) if not base_cs.is_empty() else 0.0

    if req.extrusion_mode in {"relief", "mirrored_stamp"}:
        if not base_cs.is_empty():
            base_solid = m.Manifold.extrude(base_cs, base_h)
            base_label = "Base_Carimbo" if req.extrusion_mode == "mirrored_stamp" else "Base"
            parts_3mf.append(SolidPart(name=base_label, color_hex=base_cfg.color_hex, manifold=base_solid))
            parts_stl.append(base_solid)

        # Ensure non-overlapping horizontal colors for clean multi-color 3MF:
        # higher (and smaller foreground) layers clip overlapping regions of larger layers underneath.
        ordered = sorted(layer_sections, key=lambda item: (item[0].height_mm, -item[1].area()), reverse=True)
        claimed_cs = m.CrossSection()

        for cfg, cs in ordered:
            clean_cs = cs - claimed_cs if not claimed_cs.is_empty() else cs
            claimed_cs = cs if claimed_cs.is_empty() else (claimed_cs + cs)
            if clean_cs.is_empty():
                continue

            h_mm = float(cfg.height_mm)
            solid_3mf = _extrude_with_bevel(clean_cs, h_mm, req.bevel_mm).translate([0.0, 0.0, base_h])
            if not solid_3mf.is_empty():
                parts_3mf.append(SolidPart(name=cfg.name, color_hex=cfg.hex, manifold=solid_3mf))

            # For unified single-body STL, embed 0.06mm into the base so boolean union is welded cleanly
            if base_h > 0.1:
                weld = min(0.06, base_h * 0.25)
                solid_stl = _extrude_with_bevel(clean_cs, h_mm + weld, req.bevel_mm).translate(
                    [0.0, 0.0, base_h - weld]
                )
            else:
                solid_stl = solid_3mf
            if not solid_stl.is_empty():
                parts_stl.append(solid_stl)

        if req.extrusion_mode == "mirrored_stamp":
            warnings.append("Modo Carimbo ativo: a arte foi espelhada horizontalmente automaticamente para carimbar no sentido correto.")

    elif req.extrusion_mode == "cookie_cutter":
        cc = req.cookie_cutter
        # Fill internal holes by keeping only positive-area (CCW) outer contours!
        outer_rings: list[np.ndarray] = []
        for poly in union_logo_cs.to_polygons():
            pts = np.asarray(poly, dtype=np.float64)
            if len(pts) < 3:
                continue
            signed_area = 0.5 * float(np.sum(pts[:, 0] * np.roll(pts[:, 1], -1) - np.roll(pts[:, 0], -1) * pts[:, 1]))
            if signed_area > 0:
                outer_rings.append(pts)

        silhouette = m.CrossSection(outer_rings, m.FillRule.NonZero) if outer_rings else union_logo_cs
        # Smooth tiny serrated notches on the cutting silhouette
        silhouette = silhouette.offset(0.4, m.JoinType.Round, circular_segments=20).offset(
            -0.4, m.JoinType.Round, circular_segments=20
        )
        if silhouette.is_empty():
            silhouette = union_logo_cs

        blade_t = float(cc.blade_thickness_mm)
        blade_h = float(cc.blade_height_mm)
        handle_w = float(cc.handle_width_mm)
        handle_h = min(float(cc.handle_height_mm), blade_h - 2.0)

        inner_cut = silhouette.offset(-blade_t * 0.5, m.JoinType.Round, circular_segments=24)
        outer_blade = silhouette.offset(blade_t * 0.5, m.JoinType.Round, circular_segments=24)
        outer_handle = silhouette.offset(handle_w, m.JoinType.Round, circular_segments=28)

        blade_ring = outer_blade - inner_cut
        handle_ring = outer_handle - inner_cut

        if blade_ring.is_empty() or handle_ring.is_empty():
            raise ValueError("Geometria muito pequena para gerar cortador de biscoito. Aumente o tamanho (mm).")

        cutter_solids: list[m.Manifold] = [
            m.Manifold.extrude(handle_ring, handle_h),
            m.Manifold.extrude(blade_ring, blade_h),
        ]

        # Optional recessed inner detail stamper anchored by rigid crossbars at Z = 0..handle_h
        if cc.include_inner_stamp:
            stamp_h = max(handle_h + 1.5, blade_h - float(cc.inner_stamp_recess_mm))
            safe_interior = silhouette.offset(-(blade_t + 0.8), m.JoinType.Round, circular_segments=20)
            # Detail ridges: thin outline of internal color/hole boundaries inside the safe interior
            inner_details = (union_logo_cs - union_logo_cs.offset(-max(0.8, blade_t), m.JoinType.Round, 16))
            inner_details = inner_details ^ safe_interior if hasattr(inner_details, "__xor__") else m.CrossSection.batch_boolean([inner_details, safe_interior], m.OpType.Intersect)
            if not inner_details.is_empty():
                b_min_x, b_min_y, b_max_x, b_max_y = silhouette.bounds()
                bw = b_max_x - b_min_x
                bh = b_max_y - b_min_y
                bcx = (b_min_x + b_max_x) / 2.0
                bcy = (b_min_y + b_max_y) / 2.0
                bar_w = max(2.8, handle_h)
                hbar = m.CrossSection.square([bw + handle_w, bar_w], center=True).translate([bcx, bcy])
                vbar = m.CrossSection.square([bar_w, bh + handle_w], center=True).translate([bcx, bcy])
                crossbars = m.CrossSection.batch_boolean([hbar + vbar, outer_blade], m.OpType.Intersect)
                if not crossbars.is_empty():
                    cutter_solids.append(m.Manifold.extrude(crossbars, handle_h))
                cutter_solids.append(m.Manifold.extrude(inner_details, stamp_h))

        cutter_solid = m.Manifold.batch_boolean(cutter_solids, m.OpType.Add)
        cutter_color = layer_sections[0][0].hex if layer_sections else "#38bdf8"
        parts_3mf.append(SolidPart(name="Cortador_Biscoito", color_hex=cutter_color, manifold=cutter_solid))
        parts_stl.append(cutter_solid)
        dfm_cross_sections = [blade_ring]
        warnings.append("Cortador de biscoito orientado com a borda de pega na mesa (Z = 0) para imprimir sem suportes. Use PETG/PLA food-safe ou filme plástico.")

    elif req.extrusion_mode == "flush_inlay":
        inlay_d = min(float(req.inlay_depth_mm), max(0.4, base_h - 0.6))
        if base_h < inlay_d + 0.6:
            base_h = inlay_d + 1.0
            warnings.append(f"Espessura da base ajustada para {base_h:.1f} mm para acomodar o embutido AMS de {inlay_d:.1f} mm.")

        inlay_z = base_h - inlay_d
        base_solid = m.Manifold.extrude(base_cs, base_h)

        # Smaller / higher-priority foreground details claim their footprint first so they aren't eaten by larger fills underneath!
        ordered_inlay = sorted(layer_sections, key=lambda item: (item[0].height_mm, -item[1].area()), reverse=True)
        inlay_solids: list[m.Manifold] = []
        claimed_cs = m.CrossSection()
        for cfg, cs in ordered_inlay:
            clean_cs = cs - claimed_cs if not claimed_cs.is_empty() else cs
            claimed_cs = cs if claimed_cs.is_empty() else (claimed_cs + cs)
            if clean_cs.is_empty():
                continue
            inlay = m.Manifold.extrude(clean_cs, inlay_d).translate([0.0, 0.0, inlay_z])
            if not inlay.is_empty():
                inlay_solids.append(inlay)
                parts_3mf.append(SolidPart(name=cfg.name, color_hex=cfg.hex, manifold=inlay))

        if inlay_solids:
            all_inlays = m.Manifold.batch_boolean(inlay_solids, m.OpType.Add)
            # Subtract slightly oversized top (+0.02mm) so top plane is mathematically crisp
            cutter = m.Manifold.extrude(claimed_cs, inlay_d + 0.05).translate([0.0, 0.0, inlay_z])
            base_cut = base_solid - cutter
            parts_3mf.insert(0, SolidPart(name="Base", color_hex=base_cfg.color_hex, manifold=base_cut))
            # For STL (single color), add subtle 0.25mm recess groove so logo stays visible even in 1 color!
            groove = m.Manifold.extrude(claimed_cs, 0.35).translate([0.0, 0.0, base_h - 0.3])
            parts_stl.append(base_solid - groove)
            _ = all_inlays
        else:
            parts_3mf.append(SolidPart(name="Base", color_hex=base_cfg.color_hex, manifold=base_solid))
            parts_stl.append(base_solid)

    elif req.extrusion_mode == "stamp":
        # Cutout / Stencil / Negative Engraving into the base plate
        max_cut = max(float(cfg.height_mm) for cfg, _ in layer_sections)
        base_solid = m.Manifold.extrude(base_cs, base_h)
        cut_depth = min(max_cut, base_h + 0.2)
        if cut_depth >= base_h - 0.1:
            # Through-cut stencil!
            cutter = m.Manifold.extrude(union_logo_cs, base_h + 0.4).translate([0.0, 0.0, -0.2])
        else:
            # Recessed engraving on top face
            cutter = m.Manifold.extrude(union_logo_cs, cut_depth + 0.2).translate([0.0, 0.0, base_h - cut_depth])
        carved = base_solid - cutter
        if carved.is_empty():
            raise ValueError("O corte vazado removeu toda a base. Aumente a margem da base.")
        parts_3mf.append(SolidPart(name="Base_Vazada", color_hex=base_cfg.color_hex, manifold=carved))
        parts_stl.append(carved)

    if not parts_3mf or not parts_stl:
        raise ValueError("Falha ao extrudar a geometria 3D.")

    # Normalize Z so the lowest vertex sits at exactly z = 0.0 (resting flat on build plate)
    unified_stl = (
        parts_stl[0]
        if len(parts_stl) == 1
        else m.Manifold.batch_boolean(parts_stl, m.OpType.Add)
    )
    bbox = unified_stl.bounding_box()  # (min_x, min_y, min_z, max_x, max_y, max_z)
    z_shift = -float(bbox[2])
    if abs(z_shift) > 1e-6:
        unified_stl = unified_stl.translate([0.0, 0.0, z_shift])
        parts_3mf = [
            SolidPart(name=p.name, color_hex=p.color_hex, manifold=p.manifold.translate([0.0, 0.0, z_shift]))
            for p in parts_3mf
        ]
        bbox = unified_stl.bounding_box()

    # Remove sub-0.01mm micro-slivers before STL float32 export and prune degenerate micro-shells (< 0.05 mm³)
    unified_stl = unified_stl.simplify(0.015)
    shells = [s for s in unified_stl.decompose() if float(s.volume()) >= 0.05]
    if shells:
        unified_stl = shells[0] if len(shells) == 1 else m.Manifold.compose(shells)

    # Export 1: Guaranteed-watertight binary STL (saved directly into dedicated stl/ folder when provided)
    stl_mesh = manifold_to_trimesh(unified_stl)
    stl_path = stl_output_path or (output_dir / "model.stl")
    stl_path.parent.mkdir(parents=True, exist_ok=True)
    stl_mesh.export(str(stl_path), file_type="stl")

    # Export 2: Multi-color 3MF assembly + GLB preview scene
    trimesh_parts: list[tuple[str, str, trimesh.Trimesh]] = []
    part_summaries: list[PartSummary] = []
    glb_scene = trimesh.Scene()

    for idx, p in enumerate(parts_3mf):
        if p.manifold.is_empty():
            continue
        tm = manifold_to_trimesh(p.manifold, color_hex=p.color_hex)
        trimesh_parts.append((p.name, p.color_hex, tm))
        glb_scene.add_geometry(tm, geom_name=f"{idx}_{p.name}", node_name=f"node_{idx}_{p.name}")
        part_summaries.append(
            PartSummary(
                name=p.name,
                color_hex=p.color_hex,
                triangles=int(len(tm.faces)),
                volume_cm3=round(float(p.manifold.volume()) / 1000.0, 3),
            )
        )

    threemf_path = output_dir / "model.3mf"
    export_multicolor_3mf(trimesh_parts, threemf_path)

    glb_path = output_dir / "preview.glb"
    glb_scene.export(str(glb_path), file_type="glb")

    # Save vectorized SVG as well
    svg_path = output_dir / "traced.svg"
    svg_path.write_text(artwork.combined_svg, encoding="utf-8")

    # Diagnostics & printability checks
    dim_x = round(float(bbox[3] - bbox[0]), 2)
    dim_y = round(float(bbox[4] - bbox[1]), 2)
    dim_z = round(float(bbox[5] - bbox[2]), 2)
    vol_cm3 = round(max(0.0, float(unified_stl.volume()) / 1000.0), 3)
    # PLA density = 1.24 g/cm³ (solid estimate; typical 20% infill + walls uses ~55% of solid on thin logos)
    est_grams = round(vol_cm3 * 1.24, 2)

    if dim_z < 0.8:
        warnings.append("Altura total abaixo de 0.8 mm — considere aumentar para maior resistência.")
    if dim_x > 256.0 or dim_y > 256.0:
        warnings.append("Dimensão acima de 256 mm (mesa padrão Bambu/Ender) — verifique o tamanho antes de fatiar.")

    is_manifold = unified_stl.status() == m.Error.NoError
    dfm = analyze_dfm(
        mesh=stl_mesh,
        is_manifold=is_manifold,
        nozzle_mm=req.nozzle_mm,
        cross_sections=dfm_cross_sections,
    )
    stats = MeshStats(
        is_watertight=bool(stl_mesh.is_watertight),
        is_manifold=bool(is_manifold),
        triangles=int(len(stl_mesh.faces)),
        vertices=int(len(stl_mesh.vertices)),
        dimensions_mm=(dim_x, dim_y, dim_z),
        volume_cm3=vol_cm3,
        estimated_filament_g=est_grams,
        part_count=len(part_summaries),
        warnings=warnings,
        dfm=dfm,
    )
    return stats, part_summaries
