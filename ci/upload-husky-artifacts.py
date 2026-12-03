#!/usr/bin/env python3
"""Send the frozen deployment job's files to Husky with a stable receipt ID."""

import hashlib
import http.client
import json
import os
from pathlib import Path
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener
from uuid import NAMESPACE_URL, uuid5


class RejectRedirects(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def send(opener, base, operation, job_id, bearer, root, relative):
    source = (root / relative).resolve(strict=True)
    if not source.is_relative_to(root) or not source.is_file():
        raise ValueError(f"artifact must be a regular file inside the checkout: {relative!r}")
    identity = json.dumps([operation, job_id, relative], ensure_ascii=False, separators=(",", ":"))
    upload_id = uuid5(NAMESPACE_URL, "husky:artifact:" + identity)
    query = urlencode({"path": relative})
    endpoint = f"{base}/api/v1/internal/deployments/{quote(operation, safe='')}/artifacts/{upload_id}?{query}"

    with source.open("rb") as body:
        sha256 = hashlib.file_digest(body, "sha256").hexdigest()
        size = os.fstat(body.fileno()).st_size
        headers = {
            "Authorization": f"Bearer {bearer}",
            "Content-Type": "application/octet-stream",
            "Content-Length": str(size),
            "X-Artifact-SHA256": sha256,
        }
        for attempt in range(8):
            body.seek(0)
            request = Request(endpoint, data=body, headers=headers, method="PUT")
            try:
                with opener.open(request, timeout=35) as result:
                    receipt = json.loads(result.read(65536))
                    if (result.status not in (200, 201) or receipt.get("sha256") != sha256
                            or receipt.get("sizeBytes") != size or receipt.get("path") != relative):
                        raise ValueError(f"Husky returned an invalid receipt for {relative!r}")
                    print(f"Husky received {relative!r}, SHA-256 {sha256}, attachment {receipt['id']}")
                    return
            except HTTPError as error:
                with error:
                    try:
                        code = json.loads(error.read(4096)).get("code")
                    except (ValueError, AttributeError):
                        code = None
                temporary = (error.code in (408, 429) or error.code >= 500
                             or (error.code == 409 and code == "artifact_operation_pending"))
                if not temporary:
                    raise ValueError(f"Husky rejected {relative!r} with HTTP {error.code}") from None
                failure = f"HTTP {error.code}"
            except (URLError, OSError, http.client.HTTPException):
                failure = "connection interrupted"
            if attempt < 7:
                print(f"Husky upload retry for {relative!r} ({failure})", file=sys.stderr)
                time.sleep(min(2 ** (attempt + 1), 10))
        raise ValueError(f"Husky could not receive {relative!r} ({failure})")


def main():
    target = json.loads(os.environ.get("HUSKY_TARGET_CONFIG", "{}"))
    ci = target.get("ci", {})
    paths = ci.get("artifactPaths", [])
    if not paths or ci.get("deploymentJob") != os.environ.get("CI_JOB_NAME"):
        return 0

    base = os.environ["HUSKY_ARTIFACT_BASE_URL"].rstrip("/")
    url = urlsplit(base)
    if url.scheme != "https" or not url.hostname or url.username is not None or "?" in base or "#" in base:
        raise ValueError("HUSKY_ARTIFACT_BASE_URL must be an HTTPS base URL without credentials, query or fragment")
    operation = os.environ["HUSKY_OPERATION_ID"]
    job_id = os.environ["CI_JOB_ID"]
    bearer = os.environ["HUSKY_ARTIFACT_ID_TOKEN"]
    if not bearer:
        raise ValueError("Husky artifact CI identity is missing")
    root = Path(os.environ["CI_PROJECT_DIR"]).resolve(strict=True)
    opener = build_opener(RejectRedirects)
    failed = False
    for relative in paths:
        try:
            send(opener, base, operation, job_id, bearer, root, relative)
        except (OSError, ValueError, KeyError) as error:
            print(f"Husky artifact upload failed for {relative!r}: {error}", file=sys.stderr)
            failed = True
    return int(failed)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError) as error:
        sys.exit(f"Husky artifact setup failed: {error}")
