from __future__ import annotations

import math

import manifold3d as m
import numpy as np
import trimesh

from app.schemas import DfmCheckItem, DfmReport


def _count_islands_and_floating(mesh: trimesh.Trimesh) -> tuple[int, int]:
    """Count connected triangle shells and detect any shell floating above the build plate (min_z > 0.3mm)."""
    n_faces = len(mesh.faces)
    if n_faces == 0:
        return 0, 0

    try:
        labels = trimesh.graph.connected_component_labels(
            edges=mesh.face_adjacency,
            node_count=n_faces,
        )
    except Exception:
        return 1, 0

    unique_labels = np.unique(labels)
    island_count = int(len(unique_labels))
    floating_count = 0

    verts_z = mesh.vertices[:, 2]
    face_min_z = np.min(verts_z[mesh.faces], axis=1)

    for lbl in unique_labels:
        comp_min_z = float(np.min(face_min_z[labels == lbl]))
        if comp_min_z > 0.35:
            floating_count += 1

    return island_count, floating_count


def _analyze_thin_walls_2d(
    cross_sections: list[m.CrossSection] | None,
    nozzle_mm: float,
) -> tuple[bool, float]:
    """
    Use morphological erosion via manifold3d CrossSection.offset to mathematically measure
    what fraction of 2D artwork is thinner than 1.6x nozzle diameter (risk of vanishing in slicer).
    """
    if not cross_sections:
        return False, 0.0

    valid = [cs for cs in cross_sections if not cs.is_empty()]
    if not valid:
        return False, 0.0

    combined = valid[0] if len(valid) == 1 else m.CrossSection.batch_boolean(valid, m.OpType.Add)
    orig_area = float(combined.area())
    if orig_area <= 1e-4:
        return False, 0.0

    # Erode by 0.65 * nozzle (so any stroke narrower than ~1.3 * nozzle disappears on erode+dilate opening)
    half_min = max(0.22, nozzle_mm * 0.65)
    eroded = combined.offset(-half_min, m.JoinType.Round, circular_segments=12)
    if eroded.is_empty():
        return True, 100.0

    reopened = eroded.offset(half_min, m.JoinType.Round, circular_segments=12)
    survived_area = min(orig_area, float(reopened.area()))
    loss_pct = max(0.0, min(100.0, 100.0 * (1.0 - survived_area / orig_area)))

    return loss_pct >= 12.0, round(loss_pct, 1)


def analyze_dfm(
    mesh: trimesh.Trimesh,
    is_manifold: bool,
    nozzle_mm: float = 0.4,
    cross_sections: list[m.CrossSection] | None = None,
    bed_max_mm: float = 256.0,
) -> DfmReport:
    """
    Run Design-for-Manufacturing (DFM) printability checks on a 3D mesh resting on Z = 0.
    Checks: watertight/manifold, disconnected/floating islands, thin walls vs nozzle,
    overhangs (>45° / >60°), bed adhesion area, and print-bed fit.
    """
    checks: list[DfmCheckItem] = []
    score = 100

    # 1. Watertight & Manifold check
    watertight = bool(mesh.is_watertight)
    if watertight and is_manifold:
        checks.append(
            DfmCheckItem(
                id="manifold",
                label="Malha Estanque (Manifold)",
                level="pass",
                detail="Geometria 100% fechada, sem furos ou normais invertidas.",
            )
        )
    elif watertight:
        score -= 10
        checks.append(
            DfmCheckItem(
                id="manifold",
                label="Malha Fechada (Atenção Topologia)",
                level="warn",
                detail="A malha está fechada, mas possui pequenas arestas não-manifold.",
                recommendation="Se o fatiador avisar, clique em 'Reparar Modelo' no OrcaSlicer/Bambu Studio.",
            )
        )
    else:
        score -= 35
        checks.append(
            DfmCheckItem(
                id="manifold",
                label="Malha Aberta",
                level="fail",
                detail="Foram detectados buracos na malha que podem causar falhas no fatiamento.",
                recommendation="Ative 'Fix Model' no fatiador ou use o modo CAD/Base Plana.",
            )
        )

    # 2. Disconnected & Floating Islands check
    island_count, floating_count = _count_islands_and_floating(mesh)
    if floating_count > 0:
        score -= 30
        checks.append(
            DfmCheckItem(
                id="islands",
                label=f"{floating_count} Ilha(s) Flutuando no Ar",
                level="fail",
                detail=f"{island_count} corpo(s) no total, sendo {floating_count} sem tocar a mesa (z > 0.3 mm).",
                recommendation="Ative uma Base de Apoio ou suportes no fatiador para impedir que essas partes se soltem.",
            )
        )
    elif island_count > 1:
        score -= 12
        checks.append(
            DfmCheckItem(
                id="islands",
                label=f"{island_count} Peças Soltas na Mesa",
                level="warn",
                detail="Existem partes separadas (ex.: letras ou pingo do 'i') que não estão unidas entre si.",
                recommendation="Ative uma Base (Contorno ou Placa) se quiser imprimir tudo em uma única peça conectada.",
            )
        )
    else:
        checks.append(
            DfmCheckItem(
                id="islands",
                label="Peça Única Conectada",
                level="pass",
                detail="Todos os elementos formam um único corpo sólido sem ilhas soltas.",
            )
        )

    # 3. Overhangs (> 45° and > 60°) & Bed Contact Area
    areas = np.asarray(mesh.area_faces, dtype=np.float64)
    normals = np.asarray(mesh.face_normals, dtype=np.float64)
    verts_z = mesh.vertices[:, 2]
    face_max_z = np.max(verts_z[mesh.faces], axis=1)
    face_min_z = np.min(verts_z[mesh.faces], axis=1)

    total_area = float(np.sum(areas)) if len(areas) > 0 else 1.0
    bed_contact_mask = (face_max_z <= 0.25) & (normals[:, 2] < -0.7)
    bed_contact_area = float(np.sum(areas[bed_contact_mask]))

    # Non-bed faces whose downward normal tilts past 45° / 60° from vertical
    # Note: horizontal downward face has normal.z = -1.0 (90° overhang); 45° overhang -> normal.z < -cos(45°) = -0.7071
    # 60° overhang from vertical means surface is 30° from horizontal -> normal.z < -cos(30°) = -0.8660
    above_bed = face_min_z > 0.20
    overhang_45_mask = above_bed & (normals[:, 2] < -math.cos(math.radians(45.0)))
    overhang_60_mask = above_bed & (normals[:, 2] < -math.cos(math.radians(30.0)))

    non_bed_area = max(1e-3, total_area - bed_contact_area)
    overhang_45_pct = round(100.0 * float(np.sum(areas[overhang_45_mask])) / non_bed_area, 1)
    overhang_60_pct = round(100.0 * float(np.sum(areas[overhang_60_mask])) / non_bed_area, 1)
    needs_supports = overhang_60_pct >= 2.0 or overhang_45_pct >= 9.0

    if overhang_60_pct >= 4.0:
        score -= 15
        checks.append(
            DfmCheckItem(
                id="overhangs",
                label=f"Overhangs Acentuados ({overhang_60_pct}% > 60°)",
                level="warn",
                detail=f"{overhang_45_pct}% da superfície excede 45° e {overhang_60_pct}% excede 60°.",
                recommendation="Ative Suportes em Árvore (Tree Supports) no Bambu Studio / OrcaSlicer.",
            )
        )
    elif needs_supports:
        score -= 6
        checks.append(
            DfmCheckItem(
                id="overhangs",
                label=f"Overhangs Moderados ({overhang_45_pct}% > 45°)",
                level="warn",
                detail="Algumas regiões inclinadas podem precisar de suportes leves ou resfriamento extra.",
                recommendation="Verifique a prévia de camadas; ative Tree Supports se houver pontes longas.",
            )
        )
    else:
        checks.append(
            DfmCheckItem(
                id="overhangs",
                label="Sem Overhangs Críticos (Sem Suportes)",
                level="pass",
                detail=f"Apenas {overhang_45_pct}% acima de 45° — imprime limpo sem precisar de suportes.",
            )
        )

    # 4. Thin Walls vs Nozzle Diameter
    thin_risk, thin_loss_pct = _analyze_thin_walls_2d(cross_sections, nozzle_mm=nozzle_mm)
    bounds = mesh.bounds
    dims = bounds[1] - bounds[0]
    min_dim = float(np.min(dims))

    if thin_risk or min_dim < nozzle_mm * 1.4:
        score -= 15
        checks.append(
            DfmCheckItem(
                id="thin_walls",
                label=f"Detalhes Finos para Bico {nozzle_mm:.1f} mm",
                level="warn",
                detail=(
                    f"Cerca de {thin_loss_pct}% dos traços têm largura menor que {(nozzle_mm * 1.3):.2f} mm."
                    if thin_risk
                    else f"Espessura mínima geral ({min_dim:.2f} mm) próxima ao limite do bico."
                ),
                recommendation=f"Aumente o tamanho da peça (mm), ative o gerador de paredes Arachne no fatiador ou use bico 0.2 mm.",
            )
        )
    else:
        checks.append(
            DfmCheckItem(
                id="thin_walls",
                label=f"Espessura Segura (Bico {nozzle_mm:.1f} mm)",
                level="pass",
                detail=f"Traços compatíveis com bico {nozzle_mm:.1f} mm (perda estimada {thin_loss_pct}%).",
            )
        )

    # 5. Bed Adhesion & Build Plate Fit
    height_z = float(dims[2])
    max_xy = float(max(dims[0], dims[1]))
    if max_xy > bed_max_mm:
        score -= 15
        checks.append(
            DfmCheckItem(
                id="bed_fit",
                label="Excede Mesa 256 × 256 mm",
                level="warn",
                detail=f"Dimensão XY máxima de {max_xy:.1f} mm ultrapassa uma mesa padrão de {bed_max_mm:.0f} mm.",
                recommendation="Reduza o tamanho alvo em mm ou divida a peça no fatiador.",
            )
        )

    adhesion_ratio = bed_contact_area / max(1.0, height_z)
    if bed_contact_area < 25.0 or (height_z > 40.0 and adhesion_ratio < 3.5):
        score -= 10
        checks.append(
            DfmCheckItem(
                id="adhesion",
                label=f"Baixo Contato com a Mesa ({bed_contact_area:.0f} mm²)",
                level="warn",
                detail="Área de apoio em Z = 0 é pequena em relação à altura da peça.",
                recommendation="Ative Brim (5–8 mm) no fatiador ou aumente o Pedestal/Base de Apoio.",
            )
        )
    else:
        checks.append(
            DfmCheckItem(
                id="adhesion",
                label=f"Boa Aderência na Mesa ({bed_contact_area:.0f} mm²)",
                level="pass",
                detail="Base firme em Z = 0 garante boa fixação na primeira camada.",
            )
        )

    score = max(0, min(100, int(score)))
    if any(c.level == "fail" for c in checks) or score < 60:
        status = "needs_fix"
    elif any(c.level == "warn" for c in checks) or score < 88:
        status = "caution"
    else:
        status = "ready"

    return DfmReport(
        score=score,
        status=status,
        nozzle_mm=nozzle_mm,
        island_count=island_count,
        floating_island_count=floating_count,
        overhang_45_pct=overhang_45_pct,
        overhang_60_pct=overhang_60_pct,
        needs_supports=needs_supports,
        bed_contact_area_mm2=round(bed_contact_area, 1),
        thin_wall_risk=thin_risk,
        thin_feature_loss_pct=thin_loss_pct,
        checks=checks,
    )
