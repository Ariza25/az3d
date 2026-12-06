from __future__ import annotations

from typing import Literal
from pydantic import BaseModel, Field


class ColorLayer(BaseModel):
    id: str
    name: str
    hex: str = Field(pattern=r"^#[0-9a-fA-F]{6}$")
    area_pct: float = Field(ge=0.0, le=100.0)
    enabled: bool = True
    height_mm: float = Field(default=2.0, ge=0.2, le=50.0)
    is_background_guess: bool = False


class AnalyzeLogoResponse(BaseModel):
    image_id: str
    filename: str
    is_svg: bool
    width_px: int
    height_px: int
    aspect_ratio: float
    layers: list[ColorLayer]
    preview_svg_url: str
    cleaned_image_url: str


class BasePlateConfig(BaseModel):
    shape: Literal["none", "outline", "rounded_rect", "rect", "circle"] = "outline"
    thickness_mm: float = Field(default=2.0, ge=0.4, le=30.0)
    margin_mm: float = Field(default=3.0, ge=0.0, le=30.0)
    corner_radius_mm: float = Field(default=4.0, ge=0.0, le=40.0)
    color_hex: str = Field(default="#f4f4f5", pattern=r"^#[0-9a-fA-F]{6}$")


class KeychainConfig(BaseModel):
    enabled: bool = False
    position: Literal["top", "top_left", "top_right", "left", "right"] = "top"
    outer_diameter_mm: float = Field(default=9.0, ge=4.0, le=25.0)
    hole_diameter_mm: float = Field(default=4.5, ge=1.5, le=18.0)


class CookieCutterConfig(BaseModel):
    blade_height_mm: float = Field(default=14.0, ge=6.0, le=30.0)
    blade_thickness_mm: float = Field(default=0.9, ge=0.6, le=2.4)
    handle_width_mm: float = Field(default=4.0, ge=1.5, le=10.0)
    handle_height_mm: float = Field(default=3.0, ge=1.2, le=6.0)
    include_inner_stamp: bool = False
    inner_stamp_recess_mm: float = Field(default=3.0, ge=1.0, le=8.0)


class LogoGenerateRequest(BaseModel):
    image_id: str
    target_width_mm: float = Field(default=80.0, ge=10.0, le=300.0)
    extrusion_mode: Literal["relief", "flush_inlay", "stamp", "mirrored_stamp", "cookie_cutter"] = "relief"
    inlay_depth_mm: float = Field(default=0.8, ge=0.4, le=5.0)
    bevel_mm: float = Field(default=0.0, ge=0.0, le=2.0)
    detail_preset: Literal["smooth", "balanced", "sharp"] = "balanced"
    remove_background: bool = True
    max_colors: int = Field(default=4, ge=1, le=8)
    nozzle_mm: float = Field(default=0.4, ge=0.2, le=1.0)
    layers: list[ColorLayer] = Field(default_factory=list)
    base_plate: BasePlateConfig = Field(default_factory=BasePlateConfig)
    keychain: KeychainConfig = Field(default_factory=KeychainConfig)
    cookie_cutter: CookieCutterConfig = Field(default_factory=CookieCutterConfig)


class LithophaneGenerateRequest(BaseModel):
    image_id: str
    shape: Literal["flat", "curved", "cylinder"] = "curved"
    width_mm: float = Field(default=100.0, ge=30.0, le=240.0)
    min_thickness_mm: float = Field(default=0.8, ge=0.4, le=2.5)
    max_thickness_mm: float = Field(default=3.2, ge=1.4, le=8.0)
    frame_mm: float = Field(default=3.0, ge=0.0, le=15.0)
    curve_angle_deg: float = Field(default=120.0, ge=45.0, le=220.0)
    invert_luminance: bool = False
    auto_contrast: bool = True
    resolution: Literal["draft", "standard", "high"] = "standard"
    nozzle_mm: float = Field(default=0.4, ge=0.2, le=1.0)


class DfmCheckItem(BaseModel):
    id: str
    label: str
    level: Literal["pass", "warn", "fail"]
    detail: str
    recommendation: str | None = None


class DfmReport(BaseModel):
    score: int = Field(ge=0, le=100)
    status: Literal["ready", "caution", "needs_fix"]
    nozzle_mm: float
    island_count: int
    floating_island_count: int
    overhang_45_pct: float
    overhang_60_pct: float
    needs_supports: bool
    bed_contact_area_mm2: float
    thin_wall_risk: bool
    thin_feature_loss_pct: float
    checks: list[DfmCheckItem] = Field(default_factory=list)


class PartSummary(BaseModel):
    name: str
    color_hex: str
    triangles: int
    volume_cm3: float


class MeshStats(BaseModel):
    is_watertight: bool
    is_manifold: bool
    triangles: int
    vertices: int
    dimensions_mm: tuple[float, float, float]
    volume_cm3: float
    estimated_filament_g: float
    part_count: int
    warnings: list[str] = Field(default_factory=list)
    dfm: DfmReport | None = None


class CozyPlanterRequest(BaseModel):
    theme: Literal["gamer", "cinema", "camera", "love", "coffee", "fitness", "music"] = "gamer"
    expression: Literal["happy", "wink", "sweet", "none"] = "happy"
    target_height_mm: float = Field(default=60.0, ge=35.0, le=180.0)
    wall_thickness_mm: float = Field(default=5.2, ge=2.8, le=12.0)
    floor_thickness_mm: float = Field(default=3.6, ge=2.0, le=10.0)
    drainage_hole_mm: float = Field(default=0.0, ge=0.0, le=24.0)
    detail_level: Literal["standard", "high", "ultra"] = "ultra"
    color_hex: str = Field(default="#8da86e", pattern=r"^#[0-9a-fA-F]{6}$")
    nozzle_mm: float = Field(default=0.4, ge=0.2, le=1.0)


class GenerateModelResponse(BaseModel):
    job_id: str
    mode: Literal["logo", "lithophane", "volumetric", "cozy_planter"]
    provider: str
    stl_url: str
    stl_filename: str = "model.stl"
    stl_local_path: str = ""
    threemf_url: str
    glb_url: str
    svg_url: str | None = None
    stats: MeshStats
    parts: list[PartSummary] = Field(default_factory=list)


class PlanterConfig(BaseModel):
    enabled: bool = False
    cavity_diameter_mm: float = Field(default=56.0, ge=15.0, le=200.0)
    wall_min_mm: float = Field(default=4.5, ge=1.6, le=20.0)
    floor_thickness_mm: float = Field(default=3.5, ge=1.6, le=20.0)
    drainage_hole_mm: float = Field(default=0.0, ge=0.0, le=30.0)
    rim_flatten_mm: float = Field(default=1.5, ge=0.0, le=12.0)
    rim_chamfer_mm: float = Field(default=1.5, ge=0.0, le=6.0)


class VolumetricGenerateRequest(BaseModel):
    image_id: str | None = None
    prompt: str | None = None
    provider: Literal[
        "auto",
        "sculpt_local",
        "hunyuan3d_local",
        "triposr_local",
        "tripo3d",
        "meshy",
    ] = "auto"
    target_height_mm: float = Field(default=100.0, ge=15.0, le=300.0)
    depth_scale: float = Field(default=1.0, ge=0.3, le=2.5)
    double_sided: bool = True
    add_flat_base: bool = True
    base_pedestal_mm: float = Field(default=2.5, ge=0.0, le=15.0)
    remove_background: bool = True
    smoothing: int = Field(default=2, ge=0, le=6)
    quality_preset: Literal["turbo", "high", "ultra"] = "turbo"
    surface_polish: int = Field(default=2, ge=0, le=5)
    nozzle_mm: float = Field(default=0.4, ge=0.2, le=1.0)
    planter: PlanterConfig = Field(default_factory=PlanterConfig)


class VolumetricJobStatus(BaseModel):
    job_id: str
    status: Literal["queued", "running", "completed", "failed"]
    progress: int = Field(ge=0, le=100)
    message: str
    provider: str
    result: GenerateModelResponse | None = None
    error: str | None = None


class SettingsUpdateRequest(BaseModel):
    tripo_api_key: str | None = None
    meshy_api_key: str | None = None
    hunyuan3d_repo_path: str | None = None
    persist_to_env: bool = False
