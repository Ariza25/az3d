import React, { useMemo, useState } from 'react';
import {
  CheckCircle2,
  CornerDownRight,
  MailWarning,
  MessageCircleQuestion,
  MessageSquareText,
  ShieldAlert,
  Star,
} from 'lucide-react';
import { HubPostSaleMetrics, HubQuestionsMetrics } from '../../../../../types';

interface PostSaleAndReviewsSectionProps {
  questions: HubQuestionsMetrics;
  postSale?: HubPostSaleMetrics;
}

const formatDateBR = (iso?: string) => {
  if (!iso || iso.length < 10) return '—';
  return `${iso.slice(8, 10)}/${iso.slice(5, 7)}/${iso.slice(0, 4)}`;
};

const CLAIM_STAGE_LABELS: Record<string, string> = {
  claim: 'Reclamação (Comprador ↔ Vendedor)',
  dispute: 'Mediação ML',
  recontact: 'Recontato',
  stale: 'Caso ML',
};

const CLAIM_TYPE_LABELS: Record<string, string> = {
  mediations: 'Mediação',
  returns: 'Devolução',
  return: 'Devolução',
  fulfillment: 'Full',
  cancel_sale: 'Cancelamento (vendedor)',
  cancel_purchase: 'Cancelamento (comprador)',
  ml_case: 'Caso ML (envio)',
  change: 'Troca',
};

export const PostSaleAndReviewsSection: React.FC<PostSaleAndReviewsSectionProps> = ({
  questions,
  postSale,
}) => {
  const [reviewFilter, setReviewFilter] = useState<'all' | 'with_text' | 'low_rating'>('all');
  const [channelFilter, setChannelFilter] = useState<'all' | 'mercadolivre' | 'shopee' | 'amazon'>('all');

  const openClaims = postSale?.open_claims_count || 0;
  const recentClaims = postSale?.recent_claims_count || 0;
  const unreadMsgs = postSale?.unread_messages_count || 0;
  const unreadConvs = postSale?.unread_conversations_count || 0;
  const avgRating = postSale?.avg_store_rating || 0;
  const totalReviews = postSale?.total_reviews_count || 0;
  const reviewedItems = postSale?.reviewed_items_count || 0;

  const allReviews = postSale?.recent_reviews || [];
  const mlCount = useMemo(() => allReviews.filter((r) => r.channel === 'mercadolivre').length, [allReviews]);
  const shopeeCount = useMemo(() => allReviews.filter((r) => r.channel === 'shopee').length, [allReviews]);
  const amazonCount = useMemo(() => allReviews.filter((r) => r.channel === 'amazon').length, [allReviews]);
  const activeChannelKinds = [mlCount > 0, shopeeCount > 0, amazonCount > 0].filter(Boolean).length;
  const hasMultipleChannels = activeChannelKinds > 1;

  const channelScopedReviews = useMemo(() => {
    if (channelFilter === 'all') return allReviews;
    return allReviews.filter((r) => r.channel === channelFilter);
  }, [allReviews, channelFilter]);

  const withTextCount = useMemo(
    () => channelScopedReviews.filter((r) => Boolean(r.content?.trim() || r.title?.trim())).length,
    [channelScopedReviews]
  );
  const lowRatingCount = useMemo(
    () => channelScopedReviews.filter((r) => r.rate > 0 && r.rate <= 3).length,
    [channelScopedReviews]
  );
  const filteredReviews = useMemo(() => {
    if (reviewFilter === 'with_text') {
      return channelScopedReviews.filter((r) => Boolean(r.content?.trim() || r.title?.trim()));
    }
    if (reviewFilter === 'low_rating') {
      return channelScopedReviews.filter((r) => r.rate > 0 && r.rate <= 3);
    }
    return channelScopedReviews;
  }, [channelScopedReviews, reviewFilter]);

  return (
    <div className="space-y-6">
      {/* 4 Summary KPI Cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
            <span>Perguntas Pré-Venda</span>
            <MessageCircleQuestion className="h-4 w-4 text-amber-500" aria-hidden="true" />
          </div>
          <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
            {questions.unanswered_count} pendente(s)
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            SLA médio: <strong>{questions.avg_response_minutes.toFixed(0)} min</strong> · Mediana:{' '}
            {questions.median_response_minutes.toFixed(0)} min
          </p>
          <p className="mt-0.5 text-[10px] text-slate-400">
            Amostra: {questions.answered_sample} respondida(s)
            {questions.unanswered_oldest_hours > 0
              ? ` · Mais antiga há ${questions.unanswered_oldest_hours.toFixed(1)}h`
              : ''}
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
            <span>Mensagens Pós-Venda</span>
            <MailWarning
              className={`h-4 w-4 ${unreadMsgs > 0 ? 'text-rose-500' : 'text-emerald-500'}`}
              aria-hidden="true"
            />
          </div>
          <p
            className={`mt-2 text-xl font-black tabular-nums ${
              unreadMsgs > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-700 dark:text-emerald-400'
            }`}
          >
            {unreadMsgs} não lida(s)
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            Em <strong>{unreadConvs}</strong> conversa(s) ativa(s) de pós-venda
          </p>
          <p className="mt-0.5 text-[10px] text-slate-400">
            {unreadMsgs === 0 ? 'Caixa de pós-venda 100% em dia' : 'Responda rápido para evitar abertura de reclamação'}
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
            <span>Reclamações & Mediações</span>
            <ShieldAlert
              className={`h-4 w-4 ${openClaims > 0 ? 'text-rose-500' : 'text-emerald-500'}`}
              aria-hidden="true"
            />
          </div>
          <p
            className={`mt-2 text-xl font-black tabular-nums ${
              openClaims > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-700 dark:text-emerald-400'
            }`}
          >
            {openClaims} aberta(s)
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            Histórico recente encontrado: <strong>{recentClaims}</strong> reclamação(ões)
          </p>
          <p className="mt-0.5 text-[10px] text-slate-400">
            {openClaims === 0 ? 'Nenhuma reclamação em aberto no momento' : 'Priorize solução antes da mediação ML'}
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
            <span>Avaliações de Produtos</span>
            <Star className="h-4 w-4 fill-amber-400 text-amber-500" aria-hidden="true" />
          </div>
          <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
            {totalReviews > 0 ? `${avgRating.toFixed(2)} / 5,0` : 'Sem notas'}
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            <strong>{totalReviews}</strong> avaliação(ões) em {reviewedItems} anúncio(s)
          </p>
          <p className="mt-0.5 text-[10px] text-slate-400">
            Média ponderada das estrelas de todos os itens analisados
          </p>
        </div>
      </div>

      {/* Pending Questions & Unread Messages Split Grid */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Unanswered Pre-Sale Questions */}
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <h3 className="mb-3 flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <MessageCircleQuestion className="h-4 w-4 text-amber-500" aria-hidden="true" />
            Fila de Perguntas Pré-Venda ({questions.unanswered_count})
          </h3>
          {questions.top_unanswered_items && questions.top_unanswered_items.length > 0 ? (
            <ul className="space-y-2 text-xs">
              {questions.top_unanswered_items.map((iq) => (
                <li
                  key={iq.item_id}
                  className="flex items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/50 px-3 py-2 dark:border-amber-500/20 dark:bg-amber-500/5"
                >
                  <div className="min-w-0">
                    <div className="truncate font-bold text-slate-900 dark:text-white">
                      {iq.title || iq.item_id}
                    </div>
                    <div className="font-mono text-[10px] text-slate-400">{iq.item_id}</div>
                  </div>
                  <span className="shrink-0 rounded-full bg-amber-500 px-2 py-0.5 text-[10px] font-black text-white">
                    {iq.count} pendente(s)
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <div className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50/60 p-3 text-xs text-emerald-900 dark:border-emerald-500/20 dark:bg-emerald-500/10 dark:text-emerald-200">
              <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
              Nenhuma pergunta pré-venda aguardando resposta!
            </div>
          )}
        </section>

        {/* Unread Post-Sale Messages */}
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <h3 className="mb-3 flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <MailWarning className="h-4 w-4 text-rose-500" aria-hidden="true" />
            Conversas Pós-Venda Não Lidas ({unreadConvs})
          </h3>
          {postSale?.unread_packs && postSale.unread_packs.length > 0 ? (
            <ul className="space-y-2 text-xs">
              {postSale.unread_packs.slice(0, 12).map((pack) => (
                <li
                  key={pack.resource}
                  className="flex items-center justify-between gap-3 rounded-xl border border-rose-200 bg-rose-50/50 px-3 py-2 dark:border-rose-500/20 dark:bg-rose-500/5"
                >
                  <div className="min-w-0">
                    <div className="font-bold text-slate-900 dark:text-white">
                      Pacote / Pedido #{pack.pack_id || pack.resource}
                    </div>
                    <div className="truncate font-mono text-[10px] text-slate-400">{pack.resource}</div>
                  </div>
                  <span className="shrink-0 rounded-full bg-rose-600 px-2 py-0.5 text-[10px] font-black text-white">
                    {pack.count} nova(s)
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <div className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50/60 p-3 text-xs text-emerald-900 dark:border-emerald-500/20 dark:bg-emerald-500/10 dark:text-emerald-200">
              <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
              Todas as mensagens pós-venda foram lidas!
            </div>
          )}
        </section>
      </div>

      {/* Claims Table */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <h3 className="mb-3 flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
          <ShieldAlert className="h-4 w-4 text-amber-600 dark:text-amber-400" aria-hidden="true" />
          Reclamações & Mediações Recentes ({postSale?.claims?.length || 0})
        </h3>
        {postSale?.claims && postSale.claims.length > 0 ? (
          <div
            tabIndex={0}
            role="region"
            aria-label="Lista de reclamações e mediações pós-venda"
            className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
          >
            <table className="min-w-[740px] w-full border-separate border-spacing-0 text-left text-xs">
              <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                <tr>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Reclamação / Pedido
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Status
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Tipo & Etapa
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Motivo
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                    Data
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                {postSale.claims.map((cl) => {
                  const isOpen = cl.status.toLowerCase() === 'opened';
                  return (
                    <tr key={cl.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                      <td className="whitespace-nowrap px-3 py-2 font-mono">
                        <div className="font-bold text-slate-900 dark:text-white">#{cl.id}</div>
                        {cl.resource_id && <div className="text-[10px] text-slate-400">Pedido {cl.resource_id}</div>}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2">
                        <span
                          className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-bold ${
                            isOpen
                              ? 'bg-rose-100 text-rose-800 dark:bg-rose-500/20 dark:text-rose-300'
                              : 'bg-slate-100 text-slate-700 dark:bg-chumbo-800 dark:text-slate-300'
                          }`}
                        >
                          {isOpen ? 'Aberta' : 'Encerrada'}
                        </span>
                      </td>
                      <td className="px-3 py-2">
                        <div className="font-semibold text-slate-800 dark:text-slate-200">
                          {CLAIM_TYPE_LABELS[cl.type || ''] || cl.type || '—'}
                        </div>
                        <div className="text-[10px] text-slate-400">
                          {CLAIM_STAGE_LABELS[cl.stage || ''] || cl.stage || ''}
                        </div>
                      </td>
                      <td className="px-3 py-2 text-slate-700 dark:text-slate-300">
                        <div>{cl.reason_detail || cl.reason_id || '—'}</div>
                        {cl.reason_id && (
                          <div className="font-mono text-[10px] text-slate-400">Código {cl.reason_id}</div>
                        )}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right font-mono text-[11px] text-slate-500 dark:text-slate-400">
                        {formatDateBR(cl.date_created)}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50/60 p-3 text-xs text-emerald-900 dark:border-emerald-500/20 dark:bg-emerald-500/10 dark:text-emerald-200">
            <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
            Nenhuma reclamação recente registrada para esta conta!
          </div>
        )}
      </section>

      {/* Buyer Product Reviews */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <Star className="h-4 w-4 fill-amber-400 text-amber-500" aria-hidden="true" />
            Avaliações e Comentários dos Compradores ({allReviews.length})
          </h3>
          <div className="flex flex-wrap items-center gap-2">
            {totalReviews > 0 && (
              <span className="text-xs font-bold text-amber-700 dark:text-amber-300">
                Nota média geral: {avgRating.toFixed(2)} ★ ({totalReviews} avaliações · {withTextCount} com comentário)
              </span>
            )}
          </div>
        </div>

        {allReviews.length > 0 && (
          <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Filtrar avaliações">
              {(
                [
                  { id: 'all', label: `Todas (${channelScopedReviews.length})` },
                  { id: 'with_text', label: `Com comentário (${withTextCount})` },
                  { id: 'low_rating', label: `Atenção ≤3★ (${lowRatingCount})` },
                ] as const
              ).map((opt) => {
                const active = reviewFilter === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setReviewFilter(opt.id)}
                    className={`min-h-[28px] rounded-lg border px-2.5 py-1 text-[11px] font-bold transition focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cyan-600 dark:focus-visible:outline-laser-400 ${
                      active
                        ? 'border-cyan-600 bg-cyan-600 text-white dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                        : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300 dark:hover:bg-chumbo-800'
                    }`}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>

            {hasMultipleChannels && (
              <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Filtrar por canal">
                {(
                  [
                    { id: 'all' as const, label: `Todos os canais (${allReviews.length})` },
                    ...(mlCount > 0 ? [{ id: 'mercadolivre' as const, label: `Mercado Livre (${mlCount})` }] : []),
                    ...(shopeeCount > 0 ? [{ id: 'shopee' as const, label: `Shopee (${shopeeCount})` }] : []),
                    ...(amazonCount > 0 ? [{ id: 'amazon' as const, label: `Amazon (${amazonCount})` }] : []),
                  ]
                ).map((ch) => {
                  const active = channelFilter === ch.id;
                  return (
                    <button
                      key={ch.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setChannelFilter(ch.id)}
                      className={`min-h-[28px] rounded-lg border px-2.5 py-1 text-[11px] font-bold transition focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cyan-600 dark:focus-visible:outline-laser-400 ${
                        active
                          ? 'border-indigo-600 bg-indigo-600 text-white dark:border-indigo-400 dark:bg-indigo-400 dark:text-chumbo-950'
                          : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300 dark:hover:bg-chumbo-800'
                      }`}
                    >
                      {ch.label}
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}

        {filteredReviews.length > 0 ? (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {filteredReviews.map((rev, idx) => {
              const hasWrittenText = Boolean(rev.title?.trim() || rev.content?.trim());
              return (
                <article
                  key={`${rev.channel || 'ch'}-${rev.item_id}-${rev.order_id || idx}-${idx}`}
                  className="flex flex-col justify-between rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 text-xs dark:border-chumbo-800 dark:bg-chumbo-950/60"
                >
                  <div>
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <div className="flex items-center gap-0.5 text-amber-500" aria-label={`Nota ${rev.rate} de 5`}>
                          {Array.from({ length: 5 }).map((_, starIdx) => (
                            <Star
                              key={starIdx}
                              className={`h-3.5 w-3.5 ${
                                starIdx < rev.rate ? 'fill-amber-400 text-amber-500' : 'text-slate-300 dark:text-chumbo-700'
                              }`}
                              aria-hidden="true"
                            />
                          ))}
                          <span className="ml-1 font-mono text-[11px] font-bold text-slate-700 dark:text-slate-200">
                            {rev.rate}/5
                          </span>
                        </div>
                        {rev.channel === 'shopee' && (
                          <span className="rounded bg-orange-100 px-1.5 py-0.5 text-[10px] font-extrabold text-orange-800 dark:bg-orange-500/20 dark:text-orange-300">
                            Shopee
                          </span>
                        )}
                        {rev.channel === 'mercadolivre' && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-extrabold text-amber-900 dark:bg-amber-500/20 dark:text-amber-300">
                            ML
                          </span>
                        )}
                        {rev.channel === 'amazon' && (
                          <span className="rounded bg-sky-100 px-1.5 py-0.5 text-[10px] font-extrabold text-sky-900 dark:bg-sky-500/20 dark:text-sky-300">
                            Amazon
                          </span>
                        )}
                      </div>
                      <span className="font-mono text-[10px] text-slate-400">{formatDateBR(rev.date_created)}</span>
                    </div>

                    {(rev.buyer_name || rev.variation || rev.order_id) && (
                      <div className="mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[10px] text-slate-500 dark:text-slate-400">
                        {rev.buyer_name && (
                          <span>
                            Comprador: <strong className="text-slate-700 dark:text-slate-200">{rev.buyer_name}</strong>
                          </span>
                        )}
                        {rev.variation && <span>Variação: {rev.variation}</span>}
                        {rev.order_id && <span className="font-mono">Pedido #{rev.order_id}</span>}
                      </div>
                    )}

                    {rev.title && (
                      <h4 className="mt-2 font-extrabold text-slate-900 dark:text-white">{rev.title}</h4>
                    )}

                    {rev.content ? (
                      <p className="mt-1.5 whitespace-pre-line leading-relaxed text-slate-700 dark:text-slate-200">
                        “{rev.content}”
                      </p>
                    ) : !hasWrittenText ? (
                      <p className="mt-1.5 flex items-center gap-1 italic text-[11px] text-slate-400 dark:text-slate-500">
                        <MessageSquareText className="h-3 w-3 shrink-0" aria-hidden="true" />
                        Comprador enviou apenas nota ({rev.rate}★), sem comentário escrito.
                      </p>
                    ) : null}

                    {rev.media_urls && rev.media_urls.length > 0 && (
                      <div className="mt-2.5 flex flex-wrap gap-1.5">
                        {rev.media_urls.map((imgUrl, imgIdx) => (
                          <a
                            key={`${imgUrl}-${imgIdx}`}
                            href={imgUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="overflow-hidden rounded-lg border border-slate-200 transition hover:border-cyan-500 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cyan-600 dark:border-chumbo-700 dark:hover:border-laser-400"
                          >
                            <img
                              src={imgUrl}
                              alt={`Foto enviada pelo comprador em ${rev.item_title || rev.item_id} (${imgIdx + 1})`}
                              width={56}
                              height={56}
                              loading="lazy"
                              className="h-14 w-14 object-cover"
                            />
                          </a>
                        ))}
                      </div>
                    )}

                    {rev.seller_reply && (
                      <div className="mt-2.5 rounded-lg border border-cyan-200/80 bg-cyan-50/70 p-2 text-[11px] text-cyan-950 dark:border-laser-500/25 dark:bg-laser-500/10 dark:text-laser-200">
                        <div className="flex items-center gap-1 font-bold text-cyan-800 dark:text-laser-300">
                          <CornerDownRight className="h-3 w-3 shrink-0" aria-hidden="true" />
                          <span>Resposta da loja</span>
                        </div>
                        <p className="mt-0.5 whitespace-pre-line">{rev.seller_reply}</p>
                      </div>
                    )}
                  </div>

                  <div className="mt-2.5 truncate border-t border-slate-200/70 pt-2 text-[10px] text-slate-400 dark:border-chumbo-800">
                    Anúncio:{' '}
                    <strong className="text-slate-600 dark:text-slate-300">{rev.item_title || rev.item_id}</strong> (
                    {rev.item_id})
                  </div>
                </article>
              );
            })}
          </div>
        ) : allReviews.length > 0 ? (
          <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50/60 p-4 text-xs text-slate-500 dark:border-chumbo-700 dark:bg-chumbo-950/40 dark:text-slate-400">
            Nenhuma avaliação corresponde ao filtro selecionado.
          </div>
        ) : (
          <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50/60 p-4 text-xs text-slate-500 dark:border-chumbo-700 dark:bg-chumbo-950/40 dark:text-slate-400">
            Nenhum comentário de comprador encontrado nos anúncios analisados até o momento.
          </div>
        )}
      </section>
    </div>
  );
};
