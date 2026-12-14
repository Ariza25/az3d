import React, { useEffect, useId, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  ClipboardCheck,
  Code2,
  ExternalLink,
  FileJson,
  History,
  ImagePlus,
  Layers,
  Link2,
  Package,
  RefreshCw,
  Send,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Upload,
} from 'lucide-react';
import {
  HubComplianceReport,
  HubListingTemplate,
  HubMarketplaceID,
  HubMarketplaceInfo,
  HubPictureInput,
  HubPreparedListing,
  HubPublishLog,
  HubPublishProductRequest,
  HubPublishResult,
  HubValidationResult,
  HubVariationInput,
  Product,
} from '../../../../types';
import { api } from '../../../../services/api';

interface MarketplacePublisherPanelProps {
  tenantId?: number;
  products?: Product[];
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

type PublisherTab = 'templates' | 'publish' | 'history';

const MARKETPLACE_LABELS: Record<HubMarketplaceID, string> = {
  mercadolivre: 'Mercado Livre',
  shopee: 'Shopee',
  amazon: 'Amazon',
};

const MODEL_BADGES: Record<string, string> = {
  user_products: 'User Products (MLBU)',
  legacy: 'ML Legado',
  shopee_v2: 'Shopee v2',
  amazon_sp_api_2021_08_01: 'Amazon SP-API',
};

const formatDateTime = (iso?: string) => {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' });
};

export const MarketplacePublisherPanel: React.FC<MarketplacePublisherPanelProps> = ({
  tenantId,
  products = [],
  onMessage,
}) => {
  const uid = useId();
  const [marketplace, setMarketplace] = useState<HubMarketplaceID>('mercadolivre');
  const [activeTab, setActiveTab] = useState<PublisherTab>('templates');

  const [hubStatus, setHubStatus] = useState<HubMarketplaceInfo[]>([]);
  const [templates, setTemplates] = useState<HubListingTemplate[]>([]);
  const [history, setHistory] = useState<HubPublishLog[]>([]);
  const [loading, setLoading] = useState(false);
  const [busyAction, setBusyAction] = useState<string | null>(null);

  // Import Template state
  const [importMode, setImportMode] = useState<'reference' | 'json'>('reference');
  const [importName, setImportName] = useState('');
  const [importRef, setImportRef] = useState('');
  const [parsedPreview, setParsedPreview] = useState<Record<string, any> | null>(null);
  const [rawJsonText, setRawJsonText] = useState('');
  const [rawDescription, setRawDescription] = useState('');
  const [rawSourceUrl, setRawSourceUrl] = useState('');
  const [forceUserProducts, setForceUserProducts] = useState(false);

  // Category Attributes inspector
  const [categoryAttrs, setCategoryAttrs] = useState<Array<Record<string, any>>>([]);
  const [inspectedCategory, setInspectedCategory] = useState('');

  // Publish state
  const [selectedTemplateId, setSelectedTemplateId] = useState('');
  const [selectedProductId, setSelectedProductId] = useState<number | ''>('');
  const [title, setTitle] = useState('');
  const [familyName, setFamilyName] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [price, setPrice] = useState('');
  const [quantity, setQuantity] = useState('5');
  const [sku, setSku] = useState('');
  const [gtin, setGtin] = useState('');
  const [listingTypeId, setListingTypeId] = useState('');
  const [description, setDescription] = useState('');
  const [pictures, setPictures] = useState<HubPictureInput[]>([]);
  const [pictureUrlInput, setPictureUrlInput] = useState('');
  const [extraAttrs, setExtraAttrs] = useState<Array<{ id: string; value_name: string }>>([]);
  const [allowReusePictures, setAllowReusePictures] = useState(false);
  const [allowReuseGtin, setAllowReuseGtin] = useState(false);

  // Shopee-specific controls
  const [shopeeItemStatus, setShopeeItemStatus] = useState<'UNLIST' | 'NORMAL'>('UNLIST');
  const [shopeeWeight, setShopeeWeight] = useState('');
  const [shopeePkgLength, setShopeePkgLength] = useState('');
  const [shopeePkgWidth, setShopeePkgWidth] = useState('');
  const [shopeePkgHeight, setShopeePkgHeight] = useState('');
  const [shopeeLogistics, setShopeeLogistics] = useState<
    Array<{ logistic_id: number; logistic_name?: string; enabled: boolean; is_free?: boolean }>
  >([]);
  const [variationTierName, setVariationTierName] = useState('Cor');
  const [variations, setVariations] = useState<
    Array<{ name: string; sku: string; price: string; stock: string; image_id: string }>
  >([]);

  // Amazon BR-specific controls
  const [amazonBrand, setAmazonBrand] = useState('Genérico');
  const [amazonGtinExemption, setAmazonGtinExemption] = useState(false);
  const [amazonBulletPoints, setAmazonBulletPoints] = useState('');
  const [amazonCondition, setAmazonCondition] = useState<'new' | 'used'>('new');
  const [amazonPkgWeightGrams, setAmazonPkgWeightGrams] = useState('');
  const [amazonPkgLength, setAmazonPkgLength] = useState('');
  const [amazonPkgWidth, setAmazonPkgWidth] = useState('');
  const [amazonPkgHeight, setAmazonPkgHeight] = useState('');

  // Results
  const [previewResult, setPreviewResult] = useState<HubPreparedListing | null>(null);
  const [validationResult, setValidationResult] = useState<HubValidationResult | null>(null);
  const [publishResult, setPublishResult] = useState<HubPublishResult | null>(null);

  const currentMpInfo = useMemo(
    () => hubStatus.find((m) => m.id === marketplace),
    [hubStatus, marketplace],
  );

  const filteredTemplates = useMemo(
    () => templates.filter((t) => t.marketplace === marketplace),
    [templates, marketplace],
  );

  const selectedTemplate = useMemo(
    () => templates.find((t) => t.id === selectedTemplateId) || null,
    [templates, selectedTemplateId],
  );

  const loadAll = async () => {
    if (!tenantId) return;
    setLoading(true);
    try {
      const [statusRes, tplRes, histRes] = await Promise.all([
        api.getHubStatus(tenantId).catch(() => ({ marketplaces: [] })),
        api.listHubTemplates(undefined, tenantId),
        api.listHubPublishHistory(undefined, 50, tenantId),
      ]);
      setHubStatus(statusRes.marketplaces || []);
      setTemplates(tplRes.templates || []);
      setHistory(histRes.logs || []);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao carregar o publicador.' });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadAll();
  }, [tenantId]);

  const handleSelectTemplateForPublish = (tpl: HubListingTemplate) => {
    setMarketplace(tpl.marketplace);
    setSelectedTemplateId(tpl.id);
    setCategoryId(tpl.category_id || '');
    setFamilyName(String(tpl.sanitized_payload?.family_name || ''));
    if (tpl.marketplace === 'amazon') {
      const attrs = tpl.sanitized_payload?.attributes || {};
      const amzTitle = attrs?.item_name?.[0]?.value || '';
      const amzPrice = attrs?.purchasable_offer?.[0]?.our_price?.[0]?.schedule?.[0]?.value_with_tax;
      const amzDesc = tpl.description || attrs?.product_description?.[0]?.value || '';
      const amzBrand = attrs?.brand?.[0]?.value || 'Genérico';
      const amzExempt = Boolean(attrs?.supplier_declared_has_product_identifier_exemption?.[0]?.value);
      const amzBullets = Array.isArray(attrs?.bullet_point)
        ? attrs.bullet_point
            .map((b: any) => (typeof b?.value === 'string' ? b.value.trim() : ''))
            .filter(Boolean)
            .join('\n')
        : '';
      const pkgWeight = attrs?.item_package_weight?.[0]?.value;
      const pkgDim = attrs?.item_package_dimensions?.[0];

      setTitle(String(amzTitle));
      setPrice(amzPrice != null ? String(amzPrice) : '');
      setListingTypeId('');
      setDescription(String(amzDesc));
      setAmazonBrand(String(amzBrand));
      setAmazonGtinExemption(amzExempt);
      setAmazonBulletPoints(amzBullets);
      setAmazonCondition('new');
      setAmazonPkgWeightGrams(pkgWeight != null ? String(pkgWeight) : '');
      setAmazonPkgLength(pkgDim?.length?.value != null ? String(pkgDim.length.value) : '');
      setAmazonPkgWidth(pkgDim?.width?.value != null ? String(pkgDim.width.value) : '');
      setAmazonPkgHeight(pkgDim?.height?.value != null ? String(pkgDim.height.value) : '');
    } else {
      setTitle(String(tpl.sanitized_payload?.title || tpl.sanitized_payload?.item_name || ''));
      setPrice(
        tpl.sanitized_payload?.price != null
          ? String(tpl.sanitized_payload.price)
          : tpl.sanitized_payload?.original_price != null
            ? String(tpl.sanitized_payload.original_price)
            : '',
      );
      setListingTypeId(String(tpl.sanitized_payload?.listing_type_id || ''));
      setDescription(tpl.description || '');
    }
    setPictures([]);
    if (tpl.marketplace === 'shopee') {
      const w = tpl.sanitized_payload?.weight;
      setShopeeWeight(w != null ? String(w) : '');
      const dim = tpl.sanitized_payload?.dimension;
      setShopeePkgLength(dim?.package_length != null ? String(dim.package_length) : '');
      setShopeePkgWidth(dim?.package_width != null ? String(dim.package_width) : '');
      setShopeePkgHeight(dim?.package_height != null ? String(dim.package_height) : '');
      const rawLog = Array.isArray(tpl.sanitized_payload?.logistic_info)
        ? tpl.sanitized_payload.logistic_info
        : [];
      setShopeeLogistics(
        rawLog
          .filter((l: any) => Number(l?.logistic_id) > 0)
          .map((l: any) => ({
            logistic_id: Number(l.logistic_id),
            logistic_name: l.logistic_name ? String(l.logistic_name) : undefined,
            enabled: Boolean(l.enabled),
            is_free: Boolean(l.is_free),
          })),
      );
      setShopeeItemStatus('UNLIST');
      setVariationTierName('Cor');
      setVariations([]);
    }
    setPreviewResult(null);
    setValidationResult(null);
    setPublishResult(null);
    setActiveTab('publish');
  };

  const handleFillFromAZ3DProduct = (productIdStr: string) => {
    if (!productIdStr) {
      setSelectedProductId('');
      return;
    }
    const id = Number(productIdStr);
    setSelectedProductId(id);
    const prod = products.find((p) => p.id === id);
    if (!prod) return;

    if (selectedTemplate?.model_type === 'user_products') {
      setFamilyName(prod.title.slice(0, 60));
      setTitle('');
    } else {
      setTitle(prod.title.slice(0, marketplace === 'mercadolivre' ? 60 : 120));
    }
    setPrice(prod.price ? String(prod.price) : '');
    setQuantity(String(Math.max(1, prod.stock_qty || 1)));
    setSku(prod.sku || `AZ3D-${prod.id}`);
    setDescription(prod.description || '');

    if (prod.image_url && /^https?:\/\//i.test(prod.image_url)) {
      setPictures([{ source: prod.image_url }]);
    }
  };

  const handleParseReference = async () => {
    if (!importRef.trim()) return;
    setBusyAction('parse');
    try {
      const parsed = await api.parseHubUrl(marketplace, importRef.trim(), tenantId);
      setParsedPreview(parsed);
    } catch (err: any) {
      setParsedPreview(null);
      onMessage({ type: 'error', text: err.message || 'Não foi possível extrair IDs da referência.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleImportTemplate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusyAction('import');
    try {
      let created: HubListingTemplate;
      if (importMode === 'reference') {
        if (!importRef.trim()) {
          throw new Error('Informe a URL ou ID do anúncio modelo.');
        }
        created = await api.importHubTemplateByReference(
          {
            marketplace,
            name: importName.trim() || undefined,
            reference: importRef.trim(),
          },
          tenantId,
        );
      } else {
        if (!rawJsonText.trim()) {
          throw new Error('Cole o JSON bruto do anúncio modelo.');
        }
        let parsedJson: Record<string, any>;
        try {
          parsedJson = JSON.parse(rawJsonText);
        } catch {
          throw new Error('O texto colado em JSON bruto não é um JSON válido.');
        }
        created = await api.importHubTemplateByJSON(
          {
            marketplace,
            name: importName.trim() || undefined,
            description: rawDescription.trim() || undefined,
            source_url: rawSourceUrl.trim() || undefined,
            force_user_products: marketplace === 'mercadolivre' ? forceUserProducts || undefined : undefined,
            raw_listing_json: parsedJson,
          },
          tenantId,
        );
      }
      setTemplates((prev) => [created, ...prev.filter((t) => t.id !== created.id)]);
      setImportName('');
      setImportRef('');
      setRawJsonText('');
      setRawDescription('');
      setRawSourceUrl('');
      setParsedPreview(null);
      onMessage({ type: 'success', text: `Molde "${created.name}" (${created.id}) importado com sucesso!` });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha ao importar molde.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleDeleteTemplate = async (tpl: HubListingTemplate) => {
    if (!window.confirm(`Excluir o molde "${tpl.name}"?`)) return;
    setBusyAction(`del_${tpl.id}`);
    try {
      await api.deleteHubTemplate(tpl.id, tenantId);
      setTemplates((prev) => prev.filter((item) => item.id !== tpl.id));
      if (selectedTemplateId === tpl.id) setSelectedTemplateId('');
      onMessage({ type: 'success', text: `Molde "${tpl.name}" removido.` });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao excluir molde.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleInspectCategoryAttrs = async (catId: string, mp: HubMarketplaceID = marketplace) => {
    if (!catId) return;
    setBusyAction('attrs');
    try {
      if (mp === 'mercadolivre') {
        const res = await api.getHubMLCategoryAttributes(catId, true, tenantId);
        setInspectedCategory(catId);
        setCategoryAttrs(res.attributes || []);
      } else if (mp === 'shopee') {
        const res = await api.getHubShopeeCategoryAttributes(catId, 'pt-BR', tenantId);
        const list = Array.isArray(res?.response?.attribute_list)
          ? res.response.attribute_list
          : Array.isArray(res?.attribute_list)
            ? res.attribute_list
            : [];
        setInspectedCategory(catId);
        setCategoryAttrs(
          list.map((a: any) => ({
            id: a.attribute_id,
            name: a.display_attribute_name || a.original_attribute_name || '',
            mandatory: Boolean(a.is_mandatory),
          })),
        );
      } else {
        const res = await api.getHubAmazonProductTypeDefinition(catId, tenantId);
        const groups = res?.propertyGroups && typeof res.propertyGroups === 'object' ? res.propertyGroups : {};
        const extracted: Array<Record<string, any>> = [];
        for (const [groupKey, groupVal] of Object.entries<any>(groups)) {
          const propNames: string[] = Array.isArray(groupVal?.propertyNames) ? groupVal.propertyNames : [];
          for (const prop of propNames) {
            extracted.push({
              id: prop,
              name: groupVal?.title || groupKey,
            });
          }
        }
        setInspectedCategory(catId);
        setCategoryAttrs(extracted.slice(0, 60));
      }
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao buscar atributos da categoria.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleLoadShopeeLogistics = async () => {
    setBusyAction('logistics');
    try {
      const res = await api.getHubShopeeLogistics(tenantId);
      const list = Array.isArray(res?.response?.logistics_channel_list)
        ? res.response.logistics_channel_list
        : [];
      const mapped = list
        .filter((c: any) => Number(c?.logistics_channel_id) > 0)
        .map((c: any) => ({
          logistic_id: Number(c.logistics_channel_id),
          logistic_name: String(c.logistics_channel_name || `Canal ${c.logistics_channel_id}`),
          enabled: Boolean(c.enabled),
          is_free: false,
        }));
      if (mapped.length === 0) {
        onMessage({ type: 'error', text: 'Nenhum canal logístico retornado pela Shopee.' });
        return;
      }
      setShopeeLogistics(mapped);
      onMessage({ type: 'success', text: `${mapped.length} canal(is) logístico(s) carregado(s) da Shopee.` });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao carregar logística da Shopee.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleUploadVariationPicture = async (idx: number, e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file || marketplace !== 'shopee') return;
    setBusyAction(`upload_var_${idx}`);
    try {
      const uploaded = await api.uploadHubPicture('shopee', file, tenantId);
      const picId = String(
        uploaded?.id || uploaded?.image_id || uploaded?.response?.image_info?.image_id || '',
      ).trim();
      if (!picId) {
        throw new Error('A Shopee não retornou o image_id da foto da variação.');
      }
      setVariations((prev) => prev.map((v, i) => (i === idx ? { ...v, image_id: picId } : v)));
      onMessage({ type: 'success', text: `Foto da variação enviada (ID: ${picId}).` });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha no upload da foto da variação.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleUploadPicture = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setBusyAction('upload');
    try {
      const uploaded = await api.uploadHubPicture(marketplace, file, tenantId);
      const picId =
        String(uploaded?.id || uploaded?.image_id || uploaded?.response?.image_info?.image_id || '').trim();
      const picUrl = String(uploaded?.secure_url || uploaded?.url || '').trim();
      if (picId) {
        setPictures((prev) => [...prev, { id: picId }]);
        onMessage({ type: 'success', text: `Imagem enviada ao ${MARKETPLACE_LABELS[marketplace]} (ID: ${picId}).` });
      } else if (picUrl) {
        setPictures((prev) => [...prev, { source: picUrl }]);
        onMessage({ type: 'success', text: `Imagem enviada ao ${MARKETPLACE_LABELS[marketplace]}.` });
      } else {
        onMessage({ type: 'success', text: 'Upload concluído — verifique o retorno.' });
      }
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha no upload de imagem.' });
    } finally {
      setBusyAction(null);
    }
  };

  const buildPublishPayload = (): HubPublishProductRequest => {
    if (!selectedTemplateId) {
      throw new Error('Selecione um molde salvo antes de continuar.');
    }
    const req: HubPublishProductRequest = {
      marketplace,
      template_id: selectedTemplateId,
      allow_reuse_template_pictures: allowReusePictures,
      allow_reuse_template_gtin: allowReuseGtin,
    };
    if (selectedTemplate?.model_type === 'user_products') {
      if (familyName.trim()) req.family_name = familyName.trim();
      if (title.trim()) req.title = title.trim();
    } else if (title.trim()) {
      req.title = title.trim();
    }
    if (categoryId.trim()) req.category_id = categoryId.trim();
    if (price.trim()) {
      const parsedPrice = Number(price.replace(',', '.'));
      if (!Number.isNaN(parsedPrice)) req.price = parsedPrice;
    }
    if (quantity.trim()) {
      const parsedQty = parseInt(quantity, 10);
      if (!Number.isNaN(parsedQty)) req.available_quantity = parsedQty;
    }
    if (sku.trim()) req.sku = sku.trim();
    if (gtin.trim()) req.gtin = gtin.trim();
    if (listingTypeId.trim()) req.listing_type_id = listingTypeId.trim();
    if (description.trim()) req.description = description.trim();
    if (pictures.length > 0) req.pictures = pictures;
    const cleanAttrs = extraAttrs
      .filter((a) => a.id.trim() && a.value_name.trim())
      .map((a) => ({ id: a.id.trim(), value_name: a.value_name.trim() }));
    if (cleanAttrs.length > 0) req.attributes = cleanAttrs;

    if (marketplace === 'shopee') {
      req.item_status = shopeeItemStatus;
      const extra: Record<string, any> = {};
      if (shopeeWeight.trim()) {
        const w = Number(shopeeWeight.replace(',', '.'));
        if (!Number.isNaN(w) && w > 0) extra.weight = w;
      }
      const pLen = parseInt(shopeePkgLength, 10);
      const pWid = parseInt(shopeePkgWidth, 10);
      const pHei = parseInt(shopeePkgHeight, 10);
      if (pLen > 0 && pWid > 0 && pHei > 0) {
        extra.dimension = {
          package_length: pLen,
          package_width: pWid,
          package_height: pHei,
        };
      }
      if (shopeeLogistics.length > 0) {
        extra.logistic_info = shopeeLogistics.map((l) => ({
          logistic_id: l.logistic_id,
          enabled: l.enabled,
          is_free: Boolean(l.is_free),
        }));
      }
      if (Object.keys(extra).length > 0) {
        req.extra_fields = extra;
      }

      const cleanVars: HubVariationInput[] = variations
        .filter((v) => v.name.trim())
        .map((v) => {
          const entry: HubVariationInput = { name: v.name.trim() };
          if (v.sku.trim()) entry.sku = v.sku.trim();
          if (v.price.trim()) {
            const pVal = Number(v.price.replace(',', '.'));
            if (!Number.isNaN(pVal) && pVal > 0) entry.price = pVal;
          }
          if (v.stock.trim()) {
            const sVal = parseInt(v.stock, 10);
            if (!Number.isNaN(sVal) && sVal >= 0) entry.stock = sVal;
          }
          if (v.image_id.trim()) entry.image_id = v.image_id.trim();
          return entry;
        });
      if (cleanVars.length > 0) {
        req.variation_tier_name = variationTierName.trim() || 'Cor';
        req.variations = cleanVars;
      }
    }

    if (marketplace === 'amazon') {
      req.condition = amazonCondition;
      const extra: Record<string, any> = {};
      if (amazonBrand.trim()) {
        extra.brand = amazonBrand.trim();
      }
      if (amazonGtinExemption && !gtin.trim()) {
        extra.gtin_exemption = true;
      }
      const bullets = amazonBulletPoints
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean)
        .slice(0, 5);
      if (bullets.length > 0) {
        extra.bullet_points = bullets;
      }
      if (amazonPkgWeightGrams.trim()) {
        const w = Number(amazonPkgWeightGrams.replace(',', '.'));
        if (!Number.isNaN(w) && w > 0) extra.package_weight_grams = w;
      }
      const pLen = Number(amazonPkgLength.replace(',', '.'));
      const pWid = Number(amazonPkgWidth.replace(',', '.'));
      const pHei = Number(amazonPkgHeight.replace(',', '.'));
      if (pLen > 0 && pWid > 0 && pHei > 0) {
        extra.package_dimensions_cm = {
          length: pLen,
          width: pWid,
          height: pHei,
        };
      }
      if (Object.keys(extra).length > 0) {
        req.extra_fields = extra;
      }
    }
    return req;
  };

  const handleRunPreview = async () => {
    setBusyAction('preview');
    setValidationResult(null);
    setPublishResult(null);
    try {
      const payload = buildPublishPayload();
      const res = await api.previewHubListing(payload, tenantId);
      setPreviewResult(res);
      onMessage({
        type: res.compliance.passed ? 'success' : 'error',
        text: res.compliance.passed
          ? 'Compliance local aprovado! Pronto para Dry-Run ou publicação.'
          : `Compliance local encontrou ${res.compliance.errors?.length || 0} bloqueio(s).`,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro no preview.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleRunValidate = async () => {
    setBusyAction('validate');
    setPublishResult(null);
    try {
      const payload = buildPublishPayload();
      const res = await api.validateHubListing(payload, tenantId);
      setValidationResult(res);
      setPreviewResult({
        marketplace: res.marketplace,
        template_id: res.template_id,
        payload: res.payload,
        description: res.description,
        compliance: res.compliance,
      });
      void api.listHubPublishHistory(undefined, 50, tenantId).then((h) => setHistory(h.logs || []));
      onMessage({
        type: res.valid ? 'success' : 'error',
        text: res.valid
          ? 'Validação oficial (Dry-Run) aprovada sem erros!'
          : 'A validação encontrou pendências — veja os detalhes abaixo.',
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha na validação remota.' });
    } finally {
      setBusyAction(null);
    }
  };

  const handleRunPublish = async (e: React.FormEvent) => {
    e.preventDefault();
    const shopeeModeLabel =
      marketplace === 'shopee'
        ? shopeeItemStatus === 'UNLIST'
          ? ' em modo Rascunho/Oculto (UNLIST)'
          : ' ATIVO AO VIVO (NORMAL)'
        : '';
    if (
      !window.confirm(
        `Publicar este anúncio no ${MARKETPLACE_LABELS[marketplace]}${shopeeModeLabel}? A pré-validação oficial será executada automaticamente antes de publicar.`,
      )
    ) {
      return;
    }
    setBusyAction('publish');
    try {
      const payload = buildPublishPayload();
      const res = await api.publishHubListing(payload, tenantId);
      setPublishResult(res);
      void api.listHubPublishHistory(undefined, 50, tenantId).then((h) => setHistory(h.logs || []));
      onMessage({
        type: 'success',
        text: `Anúncio publicado com sucesso! ID: ${res.external_item_id || res.log_id}`,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha ao publicar anúncio.' });
    } finally {
      setBusyAction(null);
    }
  };

  const activeCompliance: HubComplianceReport | null =
    publishResult?.compliance || validationResult?.compliance || previewResult?.compliance || null;

  return (
    <div className="space-y-6">
      {/* Header */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <Layers className="h-5 w-5 text-cyan-600 dark:text-laser-400" />
              <h2 className="text-base font-extrabold text-slate-900 dark:text-white">
                Publicador de Anúncios & Moldes
              </h2>
            </div>
            <p className="mt-1 text-xs text-slate-600 dark:text-slate-400">
              Importe anúncios publicados como molde limpo (com suporte a User Products MLBU, Shopee v2 e Amazon SP-API),
              valide diretrizes de compliance e publique direto usando a conexão OAuth da sua loja.
            </p>
          </div>

          <button
            type="button"
            onClick={() => void loadAll()}
            disabled={loading}
            className="inline-flex items-center gap-2 self-start rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-xs font-bold text-slate-700 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-200 dark:hover:bg-chumbo-700"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            Atualizar
          </button>
        </div>

        {/* Marketplace Switcher + Live Connection Status */}
        <div className="mt-4 flex flex-wrap items-center gap-2">
          {(['mercadolivre', 'shopee', 'amazon'] as HubMarketplaceID[]).map((mp) => {
            const info = hubStatus.find((s) => s.id === mp);
            const active = marketplace === mp;
            return (
              <button
                key={mp}
                type="button"
                onClick={() => {
                  setMarketplace(mp);
                  setParsedPreview(null);
                  setCategoryAttrs([]);
                }}
                aria-pressed={active}
                className={`flex items-center gap-2 rounded-xl border px-3.5 py-2 text-xs font-bold transition ${
                  active
                    ? 'border-cyan-600 bg-cyan-600 text-white shadow-sm dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                    : 'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-800/70 dark:text-slate-300 dark:hover:bg-chumbo-800'
                }`}
              >
                <span>{MARKETPLACE_LABELS[mp]}</span>
                <span
                  className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-extrabold ${
                    info?.authenticated
                      ? active
                        ? 'bg-white/20 text-white dark:bg-chumbo-950/20 dark:text-chumbo-950'
                        : 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                      : active
                        ? 'bg-white/20 text-white dark:bg-chumbo-950/20 dark:text-chumbo-950'
                        : 'bg-slate-200 text-slate-600 dark:bg-chumbo-700 dark:text-slate-400'
                  }`}
                >
                  {info?.authenticated ? 'Conectado' : 'Offline/JSON'}
                </span>
              </button>
            );
          })}
        </div>

        {currentMpInfo && !currentMpInfo.authenticated && (
          <div
            role="status"
            className="mt-3 flex items-start gap-2 rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
          >
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>
              <strong>{MARKETPLACE_LABELS[marketplace]}</strong> ainda não está conectado neste tenant. Você já pode
              importar moldes por <strong>JSON bruto</strong> e testar o <strong>Compliance Offline</strong>; para
              importar por URL, subir fotos e publicar ao vivo, conecte a conta na aba <strong>Conexões & Sync</strong>.
            </span>
          </div>
        )}
      </section>

      {/* Sub-tabs */}
      <div
        role="tablist"
        aria-label="Etapas do publicador de anúncios"
        className="flex items-center gap-1.5 overflow-x-auto rounded-2xl border border-slate-200 bg-white p-1.5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60"
      >
        {(
          [
            { id: 'templates', label: `Moldes (${filteredTemplates.length})`, icon: <FileJson className="h-4 w-4" /> },
            { id: 'publish', label: 'Montar, Validar & Publicar', icon: <Send className="h-4 w-4" /> },
            { id: 'history', label: `Histórico (${history.length})`, icon: <History className="h-4 w-4" /> },
          ] as Array<{ id: PublisherTab; label: string; icon: React.ReactNode }>
        ).map((tab) => {
          const isSelected = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={isSelected}
              onClick={() => setActiveTab(tab.id)}
              className={`relative flex items-center gap-2 whitespace-nowrap rounded-xl px-4 py-2 text-xs font-bold transition ${
                isSelected
                  ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                  : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-chumbo-800 dark:hover:text-white'
              }`}
            >
              {tab.icon}
              <span>{tab.label}</span>
            </button>
          );
        })}
      </div>

      {/* TAB 1: TEMPLATES */}
      {activeTab === 'templates' && (
        <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
          {/* Import Form */}
          <form
            onSubmit={handleImportTemplate}
            aria-labelledby={`${uid}-import-heading`}
            className="space-y-4 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60 xl:col-span-5"
          >
            <div className="flex items-center justify-between gap-2">
              <h3 id={`${uid}-import-heading`} className="text-sm font-extrabold text-slate-900 dark:text-white">
                Importar Novo Molde ({MARKETPLACE_LABELS[marketplace]})
              </h3>
              <div className="flex rounded-lg border border-slate-200 p-0.5 text-[11px] dark:border-chumbo-700">
                <button
                  type="button"
                  onClick={() => setImportMode('reference')}
                  className={`rounded-md px-2.5 py-1 font-bold transition ${
                    importMode === 'reference'
                      ? 'bg-cyan-600 text-white dark:bg-laser-400 dark:text-chumbo-950'
                      : 'text-slate-600 dark:text-slate-400'
                  }`}
                >
                  URL / ID
                </button>
                <button
                  type="button"
                  onClick={() => setImportMode('json')}
                  className={`rounded-md px-2.5 py-1 font-bold transition ${
                    importMode === 'json'
                      ? 'bg-cyan-600 text-white dark:bg-laser-400 dark:text-chumbo-950'
                      : 'text-slate-600 dark:text-slate-400'
                  }`}
                >
                  JSON Offline
                </button>
              </div>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${uid}-tpl-name`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                Nome do molde (opcional)
              </label>
              <input
                id={`${uid}-tpl-name`}
                name="template_name"
                type="text"
                value={importName}
                onChange={(e) => setImportName(e.target.value)}
                placeholder="Ex.: Suporte 3D PLA — Molde Padrão"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 focus:border-cyan-500 focus:outline-none dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
              />
            </div>

            {importMode === 'reference' ? (
              <div className="space-y-2">
                <label htmlFor={`${uid}-tpl-ref`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Link do anúncio ou ID <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-tpl-ref`}
                  name="reference"
                  type="text"
                  required
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  value={importRef}
                  onChange={(e) => setImportRef(e.target.value)}
                  placeholder={
                    marketplace === 'mercadolivre'
                      ? 'Ex.: https://www.mercadolivre.com.br/... ou MLB7513260754 / MLBU...'
                      : marketplace === 'shopee'
                        ? 'Ex.: https://shopee.com.br/produto-i.12345.67890 ou 67890'
                        : 'Ex.: SKU do vendedor ou https://www.amazon.com.br/dp/B0...'
                  }
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 focus:border-cyan-500 focus:outline-none dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    onClick={() => void handleParseReference()}
                    disabled={!importRef.trim() || busyAction === 'parse'}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-slate-300 px-3 py-1.5 text-xs font-bold text-slate-700 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:text-slate-300 dark:hover:bg-chumbo-800"
                  >
                    <Link2 className="h-3.5 w-3.5" />
                    Testar extração de IDs
                  </button>
                </div>
                {parsedPreview && (
                  <pre className="overflow-x-auto rounded-xl border border-emerald-300 bg-emerald-50 p-2.5 text-[11px] text-emerald-950 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200">
                    {JSON.stringify(parsedPreview, null, 2)}
                  </pre>
                )}
              </div>
            ) : (
              <div className="space-y-3">
                <div className="space-y-1">
                  <label htmlFor={`${uid}-raw-json`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                    JSON bruto do anúncio <span aria-hidden="true">*</span>
                  </label>
                  <textarea
                    id={`${uid}-raw-json`}
                    name="raw_listing_json"
                    required
                    rows={6}
                    spellCheck={false}
                    value={rawJsonText}
                    onChange={(e) => setRawJsonText(e.target.value)}
                    placeholder='{"id": "MLB...", "category_id": "MLB...", "price": 79.90, ...}'
                    className="w-full rounded-xl border border-slate-300 bg-white p-3 font-mono text-[11px] text-slate-900 focus:border-cyan-500 focus:outline-none dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  />
                </div>
                <div className="space-y-1">
                  <label htmlFor={`${uid}-raw-desc`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                    Descrição texto puro (opcional)
                  </label>
                  <textarea
                    id={`${uid}-raw-desc`}
                    name="raw_description"
                    rows={2}
                    value={rawDescription}
                    onChange={(e) => setRawDescription(e.target.value)}
                    placeholder="Descrição padrão do molde..."
                    className="w-full rounded-xl border border-slate-300 bg-white p-2.5 text-xs text-slate-900 focus:border-cyan-500 focus:outline-none dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  />
                </div>
                {marketplace === 'mercadolivre' && (
                  <div className="flex items-center gap-2">
                    <input
                      id={`${uid}-force-up`}
                      type="checkbox"
                      checked={forceUserProducts}
                      onChange={(e) => setForceUserProducts(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-cyan-600"
                    />
                    <label htmlFor={`${uid}-force-up`} className="text-xs font-medium text-slate-700 dark:text-slate-300">
                      Forçar modelo User Products (`family_name`)
                    </label>
                  </div>
                )}
              </div>
            )}

            <button
              type="submit"
              disabled={busyAction === 'import'}
              className="flex w-full items-center justify-center gap-2 rounded-xl bg-cyan-600 px-4 py-2.5 text-xs font-extrabold text-white shadow-sm transition hover:bg-cyan-700 disabled:opacity-50 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
            >
              <Upload className="h-4 w-4" />
              {busyAction === 'import' ? 'Importando e sanitizando...' : 'Importar Molde'}
            </button>
          </form>

          {/* Saved Templates List */}
          <div className="space-y-4 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60 xl:col-span-7">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                Moldes Salvos — {MARKETPLACE_LABELS[marketplace]} ({filteredTemplates.length})
              </h3>
            </div>

            {filteredTemplates.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-300 p-8 text-center text-xs text-slate-500 dark:border-chumbo-700 dark:text-slate-400">
                Nenhum molde salvo para <strong>{MARKETPLACE_LABELS[marketplace]}</strong> ainda. Importe um anúncio ao
                lado por URL/ID ou JSON bruto.
              </div>
            ) : (
              <div className="space-y-3">
                {filteredTemplates.map((tpl) => (
                  <article
                    key={tpl.id}
                    className="rounded-xl border border-slate-200 bg-slate-50/70 p-4 transition hover:border-cyan-400 dark:border-chumbo-800 dark:bg-chumbo-950/50 dark:hover:border-laser-500/40"
                  >
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <h4 className="truncate text-xs font-extrabold text-slate-900 dark:text-white">{tpl.name}</h4>
                          {tpl.model_type && (
                            <span className="rounded-full bg-cyan-100 px-2 py-0.5 text-[10px] font-bold text-cyan-800 dark:bg-laser-500/15 dark:text-laser-300">
                              {MODEL_BADGES[tpl.model_type] || tpl.model_type}
                            </span>
                          )}
                        </div>
                        <div className="flex flex-wrap gap-x-3 gap-y-1 font-mono text-[11px] text-slate-500 dark:text-slate-400">
                          <span>ID: {tpl.id}</span>
                          {tpl.category_id && <span>Cat: {tpl.category_id}</span>}
                          {tpl.source_item_id && <span>Origem: {tpl.source_item_id}</span>}
                          {tpl.source_user_product_id && <span>UP: {tpl.source_user_product_id}</span>}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-2">
                        {tpl.category_id && (
                          <button
                            type="button"
                            onClick={() => void handleInspectCategoryAttrs(tpl.category_id!, tpl.marketplace)}
                            className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-[11px] font-bold text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-300"
                          >
                            Atributos
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => handleSelectTemplateForPublish(tpl)}
                          className="rounded-lg bg-cyan-600 px-3 py-1.5 text-[11px] font-bold text-white hover:bg-cyan-700 dark:bg-laser-400 dark:text-chumbo-950"
                        >
                          Usar molde
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDeleteTemplate(tpl)}
                          disabled={busyAction === `del_${tpl.id}`}
                          aria-label={`Excluir molde ${tpl.name}`}
                          className="rounded-lg border border-rose-300 p-1.5 text-rose-600 hover:bg-rose-50 dark:border-rose-500/30 dark:text-rose-400 dark:hover:bg-rose-500/10"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  </article>
                ))}
              </div>
            )}

            {categoryAttrs.length > 0 && (
              <div className="rounded-xl border border-cyan-200 bg-cyan-50/70 p-3 dark:border-laser-500/30 dark:bg-laser-500/5">
                <p className="text-xs font-extrabold text-cyan-950 dark:text-laser-300">
                  Atributos obrigatórios da categoria {inspectedCategory} ({categoryAttrs.length})
                </p>
                <div className="mt-2 flex flex-wrap gap-1.5">
                  {categoryAttrs.map((attr) => (
                    <span
                      key={String(attr.id)}
                      className="rounded-lg border border-cyan-300 bg-white px-2 py-0.5 font-mono text-[10px] text-slate-800 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                    >
                      {String(attr.id)} ({String(attr.name || '')})
                    </span>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 2: PUBLISH & COMPLIANCE */}
      {activeTab === 'publish' && (
        <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
          <form
            onSubmit={handleRunPublish}
            aria-labelledby={`${uid}-pub-heading`}
            className="space-y-4 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60 xl:col-span-7"
          >
            <h3 id={`${uid}-pub-heading`} className="text-sm font-extrabold text-slate-900 dark:text-white">
              Dados do Novo Anúncio ({MARKETPLACE_LABELS[marketplace]})
            </h3>

            {/* Template + AZ3D Product Quick Fill */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <label htmlFor={`${uid}-sel-tpl`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Molde base <span aria-hidden="true">*</span>
                </label>
                <select
                  id={`${uid}-sel-tpl`}
                  name="template_id"
                  required
                  value={selectedTemplateId}
                  onChange={(e) => {
                    const found = templates.find((t) => t.id === e.target.value);
                    if (found) handleSelectTemplateForPublish(found);
                    else setSelectedTemplateId('');
                  }}
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                >
                  <option value="">Selecione um molde...</option>
                  {filteredTemplates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} ({t.id})
                    </option>
                  ))}
                </select>
              </div>

              <div className="space-y-1">
                <label htmlFor={`${uid}-sel-prod`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Preencher de Produto AZ3D (opcional)
                </label>
                <select
                  id={`${uid}-sel-prod`}
                  name="az3d_product"
                  value={selectedProductId}
                  onChange={(e) => handleFillFromAZ3DProduct(e.target.value)}
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                >
                  <option value="">Preencher manualmente</option>
                  {products.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.title} — R$ {p.price.toFixed(2)}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {/* Title / Family Name */}
            {selectedTemplate?.model_type === 'user_products' ? (
              <div className="space-y-1">
                <label htmlFor={`${uid}-family-name`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Family Name (User Products ML) <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-family-name`}
                  name="family_name"
                  type="text"
                  maxLength={60}
                  value={familyName}
                  onChange={(e) => setFamilyName(e.target.value)}
                  placeholder="Ex.: Suporte Headset Gamer 3D PLA Premium"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
                <p className="text-[11px] text-slate-500 dark:text-slate-400">
                  No modelo User Products não enviamos <code>title</code> livre; o Mercado Livre gera o título a partir
                  do <code>family_name</code> + atributos. ({familyName.length}/60)
                </p>
              </div>
            ) : (
              <div className="space-y-1">
                <label htmlFor={`${uid}-title`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Título do anúncio <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-title`}
                  name="title"
                  type="text"
                  maxLength={marketplace === 'mercadolivre' ? 60 : marketplace === 'shopee' ? 120 : 200}
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="Título limpo sem termos promocionais ou contatos"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
            )}

            {/* Price, Stock, SKU, GTIN */}
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div className="space-y-1">
                <label htmlFor={`${uid}-price`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Preço (R$)
                </label>
                <input
                  id={`${uid}-price`}
                  name="price"
                  type="text"
                  inputMode="decimal"
                  value={price}
                  onChange={(e) => setPrice(e.target.value)}
                  placeholder="89.90"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor={`${uid}-qty`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Estoque
                </label>
                <input
                  id={`${uid}-qty`}
                  name="available_quantity"
                  type="text"
                  inputMode="numeric"
                  value={quantity}
                  onChange={(e) => setQuantity(e.target.value)}
                  placeholder="5"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor={`${uid}-sku`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  SKU {marketplace === 'amazon' ? '*' : ''}
                </label>
                <input
                  id={`${uid}-sku`}
                  name="sku"
                  type="text"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  value={sku}
                  onChange={(e) => setSku(e.target.value)}
                  placeholder="AZ3D-001"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor={`${uid}-gtin`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  GTIN / EAN
                </label>
                <input
                  id={`${uid}-gtin`}
                  name="gtin"
                  type="text"
                  inputMode="numeric"
                  autoCorrect="off"
                  spellCheck={false}
                  value={gtin}
                  onChange={(e) => setGtin(e.target.value)}
                  placeholder="789..."
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
            </div>

            {/* Category & Listing Type */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <label htmlFor={`${uid}-cat`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                  Categoria / ProductType (override opcional)
                </label>
                <input
                  id={`${uid}-cat`}
                  name="category_id"
                  type="text"
                  autoCorrect="off"
                  spellCheck={false}
                  value={categoryId}
                  onChange={(e) => setCategoryId(e.target.value)}
                  placeholder={marketplace === 'amazon' ? 'Ex.: HEADPHONES' : 'Herdado do molde'}
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
              </div>
              {marketplace === 'mercadolivre' && (
                <div className="space-y-1">
                  <label htmlFor={`${uid}-ltype`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                    Tipo de anúncio ML
                  </label>
                  <select
                    id={`${uid}-ltype`}
                    name="listing_type_id"
                    value={listingTypeId}
                    onChange={(e) => setListingTypeId(e.target.value)}
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  >
                    <option value="">Manter do molde</option>
                    <option value="gold_special">Clássico (gold_special)</option>
                    <option value="gold_pro">Premium (gold_pro)</option>
                  </select>
                </div>
              )}
            </div>

            {/* Shopee-specific Status, Logistics, Dimensions & Variations */}
            {marketplace === 'shopee' && (
              <div className="space-y-4">
                <fieldset className="space-y-2 rounded-xl border border-slate-200 p-3 dark:border-chumbo-800">
                  <legend className="px-1 text-xs font-bold text-slate-700 dark:text-slate-300">
                    Status inicial na Shopee
                  </legend>
                  <div className="flex flex-wrap gap-4">
                    <div className="flex items-center gap-2">
                      <input
                        id={`${uid}-sh-unlist`}
                        type="radio"
                        name="shopee_item_status"
                        value="UNLIST"
                        checked={shopeeItemStatus === 'UNLIST'}
                        onChange={() => setShopeeItemStatus('UNLIST')}
                        className="h-4 w-4 accent-cyan-600"
                      />
                      <label htmlFor={`${uid}-sh-unlist`} className="text-xs font-medium text-slate-700 dark:text-slate-300">
                        Oculto / Rascunho (<code>UNLIST</code>) — recomendado para revisar antes
                      </label>
                    </div>
                    <div className="flex items-center gap-2">
                      <input
                        id={`${uid}-sh-normal`}
                        type="radio"
                        name="shopee_item_status"
                        value="NORMAL"
                        checked={shopeeItemStatus === 'NORMAL'}
                        onChange={() => setShopeeItemStatus('NORMAL')}
                        className="h-4 w-4 accent-cyan-600"
                      />
                      <label htmlFor={`${uid}-sh-normal`} className="text-xs font-medium text-slate-700 dark:text-slate-300">
                        Ativo imediatamente (<code>NORMAL</code>)
                      </label>
                    </div>
                  </div>
                </fieldset>

                <fieldset className="space-y-3 rounded-xl border border-slate-200 p-3 dark:border-chumbo-800">
                  <legend className="px-1 text-xs font-bold text-slate-700 dark:text-slate-300">
                    Peso, Embalagem e Logística Shopee
                  </legend>
                  <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-sh-weight`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Peso (kg)
                      </label>
                      <input
                        id={`${uid}-sh-weight`}
                        name="shopee_weight"
                        type="text"
                        inputMode="decimal"
                        value={shopeeWeight}
                        onChange={(e) => setShopeeWeight(e.target.value)}
                        placeholder="0.2"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-sh-len`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Comp. (cm)
                      </label>
                      <input
                        id={`${uid}-sh-len`}
                        name="shopee_pkg_length"
                        type="text"
                        inputMode="numeric"
                        value={shopeePkgLength}
                        onChange={(e) => setShopeePkgLength(e.target.value)}
                        placeholder="20"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-sh-wid`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Larg. (cm)
                      </label>
                      <input
                        id={`${uid}-sh-wid`}
                        name="shopee_pkg_width"
                        type="text"
                        inputMode="numeric"
                        value={shopeePkgWidth}
                        onChange={(e) => setShopeePkgWidth(e.target.value)}
                        placeholder="20"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-sh-hei`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Alt. (cm)
                      </label>
                      <input
                        id={`${uid}-sh-hei`}
                        name="shopee_pkg_height"
                        type="text"
                        inputMode="numeric"
                        value={shopeePkgHeight}
                        onChange={(e) => setShopeePkgHeight(e.target.value)}
                        placeholder="20"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                  </div>

                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] font-bold text-slate-600 dark:text-slate-400">
                        Canais logísticos ({shopeeLogistics.filter((l) => l.enabled).length} ativos)
                      </span>
                      <button
                        type="button"
                        onClick={() => void handleLoadShopeeLogistics()}
                        disabled={busyAction === 'logistics'}
                        className="rounded-lg border border-slate-300 px-2.5 py-1 text-[11px] font-bold text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:text-slate-200 dark:hover:bg-chumbo-800"
                      >
                        {busyAction === 'logistics' ? 'Carregando...' : 'Carregar canais da loja'}
                      </button>
                    </div>
                    {shopeeLogistics.length > 0 && (
                      <div className="flex flex-wrap gap-3">
                        {shopeeLogistics.map((ch) => (
                          <div key={ch.logistic_id} className="flex items-center gap-1.5">
                            <input
                              id={`${uid}-log-${ch.logistic_id}`}
                              type="checkbox"
                              checked={ch.enabled}
                              onChange={(e) =>
                                setShopeeLogistics((prev) =>
                                  prev.map((item) =>
                                    item.logistic_id === ch.logistic_id
                                      ? { ...item, enabled: e.target.checked }
                                      : item,
                                  ),
                                )
                              }
                              className="h-3.5 w-3.5 accent-cyan-600"
                            />
                            <label
                              htmlFor={`${uid}-log-${ch.logistic_id}`}
                              className="text-[11px] text-slate-700 dark:text-slate-300"
                            >
                              {ch.logistic_name ? `${ch.logistic_name} (${ch.logistic_id})` : `Canal ${ch.logistic_id}`}
                            </label>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </fieldset>

                <fieldset className="space-y-2.5 rounded-xl border border-slate-200 p-3 dark:border-chumbo-800">
                  <legend className="px-1 text-xs font-bold text-slate-700 dark:text-slate-300">
                    Variações Shopee ({variations.length}) — opcional
                  </legend>
                  <div className="flex flex-wrap items-end justify-between gap-2">
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-tier-name`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Nome do grupo (Tier)
                      </label>
                      <input
                        id={`${uid}-tier-name`}
                        name="variation_tier_name"
                        type="text"
                        value={variationTierName}
                        onChange={(e) => setVariationTierName(e.target.value)}
                        placeholder="Cor"
                        className="w-40 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <button
                      type="button"
                      onClick={() =>
                        setVariations((prev) => [
                          ...prev,
                          { name: '', sku: '', price: price || '', stock: quantity || '10', image_id: '' },
                        ])
                      }
                      className="rounded-lg border border-cyan-600 px-3 py-1.5 text-xs font-bold text-cyan-700 hover:bg-cyan-50 dark:border-laser-500/40 dark:text-laser-400 dark:hover:bg-laser-500/10"
                    >
                      + Adicionar variação
                    </button>
                  </div>

                  {variations.map((v, idx) => (
                    <div
                      key={idx}
                      className="grid grid-cols-1 gap-2 rounded-lg border border-slate-200 bg-slate-50/70 p-2.5 sm:grid-cols-12 dark:border-chumbo-800 dark:bg-chumbo-950/60"
                    >
                      <input
                        type="text"
                        value={v.name}
                        onChange={(e) =>
                          setVariations((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, name: e.target.value } : item)),
                          )
                        }
                        placeholder="Opção (ex.: Preto)"
                        aria-label={`Nome da variação ${idx + 1}`}
                        className="sm:col-span-3 rounded-lg border border-slate-300 bg-white px-2 py-1.5 text-xs dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                      />
                      <input
                        type="text"
                        autoCorrect="off"
                        spellCheck={false}
                        value={v.sku}
                        onChange={(e) =>
                          setVariations((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, sku: e.target.value } : item)),
                          )
                        }
                        placeholder="SKU"
                        aria-label={`SKU da variação ${idx + 1}`}
                        className="sm:col-span-2 rounded-lg border border-slate-300 bg-white px-2 py-1.5 font-mono text-xs dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                      />
                      <input
                        type="text"
                        inputMode="decimal"
                        value={v.price}
                        onChange={(e) =>
                          setVariations((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, price: e.target.value } : item)),
                          )
                        }
                        placeholder="Preço"
                        aria-label={`Preço da variação ${idx + 1}`}
                        className="sm:col-span-2 rounded-lg border border-slate-300 bg-white px-2 py-1.5 text-xs dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                      />
                      <input
                        type="text"
                        inputMode="numeric"
                        value={v.stock}
                        onChange={(e) =>
                          setVariations((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, stock: e.target.value } : item)),
                          )
                        }
                        placeholder="Qtd"
                        aria-label={`Estoque da variação ${idx + 1}`}
                        className="sm:col-span-1 rounded-lg border border-slate-300 bg-white px-2 py-1.5 text-xs dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                      />
                      <div className="flex items-center gap-1.5 sm:col-span-4">
                        <input
                          type="text"
                          autoCorrect="off"
                          spellCheck={false}
                          value={v.image_id}
                          onChange={(e) =>
                            setVariations((prev) =>
                              prev.map((item, i) => (i === idx ? { ...item, image_id: e.target.value } : item)),
                            )
                          }
                          placeholder="image_id Shopee"
                          aria-label={`ID da imagem da variação ${idx + 1}`}
                          className="min-w-0 flex-1 rounded-lg border border-slate-300 bg-white px-2 py-1.5 font-mono text-[11px] dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-white"
                        />
                        <label className="inline-flex shrink-0 cursor-pointer items-center rounded-lg bg-slate-900 px-2 py-1.5 text-[11px] font-bold text-white hover:bg-slate-800 dark:bg-chumbo-800">
                          <span>{busyAction === `upload_var_${idx}` ? '...' : 'Foto'}</span>
                          <input
                            type="file"
                            accept="image/*"
                            onChange={(e) => void handleUploadVariationPicture(idx, e)}
                            disabled={busyAction !== null}
                            className="sr-only"
                          />
                        </label>
                        <button
                          type="button"
                          onClick={() => setVariations((prev) => prev.filter((_, i) => i !== idx))}
                          aria-label={`Remover variação ${idx + 1}`}
                          className="rounded-lg border border-rose-300 px-2 py-1 text-xs text-rose-600 dark:border-rose-500/30 dark:text-rose-400"
                        >
                          ✕
                        </button>
                      </div>
                    </div>
                  ))}
                  {variations.length > 0 && (
                    <p className="text-[11px] text-slate-500 dark:text-slate-400">
                      Regra da Shopee: informe <code>image_id</code> em <strong>todas</strong> as variações ou deixe em
                      branco em todas.
                    </p>
                  )}
                </fieldset>
              </div>
            )}

            {/* Amazon BR-specific Brand, GTIN Exemption, Bullet Points & Package Dimensions */}
            {marketplace === 'amazon' && (
              <div className="space-y-4">
                <fieldset className="space-y-3 rounded-xl border border-sky-200/80 bg-sky-50/40 p-3.5 dark:border-sky-500/25 dark:bg-sky-500/5">
                  <legend className="px-1 text-xs font-bold text-slate-800 dark:text-slate-200">
                    Campos Amazon Brasil (SP-API)
                  </legend>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-brand`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Marca (<code>brand</code>)
                      </label>
                      <p id={`${uid}-amz-brand-hint`} className="text-[10px] text-slate-500 dark:text-slate-400">
                        Use <strong>Genérico</strong> para peças 3D sem marca registrada no Brand Registry.
                      </p>
                      <input
                        id={`${uid}-amz-brand`}
                        name="amazon_brand"
                        type="text"
                        aria-describedby={`${uid}-amz-brand-hint`}
                        value={amazonBrand}
                        onChange={(e) => setAmazonBrand(e.target.value)}
                        placeholder="Genérico"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-cond`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Condição do produto
                      </label>
                      <p className="text-[10px] text-slate-500 dark:text-slate-400">
                        Define <code>condition_type</code> no anúncio Amazon.
                      </p>
                      <select
                        id={`${uid}-amz-cond`}
                        name="amazon_condition"
                        value={amazonCondition}
                        onChange={(e) => setAmazonCondition(e.target.value as 'new' | 'used')}
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      >
                        <option value="new">Novo (new_new)</option>
                        <option value="used">Usado (used_good)</option>
                      </select>
                    </div>
                  </div>

                  <div className="flex items-start gap-2 pt-1">
                    <input
                      id={`${uid}-amz-gtin-exempt`}
                      name="amazon_gtin_exemption"
                      type="checkbox"
                      checked={amazonGtinExemption}
                      onChange={(e) => setAmazonGtinExemption(e.target.checked)}
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <label htmlFor={`${uid}-amz-gtin-exempt`} className="text-xs text-slate-700 dark:text-slate-300">
                      <strong className="block text-slate-900 dark:text-white">
                        Declarar isenção de GTIN / EAN (<code>supplier_declared_has_product_identifier_exemption</code>)
                      </strong>
                      <span className="text-[11px] text-slate-500 dark:text-slate-400">
                        Ative quando o produto de impressão 3D não possuir código de barras EAN e sua conta tiver isenção de GTIN aprovada na categoria.
                      </span>
                    </label>
                  </div>

                  <div className="space-y-1">
                    <label htmlFor={`${uid}-amz-bullets`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                      Tópicos do anúncio (<code>bullet_point</code> — 1 por linha, até 5)
                    </label>
                    <textarea
                      id={`${uid}-amz-bullets`}
                      name="amazon_bullet_points"
                      rows={4}
                      value={amazonBulletPoints}
                      onChange={(e) => setAmazonBulletPoints(e.target.value)}
                      placeholder={'Impressão 3D de alta precisão em PLA resistente\nDimensões aproximadas: 12 x 10 x 15 cm\nAcabamento artesanal pronto para uso ou presente'}
                      className="w-full rounded-lg border border-slate-300 bg-white p-2.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                    />
                  </div>

                  <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-weight`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Peso emb. (g)
                      </label>
                      <input
                        id={`${uid}-amz-weight`}
                        name="amazon_pkg_weight"
                        type="text"
                        inputMode="decimal"
                        value={amazonPkgWeightGrams}
                        onChange={(e) => setAmazonPkgWeightGrams(e.target.value)}
                        placeholder="250"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-len`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Comp. (cm)
                      </label>
                      <input
                        id={`${uid}-amz-len`}
                        name="amazon_pkg_length"
                        type="text"
                        inputMode="decimal"
                        value={amazonPkgLength}
                        onChange={(e) => setAmazonPkgLength(e.target.value)}
                        placeholder="20"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-wid`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Larg. (cm)
                      </label>
                      <input
                        id={`${uid}-amz-wid`}
                        name="amazon_pkg_width"
                        type="text"
                        inputMode="decimal"
                        value={amazonPkgWidth}
                        onChange={(e) => setAmazonPkgWidth(e.target.value)}
                        placeholder="15"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label htmlFor={`${uid}-amz-hei`} className="block text-[11px] font-bold text-slate-700 dark:text-slate-300">
                        Alt. (cm)
                      </label>
                      <input
                        id={`${uid}-amz-hei`}
                        name="amazon_pkg_height"
                        type="text"
                        inputMode="decimal"
                        value={amazonPkgHeight}
                        onChange={(e) => setAmazonPkgHeight(e.target.value)}
                        placeholder="15"
                        className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                      />
                    </div>
                  </div>
                </fieldset>
              </div>
            )}

            {/* Pictures */}
            <fieldset className="space-y-2 rounded-xl border border-slate-200 p-3 dark:border-chumbo-800">
              <legend className="px-1 text-xs font-bold text-slate-700 dark:text-slate-300">
                Fotos do novo produto ({pictures.length})
              </legend>
              <div className="flex flex-wrap items-center gap-2">
                <input
                  type="url"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  value={pictureUrlInput}
                  onChange={(e) => setPictureUrlInput(e.target.value)}
                  placeholder="Cole uma URL HTTPS pública de imagem..."
                  aria-label="URL pública de imagem do produto"
                  className="min-w-[200px] flex-1 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                />
                <button
                  type="button"
                  onClick={() => {
                    if (!pictureUrlInput.trim()) return;
                    setPictures((prev) => [...prev, { source: pictureUrlInput.trim() }]);
                    setPictureUrlInput('');
                  }}
                  className="rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:text-slate-200 dark:hover:bg-chumbo-800"
                >
                  Adicionar URL
                </button>
                <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-bold text-white hover:bg-slate-800 dark:bg-chumbo-800 dark:hover:bg-chumbo-700">
                  <ImagePlus className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>{busyAction === 'upload' ? 'Enviando...' : 'Subir arquivo'}</span>
                  <input
                    type="file"
                    accept="image/*"
                    onChange={(e) => void handleUploadPicture(e)}
                    disabled={busyAction === 'upload'}
                    className="sr-only"
                  />
                </label>
              </div>

              {pictures.length > 0 && (
                <ul className="space-y-1">
                  {pictures.map((pic, idx) => (
                    <li
                      key={`${pic.id || pic.source}-${idx}`}
                      className="flex items-center justify-between rounded-lg bg-slate-100 px-2.5 py-1.5 font-mono text-[11px] text-slate-700 dark:bg-chumbo-950 dark:text-slate-300"
                    >
                      <span className="truncate">{pic.id ? `ID: ${pic.id}` : pic.source}</span>
                      <button
                        type="button"
                        onClick={() => setPictures((prev) => prev.filter((_, i) => i !== idx))}
                        className="ml-2 text-rose-600 hover:underline dark:text-rose-400"
                      >
                        Remover
                      </button>
                    </li>
                  ))}
                </ul>
              )}

              <div className="flex flex-wrap gap-4 pt-1">
                <div className="flex items-center gap-1.5">
                  <input
                    id={`${uid}-reuse-pics`}
                    type="checkbox"
                    checked={allowReusePictures}
                    onChange={(e) => setAllowReusePictures(e.target.checked)}
                    className="h-3.5 w-3.5 accent-cyan-600"
                  />
                  <label htmlFor={`${uid}-reuse-pics`} className="text-[11px] text-slate-600 dark:text-slate-400">
                    Permitir reutilizar fotos do molde
                  </label>
                </div>
                <div className="flex items-center gap-1.5">
                  <input
                    id={`${uid}-reuse-gtin`}
                    type="checkbox"
                    checked={allowReuseGtin}
                    onChange={(e) => setAllowReuseGtin(e.target.checked)}
                    className="h-3.5 w-3.5 accent-cyan-600"
                  />
                  <label htmlFor={`${uid}-reuse-gtin`} className="text-[11px] text-slate-600 dark:text-slate-400">
                    Permitir reutilizar GTIN do molde
                  </label>
                </div>
              </div>
            </fieldset>

            {/* Extra Attributes */}
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-bold text-slate-700 dark:text-slate-300">
                  Atributos adicionais (opcional)
                </span>
                <button
                  type="button"
                  onClick={() => setExtraAttrs((prev) => [...prev, { id: '', value_name: '' }])}
                  className="text-xs font-bold text-cyan-700 hover:underline dark:text-laser-400"
                >
                  + Adicionar atributo
                </button>
              </div>
              {extraAttrs.map((attr, idx) => (
                <div key={idx} className="flex gap-2">
                  <input
                    type="text"
                    value={attr.id}
                    onChange={(e) =>
                      setExtraAttrs((prev) =>
                        prev.map((a, i) => (i === idx ? { ...a, id: e.target.value } : a)),
                      )
                    }
                    placeholder="ID (ex.: BRAND, COLOR)"
                    aria-label={`ID do atributo ${idx + 1}`}
                    className="w-1/3 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 font-mono text-xs dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  />
                  <input
                    type="text"
                    value={attr.value_name}
                    onChange={(e) =>
                      setExtraAttrs((prev) =>
                        prev.map((a, i) => (i === idx ? { ...a, value_name: e.target.value } : a)),
                      )
                    }
                    placeholder="Valor (ex.: AZ3D, Preto)"
                    aria-label={`Valor do atributo ${idx + 1}`}
                    className="flex-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  />
                  <button
                    type="button"
                    onClick={() => setExtraAttrs((prev) => prev.filter((_, i) => i !== idx))}
                    className="rounded-lg border border-rose-300 px-2 text-xs text-rose-600 dark:border-rose-500/30 dark:text-rose-400"
                  >
                    ✕
                  </button>
                </div>
              ))}
            </div>

            {/* Description */}
            <div className="space-y-1">
              <label htmlFor={`${uid}-desc`} className="block text-xs font-bold text-slate-700 dark:text-slate-300">
                Descrição (texto puro, sem HTML ou links/contatos)
              </label>
              <textarea
                id={`${uid}-desc`}
                name="description"
                rows={4}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="Descreva dimensões, material PLA/PETG, cuidados e conteúdo da embalagem..."
                className="w-full rounded-xl border border-slate-300 bg-white p-3 text-xs text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
              />
            </div>

            {/* Action buttons */}
            <div className="flex flex-wrap gap-2.5 pt-2">
              <button
                type="button"
                onClick={() => void handleRunPreview()}
                disabled={busyAction !== null}
                className="inline-flex items-center gap-2 rounded-xl border border-slate-300 bg-white px-4 py-2.5 text-xs font-bold text-slate-800 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-white dark:hover:bg-chumbo-700"
              >
                <ClipboardCheck className="h-4 w-4" />
                {busyAction === 'preview' ? 'Analisando...' : '1. Preview & Compliance'}
              </button>
              <button
                type="button"
                onClick={() => void handleRunValidate()}
                disabled={busyAction !== null}
                className="inline-flex items-center gap-2 rounded-xl border border-cyan-600 bg-cyan-50 px-4 py-2.5 text-xs font-bold text-cyan-900 transition hover:bg-cyan-100 disabled:opacity-50 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
              >
                <ShieldCheck className="h-4 w-4" />
                {busyAction === 'validate' ? 'Validando...' : '2. Validar Dry-Run'}
              </button>
              <button
                type="submit"
                disabled={busyAction !== null}
                className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2.5 text-xs font-extrabold text-white shadow-sm transition hover:bg-emerald-700 disabled:opacity-50"
              >
                <Send className="h-4 w-4" />
                {busyAction === 'publish' ? 'Publicando...' : '3. Publicar Anúncio'}
              </button>
            </div>
          </form>

          {/* Compliance & Output Inspector */}
          <div className="space-y-4 xl:col-span-5">
            {publishResult && (
              <div
                role="status"
                aria-live="polite"
                className="rounded-2xl border border-emerald-400 bg-emerald-50 p-4 dark:border-emerald-500/40 dark:bg-emerald-500/10"
              >
                <div className="flex items-center gap-2 text-sm font-extrabold text-emerald-900 dark:text-emerald-300">
                  <CheckCircle2 className="h-5 w-5" />
                  Anúncio publicado com sucesso!
                </div>
                <dl className="mt-2 space-y-1 text-xs text-emerald-950 dark:text-emerald-200">
                  {publishResult.external_item_id && (
                    <div>
                      <strong>ID Externo:</strong> <code>{publishResult.external_item_id}</code>
                    </div>
                  )}
                  {publishResult.user_product_id && (
                    <div>
                      <strong>User Product ID:</strong> <code>{publishResult.user_product_id}</code>
                    </div>
                  )}
                  <div>
                    <strong>Descrição aplicada:</strong> {publishResult.description_applied ? 'Sim' : 'Não'}
                  </div>
                  {publishResult.description_error && (
                    <div className="text-rose-700 dark:text-rose-300">
                      <strong>Aviso descrição:</strong> {publishResult.description_error}
                    </div>
                  )}
                  {(publishResult.variations_applied || publishResult.variations_error) && (
                    <div>
                      <strong>Variações aplicadas:</strong>{' '}
                      {publishResult.variations_applied
                        ? `Sim (${publishResult.variations_count || 0} variações)`
                        : 'Não'}
                    </div>
                  )}
                  {publishResult.variations_error && (
                    <div className="text-rose-700 dark:text-rose-300">
                      <strong>Aviso variações:</strong> {publishResult.variations_error}
                    </div>
                  )}
                </dl>
                {publishResult.permalink && (
                  <a
                    href={publishResult.permalink}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="mt-3 inline-flex items-center gap-1.5 rounded-lg bg-emerald-700 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-800"
                  >
                    Abrir anúncio publicado <ExternalLink className="h-3.5 w-3.5" />
                  </a>
                )}
              </div>
            )}

            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="flex items-center gap-2">
                {activeCompliance?.passed ? (
                  <ShieldCheck className="h-5 w-5 text-emerald-600 dark:text-emerald-400" />
                ) : (
                  <ShieldAlert className="h-5 w-5 text-amber-600 dark:text-amber-400" />
                )}
                <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                  Compliance & Pré-visualização
                </h3>
              </div>

              {!activeCompliance ? (
                <p className="mt-3 text-xs text-slate-500 dark:text-slate-400">
                  Clique em <strong>1. Preview & Compliance</strong> para conferir regras anti-duplicidade, dígito GS1
                  do GTIN, bloqueio de contatos/HTML e o payload JSON exato antes de enviar ao marketplace.
                </p>
              ) : (
                <div className="mt-3 space-y-3" role="status" aria-live="polite">
                  <div
                    className={`rounded-xl border px-3 py-2 text-xs font-bold ${
                      activeCompliance.passed
                        ? 'border-emerald-300 bg-emerald-50 text-emerald-900 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
                        : 'border-rose-300 bg-rose-50 text-rose-900 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300'
                    }`}
                  >
                    {activeCompliance.passed
                      ? 'Compliance local aprovado (0 erros bloqueantes).'
                      : `Bloqueado por ${activeCompliance.errors?.length || 0} erro(s) de diretrizes.`}
                  </div>

                  {activeCompliance.errors && activeCompliance.errors.length > 0 && (
                    <ul className="space-y-1.5">
                      {activeCompliance.errors.map((err, i) => (
                        <li
                          key={`${err.rule}-${i}`}
                          className="rounded-lg border border-rose-200 bg-rose-50/70 p-2.5 text-xs text-rose-900 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-200"
                        >
                          <div className="font-mono text-[10px] font-bold">
                            [{err.rule}] {err.field}
                          </div>
                          <div>{err.message}</div>
                        </li>
                      ))}
                    </ul>
                  )}

                  {activeCompliance.warnings && activeCompliance.warnings.length > 0 && (
                    <ul className="space-y-1.5">
                      {activeCompliance.warnings.map((w, i) => (
                        <li
                          key={`${w.rule}-${i}`}
                          className="rounded-lg border border-amber-200 bg-amber-50/70 p-2.5 text-xs text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
                        >
                          <div className="font-mono text-[10px] font-bold">
                            [{w.rule}] {w.field}
                          </div>
                          <div>{w.message}</div>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}

              {validationResult?.remote_checked && (
                <div className="mt-4 space-y-1.5">
                  <p className="text-xs font-extrabold text-slate-800 dark:text-slate-200">
                    Retorno Dry-Run Remoto (HTTP {validationResult.remote_status_code})
                  </p>
                  <pre className="max-h-48 overflow-auto rounded-xl border border-slate-200 bg-slate-950 p-3 font-mono text-[11px] text-slate-100 dark:border-chumbo-800">
                    {JSON.stringify(validationResult.remote_response, null, 2)}
                  </pre>
                </div>
              )}

              {previewResult?.payload && (
                <details className="mt-4">
                  <summary className="flex cursor-pointer items-center gap-1.5 text-xs font-bold text-slate-700 dark:text-slate-300">
                    <Code2 className="h-3.5 w-3.5" />
                    Ver Payload JSON Final
                  </summary>
                  <pre className="mt-2 max-h-64 overflow-auto rounded-xl border border-slate-200 bg-slate-950 p-3 font-mono text-[11px] text-slate-100 dark:border-chumbo-800">
                    {JSON.stringify(previewResult.payload, null, 2)}
                  </pre>
                </details>
              )}
            </section>
          </div>
        </div>
      )}

      {/* TAB 3: HISTORY */}
      {activeTab === 'history' && (
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="mb-4 flex items-center justify-between">
            <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
              Histórico de Validações e Publicações ({history.length})
            </h3>
          </div>

          {history.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-slate-300 py-10 text-xs text-slate-500 dark:border-chumbo-700 dark:text-slate-400">
              <Package className="h-6 w-6 opacity-60" />
              <span>Nenhuma validação ou publicação registrada ainda para esta loja.</span>
            </div>
          ) : (
            <div
              tabIndex={0}
              role="region"
              aria-label="Histórico de validações e publicações nos marketplaces"
              className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
            >
              <table className="min-w-full border-separate border-spacing-0 text-left text-xs">
                <caption className="sr-only">Histórico de auditoria do publicador de anúncios</caption>
                <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                  <tr>
                    <th scope="col" className="px-3 py-2.5 font-bold">Data</th>
                    <th scope="col" className="px-3 py-2.5 font-bold">Marketplace</th>
                    <th scope="col" className="px-3 py-2.5 font-bold">Ação</th>
                    <th scope="col" className="px-3 py-2.5 font-bold">Status</th>
                    <th scope="col" className="px-3 py-2.5 font-bold">Anúncio / Erro</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                  {history.map((log) => (
                    <tr key={log.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                      <td className="whitespace-nowrap px-3 py-2.5 text-slate-600 dark:text-slate-300">
                        {formatDateTime(log.created_at)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2.5 font-bold text-slate-800 dark:text-slate-200">
                        {MARKETPLACE_LABELS[log.marketplace] || log.marketplace}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2.5 uppercase text-slate-600 dark:text-slate-300">
                        {log.action}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2.5">
                        <span
                          className={`rounded-full px-2 py-0.5 text-[10px] font-extrabold ${
                            log.status === 'success'
                              ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                              : log.status === 'blocked_compliance'
                                ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                                : 'bg-rose-100 text-rose-800 dark:bg-rose-500/20 dark:text-rose-300'
                          }`}
                        >
                          {log.status}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 text-slate-700 dark:text-slate-300">
                        {log.permalink ? (
                          <a
                            href={log.permalink}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-1 font-mono font-bold text-cyan-700 hover:underline dark:text-laser-400"
                          >
                            {log.external_item_id || 'Abrir anúncio'}
                            <ExternalLink className="h-3 w-3" />
                          </a>
                        ) : log.external_item_id ? (
                          <span className="font-mono">{log.external_item_id}</span>
                        ) : (
                          <span className="text-rose-700 dark:text-rose-300">{log.error_message || '—'}</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
    </div>
  );
};
