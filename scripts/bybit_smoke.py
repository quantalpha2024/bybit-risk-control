#!/usr/bin/env python3
"""Bybit 公共行情接口冒烟测试（无需 API Key）。

用法:
    .venv/bin/python scripts/bybit_smoke.py
"""
import json
import sys
import urllib.request

BASE = "https://api.bybit.com"


def get(path: str, params: dict | None = None) -> dict:
    url = BASE + path
    if params:
        qs = "&".join(f"{k}={v}" for k, v in params.items())
        url = f"{url}?{qs}"
    req = urllib.request.Request(url, headers={"User-Agent": "bybit-interview-env/1.0"})
    with urllib.request.urlopen(req, timeout=10) as resp:
        return json.loads(resp.read().decode())


def main() -> int:
    time_resp = get("/v5/market/time")
    print("server time :", time_resp["result"]["timeSecond"])

    ticker = get("/v5/market/tickers", {"category": "spot", "symbol": "BTCUSDT"})
    item = ticker["result"]["list"][0]
    print(f"BTCUSDT last: {item['lastPrice']}  bid: {item['bid1Price']}  ask: {item['ask1Price']}")
    print("Bybit API smoke test passed ✅")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001
        print(f"smoke test failed: {exc}", file=sys.stderr)
        sys.exit(1)
