# AGENT.md

Instrucoes para agentes trabalhando neste repositorio.

## Contexto Do Projeto

AZ3D e uma plataforma multi-tenant para lojas de produtos de impressao 3D. O MVP atual e:

- tenant por URL;
- store publica;
- catalogo/produtos/estoque;
- login Google para comprador/admin/tenant;
- carrinho e checkout Mercado Pago;
- painel admin;
- integracoes base com marketplaces;
- conta master `master_admin`;
- transportadoras/tracking Correios por tenant;
- Docker e CI.

Tracking e modulo opcional por tenant. A consulta Correios exige credenciais validas do tenant no CWS e objetos vinculados ao contrato/remetente.

## Regras De Trabalho

- Manter mudancas pequenas e alinhadas ao escopo do MVP.
- Preferir padroes existentes do projeto.
- Nao reverter alteracoes do usuario.
- Nao versionar segredos nem editar `backend/.env` para valores reais.
- Atualizar `backend/.env.example` quando criar nova variavel de ambiente.
- Atualizar `docker-compose.yml` quando a variavel for necessaria em container.
- Depois de mexer em Go, rodar `gofmt`.
- Antes de concluir mudancas de codigo, validar com os comandos abaixo.

## Comandos

Backend:

```bash
cd backend
go test ./...
go build ./...
```

Frontend:

```bash
cd frontend
npm run build
```

Maker Engine (Estúdio 3D Python / FastAPI):

```bash
cd maker-engine
uv run --no-sync pytest -v
```

Docker:

```bash
docker compose config
```

## Arquitetura

Backend:

- `backend/main.go`: entrypoint da aplicacao (inicializa config, banco e `internal/app`).
- `backend/internal/app`: bootstrap, handlers wiring, background jobs e router (`router.go`).
- `backend/config`: carregamento de envs.
- `backend/database`: conexao, migration e bootstrap inicial.
- `backend/models`: entidades e inputs.
- `backend/handlers`: HTTP handlers.
- `backend/middleware`: auth/admin middleware.
- `backend/internal/services`: servicos de dominio (precificacao, cupons).
- `backend/internal/marketplaces`: conectores de sincronizacao de marketplace (Mercado Livre, Shopee, Amazon).
- `backend/internal/marketplacehub`: hub de templates, compliance, publicacao, metricas, boost Shopee e relatorios PDF.
- `backend/internal/fiscal` e `backend/fiscal`: cliente Go + bridge PHP (`sped-nfe`) para emissao e cancelamento de NF-e (modelo 55).
- `backend/internal/carriers`: contratos e conectores de transportadora (Correios/SuperFrete).
- `backend/cmd/az3d-*-mcp` e `backend/internal/mcpserver`: servidores MCP read-only por marketplace.
- contas de transportadora ficam em `tenant_carrier_accounts`, com credenciais criptografadas.

Maker Engine (ProjetoMaker 3D integrado):

- `maker-engine/`: servico local Python 3.12 + FastAPI (`uv`) para CAD manifold (`vtracer` + `manifold3d`), litofania, Vasinhos Cozy SDF na GPU, IA volumetrica 360° e analise DFM.
- `Iniciar-Maker-Engine.bat`: atalho Windows na raiz para iniciar o motor local em `http://127.0.0.1:8000`.
- `stl/`: pasta local (ignorada pelo git) com modelos `.3mf`/`.stl` prontos e saidas do motor.
- `.agents/rules/3d-print-preferences.md` e `.agents/skills/3d-print-geometry/SKILL.md`: regras de geometria CAD e preferencias sem AMS.

Frontend:

- `frontend/src/features/store`: catalogo e vitrine publica.
- `frontend/src/features/admin`: painel administrativo (produtos, pedidos, marketplaces, relatorios, NF-e, Estudio 3D e Split 3MF).
- `frontend/src/features/cart`: carrinho e checkout.
- `frontend/src/features/user-settings`: perfil e configuracoes do comprador.
- `frontend/src/apps`: wrappers de rota/autenticacao (`AdminApp`, `StoreApp`, `CatalogApp`, `LoginPage`).
- `frontend/src/components`: UI kit compartilhado.
- `frontend/src/shared`: hooks, utilitarios e motores 3MF/malha compartilhados.
- `frontend/src/context`: auth/cart/loading/theme.
- `frontend/src/services/api/`: clientes HTTP modularizados por dominio.
- `frontend/src/types`: contratos TypeScript.

## Pagamento

Visitante pode navegar na store, mas adicionar ao carrinho exige `customer` autenticado. O `CartContext` dispara `az3d:require-login` quando a tentativa vem de visitante ou role diferente de comprador.

Checkout usa Mercado Pago Checkout Pro:

- Pedido nasce como `pending_payment`.
- Cada tenant conecta sua conta Mercado Pago por OAuth; tokens ficam criptografados no banco.
- Backend cria preference com o access token do tenant do pedido.
- Frontend redireciona para `checkout_url`.
- Webhook `POST /api/webhooks/payments/mercadopago/{tenant_id}` atualiza status usando a credencial do mesmo tenant.
- Pagamento aprovado vira `paid`.
- Pagamento rejeitado/cancelado vira `cancelled` e libera estoque.

Env relevante:

- `MERCADO_PAGO_API_BASE_URL`
- `FRONTEND_BASE_URL`
- `API_PUBLIC_BASE_URL`
- `CREDENTIAL_ENCRYPTION_KEY`

Client ID, Client Secret, Redirect URI e secret do webhook Mercado Pago sao configurados pelo `master_admin` e persistidos criptografados; nao ficam em env.

## Login Google

Rotas:

- `GET /api/auth/google/start`
- `GET /api/auth/google/callback`

Fluxo:

- Backend usa Authorization Code Flow.
- `state` e assinado com `JWT_SECRET` e carrega `scope`, `tenant_id`, `return_to` e `store_name`.
- `scope=customer` cria/entra comprador no tenant ativo.
- `scope=admin` so entra se o e-mail ja existir como `admin`, `tenant_admin` ou `master_admin`.
- `scope=seller` cria tenant e usuario `tenant_admin` quando o e-mail ainda nao existe.
- Frontend consome `/auth/google/callback#token=...` antes de montar o `AuthProvider`.

Nao retornar token Google ou segredo OAuth em respostas. O frontend so recebe JWT AZ3D.

## Segurança

Ao mexer em seguranca, preservar ou melhorar:

- `JWT_SECRET` forte em producao.
- `JWT_TTL_HOURS`.
- `REQUIRE_STRONG_SECRETS`.
- `CORS_ALLOWED_ORIGINS`.
- `TRUSTED_PROXIES`.
- `MAX_UPLOAD_MB`.
- `CREDENTIAL_ENCRYPTION_KEY`.
- `GOOGLE_OAUTH_CLIENT_ID`.
- `GOOGLE_OAUTH_CLIENT_SECRET`.
- `GOOGLE_OAUTH_REDIRECT_URL`.
- `CORREIOS_API_BASE_URL`.
- `CORREIOS_TOKEN_BASE_URL`.
- `TRACKING_SYNC_INTERVAL_MINUTES`.
- validacao de webhook Mercado Pago.
- protecao de rotas admin por role.
- role `master_admin` pode selecionar tenant via `X-Tenant-ID`; `tenant_admin` nao deve escapar do tenant do JWT.

Evitar:

- CORS aberto em producao.
- token hardcoded.
- retorno de dados sensiveis em JSON.
- upload sem limite ou sem extensao permitida.
- retornar credenciais descriptografadas pela API.

## Admin Master E Transportadoras

Conta criada no bootstrap para desenvolvimento:

```text
usuario: admin
senha: Admin@123
role: master_admin
```

Conta tenant inicial:

```text
email: teste@gmail.com
senha: Teste@123
role: tenant_admin
```

Antes de producao, trocar senha e configurar `REQUIRE_STRONG_SECRETS=true`.

Transportadoras:

- `GET /api/admin/carrier-accounts`
- `POST /api/admin/carrier-accounts`
- `PATCH /api/admin/carrier-accounts/:id/toggle`
- `GET /api/admin/carrier-health`
- `GET /api/admin/shipments`
- `POST /api/admin/shipments`
- `POST /api/admin/shipments/:id/sync`
- `POST /api/admin/shipments/sync`

Payload esperado para salvar:

```json
{
  "provider": "correios",
  "account_name": "Correios",
  "auth_type": "contract_credentials",
  "is_active": true,
  "sync_tracking": true,
  "credentials": {}
}
```

O campo `credentials` deve ser criptografado no backend e nunca deve voltar em respostas JSON.

Correios:

- Conector em `backend/internal/carriers/correios`.
- Aceita `access_token` pronto ou gera token pela API Token com `token_username` e `token_password`.
- `auth_type=contract_credentials` usa `/v1/autentica/contrato`.
- `auth_type=posting_card` usa `/v1/autentica/cartaopostagem`.
- O sync salva novos `shipment_events`, atualiza `order_shipments` e marca o pedido como `delivered` quando o envio for entregue.
- Job automatico so roda quando `TRACKING_SYNC_INTERVAL_MINUTES > 0`.

## UX/Produto

Store deve ser orientada a compra de produto pronto:

- textos comerciais;
- estoque claro;
- produto sem estoque com botao desabilitado;
- checkout claro;
- status sem prometer rastreio.

Admin deve ser operacional e direto:

- produtos;
- estoque;
- pedidos;
- precificacao;
- marketplaces.
- transportadoras;
- rastreio por pedido quando houver envio vinculado.

## Graphify

Se `graphify-out/graph.json` existir e a tarefa for uma pergunta sobre arquitetura/conteudo do codigo, consultar o grafo primeiro:

```bash
graphify query "pergunta"
```

Use o grafo como apoio, mas confirme nos arquivos reais antes de editar.
