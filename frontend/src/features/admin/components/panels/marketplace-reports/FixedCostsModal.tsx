import React, { useEffect, useId, useRef, useState } from 'react';
import { Loader2, Plus, Receipt, Trash2, X } from 'lucide-react';
import { TenantFixedCost } from '../../../../../types';
import { api } from '../../../../../services/api';
import { currencyBRL } from '../../../../../utils/printingPricing';

interface FixedCostsModalProps {
  open: boolean;
  tenantId?: number;
  onClose: () => void;
  onChanged?: () => void;
}

export const FixedCostsModal: React.FC<FixedCostsModalProps> = ({
  open,
  tenantId,
  onClose,
  onChanged,
}) => {
  const uid = useId();
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const pressedOutsideRef = useRef(false);

  const [fixedCosts, setFixedCosts] = useState<TenantFixedCost[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [name, setName] = useState('');
  const [monthlyAmount, setMonthlyAmount] = useState('');
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  const loadFixedCosts = async () => {
    if (!tenantId) return;
    setLoading(true);
    setError(null);
    try {
      const list = await api.getFixedCosts(tenantId);
      setFixedCosts(list || []);
    } catch (err: any) {
      setError(err.message || 'Erro ao carregar custos fixos.');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (open && tenantId) {
      void loadFixedCosts();
    }
  }, [open, tenantId]);

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!tenantId) return;
    const trimmed = name.trim();
    const amount = Number(monthlyAmount);
    if (!trimmed || !Number.isFinite(amount) || amount <= 0) {
      setError('Informe a descrição e um valor mensal maior que zero.');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      await api.saveFixedCost(
        { name: trimmed, monthly_amount: amount, allocation_basis: 'monthly', is_active: true },
        tenantId
      );
      setName('');
      setMonthlyAmount('');
      await loadFixedCosts();
      onChanged?.();
    } catch (err: any) {
      setError(err.message || 'Erro ao salvar custo fixo.');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (id: number) => {
    if (!tenantId) return;
    setError(null);
    try {
      await api.deleteFixedCost(id, tenantId);
      await loadFixedCosts();
      onChanged?.();
    } catch (err: any) {
      setError(err.message || 'Erro ao remover custo fixo.');
    }
  };

  const totalMonthly = fixedCosts
    .filter((c) => c.is_active)
    .reduce((acc, c) => acc + (c.monthly_amount || 0), 0);

  const isPointerOutside = (e: React.PointerEvent<HTMLDialogElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    return e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom;
  };

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={`${uid}-title`}
      onClose={onClose}
      onPointerDown={(e) => {
        pressedOutsideRef.current = isPointerOutside(e);
      }}
      onPointerUp={(e) => {
        if (pressedOutsideRef.current && isPointerOutside(e)) {
          dialogRef.current?.close();
        }
        pressedOutsideRef.current = false;
      }}
      className="m-auto max-h-[90vh] w-[min(94vw,540px)] overflow-y-auto rounded-2xl border border-slate-200 bg-white p-0 text-slate-900 shadow-2xl dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-100"
    >
      <div className="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-chumbo-800">
        <div>
          <h1 id={`${uid}-title`} className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <Receipt className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            Custos Fixos Mensais da Operação
          </h1>
          <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            Ex.: MEI, internet, aluguel, software. Rateados automaticamente pelo período no Lucro Líquido da Operação.
          </p>
        </div>
        <button
          type="button"
          onClick={() => dialogRef.current?.close()}
          aria-label="Fechar custos fixos"
          className="rounded-xl border border-slate-200 p-1.5 text-slate-500 hover:bg-slate-100 dark:border-chumbo-700 dark:text-slate-400 dark:hover:bg-chumbo-800"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div className="space-y-4 p-5">
        {error && (
          <div className="rounded-xl border border-rose-300 bg-rose-50 p-3 text-xs text-rose-800 dark:border-rose-500/40 dark:bg-rose-500/10 dark:text-rose-200">
            {error}
          </div>
        )}

        <form onSubmit={handleAdd} className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_130px_auto]">
          <div>
            <label htmlFor={`${uid}-name`} className="sr-only">
              Descrição do custo fixo
            </label>
            <input
              id={`${uid}-name`}
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Ex.: MEI, Internet, Aluguel..."
              className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
            />
          </div>
          <div>
            <label htmlFor={`${uid}-val`} className="sr-only">
              Valor mensal em reais
            </label>
            <input
              id={`${uid}-val`}
              type="number"
              step="0.01"
              min="0"
              value={monthlyAmount}
              onChange={(e) => setMonthlyAmount(e.target.value)}
              placeholder="R$ / mês"
              className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-mono text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
            />
          </div>
          <button
            type="submit"
            disabled={saving}
            className="inline-flex items-center justify-center gap-1.5 rounded-xl bg-cyan-600 px-3.5 py-2 text-xs font-extrabold text-white transition hover:bg-cyan-700 disabled:opacity-50 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
          >
            {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" aria-hidden="true" />}
            <span>Adicionar</span>
          </button>
        </form>

        {loading ? (
          <div className="flex items-center justify-center gap-2 py-6 text-xs text-slate-500">
            <Loader2 className="h-4 w-4 animate-spin" />
            Carregando...
          </div>
        ) : fixedCosts.length > 0 ? (
          <ul className="space-y-2">
            {fixedCosts.map((cost) => (
              <li
                key={cost.id}
                className="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5 text-xs dark:border-chumbo-800 dark:bg-chumbo-950/70"
              >
                <span className="font-bold text-slate-900 dark:text-white">{cost.name}</span>
                <div className="flex items-center gap-2.5">
                  <strong className="font-mono text-cyan-700 dark:text-laser-400">
                    {currencyBRL(cost.monthly_amount)}/mês
                  </strong>
                  <button
                    type="button"
                    onClick={() => void handleDelete(cost.id)}
                    aria-label={`Remover custo fixo ${cost.name}`}
                    className="rounded-lg border border-slate-200 p-1.5 text-slate-500 transition hover:border-rose-300 hover:text-rose-600 dark:border-chumbo-700 dark:text-slate-400 dark:hover:text-rose-300"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <p className="rounded-xl border border-dashed border-slate-300 py-5 text-center text-xs text-slate-500 dark:border-chumbo-700 dark:text-slate-400">
            Nenhum custo fixo cadastrado. Se desejar, adicione despesas mensais acima.
          </p>
        )}

        <div className="flex items-center justify-between rounded-xl border border-cyan-200 bg-cyan-50/70 px-3.5 py-2.5 text-xs dark:border-laser-500/30 dark:bg-laser-500/10">
          <span className="font-bold text-cyan-950 dark:text-laser-200">Total fixo mensal ativo</span>
          <strong className="font-mono text-sm font-black text-cyan-950 dark:text-white">
            {currencyBRL(totalMonthly)}/mês
          </strong>
        </div>
      </div>
    </dialog>
  );
};
