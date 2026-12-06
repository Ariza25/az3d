import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';
import {
  CheckCircle2,
  AlertTriangle,
  Grid3X3,
  Eye,
  RotateCcw,
  Box,
} from 'lucide-react';
import type { GenerateModelResponse } from '../../../../types/makerStudio';
import { resolveMakerUrl } from '../../../../services/api/makerStudio';

interface Viewport3DProps {
  engineUrl: string;
  model: GenerateModelResponse | null;
  isLoading: boolean;
  resolvedDark: boolean;
}

type CameraPreset = 'iso' | 'top' | 'front';

export function Viewport3D({ engineUrl, model, isLoading, resolvedDark }: Viewport3DProps) {
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const sceneRef = useRef<THREE.Scene | null>(null);
  const cameraRef = useRef<THREE.PerspectiveCamera | null>(null);
  const controlsRef = useRef<OrbitControls | null>(null);
  const modelGroupRef = useRef<THREE.Group | null>(null);
  const gridGroupRef = useRef<THREE.Group | null>(null);
  const boundsRadiusRef = useRef<number>(60);
  const boundsCenterRef = useRef<THREE.Vector3>(new THREE.Vector3(0, 10, 0));

  const [wireframe, setWireframe] = useState(false);
  const [showBed, setShowBed] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const applyCameraPreset = (preset: CameraPreset) => {
    const cam = cameraRef.current;
    const ctrl = controlsRef.current;
    if (!cam || !ctrl) return;
    const r = Math.max(35, boundsRadiusRef.current);
    const c = boundsCenterRef.current;
    ctrl.target.copy(c);

    if (preset === 'top') {
      cam.position.set(c.x, c.y + r * 2.4, c.z + 0.01);
    } else if (preset === 'front') {
      cam.position.set(c.x, c.y + r * 0.35, c.z + r * 2.4);
    } else {
      cam.position.set(c.x + r * 1.45, c.y + r * 1.35, c.z + r * 1.75);
    }
    ctrl.update();
  };

  // Initialize Three.js studio scene once
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const scene = new THREE.Scene();
    sceneRef.current = scene;

    const camera = new THREE.PerspectiveCamera(
      40,
      el.clientWidth / Math.max(1, el.clientHeight),
      0.5,
      2500
    );
    camera.position.set(110, 95, 130);
    cameraRef.current = camera;

    const renderer = new THREE.WebGLRenderer({
      antialias: true,
      powerPreference: 'high-performance',
    });
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
    renderer.setSize(el.clientWidth || 500, el.clientHeight || 480);
    renderer.shadowMap.enabled = true;
    renderer.shadowMap.type = THREE.PCFSoftShadowMap;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;
    el.appendChild(renderer.domElement);

    const controls = new OrbitControls(camera, renderer.domElement);
    controls.enableDamping = true;
    controls.dampingFactor = 0.07;
    controls.maxPolarAngle = Math.PI * 0.495;
    controls.minDistance = 12;
    controls.maxDistance = 900;
    controlsRef.current = controls;

    // 3-point studio lighting
    const hemi = new THREE.HemisphereLight(0xf8fafc, 0x334155, 1.05);
    scene.add(hemi);

    const keyLight = new THREE.DirectionalLight(0xffffff, 1.45);
    keyLight.position.set(140, 220, 140);
    keyLight.castShadow = true;
    keyLight.shadow.mapSize.set(2048, 2048);
    keyLight.shadow.camera.near = 10;
    keyLight.shadow.camera.far = 650;
    const d = 160;
    keyLight.shadow.camera.left = -d;
    keyLight.shadow.camera.right = d;
    keyLight.shadow.camera.top = d;
    keyLight.shadow.camera.bottom = -d;
    keyLight.shadow.bias = -0.0005;
    scene.add(keyLight);

    const fillLight = new THREE.DirectionalLight(0xbae6fd, 0.55);
    fillLight.position.set(-140, 90, -100);
    scene.add(fillLight);

    // 256 x 256 mm build plate (Bambu Lab / OrcaSlicer reference bed)
    const gridGroup = new THREE.Group();
    const bedSize = 256;
    const bedGeo = new THREE.PlaneGeometry(bedSize, bedSize);
    const bedMat = new THREE.MeshStandardMaterial({
      color: 0x162032,
      roughness: 0.88,
      metalness: 0.08,
    });
    const bedMesh = new THREE.Mesh(bedGeo, bedMat);
    bedMesh.rotation.x = -Math.PI / 2;
    bedMesh.position.y = -0.05;
    bedMesh.receiveShadow = true;
    bedMesh.name = 'print_bed_plate';
    gridGroup.add(bedMesh);

    const gridHelper = new THREE.GridHelper(bedSize, 26, 0x38bdf8, 0x263449);
    gridHelper.position.y = 0.0;
    gridGroup.add(gridHelper);

    const borderGeo = new THREE.EdgesGeometry(new THREE.BoxGeometry(bedSize, 0.2, bedSize));
    const borderMat = new THREE.LineBasicMaterial({
      color: 0x38bdf8,
      transparent: true,
      opacity: 0.45,
    });
    const border = new THREE.LineSegments(borderGeo, borderMat);
    border.position.y = 0.05;
    gridGroup.add(border);

    scene.add(gridGroup);
    gridGroupRef.current = gridGroup;

    const modelGroup = new THREE.Group();
    scene.add(modelGroup);
    modelGroupRef.current = modelGroup;

    let rafId: number | null = null;
    let isPaused = false;

    const animate = () => {
      if (isPaused) {
        rafId = null;
        return;
      }
      rafId = requestAnimationFrame(animate);
      controls.update();
      renderer.render(scene, camera);
    };

    const pauseLoop = () => {
      isPaused = true;
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
    };

    const resumeLoop = () => {
      if (!isPaused && rafId !== null) return;
      isPaused = false;
      if (rafId === null) {
        rafId = requestAnimationFrame(animate);
      }
    };

    resumeLoop();

    let io: IntersectionObserver | null = null;
    if (wrapperRef.current && typeof IntersectionObserver !== 'undefined') {
      io = new IntersectionObserver(
        (entries) => {
          for (const entry of entries) {
            if (entry.isIntersecting) {
              resumeLoop();
            } else {
              pauseLoop();
            }
          }
        },
        { rootMargin: '200px' }
      );
      io.observe(wrapperRef.current);
    }

    const ro = new ResizeObserver((entries) => {
      const rect = entries[0]?.contentRect;
      if (!rect || rect.width < 1 || rect.height < 1) return;
      camera.aspect = rect.width / rect.height;
      camera.updateProjectionMatrix();
      renderer.setSize(rect.width, rect.height);
    });
    ro.observe(el);

    return () => {
      pauseLoop();
      io?.disconnect();
      ro.disconnect();
      controls.dispose();
      renderer.dispose();
      if (renderer.domElement.parentNode === el) {
        el.removeChild(renderer.domElement);
      }
    };
  }, []);

  // Adapt background & bed colors to resolved light/dark theme
  useEffect(() => {
    const scene = sceneRef.current;
    const gridGroup = gridGroupRef.current;
    if (!scene) return;
    scene.background = new THREE.Color(resolvedDark ? 0x0b101b : 0xe2e8f0);
    if (gridGroup) {
      const plate = gridGroup.getObjectByName('print_bed_plate') as THREE.Mesh | undefined;
      if (plate && plate.material instanceof THREE.MeshStandardMaterial) {
        plate.material.color.setHex(resolvedDark ? 0x131c2e : 0xcbd5e1);
      }
    }
  }, [resolvedDark]);

  // Toggle build plate visibility
  useEffect(() => {
    if (gridGroupRef.current) {
      gridGroupRef.current.visible = showBed;
    }
  }, [showBed]);

  // Toggle wireframe on loaded meshes
  useEffect(() => {
    const group = modelGroupRef.current;
    if (!group) return;
    group.traverse((obj) => {
      if (obj instanceof THREE.Mesh && obj.material) {
        const mats = Array.isArray(obj.material) ? obj.material : [obj.material];
        for (const mat of mats) {
          if ('wireframe' in mat) {
            (mat as THREE.MeshStandardMaterial).wireframe = wireframe;
          }
        }
      }
    });
  }, [wireframe]);

  // Load GLB model when job updates
  useEffect(() => {
    const group = modelGroupRef.current;
    if (!group) return;

    while (group.children.length > 0) {
      const child = group.children[0];
      group.remove(child);
      child.traverse((o) => {
        if (o instanceof THREE.Mesh) {
          o.geometry?.dispose();
          const mats = Array.isArray(o.material) ? o.material : [o.material];
          mats.forEach((m) => m.dispose());
        }
      });
    }

    if (!model?.glb_url) {
      setLoadError(null);
      return;
    }

    let cancelled = false;
    setLoadError(null);
    const loader = new GLTFLoader();
    const glbHref = `${resolveMakerUrl(engineUrl, model.glb_url)}?v=${encodeURIComponent(model.job_id)}`;

    loader.load(
      glbHref,
      (gltf) => {
        if (cancelled) return;
        const root = gltf.scene;
        // Convert Z-up (print bed = XY, extrusion = +Z) to Three.js Y-up (bed = XZ, height = +Y)
        root.rotation.x = -Math.PI / 2;

        root.traverse((obj) => {
          if (obj instanceof THREE.Mesh) {
            obj.castShadow = true;
            obj.receiveShadow = true;
            if (obj.material) {
              const mats = Array.isArray(obj.material) ? obj.material : [obj.material];
              for (const mat of mats) {
                if ('wireframe' in mat) {
                  (mat as THREE.MeshStandardMaterial).wireframe = wireframe;
                }
              }
            }
          }
        });

        group.add(root);

        const box = new THREE.Box3().setFromObject(root);
        if (!box.isEmpty()) {
          root.position.y -= box.min.y;
          const adjusted = new THREE.Box3().setFromObject(root);
          const center = new THREE.Vector3();
          const sphere = new THREE.Sphere();
          adjusted.getCenter(center);
          adjusted.getBoundingSphere(sphere);
          boundsCenterRef.current.copy(center);
          boundsRadiusRef.current = Math.max(25, sphere.radius);
          applyCameraPreset('iso');
        }
      },
      undefined,
      () => {
        if (!cancelled) {
          setLoadError('Não foi possível renderizar o preview GLB no navegador.');
        }
      }
    );

    return () => {
      cancelled = true;
    };
  }, [engineUrl, model]);

  return (
    <div ref={wrapperRef} className="relative flex-1 min-h-[460px] overflow-hidden">
      <div
        ref={containerRef}
        className="w-full h-full min-h-[460px]"
        aria-label="Visualizador 3D interativo da mesa de impressão"
      />

      {/* Empty state overlay */}
      {!model && !isLoading && (
        <div className="absolute inset-0 pointer-events-none flex flex-col items-center justify-center p-6 text-center">
          <div className="maker-surface-glass backdrop-blur-md border rounded-2xl px-6 py-5 max-w-md shadow-lg">
            <Box
              className="w-10 h-10 mx-auto mb-2.5"
              style={{ color: 'var(--maker-accent)' }}
              aria-hidden="true"
            />
            <h3 className="text-base font-bold">Mesa de Impressão 3D (256 × 256 mm)</h3>
            <p className="text-xs maker-text-muted mt-1.5 leading-relaxed">
              Envie uma logo (PNG, JPG ou SVG), foto para litofania, objeto 360° ou escolha um
              Vasinho Cozy no painel à esquerda para gerar STL e 3MF multi-cor com análise DFM.
            </p>
          </div>
        </div>
      )}

      {/* Loading overlay */}
      {isLoading && (
        <div className="absolute inset-0 bg-slate-950/35 backdrop-blur-[2px] flex items-center justify-center">
          <div className="maker-surface-panel border rounded-xl px-5 py-3.5 shadow-xl flex items-center gap-3">
            <div
              className="w-5 h-5 rounded-full border-2 border-t-transparent animate-spin"
              style={{ borderColor: 'var(--maker-accent)', borderTopColor: 'transparent' }}
              aria-hidden="true"
            />
            <span className="text-sm font-semibold">Construindo geometria 3D manifold...</span>
          </div>
        </div>
      )}

      {/* Viewport top-left stats HUD */}
      {model && (
        <div className="absolute top-3 left-3 flex flex-wrap items-center gap-2 pointer-events-none">
          <div className="maker-surface-glass backdrop-blur-md border rounded-lg px-3 py-1.5 text-xs font-mono shadow-sm flex items-center gap-2">
            <span>
              {model.stats.dimensions_mm[0]} × {model.stats.dimensions_mm[1]} ×{' '}
              {model.stats.dimensions_mm[2]} mm
            </span>
          </div>

          <div
            className="maker-surface-glass backdrop-blur-md border rounded-lg px-2.5 py-1.5 text-xs font-semibold shadow-sm flex items-center gap-1.5"
            style={{
              color: model.stats.is_watertight ? 'var(--maker-success)' : 'var(--maker-warning)',
            }}
          >
            {model.stats.is_watertight ? (
              <>
                <CheckCircle2 className="w-3.5 h-3.5" aria-hidden="true" />
                Malha Estanque (Manifold)
              </>
            ) : (
              <>
                <AlertTriangle className="w-3.5 h-3.5" aria-hidden="true" />
                Verificar no fatiador
              </>
            )}
          </div>
        </div>
      )}

      {/* Camera & display toolbar top-right */}
      <div className="absolute top-3 right-3 flex items-center gap-1.5">
        <div className="maker-surface-glass backdrop-blur-md border rounded-lg p-1 flex items-center gap-1 shadow-sm">
          <button
            type="button"
            onClick={() => applyCameraPreset('iso')}
            className="px-2 py-1 text-xs font-medium rounded hover:opacity-80 cursor-pointer min-h-[28px]"
          >
            Iso
          </button>
          <button
            type="button"
            onClick={() => applyCameraPreset('top')}
            className="px-2 py-1 text-xs font-medium rounded hover:opacity-80 cursor-pointer min-h-[28px]"
          >
            Topo
          </button>
          <button
            type="button"
            onClick={() => applyCameraPreset('front')}
            className="px-2 py-1 text-xs font-medium rounded hover:opacity-80 cursor-pointer min-h-[28px]"
          >
            Frente
          </button>
          <button
            type="button"
            onClick={() => applyCameraPreset('iso')}
            aria-label="Resetar câmera"
            className="p-1 rounded hover:opacity-80 cursor-pointer min-h-[28px] min-w-[28px] flex items-center justify-center"
          >
            <RotateCcw className="w-3.5 h-3.5" aria-hidden="true" />
          </button>
        </div>

        <button
          type="button"
          onClick={() => setWireframe((w) => !w)}
          aria-pressed={wireframe}
          aria-label="Alternar modo aramado (wireframe)"
          className="maker-surface-glass backdrop-blur-md border rounded-lg px-2.5 py-1.5 text-xs font-medium flex items-center gap-1.5 shadow-sm cursor-pointer min-h-[36px]"
          style={
            wireframe
              ? { borderColor: 'var(--maker-accent)', color: 'var(--maker-accent)' }
              : undefined
          }
        >
          <Eye className="w-3.5 h-3.5" aria-hidden="true" />
          <span className="hidden sm:inline">Malha</span>
        </button>

        <button
          type="button"
          onClick={() => setShowBed((b) => !b)}
          aria-pressed={showBed}
          aria-label="Alternar mesa de impressão 256mm"
          className="maker-surface-glass backdrop-blur-md border rounded-lg px-2.5 py-1.5 text-xs font-medium flex items-center gap-1.5 shadow-sm cursor-pointer min-h-[36px]"
          style={
            showBed
              ? { borderColor: 'var(--maker-accent)', color: 'var(--maker-accent)' }
              : undefined
          }
        >
          <Grid3X3 className="w-3.5 h-3.5" aria-hidden="true" />
          <span className="hidden sm:inline">Mesa</span>
        </button>
      </div>

      {loadError && (
        <div
          role="alert"
          className="absolute bottom-3 left-3 maker-surface-panel border rounded-lg px-3 py-2 text-xs"
          style={{ borderColor: 'var(--maker-danger)', color: 'var(--maker-danger)' }}
        >
          {loadError}
        </div>
      )}
    </div>
  );
}
