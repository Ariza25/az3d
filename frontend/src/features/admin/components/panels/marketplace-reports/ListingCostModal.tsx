import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Box,
  Calculator,
  CheckCircle2,
  Clock,
  FileUp,
  Layers,
  Loader2,
  Package,
  Save,
  X,
  Zap,
} from 'lucide-react';
import {
  FilamentSpool,
  HubListingMetric,
  Parsed3MFResult,
  PrintingPricingInput,
  PrintingPricingResult,
} from '../../../../../types';
import { api } from '../../../../../services/api';
import {
  DEFAULT_PRINTING_PRICING,
  currencyBRL,
  formatPrintDuration,
} from '../../../../../utils/printingPricing';
import { channelLabel } from './consolidateReports';

interface ListingCostModalProps {
  item: HubListingMetric | null;
  marketplace: 'mercadolivre' | 'shopee';
  tenantId?: number;
  currency?: string;
  onClose: () => void;
  onSaved: (payload: {
    itemId: string;
    marketplace: 'mercadolivre' | 'shopee';
    unitCost: number;
    result: PrintingPricingResult;
  }) => void;
}

const round2 = (v: number) => Math.round((v || 0) * 100) / 100;

function computeLocalOperationalCost(input: PrintingPricingInput) {
  const totalGrams = Math.max(0, input.productWeightGrams) + Math.max(0, input.supportWeightGrams);
  const costPerGram = input.spoolWeightGrams > 0 ? input.spoolPrice / input.spoolWeightGrams : 0;
  const materialCost = totalGrams * costPerGram;
  const energyKwh = Math.max(0, input.printerPowerKw) * (Math.max(0, input.printMinutes) / 60);
  const energyCost = energyKwh * Math.max(0, input.energyTariffPerKwh);
  const directCost = materialCost + energyCost;
  const failureReserve = directCost * (Math.max(0, input.failureRatePercent) / 100);
  const operationalCost =
    directCost +
    failureReserve +
    Math.max(0, input.packagingCost) +
    Math.max(0, input.laborCost) +
    Math.max(0, input.extraCost);

  return {
    totalGrams,
    costPerGram,
    materialCost: round2(materialCost),
    energyKwh,
    energyCost: round2(energyCost),
    directCost: round2(directCost),
    failureReserve: round2(failureReserve),
    operationalCost: round2(operationalCost),
  };
}

export const ListingCostModal: React.FC<ListingCostModalProps> = ({
  item,
  marketplace,
  tenantId,
  currency = 'BRL',
  onClose,
  onSaved,
}) => {
  const uid = useId();
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const pressedOutsideRef = useRef(false);

  const [input, setInput] = useState<PrintingPricingInput>({ ...DEFAULT_PRINTING_PRICING });
  const [saveAsDefaults, setSaveAsDefaults] = useState(true);
  const [isLoadingInitial, setIsLoadingInitial] = useState(false);
  const [isParsing3MF, setIsParsing3MF] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [isDragging, setIsDragging] = useState(false);
  const [parsed3MF, setParsed3MF] = useState<Parsed3MFResult | null>(null);
  const [spools, setSpools] = useState<FilamentSpool[]>([]);
  const [selectedSpoolId, setSelectedSpoolId] = useState<number | ''>('');
  const [linkedInfo, setLinkedInfo] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Sync native <dialog> showModal() lifecycle
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (item && !dialog.open) {
      dialog.showModal();
    } else if (!item && dialog.open) {
      dialog.close();
    }
  }, [item]);

  // Load existing listing snapshot + tenant defaults + spools whenever a listing opens
  useEffect(() => {
    if (!item || !tenantId) return;
    let cancelled = false;
    setIsLoadingInitial(true);
    setError(null);
    setParsed3MF(null);
    setSelectedSpoolId('');
    setLinkedInfo(null);

    Promise.all([
      api.getMarketplaceListingPricing(marketplace, item.id, item.seller_sku, tenantId),
      api.getFilamentSpools(tenantId).catch(() => [] as FilamentSpool[]),
    ])
      .then(([lookup, fetchedSpools]) => {
        if (cancelled) return;
        setSpools(fetchedSpools || []);
        const d = lookup.defaults;
        const snap = lookup.snapshot;
        if (snap) {
          setLinkedInfo(`Custo atual vinculado (${currencyBRL(snap.operational_cost)}/un.) — atualize o .3MF ou parâmetros abaixo.`);
          setInput({
            ...DEFAULT_PRINTING_PRICING,
            productWeightGrams: snap.product_weight_grams || 0,
            supportWeightGrams: snap.support_weight_grams || 0,
            printMinutes: snap.print_minutes || 0,
            spoolPrice: snap.spool_price || d?.default_spool_price || DEFAULT_PRINTING_PRICING.spoolPrice,
            spoolWeightGrams: snap.spool_weight_grams || d?.default_spool_weight || 1000,
            printerPowerKw: snap.printer_power_kw || d?.default_printer_power_kw || DEFAULT_PRINTING_PRICING.printerPowerKw,
            energyTariffPerKwh: snap.energy_tariff_per_kwh || d?.default_energy_tariff || DEFAULT_PRINTING_PRICING.energyTariffPerKwh,
            packagingCost: snap.packaging_cost ?? d?.default_packaging_cost ?? DEFAULT_PRINTING_PRICING.packagingCost,
            laborCost: snap.labor_cost ?? d?.default_labor_cost ?? 0,
            extraCost: snap.extra_cost ?? d?.default_extra_cost ?? 0,
            failureRatePercent: snap.failure_rate_percent ?? d?.default_failure_rate_percent ?? DEFAULT_PRINTING_PRICING.failureRatePercent,
            marginPercent: snap.margin_percent || d?.default_margin_percent || DEFAULT_PRINTING_PRICING.marginPercent,
            platformFeePercent: snap.platform_fee_percent || d?.default_platform_fee_percent || DEFAULT_PRINTING_PRICING.platformFeePercent,
            paymentFeePercent: snap.payment_fee_percent || d?.default_payment_fee_percent || DEFAULT_PRINTING_PRICING.paymentFeePercent,
            fixedFee: snap.fixed_fee ?? d?.default_fixed_fee ?? 0,
          });
        } else {
          setInput({
            ...DEFAULT_PRINTING_PRICING,
            productWeightGrams: 0,
            supportWeightGrams: 0,
            printMinutes: 0,
            spoolPrice: d?.default_spool_price || DEFAULT_PRINTING_PRICING.spoolPrice,
            spoolWeightGrams: d?.default_spool_weight || 1000,
            printerPowerKw: d?.default_printer_power_kw || DEFAULT_PRINTING_PRICING.printerPowerKw,
            energyTariffPerKwh: d?.default_energy_tariff || DEFAULT_PRINTING_PRICING.energyTariffPerKwh,
            packagingCost: d?.default_packaging_cost ?? DEFAULT_PRINTING_PRICING.packagingCost,
            laborCost: d?.default_labor_cost ?? 0,
            extraCost: d?.default_extra_cost ?? 0,
            failureRatePercent: d?.default_failure_rate_percent ?? DEFAULT_PRINTING_PRICING.failureRatePercent,
            marginPercent: d?.default_margin_percent || DEFAULT_PRINTING_PRICING.marginPercent,
            platformFeePercent: d?.default_platform_fee_percent || DEFAULT_PRINTING_PRICING.platformFeePercent,
            paymentFeePercent: d?.default_payment_fee_percent || DEFAULT_PRINTING_PRICING.paymentFeePercent,
            fixedFee: d?.default_fixed_fee ?? 0,
          });
        }
      })
      .catch((err: any) => {
        if (!cancelled) setError(err.message || 'Erro ao carregar parâmetros da loja.');
      })
      .finally(() => {
        if (!cancelled) setIsLoadingInitial(false);
      });

    return () => {
      cancelled = true;
    };
  }, [item, marketplace, tenantId]);

  const preview = useMemo(() => computeLocalOperationalCost(input), [input]);

  // Estimate per-unit net revenue from actual period sales or estimated fee
  const unitSimulation = useMemo(() => {
    if (!item) return null;
    const periodUnits = item.period_units || 0;
    const periodMpCosts =
      item.period_marketplace_costs ??
      (item.period_sale_fees || 0) + (item.period_shipping_cost || 0) + (item.period_discounts || 0);
    const periodNetRev =
      item.period_net_revenue ?? Math.max(0, (item.period_revenue || 0) - periodMpCosts);

    let unitGross = item.price || 0;
    let unitNetAfterChannel = 0;
    let unitBasis = 'tarifa estimada';

    if (periodUnits > 0 && item.period_revenue > 0) {
      unitGross = item.period_revenue / periodUnits;
      unitNetAfterChannel = periodNetRev / periodUnits;
      unitBasis = `média real (${periodUnits} un. no período)`;
    } else if ((item.estimated_unit_net || 0) > 0) {
      unitNetAfterChannel = item.estimated_unit_net || 0;
      unitBasis = 'tarifa oficial estimada';
    } else if (unitGross > 0) {
      const estFeeRate = marketplace === 'shopee' ? 0.2 : 0.16;
      unitNetAfterChannel = Math.max(0, unitGross * (1 - estFeeRate));
      unitBasis = 'estimativa de repasse';
    }

    const unitNetProfit = round2(unitNetAfterChannel - preview.operationalCost);
    const unitMarginPct = unitGross > 0 ? round2((unitNetProfit * 100) / unitGross) : 0;
    const periodProdCost = round2(preview.operationalCost * periodUnits);
    const periodNetProfit = round2(periodNetRev - periodProdCost);

    return {
      unitGross: round2(unitGross),
      unitNetAfterChannel: round2(unitNetAfterChannel),
      unitBasis,
      unitNetProfit,
      unitMarginPct,
      periodUnits,
      periodNetRev: round2(periodNetRev),
      periodProdCost,
      periodNetProfit,
    };
  }, [item, marketplace, preview.operationalCost]);

  const handleNumberChange = (field: keyof PrintingPricingInput, raw: string) => {
    const val = raw === '' ? 0 : Number(raw);
    setInput((prev) => ({ ...prev, [field]: Number.isFinite(val) ? Math.max(0, val) : 0 }));
  };

  const handleUpload3MF = async (file: File) => {
    if (!file.name.toLowerCase().endsWith('.3mf')) {
      setError('Por favor, selecione um arquivo com extensão .3mf.');
      return;
    }
    setIsParsing3MF(true);
    setError(null);
    try {
      const parsed = await api.parse3MF(file, tenantId);
      setParsed3MF(parsed);
      setInput((prev) => ({
        ...prev,
        productWeightGrams: parsed.product_weight_grams > 0 ? parsed.product_weight_grams : prev.productWeightGrams,
        supportWeightGrams: parsed.support_weight_grams >= 0 ? parsed.support_weight_grams : prev.supportWeightGrams,
        printMinutes: parsed.print_minutes > 0 ? parsed.print_minutes : prev.printMinutes,
        dimensions: parsed.dimensions || prev.dimensions,
        material: parsed.material || prev.material,
        layerHeight: parsed.layer_height || prev.layerHeight,
        slicerSettings: parsed.raw_settings_json || prev.slicerSettings,
      }));
    } catch (err: any) {
      setError(err.message || 'Falha ao ler arquivo .3mf.');
    } finally {
      setIsParsing3MF(false);
    }
  };

  const handleSelectSpool = (id: number | '') => {
    setSelectedSpoolId(id);
    if (!id) return;
    const spool = spools.find((s) => s.id === id);
    if (spool) {
      setInput((prev) => ({
        ...prev,
        spoolPrice: spool.price_per_kg,
        spoolWeightGrams: spool.spool_weight_g || 1000,
        material: spool.material_type || prev.material,
      }));
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!item || !tenantId) return;
    if (preview.operationalCost <= 0) {
      setError('Anexe um .3MF ou informe peso/tempo/embalagem maiores que zero.');
      return;
    }

    setIsSaving(true);
    setError(null);
    try {
      const res = await api.applyMarketplaceListingPricing(
        {
          provider: marketplace,
          external_item_id: item.id,
          external_title: item.title,
          external_sku: item.seller_sku,
          external_url: item.permalink,
          listing_price: item.price,
          save_as_defaults: saveAsDefaults,
          pricing: input,
        },
        tenantId
      );
      onSaved({
        itemId: item.id,
        marketplace,
        unitCost: res.unit_cost,
        result: res.result,
      });
      dialogRef.current?.close();
    } catch (err: any) {
      setError(err.message || 'Erro ao salvar custo do anúncio.');
    } finally {
      setIsSaving(false);
    }
  };

  const isPointerOutside = (e: React.PointerEvent<HTMLDialogElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    return (
      e.clientX < rect.left ||
      e.clientX > rect.right ||
      e.clientY < rect.top ||
      e.clientY > rect.bottom
    );
  };

  const fmtMoney = (v: number) =>
    new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(v || 0);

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
      className="m-auto max-h-[92vh] w-[min(96vw,840px)] overflow-y-auto rounded-2xl border border-slate-200 bg-white p-0 text-slate-900 shadow-2xl dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-100"
    >
      {item && (
        <form onSubmit={handleSave} className="flex flex-col">
          {/* Header */}
          <div className="sticky top-0 z-10 flex items-start justify-between gap-4 border-b border-slate-200 bg-white px-5 py-4 dark:border-chumbo-800 dark:bg-chumbo-900">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span
                  className={`inline-flex rounded-md px-2 py-0.5 text-[10px] font-extrabold uppercase ${
                    marketplace === 'mercadolivre'
                      ? 'bg-amber-100 text-amber-900 dark:bg-amber-500/20 dark:text-amber-200'
                      : 'bg-orange-100 text-orange-900 dark:bg-orange-500/20 dark:text-orange-200'
                  }`}
                >
                  {channelLabel(marketplace)}
                </span>
                <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
                  {item.id}
                  {item.seller_sku ? ` · SKU ${item.seller_sku}` : ''}
                </span>
              </div>
              <h1 id={`${uid}-title`} className="mt-1 truncate text-base font-extrabold text-slate-900 dark:text-white">
                Custo 3D (.3MF + kWh + Embalagem) — {item.title}
              </h1>
              <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                Anexe o arquivo .3MF e confirme tarifa de energia (kWh) e embalagem para deduzir automaticamente nos relatórios.
              </p>
            </div>
            <button
              type="button"
              onClick={() => dialogRef.current?.close()}
              aria-label="Fechar janela de custo 3D"
              className="rounded-xl border border-slate-200 p-2 text-slate-500 transition hover:bg-slate-100 hover:text-slate-800 dark:border-chumbo-700 dark:text-slate-400 dark:hover:bg-chumbo-800 dark:hover:text-white"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <div className="space-y-5 p-5">
            {error && (
              <div className="flex items-start gap-2 rounded-xl border border-rose-300 bg-rose-50 p-3 text-xs text-rose-800 dark:border-rose-500/40 dark:bg-rose-500/10 dark:text-rose-200">
                <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                <span>{error}</span>
              </div>
            )}

            {linkedInfo && !parsed3MF && (
              <div className="flex items-center gap-2 rounded-xl border border-emerald-300 bg-emerald-50 p-3 text-xs text-emerald-900 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200">
                <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
                <span>{linkedInfo}</span>
              </div>
            )}

            {isLoadingInitial ? (
              <div className="flex items-center justify-center gap-2 py-10 text-xs text-slate-500">
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>Carregando custos e padrões da loja...</span>
              </div>
            ) : (
              <>
                {/* 1. Upload .3MF */}
                <div className="space-y-2.5">
                  <div className="flex items-center justify-between">
                    <span className="text-[11px] font-bold uppercase tracking-wide text-slate-600 dark:text-slate-300">
                      1. Anexar arquivo .3MF (Bambu Studio / OrcaSlicer / PrusaSlicer)
                    </span>
                    <span className="text-[10px] text-slate-400">Até 25 MB · aceita .3mf e .gcode.3mf</span>
                  </div>

                  <div
                    onDragOver={(e) => {
                      e.preventDefault();
                      setIsDragging(true);
                    }}
                    onDragLeave={() => setIsDragging(false)}
                    onDrop={(e) => {
                      e.preventDefault();
                      setIsDragging(false);
                      const dropped = e.dataTransfer.files?.[0];
                      if (dropped) void handleUpload3MF(dropped);
                    }}
                    className={`relative flex flex-col items-center justify-center rounded-xl border-2 border-dashed p-4 text-center transition ${
                      isDragging
                        ? 'border-cyan-500 bg-cyan-50/70 dark:border-laser-400 dark:bg-laser-500/10'
                        : 'border-slate-300 bg-slate-50/70 hover:bg-slate-100/80 dark:border-chumbo-700 dark:bg-chumbo-950/60 dark:hover:bg-chumbo-800/50'
                    }`}
                  >
                    <input
                      ref={fileInputRef}
                      type="file"
                      accept=".3mf"
                      className="hidden"
                      onChange={(e) => {
                        const f = e.target.files?.[0];
                        if (f) void handleUpload3MF(f);
                        e.target.value = '';
                      }}
                    />
                    {isParsing3MF ? (
                      <div className="flex items-center gap-2 text-xs font-bold text-cyan-700 dark:text-laser-400">
                        <Loader2 className="h-4 w-4 animate-spin" />
                        <span>Analisando geometria e perfil do .3MF...</span>
                      </div>
                    ) : (
                      <button
                        type="button"
                        autoFocus
                        onClick={() => fileInputRef.current?.click()}
                        className="inline-flex items-center gap-2 rounded-xl bg-cyan-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-cyan-700 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
                      >
                        <FileUp className="h-4 w-4" aria-hidden="true" />
                        <span>{parsed3MF ? 'Trocar arquivo .3MF' : 'Selecionar ou arrastar .3MF'}</span>
                      </button>
                    )}
                    <span className="mt-1.5 text-[11px] text-slate-500 dark:text-slate-400">
                      Extrai automaticamente gramas de filamento, suporte, tempo de impressão, material e camada.
                    </span>
                  </div>

                  {parsed3MF && (
                    <div className="space-y-2 rounded-xl border border-cyan-300 bg-cyan-50/70 p-3 dark:border-laser-500/40 dark:bg-laser-500/10">
                      <div className="flex items-center gap-3">
                        {parsed3MF.thumbnail_base64 && (
                          <img
                            src={parsed3MF.thumbnail_base64}
                            alt={`Prévia ${parsed3MF.file_name}`}
                            className="h-14 w-14 shrink-0 rounded-lg border border-slate-200 bg-white object-contain dark:border-chumbo-700 dark:bg-chumbo-950"
                          />
                        )}
                        <div className="min-w-0 flex-1 text-xs">
                          <div className="flex flex-wrap items-center gap-2">
                            <strong className="truncate text-slate-900 dark:text-white">{parsed3MF.file_name}</strong>
                            <span
                              className={`rounded-md px-1.5 py-0.5 text-[10px] font-bold ${
                                parsed3MF.is_estimated
                                  ? 'border border-amber-300 bg-amber-100 text-amber-900 dark:border-amber-500/40 dark:bg-amber-500/20 dark:text-amber-200'
                                  : 'border border-emerald-300 bg-emerald-100 text-emerald-900 dark:border-emerald-500/40 dark:bg-emerald-500/20 dark:text-emerald-200'
                              }`}
                            >
                              {parsed3MF.is_estimated ? 'Estimativa geométrica' : 'Fatiamento exato'}
                            </span>
                          </div>
                          <div className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">
                            <span>Peça: <strong>{parsed3MF.product_weight_grams}g</strong></span>
                            {(parsed3MF.support_weight_grams || 0) > 0 && (
                              <span>Suporte: <strong>{parsed3MF.support_weight_grams}g</strong></span>
                            )}
                            <span>Tempo: <strong>{formatPrintDuration(parsed3MF.print_minutes)}</strong></span>
                            {parsed3MF.dimensions && <span>{parsed3MF.dimensions}</span>}
                            {parsed3MF.layer_height && <span>Camada {parsed3MF.layer_height}</span>}
                            {parsed3MF.material && <span>{parsed3MF.material}</span>}
                          </div>
                        </div>
                      </div>
                      {parsed3MF.is_estimated && parsed3MF.estimation_note && (
                        <p className="rounded-lg border border-amber-300/70 bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
                          {parsed3MF.estimation_note}
                        </p>
                      )}
                    </div>
                  )}
                </div>

                {/* 2. Editable Print + Energy (kWh) + Packaging Inputs */}
                <div className="grid grid-cols-1 gap-5 lg:grid-cols-[1.25fr_0.95fr]">
                  <div className="space-y-4">
                    <div>
                      <span className="mb-2 block text-[11px] font-bold uppercase tracking-wide text-slate-600 dark:text-slate-300">
                        2. Dados da impressão (do .3MF ou ajuste manual)
                      </span>
                      <div className="grid grid-cols-3 gap-2.5">
                        <NumericInput
                          id={`${uid}-pw`}
                          label="Peso peça"
                          suffix="g"
                          step="0.1"
                          value={input.productWeightGrams}
                          onChange={(v) => handleNumberChange('productWeightGrams', v)}
                        />
                        <NumericInput
                          id={`${uid}-sw`}
                          label="Suporte"
                          suffix="g"
                          step="0.1"
                          value={input.supportWeightGrams}
                          onChange={(v) => handleNumberChange('supportWeightGrams', v)}
                        />
                        <NumericInput
                          id={`${uid}-tm`}
                          label="Tempo"
                          suffix="min"
                          step="1"
                          value={input.printMinutes}
                          onChange={(v) => handleNumberChange('printMinutes', v)}
                        />
                      </div>
                    </div>

                    {spools.length > 0 && (
                      <div className="rounded-xl border border-slate-200 bg-slate-50 p-2.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
                        <label htmlFor={`${uid}-spool`} className="mb-1 flex items-center gap-1.5 text-[11px] font-bold text-slate-700 dark:text-slate-300">
                          <Layers className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                          <span>Carretel cadastrado (opcional)</span>
                        </label>
                        <select
                          id={`${uid}-spool`}
                          value={selectedSpoolId}
                          onChange={(e) => handleSelectSpool(e.target.value ? Number(e.target.value) : '')}
                          className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                        >
                          <option value="">Usar preço do rolo abaixo...</option>
                          {spools.map((s) => (
                            <option key={s.id} value={s.id}>
                              {s.name} ({s.material_type} {s.color_name}) — {fmtMoney(s.price_per_kg)}/kg
                            </option>
                          ))}
                        </select>
                      </div>
                    )}

                    <div>
                      <span className="mb-2 block text-[11px] font-bold uppercase tracking-wide text-slate-600 dark:text-slate-300">
                        3. Filamento, Energia (kWh) & Embalagem
                      </span>
                      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
                        <NumericInput
                          id={`${uid}-sp`}
                          label="Preço rolo"
                          suffix="R$"
                          value={input.spoolPrice}
                          onChange={(v) => handleNumberChange('spoolPrice', v)}
                        />
                        <NumericInput
                          id={`${uid}-swg`}
                          label="Peso rolo"
                          suffix="g"
                          step="1"
                          value={input.spoolWeightGrams}
                          onChange={(v) => handleNumberChange('spoolWeightGrams', v)}
                        />
                        <NumericInput
                          id={`${uid}-kw`}
                          label="Potência impr."
                          suffix="kW"
                          step="0.01"
                          value={input.printerPowerKw}
                          onChange={(v) => handleNumberChange('printerPowerKw', v)}
                        />
                        <NumericInput
                          id={`${uid}-kwh`}
                          label="Tarifa energia"
                          suffix="R$/kWh"
                          step="0.01"
                          value={input.energyTariffPerKwh}
                          onChange={(v) => handleNumberChange('energyTariffPerKwh', v)}
                        />
                        <NumericInput
                          id={`${uid}-pkg`}
                          label="Embalagem"
                          suffix="R$"
                          value={input.packagingCost}
                          onChange={(v) => handleNumberChange('packagingCost', v)}
                        />
                        <NumericInput
                          id={`${uid}-fail`}
                          label="Reserva perda"
                          suffix="%"
                          step="1"
                          value={input.failureRatePercent}
                          onChange={(v) => handleNumberChange('failureRatePercent', v)}
                        />
                        <NumericInput
                          id={`${uid}-lab`}
                          label="Mão de obra"
                          suffix="R$"
                          value={input.laborCost}
                          onChange={(v) => handleNumberChange('laborCost', v)}
                        />
                        <NumericInput
                          id={`${uid}-ext`}
                          label="Extras (ímã, cola...)"
                          suffix="R$"
                          value={input.extraCost}
                          onChange={(v) => handleNumberChange('extraCost', v)}
                        />
                      </div>
                    </div>

                    <label className="flex items-start gap-2.5 rounded-xl border border-slate-200 bg-slate-50/80 p-3 text-xs dark:border-chumbo-800 dark:bg-chumbo-950/60">
                      <input
                        type="checkbox"
                        checked={saveAsDefaults}
                        onChange={(e) => setSaveAsDefaults(e.target.checked)}
                        className="mt-0.5 rounded border-slate-300"
                      />
                      <span className="text-slate-700 dark:text-slate-300">
                        <strong className="block text-slate-900 dark:text-white">
                          Salvar rolo, kWh e embalagem como padrão da loja
                        </strong>
                        Os próximos arquivos .3MF que você anexar já virão preenchidos com estes valores.
                      </span>
                    </label>
                  </div>

                  {/* Live Breakdown & Net Profit Simulation Card */}
                  <div className="flex flex-col justify-between space-y-4 rounded-2xl border border-cyan-300 bg-cyan-50/60 p-4 dark:border-laser-500/30 dark:bg-laser-500/10">
                    <div className="space-y-3">
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5 text-[11px] font-extrabold uppercase tracking-wide text-cyan-900 dark:text-laser-300">
                          <Calculator className="h-3.5 w-3.5" aria-hidden="true" />
                          Custo de Produção Unitário
                        </span>
                        <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
                          {preview.totalGrams.toFixed(1)}g · {formatPrintDuration(input.printMinutes)}
                        </span>
                      </div>

                      <div className="text-2xl font-black tabular-nums text-cyan-950 dark:text-white">
                        {fmtMoney(preview.operationalCost)}{' '}
                        <span className="text-xs font-semibold text-slate-500 dark:text-slate-400">/ unidade</span>
                      </div>

                      <div className="space-y-1.5 rounded-xl border border-slate-200 bg-white p-3 text-xs dark:border-chumbo-800 dark:bg-chumbo-950/80">
                        <div className="flex items-center justify-between">
                          <span className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                            <Box className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                            Filamento ({preview.totalGrams.toFixed(1)} g)
                          </span>
                          <strong className="tabular-nums text-slate-900 dark:text-white">
                            {fmtMoney(preview.materialCost)}
                          </strong>
                        </div>
                        <div className="flex items-center justify-between">
                          <span className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                            <Zap className="h-3.5 w-3.5 text-amber-500" aria-hidden="true" />
                            Energia ({preview.energyKwh.toFixed(3)} kWh)
                          </span>
                          <strong className="tabular-nums text-slate-900 dark:text-white">
                            {fmtMoney(preview.energyCost)}
                          </strong>
                        </div>
                        <div className="flex items-center justify-between">
                          <span className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                            <Clock className="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                            Reserva perdas ({input.failureRatePercent}%)
                          </span>
                          <strong className="tabular-nums text-slate-900 dark:text-white">
                            {fmtMoney(preview.failureReserve)}
                          </strong>
                        </div>
                        <div className="flex items-center justify-between">
                          <span className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                            <Package className="h-3.5 w-3.5 text-indigo-500" aria-hidden="true" />
                            Embalagem + extras + M.O.
                          </span>
                          <strong className="tabular-nums text-slate-900 dark:text-white">
                            {fmtMoney(
                              Math.max(0, input.packagingCost) +
                                Math.max(0, input.laborCost) +
                                Math.max(0, input.extraCost)
                            )}
                          </strong>
                        </div>
                      </div>

                      {unitSimulation && (
                        <div className="space-y-1.5 rounded-xl border border-emerald-300/70 bg-white p-3 text-xs dark:border-emerald-500/30 dark:bg-chumbo-950/80">
                          <div className="text-[10px] font-bold uppercase tracking-wide text-slate-500 dark:text-slate-400">
                            Valor Líquido da Venda ({unitSimulation.unitBasis})
                          </div>
                          <div className="flex justify-between">
                            <span className="text-slate-600 dark:text-slate-400">Repasse líquido / un.</span>
                            <strong className="tabular-nums text-cyan-700 dark:text-laser-400">
                              {fmtMoney(unitSimulation.unitNetAfterChannel)}
                            </strong>
                          </div>
                          <div className="flex justify-between">
                            <span className="text-slate-600 dark:text-slate-400">(-) Custo produção 3D</span>
                            <strong className="tabular-nums text-slate-700 dark:text-slate-200">
                              -{fmtMoney(preview.operationalCost)}
                            </strong>
                          </div>
                          <div className="flex justify-between border-t border-slate-200 pt-1.5 dark:border-chumbo-800">
                            <span className="font-bold text-slate-900 dark:text-white">Lucro líquido / un.</span>
                            <strong
                              className={`tabular-nums font-black ${
                                unitSimulation.unitNetProfit < 0
                                  ? 'text-rose-600 dark:text-rose-400'
                                  : 'text-emerald-700 dark:text-emerald-400'
                              }`}
                            >
                              {fmtMoney(unitSimulation.unitNetProfit)} ({unitSimulation.unitMarginPct.toFixed(1)}%)
                            </strong>
                          </div>
                          {unitSimulation.periodUnits > 0 && (
                            <div className="mt-1 rounded-lg bg-slate-50 px-2 py-1.5 text-[11px] text-slate-600 dark:bg-chumbo-900 dark:text-slate-300">
                              No período ({unitSimulation.periodUnits} un.): custo total{' '}
                              <strong>{fmtMoney(unitSimulation.periodProdCost)}</strong> → lucro líquido{' '}
                              <strong
                                className={
                                  unitSimulation.periodNetProfit < 0
                                    ? 'text-rose-600 dark:text-rose-400'
                                    : 'text-emerald-700 dark:text-emerald-400'
                                }
                              >
                                {fmtMoney(unitSimulation.periodNetProfit)}
                              </strong>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  </div>
                </div>
              </>
            )}
          </div>

          {/* Footer */}
          <div className="sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t border-slate-200 bg-slate-50 px-5 py-3.5 dark:border-chumbo-800 dark:bg-chumbo-950">
            <button
              type="button"
              onClick={() => dialogRef.current?.close()}
              disabled={isSaving}
              className="rounded-xl border border-slate-300 bg-white px-4 py-2 text-xs font-bold text-slate-700 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800"
            >
              Cancelar
            </button>
            <button
              type="submit"
              disabled={isSaving || isLoadingInitial || preview.operationalCost <= 0}
              className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-emerald-700 disabled:opacity-50"
            >
              {isSaving ? <Loader2 className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
              <span>{isSaving ? 'Salvando...' : 'Salvar custo e atualizar relatório'}</span>
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
};

interface NumericInputProps {
  id: string;
  label: string;
  value: number;
  suffix: string;
  step?: string;
  onChange: (raw: string) => void;
}

const NumericInput: React.FC<NumericInputProps> = ({
  id,
  label,
  value,
  suffix,
  step = '0.01',
  onChange,
}) => (
  <div className="space-y-1">
    <label htmlFor={id} className="block text-[10px] font-mono font-bold uppercase text-slate-500 dark:text-slate-400">
      {label}
    </label>
    <div className="flex items-center rounded-xl border border-slate-300 bg-white shadow-xs focus-within:border-cyan-600 dark:border-chumbo-700 dark:bg-chumbo-950 dark:focus-within:border-laser-400">
      <input
        id={id}
        type="number"
        min="0"
        step={step}
        value={Number.isFinite(value) ? value : 0}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 w-full bg-transparent px-2.5 py-1.5 text-xs font-semibold tabular-nums text-slate-900 focus:outline-none dark:text-white"
      />
      <span className="shrink-0 pr-2 text-[10px] font-mono text-slate-400">{suffix}</span>
    </div>
  </div>
);
