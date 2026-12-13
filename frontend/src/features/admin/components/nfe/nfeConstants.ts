export const BRAZILIAN_UFS = [
  'AC', 'AL', 'AP', 'AM', 'BA', 'CE', 'DF', 'ES', 'GO',
  'MA', 'MT', 'MS', 'MG', 'PA', 'PB', 'PR', 'PE', 'PI',
  'RJ', 'RN', 'RS', 'RO', 'RR', 'SC', 'SP', 'SE', 'TO',
] as const;

export const NFE_PAYMENT_TYPES = [
  { value: '17', label: '17 — PIX Dinâmico' },
  { value: '20', label: '20 — PIX Estático' },
  { value: '03', label: '03 — Cartão de Crédito' },
  { value: '04', label: '04 — Cartão de Débito' },
  { value: '01', label: '01 — Dinheiro' },
  { value: '15', label: '15 — Boleto Bancário' },
  { value: '18', label: '18 — Transferência / Carteira Digital' },
  { value: '99', label: '99 — Outros' },
  { value: '90', label: '90 — Sem Pagamento' },
] as const;

export const NFE_PRESENCE_OPTIONS = [
  { value: 1, label: '1 — Operação presencial' },
  { value: 2, label: '2 — Não presencial (Internet)' },
  { value: 3, label: '3 — Não presencial (Teleatendimento)' },
  { value: 9, label: '9 — Não presencial (Outros)' },
] as const;

export const NFE_FREIGHT_MODES = [
  { value: 9, label: '9 — Sem ocorrência de transporte' },
  { value: 0, label: '0 — Por conta do remetente (CIF)' },
  { value: 1, label: '1 — Por conta do destinatário (FOB)' },
  { value: 2, label: '2 — Por conta de terceiros' },
  { value: 3, label: '3 — Transporte próprio pelo remetente' },
  { value: 4, label: '4 — Transporte próprio pelo destinatário' },
] as const;

export const MEI_CSOSN_OPTIONS = [
  { value: '400', label: '400 — Não tributada pelo Simples Nacional (Padrão configurado)' },
  { value: '102', label: '102 — Tributada pelo Simples sem permissão de crédito' },
  { value: '103', label: '103 — Isenção do ICMS no Simples por faixa de receita' },
  { value: '300', label: '300 — Imune' },
  { value: '900', label: '900 — Outros' },
] as const;

export const NFE_ORIGIN_OPTIONS = [
  { value: 0, label: '0 — Nacional (exceto códigos 3, 4, 5 e 8)' },
  { value: 1, label: '1 — Estrangeira (Importação direta)' },
  { value: 2, label: '2 — Estrangeira (Adquirida no mercado interno)' },
  { value: 3, label: '3 — Nacional (conteúdo de importação > 40% e <= 70%)' },
  { value: 4, label: '4 — Nacional (processos produtivos básicos)' },
  { value: 5, label: '5 — Nacional (conteúdo de importação <= 40%)' },
  { value: 8, label: '8 — Nacional (conteúdo de importação > 70%)' },
] as const;

export const cleanDigits = (value: string): string => value.replace(/\D/g, '');

export const formatCurrencyBRL = (value: number): string =>
  new Intl.NumberFormat('pt-BR', {
    style: 'currency',
    currency: 'BRL',
  }).format(Number.isFinite(value) ? value : 0);

export const formatDocumentBR = (raw: string): string => {
  const digits = cleanDigits(raw);
  if (digits.length === 11) {
    return digits.replace(/(\d{3})(\d{3})(\d{3})(\d{2})/, '$1.$2.$3-$4');
  }
  if (digits.length === 14) {
    return digits.replace(/(\d{2})(\d{3})(\d{3})(\d{4})(\d{2})/, '$1.$2.$3/$4-$5');
  }
  return raw;
};

export const fileToBase64 = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = typeof reader.result === 'string' ? reader.result : '';
      const commaIdx = result.indexOf(',');
      resolve(commaIdx >= 0 ? result.slice(commaIdx + 1) : result);
    };
    reader.onerror = () => reject(new Error('Não foi possível ler o arquivo selecionado.'));
    reader.readAsDataURL(file);
  });

export const inputBaseClass =
  'block w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 placeholder:text-slate-400 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-600 focus-visible:border-cyan-600 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white dark:placeholder-slate-500 dark:focus-visible:ring-laser-400 dark:focus-visible:border-laser-400';

export const monoInputClass = `${inputBaseClass} font-mono`;
