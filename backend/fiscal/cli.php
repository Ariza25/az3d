<?php

declare(strict_types=1);

// Garante que warnings/notices do PHP nunca corrompam o JSON retornado no stdout.
ini_set('display_errors', '0');
error_reporting(E_ALL);
date_default_timezone_set(getenv('TZ') ?: 'America/Sao_Paulo');

function respond(array $payload, int $exitCode = 0): never
{
    echo json_encode($payload, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES);
    exit($exitCode);
}

function listAvailableSchemes(): array
{
    $schemesDir = __DIR__ . '/vendor/nfephp-org/sped-nfe/schemes';
    if (!is_dir($schemesDir)) {
        return [];
    }
    $entries = scandir($schemesDir);
    if ($entries === false) {
        return [];
    }
    $dirs = [];
    foreach ($entries as $entry) {
        if ($entry === '.' || $entry === '..') {
            continue;
        }
        if (is_dir($schemesDir . '/' . $entry) && str_starts_with($entry, 'PL_')) {
            $dirs[] = $entry;
        }
    }
    natsort($dirs);
    return array_values(array_reverse($dirs));
}

function resolveScheme(string $requested): string
{
    $available = listAvailableSchemes();
    $requested = trim($requested);
    if ($requested !== '' && in_array($requested, $available, true)) {
        return $requested;
    }
    if (!empty($available)) {
        return $available[0];
    }
    return $requested !== '' ? $requested : 'PL_009_V4';
}

function checkRequiredExtensions(): array
{
    $required = ['openssl', 'soap', 'dom', 'curl', 'gd', 'mbstring', 'xml', 'json'];
    $missing = [];
    foreach ($required as $ext) {
        if (!extension_loaded($ext)) {
            $missing[] = $ext;
        }
    }
    return $missing;
}

$action = $argv[1] ?? '';
$autoloadPath = __DIR__ . '/vendor/autoload.php';

if ($action === 'health') {
    $vendorInstalled = is_file($autoloadPath);
    $missingExt = checkRequiredExtensions();
    $schemes = listAvailableSchemes();
    respond([
        'ok' => $vendorInstalled && empty($missingExt),
        'php_version' => PHP_VERSION,
        'vendor_installed' => $vendorInstalled,
        'missing_extensions' => $missingExt,
        'detected_scheme' => $schemes[0] ?? '',
        'available_schemes' => $schemes,
    ]);
}

if (!is_file($autoloadPath)) {
    respond([
        'ok' => false,
        'erro' => 'Dependencias PHP fiscais nao instaladas (execute "composer install" em backend/fiscal ou rode via Docker).',
    ], 1);
}

require $autoloadPath;

use NFePHP\Common\Certificate;
use NFePHP\DA\NFe\Danfe;
use NFePHP\NFe\Common\Standardize;
use NFePHP\NFe\Complements;
use NFePHP\NFe\Make;
use NFePHP\NFe\Tools;

function onlyDigits(string $value): string
{
    return (string)preg_replace('/\D+/', '', $value);
}

function generateSafeCNF(int $nNF): string
{
    $nNFStr = str_pad((string)$nNF, 8, '0', STR_PAD_LEFT);
    $forbidden = [
        '00000000', '11111111', '22222222', '33333333', '44444444',
        '55555555', '66666666', '77777777', '88888888', '99999999',
        '12345678', '23456789', '34567890', '45678901', '56789012',
        '67890123', '78901234', '89012345', '90123456', '01234567',
        $nNFStr,
    ];

    for ($i = 0; $i < 20; $i++) {
        $candidate = str_pad((string)random_int(10000000, 99999999), 8, '0', STR_PAD_LEFT);
        if (!in_array($candidate, $forbidden, true)) {
            return $candidate;
        }
    }
    return '74928163';
}

function renderDanfePdfBase64(string $xmlAutorizado, ?string $logoBase64 = null): string
{
    $danfe = new Danfe($xmlAutorizado);
    $danfe->debugMode(false);
    $logo = null;
    if (!empty($logoBase64)) {
        $clean = trim($logoBase64);
        if (str_contains($clean, ',')) {
            $parts = explode(',', $clean, 2);
            $clean = $parts[1];
        }
        $logo = 'data://text/plain;base64,' . $clean;
    }
    $pdfBytes = $danfe->render($logo);
    return base64_encode($pdfBytes);
}

function buildNFeXml(array $nota, int $tpAmb): string
{
    $nfe = new Make();

    // 1. Cabecalho infNFe
    $inf = new stdClass();
    $inf->versao = '4.00';
    $inf->Id = '';
    $nfe->taginfNFe($inf);

    $emitInput = $nota['emitente'] ?? [];
    $emitEnd = $emitInput['endereco'] ?? [];
    $destInput = $nota['destinatario'] ?? [];
    $destEnd = $destInput['endereco'] ?? [];

    $ufEmit = strtoupper(trim((string)($emitEnd['uf'] ?? '')));
    $ufDest = strtoupper(trim((string)($destEnd['uf'] ?? '')));
    $operacaoInterna = ($ufEmit !== '' && $ufEmit === $ufDest);

    $numero = (int)($nota['numero'] ?? 1);
    $serie = (int)($nota['serie'] ?? 5);

    // 2. Identificacao (ide)
    $ide = new stdClass();
    $ide->cUF = (int)($nota['cuf'] ?? 35);
    $ide->cNF = generateSafeCNF($numero);
    $ide->natOp = trim((string)($nota['nat_op'] ?? 'VENDA DE MERCADORIA'));
    $ide->mod = 55; // NF-e apenas
    $ide->serie = $serie;
    $ide->nNF = $numero;
    $ide->dhEmi = !empty($nota['dh_emi']) ? (string)$nota['dh_emi'] : date('c');
    $ide->tpNF = 1; // 1 = Saida
    $ide->idDest = $operacaoInterna ? 1 : 2; // 1 = Interna, 2 = Interestadual
    $ide->cMunFG = onlyDigits((string)($emitEnd['cmun'] ?? ''));
    $ide->tpImp = 1; // 1 = DANFE Retrato
    $ide->tpEmis = 1; // 1 = Emissao normal
    $ide->tpAmb = $tpAmb;
    $ide->finNFe = 1; // 1 = NF-e normal
    $ide->indFinal = (int)($nota['ind_final'] ?? 1); // 1 = Consumidor final
    $ide->indPres = (int)($nota['ind_pres'] ?? 2);   // 1 = Presencial, 2 = Internet
    if (in_array($ide->indPres, [2, 3, 4, 9], true)) {
        $ide->indIntermed = (int)($nota['ind_intermed'] ?? 0); // 0 = Sem intermediador
    }
    $ide->procEmi = 0;
    $ide->verProc = 'AZ3D-NFE-1.0';
    $nfe->tagide($ide);

    // 3. Emitente (MEI Simples Nacional -> CRT = 4 obrigatorio pela NT 2024.001)
    $emit = new stdClass();
    $emit->xNome = trim((string)($emitInput['razao_social'] ?? ''));
    $fantasia = trim((string)($emitInput['nome_fantasia'] ?? ''));
    if ($fantasia !== '') {
        $emit->xFant = $fantasia;
    }
    $emit->CNPJ = onlyDigits((string)($emitInput['cnpj'] ?? ''));
    $ieEmit = strtoupper(trim((string)($emitInput['ie'] ?? '')));
    $emit->IE = $ieEmit === 'ISENTO' ? 'ISENTO' : onlyDigits($ieEmit);
    $emit->CRT = 4; // Simples Nacional - Microempreendedor Individual (MEI)
    $nfe->tagemit($emit);

    $enderEmit = new stdClass();
    $enderEmit->xLgr = trim((string)($emitEnd['logradouro'] ?? ''));
    $enderEmit->nro = trim((string)($emitEnd['numero'] ?? 'S/N'));
    $cplEmit = trim((string)($emitEnd['complemento'] ?? ''));
    if ($cplEmit !== '') {
        $enderEmit->xCpl = $cplEmit;
    }
    $enderEmit->xBairro = trim((string)($emitEnd['bairro'] ?? ''));
    $enderEmit->cMun = onlyDigits((string)($emitEnd['cmun'] ?? ''));
    $enderEmit->xMun = trim((string)($emitEnd['municipio'] ?? ''));
    $enderEmit->UF = $ufEmit;
    $enderEmit->CEP = onlyDigits((string)($emitEnd['cep'] ?? ''));
    $enderEmit->cPais = '1058';
    $enderEmit->xPais = 'BRASIL';
    $foneEmit = onlyDigits((string)($emitEnd['fone'] ?? ''));
    if ($foneEmit !== '') {
        $enderEmit->fone = $foneEmit;
    }
    $nfe->tagenderEmit($enderEmit);

    // 4. Destinatario
    $dest = new stdClass();
    // Em Homologacao (tpAmb=2), a SEFAZ exige exatamente este texto em xNome.
    $dest->xNome = ($tpAmb === 2)
        ? 'NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL'
        : trim((string)($destInput['nome'] ?? ''));

    $docDest = onlyDigits((string)($destInput['cpf_cnpj'] ?? ''));
    if (strlen($docDest) === 11) {
        $dest->CPF = $docDest;
        $dest->indIEDest = 9; // Nao contribuinte
    } else {
        $dest->CNPJ = $docDest;
        $dest->indIEDest = (int)($destInput['ind_ie_dest'] ?? 9);
        $ieDest = onlyDigits((string)($destInput['ie'] ?? ''));
        if ($dest->indIEDest === 1 && $ieDest !== '') {
            $dest->IE = $ieDest;
        }
    }
    $emailDest = trim((string)($destInput['email'] ?? ''));
    if ($emailDest !== '') {
        $dest->email = $emailDest;
    }
    $nfe->tagdest($dest);

    $enderDest = new stdClass();
    $enderDest->xLgr = trim((string)($destEnd['logradouro'] ?? ''));
    $enderDest->nro = trim((string)($destEnd['numero'] ?? 'S/N'));
    $cplDest = trim((string)($destEnd['complemento'] ?? ''));
    if ($cplDest !== '') {
        $enderDest->xCpl = $cplDest;
    }
    $enderDest->xBairro = trim((string)($destEnd['bairro'] ?? ''));
    $enderDest->cMun = onlyDigits((string)($destEnd['cmun'] ?? ''));
    $enderDest->xMun = trim((string)($destEnd['municipio'] ?? ''));
    $enderDest->UF = $ufDest;
    $enderDest->CEP = onlyDigits((string)($destEnd['cep'] ?? ''));
    $enderDest->cPais = '1058';
    $enderDest->xPais = 'BRASIL';
    $foneDest = onlyDigits((string)($destEnd['fone'] ?? ''));
    if ($foneDest !== '') {
        $enderDest->fone = $foneDest;
    }
    $nfe->tagenderDest($enderDest);

    // 5. Itens + Tributacao MEI (CSOSN 102 + PIS/COFINS CST 07)
    $itens = $nota['itens'] ?? [];
    if (empty($itens) || !is_array($itens)) {
        throw new RuntimeException('Informe ao menos 1 item na NF-e.');
    }

    $totalProd = 0.0;
    $totalFrete = 0.0;
    $totalDesc = 0.0;
    $totalPesoL = 0.0;
    $totalPesoB = 0.0;

    foreach ($itens as $idx => $item) {
        $nItem = $idx + 1;
        $qCom = (float)($item['quantidade'] ?? 1);
        $vUn = (float)($item['valor_unitario'] ?? 0);
        $vProd = round($qCom * $vUn, 2);
        $vFrete = round((float)($item['frete'] ?? 0), 2);
        $vDesc = round((float)($item['desconto'] ?? 0), 2);
        $pesoLItem = max(0.0, (float)($item['peso_liquido_kg'] ?? 0));
        $pesoBItem = max(0.0, (float)($item['peso_bruto_kg'] ?? 0));

        $totalProd = round($totalProd + $vProd, 2);
        $totalFrete = round($totalFrete + $vFrete, 2);
        $totalDesc = round($totalDesc + $vDesc, 2);
        $totalPesoL = round($totalPesoL + ($pesoLItem * $qCom), 3);
        $totalPesoB = round($totalPesoB + ($pesoBItem * $qCom), 3);

        $cfop = onlyDigits((string)($item['cfop'] ?? ''));
        if ($cfop === '') {
            $cfop = $operacaoInterna ? '5102' : '6102';
        }
        $ncm = onlyDigits((string)($item['ncm'] ?? ''));
        if ($ncm === '') {
            $ncm = '39264000';
        }
        $cest = onlyDigits((string)($item['cest'] ?? ''));
        $ean = trim((string)($item['ean'] ?? ''));
        if ($ean === '') {
            $ean = 'SEM GTIN';
        }
        $unidade = strtoupper(trim((string)($item['unidade'] ?? 'UN')));
        if ($unidade === '' || $unidade === 'UNIDADE') {
            $unidade = 'UN';
        }

        $prod = new stdClass();
        $prod->item = $nItem;
        $prod->cProd = trim((string)($item['codigo'] ?? ('ITEM' . $nItem)));
        $prod->cEAN = $ean;
        $prod->xProd = trim((string)($item['descricao'] ?? 'PRODUTO'));
        $prod->NCM = $ncm;
        $prod->CFOP = $cfop;
        $prod->uCom = $unidade;
        $prod->qCom = number_format($qCom, 4, '.', '');
        $prod->vUnCom = number_format($vUn, 2, '.', '');
        $prod->vProd = number_format($vProd, 2, '.', '');
        $prod->cEANTrib = $ean;
        $prod->uTrib = $unidade;
        $prod->qTrib = $prod->qCom;
        $prod->vUnTrib = $prod->vUnCom;
        if ($vFrete > 0) {
            $prod->vFrete = number_format($vFrete, 2, '.', '');
        }
        if ($vDesc > 0) {
            $prod->vDesc = number_format($vDesc, 2, '.', '');
        }
        $prod->indTot = 1;
        $nfe->tagprod($prod);

        if (strlen($cest) === 7) {
            $cestObj = new stdClass();
            $cestObj->item = $nItem;
            $cestObj->CEST = $cest;
            $nfe->tagCEST($cestObj);
        }

        $imp = new stdClass();
        $imp->item = $nItem;
        $imp->vTotTrib = 0.00;
        $nfe->tagimposto($imp);

        $icms = new stdClass();
        $icms->item = $nItem;
        $icms->orig = (int)($item['origem'] ?? 0); // 0 = Nacional
        $icms->CSOSN = trim((string)($item['csosn'] ?? '400')) ?: '400';
        $nfe->tagICMSSN($icms);

        $pis = new stdClass();
        $pis->item = $nItem;
        $pis->CST = '07'; // Operacao isenta (MEI recolhe via DAS)
        $nfe->tagPIS($pis);

        $cofins = new stdClass();
        $cofins->item = $nItem;
        $cofins->CST = '07';
        $nfe->tagCOFINS($cofins);
    }

    // 6. Totais (ICMSTot)
    $vNF = round($totalProd + $totalFrete - $totalDesc, 2);
    if ($vNF < 0) {
        $vNF = 0.00;
    }

    $tot = new stdClass();
    $tot->vBC = 0.00;
    $tot->vICMS = 0.00;
    $tot->vICMSDeson = 0.00;
    $tot->vFCP = 0.00;
    $tot->vBCST = 0.00;
    $tot->vST = 0.00;
    $tot->vFCPST = 0.00;
    $tot->vFCPSTRet = 0.00;
    $tot->vProd = number_format($totalProd, 2, '.', '');
    $tot->vFrete = number_format($totalFrete, 2, '.', '');
    $tot->vSeg = 0.00;
    $tot->vDesc = number_format($totalDesc, 2, '.', '');
    $tot->vII = 0.00;
    $tot->vIPI = 0.00;
    $tot->vIPIDevol = 0.00;
    $tot->vPIS = 0.00;
    $tot->vCOFINS = 0.00;
    $tot->vOutro = 0.00;
    $tot->vNF = number_format($vNF, 2, '.', '');
    $tot->vTotTrib = 0.00;
    $nfe->tagICMSTot($tot);

    // 7. Transporte + Volumes (peso liquido / peso bruto quando informados)
    $transp = new stdClass();
    $transp->modFrete = (int)($nota['mod_frete'] ?? 9);
    $nfe->tagtransp($transp);

    if ($totalPesoL > 0 || $totalPesoB > 0) {
        $vol = new stdClass();
        $vol->item = 1;
        $vol->qVol = 1;
        $vol->esp = 'CAIXA';
        if ($totalPesoL > 0) {
            $vol->pesoL = number_format($totalPesoL, 3, '.', '');
        }
        if ($totalPesoB > 0) {
            $vol->pesoB = number_format($totalPesoB, 3, '.', '');
        }
        $nfe->tagvol($vol);
    }

    // 8. Pagamento
    $pag = new stdClass();
    $pag->vTroco = 0.00;
    $nfe->tagpag($pag);

    $pagInput = $nota['pagamento'] ?? [];
    $tPag = trim((string)($pagInput['tipo'] ?? '17'));
    if ($tPag === '') {
        $tPag = '17';
    }
    $vPag = isset($pagInput['valor']) && (float)$pagInput['valor'] > 0
        ? round((float)$pagInput['valor'], 2)
        : $vNF;

    $detPag = new stdClass();
    $detPag->indPag = (int)($pagInput['ind_pag'] ?? 0); // 0 = A vista, 1 = A prazo
    $detPag->tPag = $tPag;
    $detPag->vPag = number_format($vPag, 2, '.', '');
    if ($tPag === '99' && !empty($pagInput['descricao_outros'])) {
        $detPag->xPag = trim((string)$pagInput['descricao_outros']);
    }
    if (in_array($tPag, ['03', '04', '17'], true)) {
        $detPag->tpIntegra = (int)($pagInput['tp_integra'] ?? 2); // 2 = Pagamento nao integrado
    }
    $nfe->tagdetPag($detPag);

    // 9. Informacoes complementares
    $infCpl = trim((string)($nota['inf_cpl'] ?? ''));
    if ($infCpl === '') {
        $infCpl = 'DOCUMENTO EMITIDO POR MEI OPTANTE PELO SIMPLES NACIONAL. NAO GERA DIREITO A CREDITO FISCAL DE ICMS/IPI.';
    }
    $infAdic = new stdClass();
    $infAdic->infCpl = $infCpl;
    $nfe->taginfAdic($infAdic);

    // 10. Responsavel Tecnico + CSRT (obrigatorio na SEFAZ-PR em producao desde 01/04/2026)
    $respTec = $nota['resp_tec'] ?? null;
    if (is_array($respTec) && !empty($respTec['cnpj']) && !empty($respTec['contato']) && !empty($respTec['email']) && !empty($respTec['fone'])) {
        $rt = new stdClass();
        $rt->CNPJ = onlyDigits((string)$respTec['cnpj']);
        $rt->xContato = trim((string)$respTec['contato']);
        $rt->email = trim((string)$respTec['email']);
        $rt->fone = onlyDigits((string)$respTec['fone']);
        $idCSRT = trim((string)($respTec['id_csrt'] ?? ''));
        $csrt = trim((string)($respTec['csrt'] ?? ''));
        if ($idCSRT !== '' && $csrt !== '') {
            $rt->idCSRT = $idCSRT;
            $rt->CSRT = $csrt;
        }
        $nfe->taginfRespTec($rt);
    }

    $xml = $nfe->getXML();
    $errors = $nfe->getErrors();
    if (!empty($errors)) {
        throw new RuntimeException('Erros de validacao do XML: ' . implode(' | ', $errors));
    }
    return $xml;
}

try {
    $rawInput = stream_get_contents(STDIN);
    $input = json_decode($rawInput ?: '{}', true, 512, JSON_THROW_ON_ERROR);

    if ($action === 'danfe') {
        $xml = (string)($input['xml_autorizado'] ?? '');
        if (trim($xml) === '') {
            respond(['ok' => false, 'erro' => 'xml_autorizado obrigatorio'], 1);
        }
        $pdfBase64 = renderDanfePdfBase64($xml, $input['logo_base64'] ?? null);
        respond([
            'ok' => true,
            'pdf_base64' => $pdfBase64,
        ]);
    }

    if ($action === 'preview') {
        $config = $input['config'] ?? [];
        $tpAmb = (int)($config['tpAmb'] ?? 2);
        $xmlPreview = buildNFeXml($input['nota'] ?? [], $tpAmb);

        $chave = '';
        if (preg_match('/Id="NFe(\d{44})"/', $xmlPreview, $m)) {
            $chave = $m[1];
        }

        // Danfe renderiza XML nao protocolado automaticamente com a tarja "SEM VALOR FISCAL".
        $pdfBase64 = renderDanfePdfBase64($xmlPreview, $input['logo_base64'] ?? null);

        respond([
            'ok' => true,
            'chave' => $chave,
            'xml_preview' => $xmlPreview,
            'pdf_base64' => $pdfBase64,
        ]);
    }

    if ($action === 'cancelar') {
        $config = $input['config'] ?? [];
        $config['schemes'] = resolveScheme((string)($config['schemes'] ?? ''));
        $config['versao'] = (string)($config['versao'] ?? '4.00');
        $config['atualizacao'] = (string)($config['atualizacao'] ?? date('Y-m-d H:i:s'));

        $chave = onlyDigits((string)($input['chave'] ?? ''));
        $protocolo = trim((string)($input['protocolo'] ?? ''));
        $justificativa = trim((string)($input['justificativa'] ?? ''));

        if (strlen($chave) !== 44) {
            throw new RuntimeException('Chave de acesso da NF-e invalida (esperados 44 digitos).');
        }
        if ($protocolo === '') {
            throw new RuntimeException('Protocolo de autorizacao da NF-e obrigatorio para cancelamento.');
        }
        $justLen = mb_strlen($justificativa, 'UTF-8');
        if ($justLen < 15 || $justLen > 255) {
            throw new RuntimeException('A justificativa do cancelamento deve ter entre 15 e 255 caracteres.');
        }

        $pfxRaw = base64_decode((string)($input['cert_pfx_base64'] ?? ''), true);
        if ($pfxRaw === false || $pfxRaw === '') {
            throw new RuntimeException('Certificado digital A1 (.pfx) ausente ou invalido.');
        }

        $cert = Certificate::readPfx($pfxRaw, (string)($input['cert_password'] ?? ''));
        $tools = new Tools(json_encode($config, JSON_THROW_ON_ERROR), $cert);
        $tools->model('55');

        $respSefaz = $tools->sefazCancela($chave, $justificativa, $protocolo);
        $std = (new Standardize($respSefaz))->toStd();
        $cStatLote = (int)($std->cStat ?? 0);

        if ($cStatLote !== 128) {
            respond([
                'ok' => false,
                'cstat' => (string)$cStatLote,
                'motivo' => (string)($std->xMotivo ?? 'Lote de evento de cancelamento nao processado pela SEFAZ'),
            ], 1);
        }

        $infEvento = $std->retEvento->infEvento ?? null;
        $cStatEvento = (int)($infEvento->cStat ?? 0);
        $motivoEvento = (string)($infEvento->xMotivo ?? 'Evento de cancelamento rejeitado pela SEFAZ');

        // 135 = Evento registrado e vinculado a NF-e, 136 = registrado sem vinculo, 155 = homologado fora de prazo
        if (!in_array($cStatEvento, [135, 136, 155], true)) {
            respond([
                'ok' => false,
                'cstat' => (string)$cStatEvento,
                'motivo' => $motivoEvento,
            ], 1);
        }

        $xmlCancelamento = Complements::toAuthorize($tools->lastRequest, $respSefaz);

        respond([
            'ok' => true,
            'cstat' => (string)$cStatEvento,
            'motivo' => $motivoEvento,
            'protocolo_cancelamento' => (string)($infEvento->nProt ?? ''),
            'xml_cancelamento' => $xmlCancelamento,
        ]);
    }

    if ($action === 'emitir') {
        $config = $input['config'] ?? [];
        $config['schemes'] = resolveScheme((string)($config['schemes'] ?? ''));
        $config['versao'] = (string)($config['versao'] ?? '4.00');
        $config['atualizacao'] = (string)($config['atualizacao'] ?? date('Y-m-d H:i:s'));
        $tpAmb = (int)($config['tpAmb'] ?? 2);

        $pfxRaw = base64_decode((string)($input['cert_pfx_base64'] ?? ''), true);
        if ($pfxRaw === false || $pfxRaw === '') {
            throw new RuntimeException('Certificado digital A1 (.pfx) ausente ou invalido.');
        }

        $cert = Certificate::readPfx($pfxRaw, (string)($input['cert_password'] ?? ''));
        $tools = new Tools(json_encode($config, JSON_THROW_ON_ERROR), $cert);
        $tools->model('55');

        $xmlNaoAssinado = buildNFeXml($input['nota'] ?? [], $tpAmb);
        $xmlAssinado = $tools->signNFe($xmlNaoAssinado);

        // NT 2025.001: lote com 1 NF-e exige modo sincrono ($indSinc = 1).
        $idLote = str_pad((string)($input['id_lote'] ?? 1), 15, '0', STR_PAD_LEFT);
        $respSefaz = $tools->sefazEnviaLote([$xmlAssinado], $idLote, 1);

        $std = (new Standardize($respSefaz))->toStd();
        $cStatLote = (int)($std->cStat ?? 0);

        if ($cStatLote !== 104) {
            respond([
                'ok' => false,
                'cstat' => (string)$cStatLote,
                'motivo' => (string)($std->xMotivo ?? 'Erro no processamento do lote pela SEFAZ'),
                'scheme' => $config['schemes'],
            ], 1);
        }

        $infProt = $std->protNFe->infProt ?? null;
        $cStatNota = (int)($infProt->cStat ?? 0);
        $chave = (string)($infProt->chNFe ?? '');
        $motivo = (string)($infProt->xMotivo ?? 'NF-e rejeitada pela SEFAZ');

        if ($cStatNota !== 100) {
            respond([
                'ok' => false,
                'cstat' => (string)$cStatNota,
                'motivo' => $motivo,
                'chave' => $chave,
                'scheme' => $config['schemes'],
            ], 1);
        }

        $xmlAutorizado = Complements::toAuthorize($xmlAssinado, $respSefaz);
        $pdfBase64 = '';
        if ($input['gerar_pdf'] ?? true) {
            $pdfBase64 = renderDanfePdfBase64($xmlAutorizado, $input['logo_base64'] ?? null);
        }

        respond([
            'ok' => true,
            'cstat' => (string)$cStatNota,
            'motivo' => $motivo,
            'chave' => $chave,
            'protocolo' => (string)($infProt->nProt ?? ''),
            'scheme' => $config['schemes'],
            'xml_autorizado' => $xmlAutorizado,
            'pdf_base64' => $pdfBase64,
        ]);
    }

    respond(['ok' => false, 'erro' => "Acao desconhecida: {$action}"], 1);
} catch (Throwable $e) {
    fwrite(STDERR, $e->getMessage() . "\n" . $e->getTraceAsString() . "\n");
    respond(['ok' => false, 'erro' => $e->getMessage()], 1);
}
