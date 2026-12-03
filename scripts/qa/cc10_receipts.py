"""比對 CC10 發送端 evidence.jsonl 與已驗章接收器的 JSONL。"""

import argparse
from collections import defaultdict
import json
from pathlib import Path
import re


def rows(path):
    with path.open(encoding="utf-8") as source:
        for line in source:
            if line.strip():
                yield json.loads(line)


def verify(sender, receiver):
    completed = [r for r in sender if r.get("status") == "scenario_passed" and r.get("webhook_delivered") is True]
    reports = [r for r in sender if "http_statuses" in r and "deliveries" in r]
    if len(completed) != 1 or len(reports) != 1:
        raise ValueError("需要單次完整 HTTPS 投遞的發送端紀錄")
    run = completed[0]["run_id"]
    by_route = defaultdict(list)
    for receipt in receiver:
        if receipt["run_id"] == run:
            by_route[receipt["endpoint"]].append(receipt)
    expected = {"merge_failed", "deploy_failed", "deploy_succeeded", "retry"}
    report = reports[0]
    history = report["deliveries"]
    if set(by_route) != expected or set(history) != expected | {"disabled"} or history["disabled"]:
        raise ValueError("啟用及停用端點的紀錄與預期不符")
    digests = {}
    for route in sorted(expected):
        items = history[route]
        receipts = by_route[route]
        codes = [503, 204] if route == "retry" else [204]
        if route == "retry" and report["http_statuses"] != codes:
            raise ValueError("發送端的重試狀態與接收紀錄不符")
        if len(items) != 1 or [r["status"] for r in receipts] != codes:
            raise ValueError(f"{route} 投遞次數或狀態不符")
        item = items[0]
        if item["state"] != "delivered" or item["attemptCount"] != len(codes) or item["lastHttpStatus"] != codes[-1]:
            raise ValueError(f"{route} 發送端終態不符")
        for attempt, r in enumerate(receipts, start=1):
            if r.get("attempt", attempt) != attempt:
                raise ValueError(f"{route} 接收次序不符")
            if (r["event_id"], r["delivery_id"]) != (item["eventId"], item["id"]):
                raise ValueError(f"{route} 事件或投遞 ID 不符")
            digest = r["body_sha256"]
            if not re.fullmatch("[0-9a-f]{64}", digest) or digests.setdefault(item["eventId"], digest) != digest:
                raise ValueError(f"{route} 同一事件的本文摘要不符")
    return run


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sender", type=Path)
    parser.add_argument("receiver", type=Path)
    args = parser.parse_args()
    try:
        run = verify(list(rows(args.sender)), rows(args.receiver))
    except (OSError, ValueError, KeyError, TypeError) as err:
        parser.exit(1, f"CC10 收據比對失敗（{type(err).__name__}）\n")
    print(f"CC10 批次 {run} 發送與接收紀錄一致")
