"""环境自检测试：确保面试所需基础依赖可用。"""
import importlib


def test_python_packages():
    for mod in ("requests", "httpx", "aiohttp", "websockets", "fastapi", "pydantic", "pandas", "numpy", "pybit"):
        importlib.import_module(mod)


def test_pytest_works():
    assert 1 + 1 == 2
