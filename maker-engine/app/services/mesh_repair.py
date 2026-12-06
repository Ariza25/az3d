from __future__ import annotations

import math
from pathlib import Path

import manifold3d as m
import numpy as np
import trimesh
from shapely.geometry import Point, Polygon
from shapely.ops import unary_union

from app.schemas import MeshStats, PartSummary, PlanterConfig
from app.services.cad_extruder import export_multicolor_3mf, manifold_to_trimesh
from app.services.dfm_analyzer import analyze_dfm


def _load_as_single_trimesh(path: Path) -> trimesh.Trimesh:
    loaded = trimesh.load(str(path), force="scene")
    if isinstance(loaded, trimesh.Trimesh):
        return loaded
    if isinstance(loaded, trimesh.Scene):
        geoms = list(loaded.dump())
        if not geoms:
            raise ValueError("Arquivo 3D gerado está vazio.")
        if len(geoms) == 1:
            return geoms[0]
        return trimesh.util.concatenate(geoms)
    raise ValueError("Formato 3D não suportado para pós-processamento.")


def _trimesh_to_manifold(mesh: trimesh.Trimesh) -> m.Manifold | None:
    """Convert a Trimesh into a valid manifold3d.Manifold, falling back to PyMeshLab repair if needed."""

    def _try_build(verts: np.ndarray, faces: np.ndarray) -> m.Manifold | None:
        try:
            m_mesh = m.Mesh(
                vert_properties=np.asarray(verts, dtype=np.float32),
                tri_verts=np.asarray(faces, dtype=np.uint32),
            )
            solid = m.Manifold(m_mesh)
            if solid.status() == m.Error.NoError and not solid.is_empty():
                return solid
        except Exception:
            return None
        return None

    solid = _try_build(mesh.vertices, mesh.faces)
    if solid is not None:
        return solid

    # Fallback: topological cleanup via PyMeshLab when AI meshes have tiny non-manifold artifacts
    try:
        import pymeshlab  # type: ignore

        ms = pymeshlab.MeshSet()
        ms.add_mesh(
            pymeshlab.Mesh(
                vertex_matrix=np.asarray(mesh.vertices, dtype=np.float64),
                face_matrix=np.asarray(mesh.faces, dtype=np.int32),
            )
        )
        ms.meshing_remove_duplicate_vertices()
        ms.meshing_remove_duplicate_faces()
        ms.meshing_remove_null_faces()
        ms.meshing_repair_non_manifold_edges()
        ms.meshing_repair_non_manifold_vertices()
        ms.meshing_close_holes(maxholesize=400)
        ms.meshing_re_orient_faces_coherently()
        repaired = ms.current_mesh()
        return _try_build(repaired.vertex_matrix(), repaired.face_matrix())
    except Exception:
        return None


def _filled_outer_polygon(cs: m.CrossSection) -> Polygon | None:
    """Return the filled outer silhouette of a 2D CrossSection (ignoring any existing inner cavity hole)."""
    polys: list[Polygon] = []
    for ring in cs.to_polygons():
        pts = np.asarray(ring, dtype=np.float64)
        if len(pts) < 3:
            continue
        signed_area = 0.5 * float(
            np.sum(pts[:, 0] * np.roll(pts[:, 1], -1) - np.roll(pts[:, 0], -1) * pts[:, 1])
        )
        if signed_area > 0.5:
            p = Polygon(pts)
            if not p.is_valid:
                p = p.buffer(0)
            if not p.is_empty and p.area > 1.0:
                polys.append(p)
    if not polys:
        return None
    merged = unary_union(polys)
    if merged.geom_type == "MultiPolygon":
        return max(merged.geoms, key=lambda g: g.area)
    return merged if isinstance(merged, Polygon) else None


def _find_pot_axis_and_safe_radii(
    solid: m.Manifold,
    total_h: float,
    floor_z: float,
    preserve_rounded_rim: bool = False,
) -> tuple[float, float, list[tuple[float, float]]]:
    """
    Locate the true central axis (cx, cy) of the upper pot body (ignoring protruding front arms/feet/props)
    and measure the safe outer-wall clearance radius at multiple heights from floor_z to total_h.
    """
    top_cap = total_h * 0.91 if preserve_rounded_rim else total_h - 0.6
    z_levels = [
        z
        for z in [
            floor_z + 1.0,
            total_h * 0.22,
            total_h * 0.36,
            total_h * 0.50,
            total_h * 0.64,
            total_h * 0.76,
            total_h * 0.85,
            total_h * 0.91,
            top_cap,
        ]
        if floor_z + 0.5 <= z <= top_cap
    ]
    z_levels = sorted(set(round(z, 2) for z in z_levels))

    slices: list[tuple[float, Polygon]] = []
    for z_val in z_levels:
        poly = _filled_outer_polygon(solid.slice(float(z_val)))
        if poly is not None:
            slices.append((z_val, poly))

    if not slices:
        bbox = solid.bounding_box()
        cx = 0.5 * (float(bbox[0]) + float(bbox[3]))
        cy = 0.5 * (float(bbox[1]) + float(bbox[4]))
        r_est = 0.35 * min(float(bbox[3] - bbox[0]), float(bbox[4] - bbox[1]))
        return cx, cy, [(floor_z, r_est), (total_h, r_est)]

    # Use upper slices (above feet/front props) to find the maximum inscribed circle center
    upper_slices = [p for z_val, p in slices if z_val >= total_h * 0.62]
    if not upper_slices:
        upper_slices = [slices[-1][1]]

    common_upper = upper_slices[0]
    for p in upper_slices[1:]:
        inter = common_upper.intersection(p)
        if not inter.is_empty:
            common_upper = inter

    if common_upper.geom_type == "MultiPolygon":
        common_upper = max(common_upper.geoms, key=lambda g: g.area)

    minx, miny, maxx, maxy = common_upper.bounds
    rep = common_upper.representative_point()
    best_x, best_y = float(rep.x), float(rep.y)
    best_r = 0.0

    # Coarse-to-fine grid search for maximum inscribed circle center inside upper pot body
    gx = np.linspace(minx, maxx, 25)
    gy = np.linspace(miny, maxy, 25)
    for x in gx:
        for y in gy:
            pt = Point(float(x), float(y))
            if common_upper.contains(pt):
                d = min(float(p.exterior.distance(pt)) for p in upper_slices)
                if d > best_r:
                    best_r = d
                    best_x, best_y = float(x), float(y)

    step = max((maxx - minx) / 24.0, (maxy - miny) / 24.0, 0.5)
    for _ in range(3):
        sub_x = np.linspace(best_x - step, best_x + step, 9)
        sub_y = np.linspace(best_y - step, best_y + step, 9)
        for x in sub_x:
            for y in sub_y:
                pt = Point(float(x), float(y))
                if common_upper.contains(pt):
                    d = min(float(p.exterior.distance(pt)) for p in upper_slices)
                    if d > best_r:
                        best_r = d
                        best_x, best_y = float(x), float(y)
        step *= 0.35

    axis_pt = Point(best_x, best_y)
    radii_profile: list[tuple[float, float]] = []
    for z_val, poly in slices:
        if poly.contains(axis_pt):
            r_out = float(poly.exterior.distance(axis_pt))
        else:
            r_out = max(2.0, best_r * 0.6)
        radii_profile.append((z_val, r_out))

    return best_x, best_y, radii_profile


def _carve_planter_cavity(
    solid: m.Manifold,
    planter: PlanterConfig,
    target_height_mm: float,
    warnings: list[str],
) -> m.Manifold:
    """
    Transform a watertight volumetric 3D sculpture into a clean, support-free planter/cachepot:
    - Levels the bottom cleanly at Z = 0 and optionally trims the top rim flat.
    - Detects the true upper-body pot axis (ignoring protruding front limbs/props).
    - Carves a smooth filleted revolved cavity respecting wall_min_mm & floor_thickness_mm.
    - Optionally adds a countersunk bottom drainage hole.
    """
    bbox = solid.bounding_box()
    cur_h = max(1e-3, float(bbox[5] - bbox[2]))

    # Measure bottom flatness on a pre-scaled copy to choose adaptive bottom_trim:
    # already-flat bases get a light 0.6mm trim; rounded AI undersides get up to 2.4mm so bottom overhangs vanish.
    max_btrim = min(2.4, target_height_mm * 0.04)
    rim_trim = min(float(planter.rim_flatten_mm), target_height_mm * 0.16)
    probe = solid.scale([(target_height_mm + max_btrim + rim_trim) / cur_h] * 3)
    pb = probe.bounding_box()
    probe = probe.translate([0.0, 0.0, -float(pb[2])])
    area_low = float(probe.slice(0.5).area())
    area_high = float(probe.slice(max(1.0, max_btrim)).area())
    if area_high > 1.0 and (area_low / area_high) < 0.88:
        bottom_trim = max_btrim
    else:
        bottom_trim = min(0.6, target_height_mm * 0.012)

    # Pre-scale so that after trimming bottom_trim + rim_flatten_mm, final height equals target_height_mm
    pre_h = target_height_mm + bottom_trim + rim_trim
    solid = solid.scale([pre_h / cur_h] * 3)
    bbox = solid.bounding_box()
    solid = solid.translate([0.0, 0.0, -float(bbox[2])])

    # Level bottom flat at Z = 0 (without adding an artificial circular disc pedestal)
    if bottom_trim > 0.05:
        solid = solid.trim_by_plane([0.0, 0.0, 1.0], bottom_trim).translate([0.0, 0.0, -bottom_trim])

    # Level top rim flat at Z = target_height_mm for a crisp circular planter lip
    if rim_trim > 0.05:
        solid = solid.trim_by_plane([0.0, 0.0, -1.0], -float(target_height_mm))

    bbox = solid.bounding_box()
    actual_h = float(bbox[5] - bbox[2])
    solid = solid.translate([0.0, 0.0, -float(bbox[2])])

    floor_z = min(float(planter.floor_thickness_mm), actual_h * 0.35)
    wall_min = float(planter.wall_min_mm)
    want_r = float(planter.cavity_diameter_mm) / 2.0

    preserve_rounded = rim_trim <= 0.05
    pot_cx, pot_cy, outer_profile = _find_pot_axis_and_safe_radii(
        solid, actual_h, floor_z, preserve_rounded_rim=preserve_rounded
    )

    # Safe cavity radius at each height: guaranteed >= wall_min from outer surface
    safe_pts: list[tuple[float, float]] = []
    for z_val, r_out in outer_profile:
        r_safe = max(4.0, r_out - wall_min)
        safe_pts.append((z_val, r_safe))

    upper_safe = [r for z_val, r in safe_pts if z_val >= actual_h * 0.72]
    r_top_limit = min(upper_safe) if upper_safe else min(r for _, r in safe_pts)
    r_top = min(want_r, r_top_limit)

    if r_top < 5.0:
        warnings.append(
            "Corpo estreito demais para escavar uma cavidade segura sem romper as paredes — aumente a altura do modelo."
        )
        return solid

    if r_top < want_r - 0.5:
        warnings.append(
            f"Boca interna ajustada de {2.0 * want_r:.1f} mm para {2.0 * r_top:.1f} mm "
            f"para preservar parede mínima segura de {wall_min:.1f} mm."
        )

    # Build monotonic, support-free inner wall profile (max inward overhang angle <= 28 deg from vertical)
    max_slope = math.tan(math.radians(28.0))
    # Cap interior belly bulge at <= 1.12 * r_top so nursery pots / pens fit cleanly
    capped_pts = [(z_val, min(r_safe, r_top * 1.12)) for z_val, r_safe in safe_pts]
    # Anchor top rim radius exactly at r_top
    z_list = [p[0] for p in capped_pts]
    r_list = [p[1] for p in capped_pts]
    if z_list[-1] < actual_h - 0.1:
        z_list.append(actual_h)
        r_list.append(r_top)
    else:
        r_list[-1] = r_top

    # Backward pass (top -> bottom): prevent steep internal ceiling overhang as z increases
    for i in range(len(r_list) - 2, -1, -1):
        dz = max(0.0, z_list[i + 1] - z_list[i])
        r_list[i] = min(r_list[i], r_list[i + 1] + dz * max_slope)

    # Forward pass (bottom -> top): keep smooth upward expansion too (no jagged jumps)
    for i in range(1, len(r_list)):
        dz = max(0.0, z_list[i] - z_list[i - 1])
        r_list[i] = min(r_list[i], r_list[i - 1] + dz * max_slope)

    # Construct smooth revolved RZ cross-section for the cavity cutter
    r_bot = max(4.0, r_list[0])
    fillet = min(7.0, r_bot * 0.42, (actual_h - floor_z) * 0.25)
    rim_chamfer = min(float(planter.rim_chamfer_mm), wall_min * 0.45, 3.0)

    rz_pts: list[list[float]] = [[0.0, floor_z]]
    # Smooth quarter-circle fillet at bottom floor corner
    if fillet >= 0.8:
        fc_r = r_bot - fillet
        fc_z = floor_z + fillet
        for step in range(10):
            ang = -math.pi / 2.0 + (math.pi / 2.0) * (step / 9.0)
            rz_pts.append([fc_r + fillet * math.cos(ang), fc_z + fillet * math.sin(ang)])
    else:
        rz_pts.append([r_bot, floor_z])

    # Interior wall profile up to rim chamfer start
    chamfer_z = max(floor_z + fillet + 1.0, actual_h - rim_chamfer)
    for z_val, r_val in zip(z_list, r_list):
        if floor_z + fillet + 0.5 < z_val < chamfer_z - 0.3:
            rz_pts.append([float(r_val), float(z_val)])

    rz_pts.append([float(r_top), float(chamfer_z)])

    # Smooth curved inner rim fillet so the planter lip feels rounded and tactile
    if rim_chamfer >= 0.25:
        rc_r = r_top + rim_chamfer
        rc_z = actual_h - rim_chamfer
        for step in range(1, 7):
            ang = math.pi - (math.pi / 2.0) * (step / 6.0)
            rz_pts.append([float(rc_r + rim_chamfer * math.cos(ang)), float(rc_z + rim_chamfer * math.sin(ang))])
        rz_pts.append([float(r_top + rim_chamfer), float(actual_h + 4.0)])
    else:
        rz_pts.append([float(r_top), float(actual_h + 4.0)])

    rz_pts.append([0.0, float(actual_h + 4.0)])

    cavity_cs = m.CrossSection([np.array(rz_pts, dtype=np.float64)])
    cavity_solid = m.Manifold.revolve(cavity_cs, circular_segments=96).translate([pot_cx, pot_cy, 0.0])

    cutters: list[m.Manifold] = [cavity_solid]

    # Optional bottom drainage hole with subtle anti-elephant's-foot bottom chamfer
    if float(planter.drainage_hole_mm) >= 2.0:
        hole_r = min(float(planter.drainage_hole_mm) / 2.0, r_bot * 0.65)
        hole_cyl = m.Manifold.cylinder(
            floor_z + 4.0,
            hole_r,
            hole_r,
            circular_segments=48,
        ).translate([pot_cx, pot_cy, -1.5])
        bottom_chamfer = m.Manifold.cylinder(
            0.8,
            hole_r + 0.6,
            hole_r,
            circular_segments=48,
        ).translate([pot_cx, pot_cy, -0.1])
        cutters.extend([hole_cyl, bottom_chamfer])

    cutter_union = cutters[0] if len(cutters) == 1 else m.Manifold.batch_boolean(cutters, m.OpType.Add)
    carved = solid - cutter_union

    # Keep only the main connected planter body (prune any tiny detached slivers)
    shells = carved.decompose()
    if len(shells) > 1:
        shells_sorted = sorted(shells, key=lambda s: float(s.volume()), reverse=True)
        carved = shells_sorted[0]

    # Re-center XY around (0, 0) and ensure Z sits cleanly at 0
    cb = carved.bounding_box()
    carved = carved.translate(
        [
            -0.5 * (float(cb[0]) + float(cb[3])),
            -0.5 * (float(cb[1]) + float(cb[4])),
            -float(cb[2]),
        ]
    )
    return carved


def _polish_organic_mesh(mesh: trimesh.Trimesh, polish_level: int) -> trimesh.Trimesh:
    """
    Apply feature-preserving + volume-preserving clay smoothing (Two-Steps + Taubin) via PyMeshLab
    to eliminate AI marching-cubes voxel ripples and orange-peel bumps without shrinking geometry
    or washing out sharp sculpted details (eyes, smile, buttons, grooves).
    """
    level = int(max(0, min(5, polish_level)))
    if level <= 0 or len(mesh.faces) < 200:
        return mesh

    try:
        import pymeshlab  # type: ignore

        ms = pymeshlab.MeshSet()
        ms.add_mesh(
            pymeshlab.Mesh(
                vertex_matrix=np.asarray(mesh.vertices, dtype=np.float64),
                face_matrix=np.asarray(mesh.faces, dtype=np.int32),
            )
        )
        ms.meshing_remove_duplicate_vertices()
        ms.meshing_remove_duplicate_faces()
        ms.meshing_remove_null_faces()

        # Stage 1: Feature-preserving two-step normal+vertex smoothing (polishes smooth clay areas while keeping creases crisp)
        two_steps = 1 if level <= 2 else (2 if level <= 4 else 3)
        ms.apply_coord_two_steps_smoothing(
            stepsmoothnum=two_steps,
            normalthr=38.0 if level <= 3 else 45.0,
            stepnormalnum=12,
            stepfitnum=12,
        )

        # Stage 2: Volume-preserving Taubin smoothing (eliminates remaining high-frequency marching-cubes staircase artifacts)
        taubin_steps = level * 4  # 4, 8, 12, 16, 20
        ms.apply_coord_taubin_smoothing(
            lambda_=0.5,
            mu=-0.53,
            stepsmoothnum=taubin_steps,
        )

        pm = ms.current_mesh()
        out = trimesh.Trimesh(
            vertices=np.asarray(pm.vertex_matrix(), dtype=np.float64),
            faces=np.asarray(pm.face_matrix(), dtype=np.int64),
            process=True,
        )
        trimesh.repair.fix_winding(out)
        trimesh.repair.fix_normals(out)
        return out
    except Exception:
        return mesh


def prepare_volumetric_mesh_for_printing(
    raw_mesh: trimesh.Trimesh | Path,
    output_dir: Path,
    target_height_mm: float = 100.0,
    add_flat_base: bool = True,
    base_pedestal_mm: float = 2.5,
    rotate_yup_to_zup: bool = False,
    nozzle_mm: float = 0.4,
    stl_output_path: Path | None = None,
    planter: PlanterConfig | None = None,
    export_color_hex: str = "#94a3b8",
    surface_polish: int = 0,
) -> tuple[MeshStats, list[PartSummary]]:
    """
    Normalize any volumetric 3D mesh (from local GPU, Cloud AI API, or local sculpt)
    into a centered, millimeter-scaled, flat-bottomed, print-ready STL + 3MF + GLB.
    When `planter.enabled` is True, also carves a watertight CAD planter cavity.
    """
    mesh = _load_as_single_trimesh(raw_mesh) if isinstance(raw_mesh, Path) else raw_mesh.copy()

    if rotate_yup_to_zup:
        # GLB models from Hunyuan3D / Tripo3D / Meshy are typically Y-up -> convert to Z-up for 3D slicers!
        rot = trimesh.transformations.rotation_matrix(np.pi / 2.0, [1, 0, 0])
        mesh.apply_transform(rot)

    # Basic topological repair
    mesh.merge_vertices()
    mesh.update_faces(mesh.nondegenerate_faces())
    mesh.update_faces(mesh.unique_faces())
    trimesh.repair.fix_winding(mesh)
    trimesh.repair.fix_inversion(mesh)
    if not mesh.is_watertight:
        trimesh.repair.fill_holes(mesh)

    # Optional clay-style feature-preserving surface polish BEFORE CAD boolean cavity carving
    if surface_polish > 0:
        mesh = _polish_organic_mesh(mesh, surface_polish)

    # Scale proportionally so height (Z) equals target_height_mm
    bounds = mesh.bounds  # [[min_x, min_y, min_z], [max_x, max_y, max_z]]
    extents = bounds[1] - bounds[0]
    current_h = float(max(extents[2], 1e-4))
    scale = float(target_height_mm) / current_h
    mesh.apply_scale(scale)

    # Center X/Y around (0, 0) and place bottom at Z = 0
    bounds = mesh.bounds
    cx = float((bounds[0][0] + bounds[1][0]) / 2.0)
    cy = float((bounds[0][1] + bounds[1][1]) / 2.0)
    min_z = float(bounds[0][2])
    mesh.apply_translation([-cx, -cy, -min_z])

    warnings: list[str] = []
    is_manifold_ok = False
    final_mesh = mesh
    planter_active = bool(planter and planter.enabled)

    # Convert into manifold3d for rock-solid flat base trimming, pedestal union, or planter cavity carving
    solid = _trimesh_to_manifold(mesh)
    if solid is not None:
        is_manifold_ok = True
        if planter_active and planter is not None:
            solid = _carve_planter_cavity(
                solid=solid,
                planter=planter,
                target_height_mm=float(target_height_mm),
                warnings=warnings,
            )
        elif add_flat_base:
            bbox = solid.bounding_box()
            # Slightly trim bottom 0.4mm if no pedestal so model sits flat, or add a sleek chamfered plinth
            if base_pedestal_mm >= 0.6:
                foot_r = max(8.0, min(float(bbox[3] - bbox[0]), float(bbox[4] - bbox[1])) * 0.42)
                pedestal = m.Manifold.cylinder(
                    float(base_pedestal_mm),
                    foot_r * 1.04,
                    foot_r * 0.96,
                    circular_segments=64,
                )
                # Sink model 0.6mm into top of pedestal so it welds solidly
                solid = solid.translate([0.0, 0.0, float(base_pedestal_mm) - 0.6])
                solid = m.Manifold.batch_boolean([pedestal, solid], m.OpType.Add)
            else:
                # Trim bottom 0.4mm flat with XY plane
                solid = solid.trim_by_plane([0.0, 0.0, 1.0], 0.4).translate([0.0, 0.0, -0.4])

        # Use ultra-fine simplify tolerance (0.0025mm) on curved organic sculptures: eliminates
        # sub-0.002mm boolean slivers for 100% watertight 3MF/STL reload WITHOUT long planar decimation creases!
        solid = solid.simplify(0.0025)
        shells = [s for s in solid.decompose() if float(s.volume()) >= 0.5]
        if shells:
            if planter_active:
                solid = max(shells, key=lambda s: float(s.volume()))
            else:
                solid = shells[0] if len(shells) == 1 else m.Manifold.compose(shells)

        bbox = solid.bounding_box()
        solid = solid.translate([0.0, 0.0, -float(bbox[2])])
        final_mesh = manifold_to_trimesh(solid, color_hex=export_color_hex)
    elif planter_active:
        warnings.append(
            "A malha gerada não pôde ser convertida em sólido manifold para escavar a cavidade do vasinho automaticamente."
        )

    if not is_manifold_ok and not planter_active and add_flat_base and base_pedestal_mm >= 0.6:
        # Fallback pedestal concatenation when AI mesh wasn't strictly manifold
        bounds = final_mesh.bounds
        extents = bounds[1] - bounds[0]
        foot_r = max(8.0, min(float(extents[0]), float(extents[1])) * 0.42)
        ped = trimesh.creation.cylinder(radius=foot_r, height=float(base_pedestal_mm), sections=64)
        ped.apply_translation([0.0, 0.0, float(base_pedestal_mm) / 2.0])
        final_mesh.apply_translation([0.0, 0.0, float(base_pedestal_mm) - 0.6])
        final_mesh = trimesh.util.concatenate([ped, final_mesh])
        warnings.append("Malha gerada por IA não era 100% manifold — use o reparo automático do fatiador se necessário.")

    # Ensure positive outward volume
    if final_mesh.is_watertight and final_mesh.volume < 0:
        final_mesh.invert()

    # Apply pleasant matte studio PLA material for GLB preview
    preview_mesh = final_mesh.copy()
    if not isinstance(preview_mesh.visual, trimesh.visual.TextureVisuals):
        preview_mesh.visual = trimesh.visual.TextureVisuals(
            material=trimesh.visual.material.PBRMaterial(
                baseColorFactor=[0.62, 0.69, 0.78, 1.0],
                metallicFactor=0.06,
                roughnessFactor=0.45,
            )
        )

    stl_path = stl_output_path or (output_dir / "model.stl")
    stl_path.parent.mkdir(parents=True, exist_ok=True)
    final_mesh.export(str(stl_path), file_type="stl")

    part_name = "Vasinho_3D" if planter_active else "Modelo_3D"
    threemf_path = output_dir / "model.3mf"
    export_multicolor_3mf([(part_name, export_color_hex, final_mesh)], threemf_path)

    glb_path = output_dir / "preview.glb"
    scene = trimesh.Scene()
    scene.add_geometry(preview_mesh, geom_name=part_name, node_name=f"node_{part_name.lower()}")
    scene.export(str(glb_path), file_type="glb")

    b = final_mesh.bounds
    dims = (
        round(float(b[1][0] - b[0][0]), 2),
        round(float(b[1][1] - b[0][1]), 2),
        round(float(b[1][2] - b[0][2]), 2),
    )
    vol_cm3 = round(abs(float(final_mesh.volume)) / 1000.0, 3) if final_mesh.is_watertight else 0.0
    est_g = round(vol_cm3 * 1.24 * 0.35, 2) if vol_cm3 > 0 else 0.0

    if not final_mesh.is_watertight:
        warnings.append("Malha aberta detectada; recomenda-se ativar 'Fix Model' no OrcaSlicer/Bambu Studio.")

    dfm = analyze_dfm(
        mesh=final_mesh,
        is_manifold=bool(is_manifold_ok or final_mesh.is_watertight),
        nozzle_mm=nozzle_mm,
    )
    stats = MeshStats(
        is_watertight=bool(final_mesh.is_watertight),
        is_manifold=bool(is_manifold_ok or final_mesh.is_watertight),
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
            name="Vasinho / Cachepô 3D" if planter_active else "Modelo 3D Volumétrico",
            color_hex=export_color_hex,
            triangles=int(len(final_mesh.faces)),
            volume_cm3=vol_cm3,
        )
    ]
    return stats, parts
