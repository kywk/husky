"""Shared HTTP checks and evidence for the T11 lab."""

import http.client
import json
import time
from datetime import datetime, timezone
from urllib.parse import quote, urlsplit


class CheckFailed(Exception):
    pass


def require(condition, message):
    if not condition:
        raise CheckFailed(message)


def segment(value):
    return quote(str(value), safe="")


class API:
    def __init__(self, name, url, prefix, headers=None):
        address = urlsplit(url)
        require(
            address.scheme == "http"
            and address.hostname == "127.0.0.1"
            and address.port is not None
            and address.path in ("", "/")
            and not (address.username or address.password or address.query or address.fragment),
            f"{name} 須使用 lab 的 127.0.0.1 HTTP 入口",
        )
        self.name = name
        self.port = address.port
        self.prefix = prefix
        self.headers = headers or {}

    def call(self, method, path, body=None, status=200, *, raw=False):
        label = f"{method} {path}"
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        headers = self.headers.copy()
        if body is not None:
            body = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        try:
            connection.request(method, self.prefix + path, body, headers)
            response = connection.getresponse()
            data = response.read()
        except (OSError, http.client.HTTPException) as exc:
            raise CheckFailed(f"{self.name} {label} 連線失敗（{type(exc).__name__}）") from None
        finally:
            connection.close()
        allowed = status if isinstance(status, tuple) else (status,)
        require(response.status in allowed, f"{self.name} {label} 預期 HTTP {status}，收到 {response.status}")
        if raw:
            return data
        if not data:
            return None
        try:
            return json.loads(data)
        except ValueError:
            raise CheckFailed(f"{self.name} {label} 未回傳 JSON") from None


class Evidence:
    def __init__(self, directory):
        self.path = directory / "evidence.jsonl"

    def record(self, step, **fields):
        record = {"at": datetime.now(timezone.utc).isoformat(), "step": step, **fields}
        with self.path.open("a", encoding="utf-8") as out:
            out.write(json.dumps(record, ensure_ascii=False) + "\n")
        print(step, flush=True)


def wait_for(label, observe, timeout, interval=1):
    deadline = time.monotonic() + timeout
    while True:
        result = observe()
        if result is not None:
            return result
        remaining = deadline - time.monotonic()
        require(remaining > 0, f"等待逾時（{label}）")
        time.sleep(min(interval, remaining))
