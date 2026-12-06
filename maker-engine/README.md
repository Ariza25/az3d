# AZ3D Maker Engine (ProjetoMaker 3D)

Motor local em **Python 3.12 + FastAPI (`uv`)** integrado à aba **Estúdio 3D** do painel administrativo do **AZ3D**.

## Recursos

- **Logos & CAD**: limpeza de fundo + quantização perceptual LAB (`OpenCV`) → vetorização Bézier (`vtracer` / `.svg` direto) → extrusão booleana CAD estanque (`manifold3d`) em 5 modos (**Relevo 3D**, **AMS Liso**, **Cortador de Biscoito**, **Carimbo Espelhado** e **Vazado/Stencil**) com base, argola de chaveiro e exportação `.STL`, `.3MF` multi-cor, `.GLB` e `.SVG`.
- **Litofania**: conversão de fotos em litofania estanque calibrada para PLA branco (**Arco Curvo**, **Placa Plana** e **Luminária Cilíndrica 360°**) com auto-contraste CLAHE.
- **Vasinhos Cozy (CAD Argila SDF na GPU)**: motor paramétrico analítico em PyTorch CUDA + Marching Cubes + `manifold3d`, DFM 100/100 sem suportes, temas prontos e furo de drenagem opcional.
- **Objetos 360° (IA) + Modo Vasinho / Cachepô**: Escultura Volumétrica Local offline, **Hunyuan3D-2 / 2mini** local na GPU (RTX 4060), TripoSR local e **Tripo3D / Meshy Cloud API**, além de escavação CAD de cavidade de vasinho.
- **Análise DFM automática (`0–100`)**: verifica malha estanque, ilhas soltas/flutuantes, paredes finas em relação ao bico (`0.2–0.8 mm`), overhangs (`> 45°`/`> 60°`) e área de aderência à mesa.

## Como executar

### Atalho 1 clique (Windows)
Execute `Iniciar-Maker-Engine.bat` na raiz do repositório `az3d` e abra a aba **Estúdio 3D** no painel Admin do AZ3D.

### Manualmente

```powershell
cd maker-engine
uv sync --extra gpu   # ou `uv sync` para modo CPU sem PyTorch CUDA
uv run --no-sync uvicorn app.main:app --host 127.0.0.1 --port 8000 --reload
```

A API escuta em `http://127.0.0.1:8000` e salva os arquivos gerados em `../stl/` (pasta ignorada pelo Git).

## Testes

```powershell
cd maker-engine
uv run --no-sync pytest -v
```
