@echo off
title AZ3D Maker Engine (ProjetoMaker 3D)
cd /d "%~dp0maker-engine"

echo ====================================================================
echo  AZ3D Maker Engine - FastAPI + vtracer + manifold3d + GPU CUDA
echo  Escutando em: http://127.0.0.1:8000
echo  Pasta de saida STL/3MF: %~dp0stl
echo ====================================================================
echo.

if not exist ".venv" (
    echo Ambiente virtual .venv nao encontrado. Executando uv sync --extra gpu...
    uv sync --extra gpu
)

uv run --no-sync uvicorn app.main:app --host 127.0.0.1 --port 8000 --reload
pause
