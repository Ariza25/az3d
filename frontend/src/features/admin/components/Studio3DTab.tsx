import React, { useState } from 'react';
import { Cpu, Sparkles, Zap } from 'lucide-react';
import { MakerStudioWorkspace } from './studio-3d/MakerStudioWorkspace';
import { BrowserQuickStudio } from './studio-3d/BrowserQuickStudio';

type StudioEngineView = 'maker_engine' | 'browser_quick';

export const Studio3DTab: React.FC = () => {
  const [engineView, setEngineView] = useState<StudioEngineView>('maker_engine');

  return (
    <div className="space-y-5">
      {/* Header + Engine Switcher */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-slate-200 dark:border-chumbo-800 pb-4">
        <div>
          <h2 className="text-xl font-black text-slate-900 dark:text-white flex items-center gap-2">
            <Sparkles className="w-5 h-5 text-emerald-500" />
            Estúdio 3D Maker (2D ➔ STL &amp; 3MF)
          </h2>
          <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">
            Logos CAD manifold, AMS Liso, cortadores, carimbos, litofanias, Vasinhos Cozy SDF na GPU e objetos 360° com análise DFM.
          </p>
        </div>

        <div
          role="group"
          aria-label="Motor do Estúdio 3D"
          className="inline-flex items-center gap-1 p-1 rounded-xl border border-slate-200 bg-slate-100 dark:border-chumbo-800 dark:bg-chumbo-900/70 self-start sm:self-auto"
        >
          <button
            type="button"
            onClick={() => setEngineView('maker_engine')}
            aria-pressed={engineView === 'maker_engine'}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold flex items-center gap-1.5 transition-all cursor-pointer ${
              engineView === 'maker_engine'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white'
            }`}
          >
            <Cpu className="w-3.5 h-3.5" />
            <span>Maker Studio (CAD + GPU)</span>
          </button>

          <button
            type="button"
            onClick={() => setEngineView('browser_quick')}
            aria-pressed={engineView === 'browser_quick'}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold flex items-center gap-1.5 transition-all cursor-pointer ${
              engineView === 'browser_quick'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white'
            }`}
          >
            <Zap className="w-3.5 h-3.5" />
            <span>Modo Rápido (Navegador)</span>
          </button>
        </div>
      </div>

      {engineView === 'maker_engine' ? (
        <MakerStudioWorkspace onSwitchToBrowserQuick={() => setEngineView('browser_quick')} />
      ) : (
        <BrowserQuickStudio />
      )}
    </div>
  );
};
