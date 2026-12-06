---
trigger: always_on
description: Preferências persistentes de impressão 3D (sem AMS), pasta de saída stl/ e tolerâncias de encaixe do usuário no AZ3D / Maker Engine.
---

# Preferências de Impressão 3D do Usuário (AZ3D / Maker Engine)

- **Formato de saída padrão:** gerar **apenas 1 arquivo `.3mf`** por pedido na pasta dedicada `stl/` na raiz do repositório `az3d` (não duplicar múltiplos `.stl` + `.3mf` ou múltiplas variações, salvo pedido explícito).
- **Impressora sem AMS (multi-cor manual):**
  - Quando o modelo tiver cores diferentes (ex.: base preta + letras brancas), separar as peças por cor como objetos `<item>` independentes **lado a lado em `z = 0`** no `<build>` do `.3mf`, preservando as cores corretas em `<m:basematerials>` para facilitar dividir em Placa 1 / Placa 2 no fatiador.
- **Padrão de encaixe manual em depressão (cavidade sem relevo):**
  - **Folga da cavidade:** **`+0,25 mm`** em todo o contorno da depressão (`offset(+0.25)`), garantindo encaixe suave mesmo sem calibração fina de fluxo XY.
  - **Chanfro inferior anti-pé-de-elefante (lead-in chamfer):** aplicar chanfro recuado na base inferior (`z = 0 .. 0,30 mm`) das peças encaixáveis (mantendo núcleo mínimo seguro em traços finos para nunca gerar ilhas flutuantes nem perder aderência na mesa).
  - **Acabamento rente:** quando o usuário pedir sem relevo, igualar a altura da peça encaixável à profundidade da depressão (ex.: `1,6 mm` na cavidade e `1,6 mm` na escrita) para superfície final totalmente plana.
