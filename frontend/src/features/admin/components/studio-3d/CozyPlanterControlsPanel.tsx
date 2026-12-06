import { useId } from 'react';
import { Flower2, Sparkles } from 'lucide-react';
import type {
  CozyPlanterDetail,
  CozyPlanterExpression,
  CozyPlanterRequest,
  CozyPlanterTheme,
} from '../../../../types/makerStudio';

interface CozyPlanterControlsPanelProps {
  config: CozyPlanterRequest;
  onChange: (patch: Partial<CozyPlanterRequest>) => void;
  isGenerating: boolean;
  onGenerate: () => void;
}

const THEMES: { id: CozyPlanterTheme; label: string; desc: string }[] = [
  { id: 'gamer', label: 'Gamer', desc: 'Controle + headset' },
  { id: 'cinema', label: 'Cinema', desc: 'Pipoca + óculos 3D' },
  { id: 'camera', label: 'Fotógrafo', desc: 'Câmera retrô + alça' },
  { id: 'love', label: 'Coração', desc: 'Abraçando coração 3D' },
  { id: 'coffee', label: 'Café', desc: 'Caneca quentinha' },
  { id: 'music', label: 'Música', desc: 'Vinil + fones' },
  { id: 'fitness', label: 'Academia', desc: 'Haltere + faixa' },
];

const EXPRESSIONS: { id: CozyPlanterExpression; label: string }[] = [
  { id: 'happy', label: 'Feliz' },
  { id: 'wink', label: 'Piscando' },
  { id: 'sweet', label: 'Meigo' },
  { id: 'none', label: 'Sem rosto' },
];

const SWATCHES = [
  { name: 'Verde Sálvia', hex: '#8da86e' },
  { name: 'Rosa Pastel', hex: '#e8a8b5' },
  { name: 'Terracota', hex: '#c97a5a' },
  { name: 'Areia / Mármore', hex: '#dcd6cb' },
  { name: 'Grafite Fosco', hex: '#3a3f47' },
];

export function CozyPlanterControlsPanel({
  config,
  onChange,
  isGenerating,
  onGenerate,
}: CozyPlanterControlsPanelProps) {
  const uid = useId();

  return (
    <div className="space-y-5">
      <section className="space-y-2.5">
        <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
          <Flower2 className="w-3.5 h-3.5" aria-hidden="true" />
          Estúdio de Vasinhos Cozy (CAD Argila SDF)
        </h3>

        <p className="text-[11px] maker-text-muted leading-relaxed">
          Geometria matemática 100% lisa e simétrica na GPU (zero ondulações de IA), calibrada no
          formato gota arredondado com boca larga e impressão sem suportes.
        </p>

        <div className="maker-surface-elevated border rounded-xl p-3 space-y-4">
          <fieldset className="space-y-2">
            <legend className="text-xs font-semibold">Temática da coleção</legend>
            <div className="grid grid-cols-2 gap-1.5">
              {THEMES.map((item) => {
                const selected = config.theme === item.id;
                const radioId = `${uid}-theme-${item.id}`;
                return (
                  <label
                    key={item.id}
                    htmlFor={radioId}
                    className="rounded-lg border px-2.5 py-2 cursor-pointer transition-colors block"
                    style={
                      selected
                        ? {
                            borderColor: 'var(--maker-accent)',
                            backgroundColor:
                              'color-mix(in srgb, var(--maker-accent) 12%, transparent)',
                          }
                        : { borderColor: 'var(--maker-border)' }
                    }
                  >
                    <input
                      id={radioId}
                      type="radio"
                      name={`${uid}-cozy-theme`}
                      value={item.id}
                      checked={selected}
                      onChange={() => onChange({ theme: item.id })}
                      className="maker-visually-hidden"
                    />
                    <span className="block text-xs font-bold leading-tight">{item.label}</span>
                    <span className="block text-[11px] maker-text-muted leading-tight mt-0.5">
                      {item.desc}
                    </span>
                  </label>
                );
              })}
            </div>
          </fieldset>

          <fieldset className="space-y-2">
            <legend className="text-xs font-semibold">Expressão facial</legend>
            <div className="grid grid-cols-4 gap-1.5">
              {EXPRESSIONS.map((item) => {
                const selected = config.expression === item.id;
                const radioId = `${uid}-expr-${item.id}`;
                return (
                  <label
                    key={item.id}
                    htmlFor={radioId}
                    className="rounded-lg border px-1.5 py-1.5 text-center text-[11px] font-semibold cursor-pointer transition-colors block"
                    style={
                      selected
                        ? {
                            borderColor: 'var(--maker-accent)',
                            backgroundColor:
                              'color-mix(in srgb, var(--maker-accent) 12%, transparent)',
                          }
                        : { borderColor: 'var(--maker-border)' }
                    }
                  >
                    <input
                      id={radioId}
                      type="radio"
                      name={`${uid}-cozy-expression`}
                      value={item.id}
                      checked={selected}
                      onChange={() => onChange({ expression: item.id })}
                      className="maker-visually-hidden"
                    />
                    {item.label}
                  </label>
                );
              })}
            </div>
          </fieldset>

          <fieldset
            className="space-y-2.5 pt-2 border-t"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <legend className="text-xs font-semibold">Dimensões e fundo</legend>

            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                onClick={() =>
                  onChange({
                    target_height_mm: 60,
                    wall_thickness_mm: 5.2,
                    floor_thickness_mm: 3.6,
                    drainage_hole_mm: 0,
                  })
                }
                className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
              >
                Cozy 60 mm
              </button>
              <button
                type="button"
                onClick={() =>
                  onChange({
                    target_height_mm: 65,
                    wall_thickness_mm: 5.0,
                    floor_thickness_mm: 3.6,
                    drainage_hole_mm: 10,
                  })
                }
                className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
              >
                Pote 6 + Furo
              </button>
              <button
                type="button"
                onClick={() =>
                  onChange({
                    target_height_mm: 90,
                    wall_thickness_mm: 6.0,
                    floor_thickness_mm: 4.2,
                    drainage_hole_mm: 0,
                  })
                }
                className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
              >
                Grande 90 mm
              </button>
            </div>

            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-height`} className="font-medium">
                  Altura do vasinho
                </label>
                <span className="font-mono font-semibold">{config.target_height_mm} mm</span>
              </div>
              <input
                id={`${uid}-height`}
                name="target_height_mm"
                type="range"
                min={45}
                max={130}
                step={5}
                value={config.target_height_mm}
                onChange={(e) => onChange({ target_height_mm: Number(e.target.value) })}
                className="w-full cursor-pointer"
              />
            </div>

            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-wall`} className="font-medium">
                  Espessura da parede
                </label>
                <span className="font-mono font-semibold">
                  {config.wall_thickness_mm.toFixed(1)} mm
                </span>
              </div>
              <input
                id={`${uid}-wall`}
                name="wall_thickness_mm"
                type="range"
                min={3.4}
                max={8.0}
                step={0.2}
                value={config.wall_thickness_mm}
                onChange={(e) => onChange({ wall_thickness_mm: Number(e.target.value) })}
                className="w-full cursor-pointer"
              />
            </div>

            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-drain`} className="font-medium">
                  Furo de drenagem (0 = fechado)
                </label>
                <span className="font-mono font-semibold">
                  {config.drainage_hole_mm <= 0.1 ? 'Fechado' : `${config.drainage_hole_mm} mm`}
                </span>
              </div>
              <input
                id={`${uid}-drain`}
                name="drainage_hole_mm"
                type="range"
                min={0}
                max={18}
                step={2}
                value={config.drainage_hole_mm}
                onChange={(e) => onChange({ drainage_hole_mm: Number(e.target.value) })}
                className="w-full cursor-pointer"
              />
            </div>
          </fieldset>

          <div
            className="pt-2 border-t space-y-2.5"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <div>
              <label htmlFor={`${uid}-detail`} className="block text-xs font-medium mb-1">
                Resolução da malha SDF
              </label>
              <select
                id={`${uid}-detail`}
                name="detail_level"
                value={config.detail_level}
                onChange={(e) => onChange({ detail_level: e.target.value as CozyPlanterDetail })}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value="standard">Rápida (0,42 mm — ~3s)</option>
                <option value="high">Alta (0,33 mm — ~6s)</option>
                <option value="ultra">Ultra Porcelana (0,28 mm — ~10s)</option>
              </select>
            </div>

            <div>
              <span className="block text-xs font-medium mb-1.5">Cor de referência (.3MF)</span>
              <div className="flex items-center gap-2">
                {SWATCHES.map((sw) => (
                  <button
                    key={sw.hex}
                    type="button"
                    title={sw.name}
                    aria-label={`Cor ${sw.name}`}
                    aria-pressed={config.color_hex.toLowerCase() === sw.hex.toLowerCase()}
                    onClick={() => onChange({ color_hex: sw.hex })}
                    className="w-6 h-6 rounded-full border-2 cursor-pointer"
                    style={{
                      backgroundColor: sw.hex,
                      borderColor:
                        config.color_hex.toLowerCase() === sw.hex.toLowerCase()
                          ? 'var(--maker-accent)'
                          : 'var(--maker-border)',
                    }}
                  />
                ))}
              </div>
            </div>
          </div>
        </div>
      </section>

      <button
        type="button"
        onClick={onGenerate}
        disabled={isGenerating}
        className="w-full maker-btn-primary rounded-xl py-2.5 px-4 text-sm font-bold flex items-center justify-center gap-2 shadow-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
      >
        <Sparkles className="w-4 h-4" aria-hidden="true" />
        {isGenerating ? 'Esculpindo vasinho na GPU...' : 'Gerar Vasinho Cozy (.3MF + .STL)'}
      </button>
    </div>
  );
}
