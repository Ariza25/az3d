import type {
  AnalyzeLogoResponse,
  CozyPlanterRequest,
  GenerateModelResponse,
  LithophaneGenerateRequest,
  LogoGenerateRequest,
  MakerHealthResponse,
  SystemCapabilities,
  VolumetricGenerateRequest,
  VolumetricJobStatus,
} from '../../types/makerStudio';

export const DEFAULT_MAKER_ENGINE_URL =
  import.meta.env.VITE_MAKER_ENGINE_URL?.trim() || 'http://127.0.0.1:8000';

export const MAKER_ENGINE_URL_STORAGE_KEY = 'az3d_maker_engine_url';

export function getSavedMakerEngineUrl(): string {
  try {
    const saved = localStorage.getItem(MAKER_ENGINE_URL_STORAGE_KEY)?.trim();
    if (saved) return normalizeBaseUrl(saved);
  } catch {
    // ignore storage access issues
  }
  return normalizeBaseUrl(DEFAULT_MAKER_ENGINE_URL);
}

export function saveMakerEngineUrl(url: string): string {
  const normalized = normalizeBaseUrl(url || DEFAULT_MAKER_ENGINE_URL);
  try {
    localStorage.setItem(MAKER_ENGINE_URL_STORAGE_KEY, normalized);
  } catch {
    // ignore
  }
  return normalized;
}

export function normalizeBaseUrl(url: string): string {
  return url.trim().replace(/\/+$/, '') || 'http://127.0.0.1:8000';
}

export function resolveMakerUrl(baseUrl: string, path: string): string {
  if (!path) return '';
  if (/^https?:\/\//i.test(path)) return path;
  const cleanBase = normalizeBaseUrl(baseUrl);
  const cleanPath = path.startsWith('/') ? path : `/${path}`;
  return `${cleanBase}${cleanPath}`;
}

async function parseError(res: Response): Promise<string> {
  try {
    const body = await res.json();
    if (typeof body?.detail === 'string') return body.detail;
    if (Array.isArray(body?.detail)) {
      return body.detail
        .map((d: { msg?: string }) => d.msg)
        .filter(Boolean)
        .join('; ');
    }
  } catch {
    // ignore JSON error
  }
  return `Erro HTTP ${res.status} ao comunicar com o Maker Engine.`;
}

export async function fetchMakerHealth(baseUrl: string): Promise<MakerHealthResponse> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/health'), {
    signal: AbortSignal.timeout(4000),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as MakerHealthResponse;
}

export async function updateMakerSettings(
  baseUrl: string,
  payload: {
    tripo_api_key?: string;
    meshy_api_key?: string;
    hunyuan3d_repo_path?: string;
    persist_to_env: boolean;
  }
): Promise<SystemCapabilities> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/settings'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await parseError(res));
  const data = await res.json();
  return data.system as SystemCapabilities;
}

export async function analyzeMakerImage(
  baseUrl: string,
  params: {
    file?: File;
    imageId?: string;
    maxColors: number;
    removeBackground: boolean;
  }
): Promise<AnalyzeLogoResponse> {
  const form = new FormData();
  if (params.file) {
    form.append('file', params.file);
  } else if (params.imageId) {
    form.append('image_id', params.imageId);
  }
  form.append('max_colors', String(params.maxColors));
  form.append('remove_background', String(params.removeBackground));

  const res = await fetch(resolveMakerUrl(baseUrl, '/api/logo/analyze'), {
    method: 'POST',
    body: form,
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as AnalyzeLogoResponse;
}

export async function generateMakerLogo3D(
  baseUrl: string,
  req: LogoGenerateRequest
): Promise<GenerateModelResponse> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/logo/generate'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as GenerateModelResponse;
}

export async function generateMakerLithophane3D(
  baseUrl: string,
  req: LithophaneGenerateRequest
): Promise<GenerateModelResponse> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/lithophane/generate'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as GenerateModelResponse;
}

export async function generateMakerCozyPlanter3D(
  baseUrl: string,
  req: CozyPlanterRequest
): Promise<GenerateModelResponse> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/cozy-planter/generate'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as GenerateModelResponse;
}

export async function startMakerVolumetric3D(
  baseUrl: string,
  req: VolumetricGenerateRequest
): Promise<VolumetricJobStatus> {
  const res = await fetch(resolveMakerUrl(baseUrl, '/api/volumetric/generate'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as VolumetricJobStatus;
}

export async function pollMakerVolumetricJob(
  baseUrl: string,
  jobId: string
): Promise<VolumetricJobStatus> {
  const res = await fetch(
    resolveMakerUrl(baseUrl, `/api/volumetric/jobs/${encodeURIComponent(jobId)}`)
  );
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as VolumetricJobStatus;
}
