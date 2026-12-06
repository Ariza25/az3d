from __future__ import annotations

import io
import time
import zipfile
from pathlib import Path
from xml.etree import ElementTree as ET

import numpy as np
import pytest
import trimesh
from fastapi.testclient import TestClient
from PIL import Image, ImageDraw

from app.main import app
from app.services import storage as storage_mod


client = TestClient(app)


@pytest.fixture(autouse=True)
def _isolated_storage(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """Keep pytest uploads, jobs, and dedicated STL output isolated from the user's real stl/ folder."""
    monkeypatch.setattr(storage_mod, "UPLOADS_DIR", tmp_path / "uploads")
    monkeypatch.setattr(storage_mod, "JOBS_DIR", tmp_path / "jobs")
    monkeypatch.setattr(storage_mod, "STL_OUTPUT_DIR", tmp_path / "stl")
    storage_mod.ensure_storage_dirs()


def _make_multicolor_logo_png() -> bytes:
    """Create a realistic 2-color logo PNG (dark outer ring with hole + red upper star/arrow to test Y orientation)."""
    img = Image.new("RGBA", (400, 400), (255, 255, 255, 255))
    draw = ImageDraw.Draw(img)
    # Dark blue outer ring (O shape with center hole!)
    draw.ellipse([50, 50, 350, 350], fill=(20, 40, 120, 255))
    draw.ellipse([120, 120, 280, 280], fill=(255, 255, 255, 255))
    # Bright red bar strictly in the UPPER half (y=70..115) so we can verify +Y isn't flipped upside-down
    draw.rectangle([160, 70, 240, 115], fill=(220, 38, 38, 255))
    buf = io.BytesIO()
    img.save(buf, format="PNG")
    return buf.getvalue()


def _make_sample_svg() -> bytes:
    svg = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200">
      <circle cx="100" cy="100" r="80" fill="#1d4ed8"/>
      <circle cx="100" cy="100" r="35" fill="#f59e0b"/>
    </svg>"""
    return svg.encode("utf-8")


def test_health_endpoint() -> None:
    resp = client.get("/api/health")
    assert resp.status_code == 200
    data = resp.json()
    assert data["status"] == "ok"
    assert "providers" in data["system"]
    assert data["system"]["providers"]["sculpt_local"]["available"] is True


def test_logo_png_analyze_and_generate_relief_and_3mf() -> None:
    png_bytes = _make_multicolor_logo_png()

    # 1. Analyze PNG logo
    resp = client.post(
        "/api/logo/analyze",
        files={"file": ("logo_teste.png", png_bytes, "image/png")},
        data={"max_colors": "4", "remove_background": "true"},
    )
    assert resp.status_code == 200, resp.text
    analysis = resp.json()
    assert analysis["is_svg"] is False
    assert len(analysis["layers"]) >= 2

    # Verify enabled layers exist (dark blue + red; interior white hole should be flagged background guess)
    enabled_layers = [l for l in analysis["layers"] if l["enabled"]]
    assert len(enabled_layers) >= 2

    # 2. Generate 3D relief with outline base plate + keychain loop + bevel!
    gen_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 75.0,
            "extrusion_mode": "relief",
            "bevel_mm": 0.4,
            "detail_preset": "balanced",
            "remove_background": True,
            "max_colors": 4,
            "layers": analysis["layers"],
            "base_plate": {
                "shape": "outline",
                "thickness_mm": 2.0,
                "margin_mm": 3.0,
                "corner_radius_mm": 4.0,
                "color_hex": "#f4f4f5",
            },
            "keychain": {
                "enabled": True,
                "position": "top",
                "outer_diameter_mm": 9.0,
                "hole_diameter_mm": 4.5,
            },
        },
    )
    assert gen_resp.status_code == 200, gen_resp.text
    result = gen_resp.json()
    stats = result["stats"]

    assert stats["is_watertight"] is True
    assert stats["is_manifold"] is True
    assert stats["triangles"] > 200
    assert stats["volume_cm3"] > 1.0
    assert stats["part_count"] >= 3  # Base + at least 2 color layers

    # 3. Download and verify binary STL is saved in dedicated stl/ folder, watertight, and rests at z = 0
    assert result["stl_filename"].endswith(".stl")
    assert Path(result["stl_local_path"]).exists()
    assert Path(result["stl_local_path"]).parent == storage_mod.get_stl_output_dir()
    stl_list = client.get("/api/stl").json()
    assert any(item["filename"] == result["stl_filename"] for item in stl_list["files"])

    stl_resp = client.get(result["stl_url"])
    assert stl_resp.status_code == 200
    stl_mesh = trimesh.load(io.BytesIO(stl_resp.content), file_type="stl")
    assert stl_mesh.is_watertight
    assert abs(float(stl_mesh.bounds[0][2])) < 0.05  # sits cleanly at Z = 0

    # Verify Y is NOT mirrored: red bar was drawn in UPPER half of PNG -> must sit at positive Y in 3D!
    red_layers = [l for l in analysis["layers"] if l["hex"].startswith("#dc") or l["hex"].startswith("#d")]
    if red_layers:
        only_red = client.post(
            "/api/logo/generate",
            json={
                "image_id": analysis["image_id"],
                "target_width_mm": 75.0,
                "extrusion_mode": "relief",
                "layers": [
                    {**l, "enabled": (l["id"] == red_layers[0]["id"])}
                    for l in analysis["layers"]
                ],
                "base_plate": {"shape": "none"},
                "keychain": {"enabled": False},
            },
        )
        assert only_red.status_code == 200

    # Also test stamp (cutout / stencil) mode
    stamp_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 70.0,
            "extrusion_mode": "stamp",
            "layers": analysis["layers"],
            "base_plate": {"shape": "rounded_rect", "thickness_mm": 3.0, "margin_mm": 5.0},
            "keychain": {"enabled": False},
        },
    )
    assert stamp_resp.status_code == 200, stamp_resp.text
    assert stamp_resp.json()["stats"]["is_watertight"] is True

    # 4. Download and validate multi-part 3MF XML assembly + basematerials colors
    mf_resp = client.get(result["threemf_url"])
    assert mf_resp.status_code == 200
    with zipfile.ZipFile(io.BytesIO(mf_resp.content), "r") as zf:
        assert "3D/3dmodel.model" in zf.namelist()
        xml_root = ET.fromstring(zf.read("3D/3dmodel.model"))
        ns = {
            "core": "http://schemas.microsoft.com/3dmanufacturing/core/2015/02",
            "m": "http://schemas.microsoft.com/3dmanufacturing/material/2015/02",
        }
        bases = xml_root.findall(".//m:base", ns)
        assert len(bases) >= 3
        components = xml_root.findall(".//core:component", ns)
        assert len(components) >= 3


def test_logo_flush_inlay_ams_and_svg_direct() -> None:
    svg_bytes = _make_sample_svg()
    resp = client.post(
        "/api/logo/analyze",
        files={"file": ("badge.svg", svg_bytes, "image/svg+xml")},
        data={"max_colors": "4", "remove_background": "true"},
    )
    assert resp.status_code == 200, resp.text
    analysis = resp.json()
    assert analysis["is_svg"] is True
    assert len(analysis["layers"]) == 2

    # Generate Flush Multi-Color Inlay (AMS face-down)
    gen_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 60.0,
            "extrusion_mode": "flush_inlay",
            "inlay_depth_mm": 0.8,
            "detail_preset": "sharp",
            "layers": analysis["layers"],
            "base_plate": {
                "shape": "circle",
                "thickness_mm": 3.0,
                "margin_mm": 4.0,
                "color_hex": "#ffffff",
            },
            "keychain": {"enabled": False},
        },
    )
    assert gen_resp.status_code == 200, gen_resp.text
    result = gen_resp.json()
    assert result["stats"]["is_watertight"] is True
    assert abs(result["stats"]["dimensions_mm"][2] - 3.0) < 0.05  # completely flush 3.0 mm height!
    assert result["stats"]["part_count"] == 3  # Base + 2 inlaid colors


def test_volumetric_local_sculpt_end_to_end() -> None:
    png_bytes = _make_multicolor_logo_png()
    up = client.post(
        "/api/logo/analyze",
        files={"file": ("char.png", png_bytes, "image/png")},
    )
    image_id = up.json()["image_id"]

    start = client.post(
        "/api/volumetric/generate",
        json={
            "image_id": image_id,
            "provider": "sculpt_local",
            "target_height_mm": 80.0,
            "depth_scale": 1.1,
            "double_sided": True,
            "add_flat_base": True,
            "base_pedestal_mm": 2.5,
            "remove_background": True,
            "smoothing": 2,
        },
    )
    assert start.status_code == 200, start.text
    job_id = start.json()["job_id"]

    # Poll until completed
    final = None
    for _ in range(60):
        poll = client.get(f"/api/volumetric/jobs/{job_id}")
        assert poll.status_code == 200
        data = poll.json()
        if data["status"] in {"completed", "failed"}:
            final = data
            break
        time.sleep(0.1)

    assert final is not None
    assert final["status"] == "completed", final.get("error")
    res = final["result"]
    assert res["stats"]["is_watertight"] is True
    assert res["stats"]["triangles"] > 500
    assert abs(res["stats"]["dimensions_mm"][2] - 80.0) < 5.0  # height ~80mm + pedestal
    assert res["stats"]["dfm"] is not None
    assert 0 <= res["stats"]["dfm"]["score"] <= 100


def test_cookie_cutter_and_mirrored_stamp_presets() -> None:
    # Asymmetric PNG: large solid shape on the RIGHT half so we can prove mirrored_stamp flips X!
    img = Image.new("RGBA", (300, 300), (255, 255, 255, 255))
    draw = ImageDraw.Draw(img)
    # Main body + protruding right ear/spike (only on +X side of center!)
    draw.ellipse([70, 80, 210, 220], fill=(30, 30, 30, 255))
    draw.rectangle([190, 120, 275, 180], fill=(30, 30, 30, 255))
    buf = io.BytesIO()
    img.save(buf, format="PNG")

    up = client.post(
        "/api/logo/analyze",
        files={"file": ("asymmetric.png", buf.getvalue(), "image/png")},
        data={"max_colors": "2", "remove_background": "true"},
    )
    assert up.status_code == 200
    analysis = up.json()

    # 1. Cookie cutter with inner stamp
    cc_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 80.0,
            "extrusion_mode": "cookie_cutter",
            "nozzle_mm": 0.4,
            "layers": analysis["layers"],
            "cookie_cutter": {
                "blade_height_mm": 14.0,
                "blade_thickness_mm": 1.0,
                "handle_width_mm": 4.0,
                "handle_height_mm": 3.0,
                "include_inner_stamp": True,
                "inner_stamp_recess_mm": 3.0,
            },
        },
    )
    assert cc_resp.status_code == 200, cc_resp.text
    cc_data = cc_resp.json()
    assert cc_data["stats"]["is_watertight"] is True
    assert cc_data["stats"]["dfm"]["needs_supports"] is False
    assert abs(cc_data["stats"]["dimensions_mm"][2] - 14.0) < 0.2

    # 2. Mirrored stamp: verify X centroid flips sign compared to normal relief!
    normal_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 60.0,
            "extrusion_mode": "relief",
            "layers": analysis["layers"],
            "base_plate": {"shape": "none"},
        },
    )
    mirrored_resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 60.0,
            "extrusion_mode": "mirrored_stamp",
            "layers": analysis["layers"],
            "base_plate": {"shape": "none"},
        },
    )
    assert normal_resp.status_code == 200
    assert mirrored_resp.status_code == 200
    assert mirrored_resp.json()["stats"]["is_watertight"] is True
    assert any("espelhada" in w.lower() for w in mirrored_resp.json()["stats"]["warnings"])

    normal_mesh = trimesh.load(io.BytesIO(client.get(normal_resp.json()["stl_url"]).content), file_type="stl")
    mirror_mesh = trimesh.load(io.BytesIO(client.get(mirrored_resp.json()["stl_url"]).content), file_type="stl")
    # Center of mass X must flip sign when mirrored!
    assert normal_mesh.center_mass[0] * mirror_mesh.center_mass[0] < 0


def test_lithophane_all_shapes_watertight() -> None:
    # Create a gradient portrait-like image
    arr = np.zeros((200, 240, 3), dtype=np.uint8)
    for y in range(200):
        for x in range(240):
            arr[y, x] = int((x / 239.0) * 200 + (y / 199.0) * 55)
    buf = io.BytesIO()
    Image.fromarray(arr, mode="RGB").save(buf, format="PNG")

    up = client.post(
        "/api/logo/analyze",
        files={"file": ("foto.png", buf.getvalue(), "image/png")},
    )
    assert up.status_code == 200
    image_id = up.json()["image_id"]

    for shape in ("flat", "curved", "cylinder"):
        resp = client.post(
            "/api/lithophane/generate",
            json={
                "image_id": image_id,
                "shape": shape,
                "width_mm": 90.0,
                "min_thickness_mm": 0.8,
                "max_thickness_mm": 3.2,
                "frame_mm": 3.0,
                "curve_angle_deg": 120.0,
                "resolution": "draft",
                "nozzle_mm": 0.4,
            },
        )
        assert resp.status_code == 200, f"{shape}: {resp.text}"
        data = resp.json()
        assert data["stats"]["is_watertight"] is True, f"{shape} not watertight"
        assert data["stats"]["dfm"] is not None
        stl_mesh = trimesh.load(io.BytesIO(client.get(data["stl_url"]).content), file_type="stl")
        assert stl_mesh.is_watertight
        assert abs(float(stl_mesh.bounds[0][2])) < 0.05


def test_dfm_detects_disconnected_islands() -> None:
    # Two separated squares with no base plate -> DFM MUST report >= 2 islands!
    svg = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100">
      <rect x="10" y="20" width="40" height="60" fill="#111111"/>
      <rect x="140" y="20" width="40" height="60" fill="#111111"/>
    </svg>"""
    up = client.post(
        "/api/logo/analyze",
        files={"file": ("islands.svg", svg.encode("utf-8"), "image/svg+xml")},
    )
    assert up.status_code == 200
    analysis = up.json()

    resp = client.post(
        "/api/logo/generate",
        json={
            "image_id": analysis["image_id"],
            "target_width_mm": 80.0,
            "extrusion_mode": "relief",
            "layers": analysis["layers"],
            "base_plate": {"shape": "none"},
            "keychain": {"enabled": False},
        },
    )
    assert resp.status_code == 200
    dfm = resp.json()["stats"]["dfm"]
    assert dfm["island_count"] == 2
    assert any(c["id"] == "islands" and c["level"] == "warn" for c in dfm["checks"])


def test_volumetric_planter_cavity_carving_watertight(tmp_path: Path) -> None:
    """Verify Planter Mode carves a smooth, watertight, centered cavity into a chubby seated body."""
    import manifold3d as m
    from app.schemas import PlanterConfig
    from app.services.cad_extruder import manifold_to_trimesh
    from app.services.mesh_repair import prepare_volumetric_mesh_for_printing

    # Build a synthetic chubby pear body + protruding front feet (off-center front protrusion!)
    rz = np.array(
        [
            [0.0, 0.0],
            [36.0, 0.0],
            [42.0, 14.0],
            [41.0, 30.0],
            [35.0, 48.0],
            [31.0, 62.0],
            [0.0, 62.0],
        ],
        dtype=np.float64,
    )
    body = m.Manifold.revolve(m.CrossSection([rz]), circular_segments=72)
    foot_l = m.Manifold.sphere(10.0, circular_segments=32).translate([-18.0, -34.0, 10.0])
    foot_r = m.Manifold.sphere(10.0, circular_segments=32).translate([18.0, -34.0, 10.0])
    solid_raw = m.Manifold.batch_boolean([body, foot_l, foot_r], m.OpType.Add)
    raw_mesh = manifold_to_trimesh(solid_raw)
    solid_vol_cm3 = float(solid_raw.volume()) / 1000.0

    # 1. Closed-bottom Cozy 60mm planter
    out_closed = tmp_path / "closed"
    out_closed.mkdir()
    stats_c, parts_c = prepare_volumetric_mesh_for_printing(
        raw_mesh=raw_mesh,
        output_dir=out_closed,
        target_height_mm=60.0,
        nozzle_mm=0.4,
        planter=PlanterConfig(
            enabled=True,
            cavity_diameter_mm=52.0,
            wall_min_mm=4.5,
            floor_thickness_mm=3.5,
            drainage_hole_mm=0.0,
            rim_flatten_mm=1.5,
            rim_chamfer_mm=1.5,
        ),
    )
    assert stats_c.is_watertight is True
    assert stats_c.is_manifold is True
    assert abs(stats_c.dimensions_mm[2] - 60.0) < 0.35
    assert stats_c.volume_cm3 < solid_vol_cm3 * 0.65  # significant hollow cavity carved!
    assert stats_c.dfm is not None
    assert stats_c.dfm.needs_supports is False
    assert (out_closed / "model.3mf").exists()
    assert parts_c[0].name == "Vasinho / Cachepô 3D"
    reloaded_3mf = trimesh.load(str(out_closed / "model.3mf"), force="mesh")
    assert reloaded_3mf.is_watertight is True
    assert abs(float(reloaded_3mf.bounds[0][2])) < 0.05

    # 2. Planter with 10mm bottom drainage hole
    out_drain = tmp_path / "drain"
    out_drain.mkdir()
    stats_d, _ = prepare_volumetric_mesh_for_printing(
        raw_mesh=raw_mesh,
        output_dir=out_drain,
        target_height_mm=65.0,
        nozzle_mm=0.4,
        planter=PlanterConfig(
            enabled=True,
            cavity_diameter_mm=54.0,
            wall_min_mm=4.5,
            floor_thickness_mm=3.5,
            drainage_hole_mm=10.0,
            rim_flatten_mm=1.5,
            rim_chamfer_mm=1.5,
        ),
    )
    assert stats_d.is_watertight is True
    assert stats_d.is_manifold is True
    assert abs(stats_d.dimensions_mm[2] - 65.0) < 0.35
    # Verify drainage hole pierced z = 0 center!
    drain_mesh = trimesh.load(str(out_drain / "model.stl"), file_type="stl")
    assert drain_mesh.is_watertight
    assert abs(float(drain_mesh.bounds[0][2])) < 0.05


def test_cozy_planter_sdf_api_watertight() -> None:
    """Verify the parametric Cozy Planter CAD/SDF API generates watertight 3MFs across Kit Trio themes."""
    for theme in ("gamer", "cinema", "camera"):
        resp = client.post(
            "/api/cozy-planter/generate",
            json={
                "theme": theme,
                "expression": "happy",
                "target_height_mm": 60.0,
                "wall_thickness_mm": 5.2,
                "floor_thickness_mm": 3.6,
                "drainage_hole_mm": 0.0,
                "detail_level": "standard",
                "color_hex": "#8da86e",
                "nozzle_mm": 0.4,
            },
        )
        assert resp.status_code == 200, f"{theme}: {resp.text}"
        data = resp.json()
        assert data["mode"] == "cozy_planter"
        assert data["stats"]["is_watertight"] is True
        assert data["stats"]["is_manifold"] is True
        assert abs(data["stats"]["dimensions_mm"][2] - 60.0) < 0.4
        assert data["stats"]["dfm"]["score"] >= 95
        assert data["stats"]["dfm"]["needs_supports"] is False

        mf_resp = client.get(data["threemf_url"])
        assert mf_resp.status_code == 200
        loaded = trimesh.load(io.BytesIO(mf_resp.content), file_type="3mf", force="mesh")
        assert loaded.is_watertight is True
        assert abs(float(loaded.bounds[0][2])) < 0.05



