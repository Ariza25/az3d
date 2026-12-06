export type MakerStudioMode = 'logo' | 'lithophane' | 'volumetric' | 'cozy_planter';

export type CozyPlanterTheme =
  | 'gamer'
  | 'cinema'
  | 'camera'
  | 'love'
  | 'coffee'
  | 'music'
  | 'fitness';
export type CozyPlanterExpression = 'happy' | 'wink' | 'sweet' | 'none';
export type CozyPlanterDetail = 'standard' | 'high' | 'ultra';

export interface CozyPlanterRequest {
  theme: CozyPlanterTheme;
  expression: CozyPlanterExpression;
  target_height_mm: number;
  wall_thickness_mm: number;
  floor_thickness_mm: number;
  drainage_hole_mm: number;
  detail_level: CozyPlanterDetail;
  color_hex: string;
  nozzle_mm: number;
}

export interface ProviderInfo {
  available: boolean;
  label: string;
  description: string;
}

export interface SystemCapabilities {
  gpu_name: string | null;
  gpu_vram_mb: number | null;
  torch_cuda_ready: boolean;
  rembg_available: boolean;
  providers: Record<string, ProviderInfo>;
}

export interface MakerHealthResponse {
  status: string;
  stl_output_dir: string;
  system: SystemCapabilities;
}

export interface ColorLayer {
  id: string;
  name: string;
  hex: string;
  area_pct: number;
  enabled: boolean;
  height_mm: number;
  is_background_guess: boolean;
}

export interface AnalyzeLogoResponse {
  image_id: string;
  filename: string;
  is_svg: boolean;
  width_px: number;
  height_px: number;
  aspect_ratio: number;
  layers: ColorLayer[];
  preview_svg_url: string;
  cleaned_image_url: string;
}

export type BasePlateShape = 'none' | 'outline' | 'rounded_rect' | 'rect' | 'circle';
export type ExtrusionMode =
  | 'relief'
  | 'flush_inlay'
  | 'stamp'
  | 'mirrored_stamp'
  | 'cookie_cutter';
export type DetailPreset = 'smooth' | 'balanced' | 'sharp';
export type KeychainPosition = 'top' | 'top_left' | 'top_right' | 'left' | 'right';

export interface BasePlateConfig {
  shape: BasePlateShape;
  thickness_mm: number;
  margin_mm: number;
  corner_radius_mm: number;
  color_hex: string;
}

export interface KeychainConfig {
  enabled: boolean;
  position: KeychainPosition;
  outer_diameter_mm: number;
  hole_diameter_mm: number;
}

export interface CookieCutterConfig {
  blade_height_mm: number;
  blade_thickness_mm: number;
  handle_width_mm: number;
  handle_height_mm: number;
  include_inner_stamp: boolean;
  inner_stamp_recess_mm: number;
}

export interface LogoGenerateRequest {
  image_id: string;
  target_width_mm: number;
  extrusion_mode: ExtrusionMode;
  inlay_depth_mm: number;
  bevel_mm: number;
  detail_preset: DetailPreset;
  remove_background: boolean;
  max_colors: number;
  nozzle_mm: number;
  layers: ColorLayer[];
  base_plate: BasePlateConfig;
  keychain: KeychainConfig;
  cookie_cutter: CookieCutterConfig;
}

export type LithophaneShape = 'flat' | 'curved' | 'cylinder';
export type LithophaneResolution = 'draft' | 'standard' | 'high';

export interface LithophaneGenerateRequest {
  image_id: string;
  shape: LithophaneShape;
  width_mm: number;
  min_thickness_mm: number;
  max_thickness_mm: number;
  frame_mm: number;
  curve_angle_deg: number;
  invert_luminance: boolean;
  auto_contrast: boolean;
  resolution: LithophaneResolution;
  nozzle_mm: number;
}

export interface DfmCheckItem {
  id: string;
  label: string;
  level: 'pass' | 'warn' | 'fail';
  detail: string;
  recommendation: string | null;
}

export interface DfmReport {
  score: number;
  status: 'ready' | 'caution' | 'needs_fix';
  nozzle_mm: number;
  island_count: number;
  floating_island_count: number;
  overhang_45_pct: number;
  overhang_60_pct: number;
  needs_supports: boolean;
  bed_contact_area_mm2: number;
  thin_wall_risk: boolean;
  thin_feature_loss_pct: number;
  checks: DfmCheckItem[];
}

export interface PartSummary {
  name: string;
  color_hex: string;
  triangles: number;
  volume_cm3: number;
}

export interface MeshStats {
  is_watertight: boolean;
  is_manifold: boolean;
  triangles: number;
  vertices: number;
  dimensions_mm: [number, number, number];
  volume_cm3: number;
  estimated_filament_g: number;
  part_count: number;
  warnings: string[];
  dfm: DfmReport | null;
}

export interface GenerateModelResponse {
  job_id: string;
  mode: MakerStudioMode;
  provider: string;
  stl_url: string;
  stl_filename: string;
  stl_local_path: string;
  threemf_url: string;
  glb_url: string;
  svg_url: string | null;
  stats: MeshStats;
  parts: PartSummary[];
}

export type VolumetricProvider =
  | 'auto'
  | 'sculpt_local'
  | 'hunyuan3d_local'
  | 'triposr_local'
  | 'tripo3d'
  | 'meshy';

export interface PlanterConfig {
  enabled: boolean;
  cavity_diameter_mm: number;
  wall_min_mm: number;
  floor_thickness_mm: number;
  drainage_hole_mm: number;
  rim_flatten_mm: number;
  rim_chamfer_mm: number;
}

export type VolumetricQualityPreset = 'turbo' | 'high' | 'ultra';

export interface VolumetricGenerateRequest {
  image_id?: string | null;
  prompt?: string | null;
  provider: VolumetricProvider;
  target_height_mm: number;
  depth_scale: number;
  double_sided: boolean;
  add_flat_base: boolean;
  base_pedestal_mm: number;
  remove_background: boolean;
  smoothing: number;
  quality_preset?: VolumetricQualityPreset;
  surface_polish?: number;
  nozzle_mm: number;
  planter?: PlanterConfig;
}

export interface VolumetricJobStatus {
  job_id: string;
  status: 'queued' | 'running' | 'completed' | 'failed';
  progress: number;
  message: string;
  provider: string;
  result: GenerateModelResponse | null;
  error: string | null;
}
