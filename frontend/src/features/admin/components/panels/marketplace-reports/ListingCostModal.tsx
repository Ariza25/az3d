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
  Minus,
  Package,
  Plus,
  Save,
  Trash2,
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
  marketplace: 'mercadolivre' | 'shopee' | 'amazon';
  tenantId?: number;
  currency?: string;
  onClose: () => void;
  onSaved: (payload: {
    itemId: string;
    marketplace: 'mercadolivre' | 'shopee' | 'amazon';
    unitCost: number;
    result: PrintingPricingResult;
  }) => void;
}

interface KitPartItem {
  id: string;
  fileName: string;
  productWeightGrams: number;
  supportWeightGrams: number;
  printMinutes: number;
  quantity: number;
  thumbnailBase64?: string;
  isEstimated?: boolean;
  estimationNote?: string;
  dimensions?: string;
  material?: string;
  layerHeight?: string;
}

const round2 = (v: number) => Math.round((v || 0) * 100) / 100;

function parseSavedKitParts(rawSettings?: string): KitPartItem[] {
  if (!rawSettings) return [];
  try {
    const parsed = JSON.parse(rawSettings);
    const list = Array.isArray(parsed?.kit_parts) ? parsed.kit_parts : [];
    return list
      .filter((p: any) => p && typeof p.file_name === 'string')
      .map((p: any, idx: number) => ({
        id: `saved-${idx}-${p.file_name}`,
        fileName: String(p.file_name),
        productWeightGrams: Math.max(0, Number(p.product_weight_grams) || 0),
        supportWeightGrams: Math.max(0, Number(p.support_weight_grams) || 0),
        printMinutes: Math.max(0, Math.round(Number(p.print_minutes) || 0)),
        quantity: Math.max(1, Math.min(99, Math.round(Number(p.quantity) || 1))),
        isEstimated: Boolean(p.is_estimated),
        dimensions: typeof p.dimensions === 'string' ? p.dimensions : undefined,
        material: typeof p.material === 'string' ? p.material : undefined,
        layerHeight: typeof p.layer_height === 'string' ? p.layer_height : undefined,
      }));
  } catch {
    return [];
  }
}

function serializeKitParts(parts: KitPartItem[]): string {
  return JSON.stringify({
    kit_parts: parts.map((p) => ({
      file_name: p.fileName,
      product_weight_grams: round2(p.productWeightGrams),
      support_weight_grams: round2(p.supportWeightGrams),
      print_minutes: Math.round(p.printMinutes),
      quantity: p.quantity,
      is_estimated: Boolean(p.isEstimated),
      dimensions: p.dimensions || undefined,
      material: p.material || undefined,
      layer_height: p.layerHeight || undefined,
    })),
  });
}

function sumKitParts(parts: KitPartItem[]) {
  let productWeightGrams = 0;
  let supportWeightGrams = 0;
  let printMinutes = 0;
  let totalPieces = 0;
  for (const p of parts) {
    const qty = Math.max(1, p.quantity || 1);
    productWeightGrams += (p.productWeightGrams || 0) * qty;
    supportWeightGrams += (p.supportWeightGrams || 0) * qty;
    printMinutes += (p.printMinutes || 0) * qty;
    totalPieces += qty;
  }
  return {
    productWeightGrams: round2(productWeightGrams),
    supportWeightGrams: round2(supportWeightGrams),
    printMinutes: Math.round(printMinutes),
    totalPieces,
  };
}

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
  const [kitParts, setKitParts] = useState<KitPartItem[]>([]);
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
    setKitParts([]);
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
        const restoredParts = parseSavedKitParts((lookup.product as any)?.slicer_settings);
        if (restoredParts.length > 0) {
          setKitParts(restoredParts);
        }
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
            slicerSettings: (lookup.product as any)?.slicer_settings || undefined,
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
      const estFeeRate = marketplace === 'shopee' ? 0.2 : marketplace === 'amazon' ? 0.15 : 0.16;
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

  const syncInputFromKitParts = (nextParts: KitPartItem[]) => {
    setKitParts(nextParts);
    if (nextParts.length === 0) {
      setInput((prev) => ({
        ...prev,
        productWeightGrams: 0,
        supportWeightGrams: 0,
        printMinutes: 0,
        slicerSettings: undefined,
      }));
      return;
    }
    const totals = sumKitParts(nextParts);
    const first = nextParts[0];
    setInput((prev) => ({
      ...prev,
      productWeightGrams: totals.productWeightGrams,
      supportWeightGrams: totals.supportWeightGrams,
      printMinutes: totals.printMinutes,
      dimensions: nextParts.length === 1 ? first.dimensions || prev.dimensions : `${totals.totalPieces} peças no kit`,
      material: first.material || prev.material,
      layerHeight: first.layerHeight || prev.layerHeight,
      slicerSettings: serializeKitParts(nextParts),
    }));
  };

  const handleUpload3MFs = async (files: FileList | File[]) => {
    const validFiles = Array.from(files).filter((f) => f.name.toLowerCase().endsWith('.3mf'));
    if (validFiles.length === 0) {
      setError('Por favor, selecione um ou mais arquivos com extensão .3mf.');
      return;
    }
    setIsParsing3MF(true);
    setError(null);
    try {
      const parsedResults: Parsed3MFResult[] = [];
      for (const file of validFiles) {
        const parsed = await api.parse3MF(file, tenantId);
        parsedResults.push(parsed);
      }
      const addedParts: KitPartItem[] = parsedResults.map((parsed, idx) => ({
        id: `${Date.now()}-${idx}-${parsed.file_name}`,
        fileName: parsed.file_name,
        productWeightGrams: parsed.product_weight_grams || 0,
        supportWeightGrams: parsed.support_weight_grams || 0,
        printMinutes: parsed.print_minutes || 0,
        quantity: 1,
        thumbnailBase64: parsed.thumbnail_base64,
        isEstimated: parsed.is_estimated,
        estimationNote: parsed.estimation_note,
        dimensions: parsed.dimensions,
        material: parsed.material,
        layerHeight: parsed.layer_height,
      }));
      syncInputFromKitParts([...kitParts, ...addedParts]);
    } catch (err: any) {
      setError(err.message || 'Falha ao ler arquivo .3mf.');
    } finally {
      setIsParsing3MF(false);
    }
  };

  const handlePartQuantityChange = (partId: string, nextQty: number) => {
    const safeQty = Math.max(1, Math.min(99, Math.round(nextQty) || 1));
    const updated = kitParts.map((p) => (p.id === partId ? { ...p, quantity: safeQty } : p));
    syncInputFromKitParts(updated);
  };

  const handleRemovePart = (partId: string) => {
    syncInputFromKitParts(kitParts.filter((p) => p.id !== partId));
  };

  const kitTotals = useMemo(() => sumKitParts(kitParts), [kitParts]);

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
                      : marketplace === 'amazon'
                        ? 'bg-sky-100 text-sky-900 dark:bg-sky-500/20 dark:text-sky-200'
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
                Anexe 1 arquivo .3MF (item único) ou vários .3MF (para kits) e confirme kWh e embalagem. O relatório multiplica automaticamente pelas unidades vendidas.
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

            {linkedInfo && kitParts.length === 0 && (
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
                {/* 1. Upload 1 or multiple .3MF (single item or Kit) */}
                <div className="space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-1">
                    <span className="text-[11px] font-bold uppercase tracking-wide text-slate-600 dark:text-slate-300">
                      1. Anexar .3MF (1 arquivo ou vários para montar um Kit)
                    </span>
                    <span className="text-[10px] text-slate-400">Até 25 MB/arquivo · aceita vários .3mf simultâneos</span>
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
                      if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                        void handleUpload3MFs(e.dataTransfer.files);
                      }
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
                      multiple
                      className="hidden"
                      onChange={(e) => {
                        if (e.target.files && e.target.files.length > 0) {
                          void handleUpload3MFs(e.target.files);
                        }
                        e.target.value = '';
                      }}
                    />
                    {isParsing3MF ? (
                      <div className="flex items-center gap-2 text-xs font-bold text-cyan-700 dark:text-laser-400">
                        <Loader2 className="h-4 w-4 animate-spin" />
                        <span>Analisando geometria e perfil do(s) .3MF...</span>
                      </div>
                    ) : (
                      <button
                        type="button"
                        autoFocus
                        onClick={() => fileInputRef.current?.click()}
                        className="inline-flex items-center gap-2 rounded-xl bg-cyan-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-cyan-700 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
                      >
                        <FileUp className="h-4 w-4" aria-hidden="true" />
                        <span>
                          {kitParts.length > 0
                            ? '+ Adicionar outro .3MF (compor kit)'
                            : 'Selecionar ou arrastar .3MF (1 ou mais)'}
                        </span>
                      </button>
                    )}
                    <span className="mt-1.5 text-[11px] text-slate-500 dark:text-slate-400">
                      Para kits com 3 vasos diferentes, anexe os 3 arquivos .3MF. Para 3 iguais, anexe 1 e mude a quantidade para 3×.
                    </span>
                  </div>

                  {kitParts.length > 0 && (
                    <div className="space-y-2 rounded-xl border border-cyan-300 bg-cyan-50/70 p-3 dark:border-laser-500/40 dark:bg-laser-500/10">
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] font-bold text-cyan-950 dark:text-laser-200">
                        <span>
                          {kitParts.length === 1 && kitTotals.totalPieces === 1
                            ? 'Peça anexada (.3MF)'
                            : `Composição do Kit (${kitParts.length} arquivo(s) · ${kitTotals.totalPieces} peças por kit)`}
                        </span>
                        <span className="font-mono">
                          Total: {(kitTotals.productWeightGrams + kitTotals.supportWeightGrams).toFixed(1)}g ·{' '}
                          {formatPrintDuration(kitTotals.printMinutes)}
                        </span>
                      </div>

                      <ul className="space-y-2">
                        {kitParts.map((part) => {
                          const unitGrams = round2(part.productWeightGrams + part.supportWeightGrams);
                          return (
                            <li
                              key={part.id}
                              className="rounded-lg border border-slate-200 bg-white p-2.5 text-xs dark:border-chumbo-700 dark:bg-chumbo-950/80"
                            >
                              <div className="flex items-center gap-2.5">
                                {part.thumbnailBase64 && (
                                  <img
                                    src={part.thumbnailBase64}
                                    alt={`Miniatura do modelo ${part.fileName}`}
                                    width={44}
                                    height={44}
                                    loading="lazy"
                                    className="h-11 w-11 shrink-0 rounded-md border border-slate-200 bg-white object-contain dark:border-chumbo-700 dark:bg-chumbo-900"
                                  />
                                )}
                                <div className="min-w-0 flex-1">
                                  <div className="flex flex-wrap items-center gap-1.5">
                                    <strong className="truncate text-slate-900 dark:text-white">{part.fileName}</strong>
                                    <span
                                      className={`rounded px-1.5 py-0.5 text-[10px] font-bold ${
                                        part.isEstimated
                                          ? 'bg-amber-100 text-amber-900 dark:bg-amber-500/20 dark:text-amber-200'
                                          : 'bg-emerald-100 text-emerald-900 dark:bg-emerald-500/20 dark:text-emerald-200'
                                      }`}
                                    >
                                      {part.isEstimated ? 'Estimativa geométrica' : 'Fatiamento exato'}
                                    </span>
                                  </div>
                                  <div className="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">
                                    <span>
                                      1×: <strong>{unitGrams}g</strong> ({formatPrintDuration(part.printMinutes)})
                                    </span>
                                    {part.quantity > 1 && (
                                      <span className="text-cyan-700 dark:text-laser-400">
                                        {part.quantity}×: <strong>{round2(unitGrams * part.quantity)}g</strong> (
                                        {formatPrintDuration(part.printMinutes * part.quantity)})
                                      </span>
                                    )}
                                    {part.material && <span>{part.material}</span>}
                                  </div>
                                </div>

                                <div className="flex shrink-0 items-center gap-1">
                                  <button
                                    type="button"
                                    aria-label={`Diminuir quantidade de ${part.fileName}`}
                                    disabled={part.quantity <= 1}
                                    onClick={() => handlePartQuantityChange(part.id, part.quantity - 1)}
                                    className="flex h-7 w-7 items-center justify-center rounded-lg border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 disabled:opacity-40 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                                  >
                                    <Minus className="h-3 w-3" aria-hidden="true" />
                                  </button>
                                  <span
                                    className="min-w-[28px] text-center font-mono text-xs font-extrabold text-slate-900 dark:text-white"
                                    aria-label={`Quantidade de ${part.fileName}: ${part.quantity}`}
                                  >
                                    {part.quantity}×
                                  </span>
                                  <button
                                    type="button"
                                    aria-label={`Aumentar quantidade de ${part.fileName}`}
                                    onClick={() => handlePartQuantityChange(part.id, part.quantity + 1)}
                                    className="flex h-7 w-7 items-center justify-center rounded-lg border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                                  >
                                    <Plus className="h-3 w-3" aria-hidden="true" />
                                  </button>
                                  <button
                                    type="button"
                                    aria-label={`Remover ${part.fileName}`}
                                    onClick={() => handleRemovePart(part.id)}
                                    className="ml-1 flex h-7 w-7 items-center justify-center rounded-lg border border-rose-200 bg-rose-50 text-rose-600 hover:bg-rose-100 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                                  </button>
                                </div>
                              </div>
                              {part.isEstimated && part.estimationNote && (
                                <p className="mt-1.5 rounded border border-amber-300/70 bg-amber-50 px-2 py-1 text-[10px] text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
                                  {part.estimationNote}
                                </p>
                              )}
                            </li>
                          );
                        })}
                      </ul>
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
                          label="Embalagem (envio)"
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
