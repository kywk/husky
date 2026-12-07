"""CC10-only TLS edge, GitLab issuer and project Runner lifecycle."""

from contextlib import contextmanager, redirect_stdout
import io
import json
import os
import re
import subprocess
import sys
from urllib.parse import urlsplit

from support import CheckFailed, require, wait_for
from t11 import ROOT, Lab, command

sys.path.insert(0, str(ROOT / "lab"))
from lab import Lab as RuntimeLab
from qa import manage_qa_runner
sys.path.pop(0)


INSTANCE = "cc10-control"
ISSUER = "https://cc10-gitlab.test:8443"
RECEIVER = "https://cc10-husky.test:8443"
AUDIENCE = RECEIVER + "/artifacts"
CI_FILES = {
    "cc10/qa.gitlab-ci.yml": ".gitlab-ci.yml",
    "cc10/deploy.sh": "ci/cc10-deploy.sh",
    "validate-deployment.sh": "ci/husky-validate-deployment.sh",
    "../ci/husky-artifacts.gitlab-ci.yml": "ci/husky-artifacts.gitlab-ci.yml",
    "../ci/upload-husky-artifacts.py": "ci/upload-husky-artifacts.py",
}


def runtime_for_cc10():
    runtime = RuntimeLab(INSTANCE)
    runtime.load()
    command([*runtime.docker_command, "info", "--format", "{{.ServerVersion}}"],
            "讀取 cc10-control Docker Engine（需有專用 lab socket 存取權）", env=runtime.env)
    return runtime


def create_certificates(directory):
    command(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2",
             "-subj", "/CN=Husky CC10 Lab CA", "-addext", "basicConstraints=critical,CA:TRUE",
             "-addext", "keyUsage=critical,keyCertSign,cRLSign", "-addext", "subjectKeyIdentifier=hash", "-keyout", "ca.key", "-out", "ca.crt"],
            "建立 CC10 專用 CA", cwd=directory)
    command(["openssl", "req", "-new", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=cc10-gitlab.test",
             "-keyout", "edge.key", "-out", "edge.csr"], "建立 CC10 入口憑證請求", cwd=directory)
    (directory / "edge.ext").write_text(
        "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\n"
        "subjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid:always\nextendedKeyUsage=serverAuth\n"
        "subjectAltName=DNS:cc10-gitlab.test,DNS:cc10-husky.test\n", encoding="ascii")
    command(["openssl", "x509", "-req", "-in", "edge.csr", "-CA", "ca.crt", "-CAkey", "ca.key",
             "-CAcreateserial", "-days", "2", "-extfile", "edge.ext", "-out", "edge.crt"],
            "簽發 CC10 HTTPS 入口憑證", cwd=directory)


class ControlLab(Lab):
    suite = "CC10"
    ci_files = CI_FILES

    def __init__(self, evidence, run_id, runtime):
        super().__init__(evidence, run_id, instance=INSTANCE)
        self.runtime = runtime
        require(self.config["gitlab_url"] == runtime.gitlab_url and
                self.config["husky_api_internal_url"] == "http://husky-api:8080" and
                self.config["runner_tag"] == "husky-t11", "QA manifest 與 cc10-control 設定不符")
        self.mounts = []
        self.webhook_base = None

    def preflight(self):
        mode = self.docker(["network", "inspect", "--format",
                            '{{index .Options "com.docker.network.bridge.gateway_mode_ipv4"}}', self.network],
                           "核對 cc10-control Docker 網路模式")
        require(mode == "isolated", "cc10-control 須使用 isolated gateway mode")
        super().preflight()
        attached = json.loads(self.docker(["network", "inspect", "--format", "{{json .Containers}}", self.network],
                                          "讀取 cc10-control 網路成員"))
        if attached:
            lines = self.docker(["inspect", "--format", "{{json .NetworkSettings.Networks}}", *attached],
                                "核對 CC10 專用路由可用").splitlines()
            reserved = {"husky-api", "cc10-gitlab.test", "cc10-husky.test"}
            for line in lines:
                endpoint = json.loads(line)[self.network]
                require(not reserved.intersection((endpoint.get("Aliases") or []) + (endpoint.get("DNSNames") or [])),
                        "cc10-control 已有 CC10／T11 API 或 TLS 路由，請先完成該次 QA")
        services = self.runtime.compose("ps", "--status", "running", "--services", capture=True).stdout.splitlines()
        require({"gitlab", "runner", "postgres", "ingress", "fake-deploy"}.issubset(services),
                "cc10-control 的基礎服務尚未全數啟動")

    def configure(self, scratch, directory, webhook_base):
        self.tls = scratch / "tls"
        self.tls.mkdir()
        create_certificates(self.tls)
        artifacts = directory / "artifacts"
        artifacts.mkdir(mode=0o700)
        self.mounts = [
            "--user", f"{os.getuid()}:{os.getgid()}",
            "--mount", f"type=bind,src={self.tls / 'ca.crt'},dst=/cc10/ca.crt,readonly",
            "--mount", f"type=bind,src={artifacts},dst=/cc10/artifacts",
        ]
        self.app_env.update({
            "HOME": "/tmp",
            "SSL_CERT_FILE": "/cc10/ca.crt",
            "GIT_SSL_CAINFO": "/cc10/ca.crt",
            "NO_PROXY": "cc10-gitlab.test,cc10-husky.test",
            "HUSKY_GITLAB_ALLOWED_HOSTS": urlsplit(ISSUER).netloc,
            "HUSKY_ARTIFACT_DIRECTORY": "/cc10/artifacts",
            "HUSKY_ARTIFACT_AUDIENCE": AUDIENCE,
            "HUSKY_WEBHOOK_PAUSED": "true",
        })
        if webhook_base:
            key = self.runtime.secrets / "cc10-webhook-key"
            require(key.is_file() and not key.is_symlink() and key.stat().st_mode & 0o077 == 0
                    and 32 <= key.stat().st_size <= 4096, "接收端金鑰須放在專用 lab 的 secrets/cc10-webhook-key（0600）")
            self.webhook_base = webhook_base
            self.mounts += ["--mount", f"type=bind,src={key},dst=/cc10/keys/cc10,readonly"]
            self.app_env.update(HUSKY_WEBHOOK_SIGNING_KEY_DIR="/cc10/keys",
                                HUSKY_WEBHOOK_ALLOWED_HOSTS=urlsplit(webhook_base).netloc)

    @contextmanager
    def gitlab_issuer(self, scratch):
        settings = json.loads(self.runtime.compose("config", "--format", "json", capture=True).stdout)
        gitlab = settings["services"]["gitlab"]
        current = self.runtime.compose("ps", "-q", "gitlab", capture=True).stdout.strip()
        running = self.docker(["inspect", "--format", "{{.Image}}", current], "讀取執行中的 GitLab 映像 ID")
        tagged = self.docker(["image", "inspect", "--format", "{{.Id}}", gitlab["image"]], "核對 GitLab 本機映像")
        require(running == tagged, "GitLab 映像標籤已移動，請先由 PM 以目前運行的映像固定 cc10-control")
        original = gitlab["environment"]["GITLAB_OMNIBUS_CONFIG"]
        require("ci_id_tokens_issuer_url" not in original, "cc10-control 已設定專用 issuer，請先確認前次回切")
        overlay = scratch / "issuer.json"
        overlay.write_text(json.dumps({"services": {"gitlab": {"environment": {
            "GITLAB_OMNIBUS_CONFIG": original + f"\ngitlab_rails['ci_id_tokens_issuer_url'] = '{ISSUER}'\n",
        }}}}), encoding="utf-8")
        up = ("up", "--detach", "--no-deps", "--pull", "never", "--wait", "--wait-timeout", "900", "gitlab")
        try:
            self.runtime.compose("-f", str(overlay), *up, capture=True, timeout=960)
            self.check_issuer(ISSUER)
            yield
        except subprocess.SubprocessError:
            raise CheckFailed("CC10 GitLab 自訂 issuer 或專用 Runner 啟動失敗") from None
        finally:
            try:
                self.runtime.compose(*up, capture=True, timeout=960)
                self.check_issuer(self.runtime.gitlab_url)
            except (OSError, subprocess.SubprocessError):
                raise CheckFailed("cc10-control GitLab issuer 回切未確認，請依 CC10 交接復原") from None
            self.evidence.record("cc10-control GitLab 已回切原 issuer", issuer=self.runtime.gitlab_url)

    def check_issuer(self, expected):
        ruby = f"abort('unexpected CI issuer') unless Gitlab.config.ci_id_tokens.issuer_url == {json.dumps(expected)}"
        self.runtime.compose("exec", "-T", "gitlab", "gitlab-rails", "runner", "-e", "production", "-",
                             input=ruby, capture=True, timeout=120)

    def build_runner(self, source, commit, directory):
        self.runner_image = f"husky-cc10-runner:{commit[:12]}"
        root = source / "lab/cc10"
        self.docker(["build", "--file", str(root / "Runner.Dockerfile"), "--tag", self.runner_image,
                     "--build-arg", "RUNNER_IMAGE=" + self.settings["images"]["LAB_RUNNER_IMAGE"], str(root)],
                    "建置 CC10 專用 Python Runner 映像", timeout=600, log=directory / "runner-build.log")

    def start_runner(self, source, project_id):
        original = self.runtime.env["LAB_RUNNER_IMAGE"]
        out = io.StringIO()
        try:
            self.runtime.env["LAB_RUNNER_IMAGE"] = self.runner_image
            with redirect_stdout(out):
                manage_qa_runner(self.runtime, int(project_id), start=True)
        finally:
            self.runtime.env["LAB_RUNNER_IMAGE"] = original
        return json.loads(out.getvalue())

    def stop_runner(self, source, project_id):
        try:
            manage_qa_runner(self.runtime, int(project_id), start=False)
        except (OSError, subprocess.SubprocessError, ValueError) as exc:
            raise CheckFailed(f"停止 CC10 專用 Runner 失敗（{type(exc).__name__}）") from None

    def project_settings(self):
        return {"auto_devops_enabled": False, "auto_cancel_pending_pipelines": "disabled"}

    def create_project(self, role, source):
        project = super().create_project(role, source)
        self.variable(project.api_path, "HUSKY_CC10_CA",
                      (self.tls / "ca.crt").read_text(encoding="ascii"), variable_type="file")
        self.variable(project.api_path, "HUSKY_ARTIFACT_BASE_URL", RECEIVER)
        self.variable(project.api_path, "HUSKY_ARTIFACT_AUDIENCE", AUDIENCE)
        return project

    def start_tls(self, source):
        self.containers["tls"] = self.docker([
            "run", "--rm", "-d", "--pull", "never", "--name", self.name + "-tls",
            "--network", f"name={self.network},alias=cc10-gitlab.test,alias=cc10-husky.test",
            "--user", f"{os.getuid()}:{os.getgid()}", "--read-only", "--tmpfs", "/tmp",
            "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
            "--mount", f"type=bind,src={source / 'lab/cc10/nginx.conf'},dst=/cc10/nginx.conf,readonly",
            "--mount", f"type=bind,src={self.tls / 'edge.crt'},dst=/cc10/edge.crt,readonly",
            "--mount", f"type=bind,src={self.tls / 'edge.key'},dst=/cc10/edge.key,readonly",
            "--entrypoint", "nginx", self.settings["images"]["LAB_INGRESS_IMAGE"],
            "-c", "/cc10/nginx.conf", "-g", "daemon off;",
        ], "啟動 CC10 內網 TLS 入口")

        def keys():
            try:
                status, payload = self.https("GET", ISSUER + "/oauth/discovery/keys")
            except CheckFailed:
                return None
            require(status == 200 and payload.get("keys"), f"GitLab HTTPS JWKS 未提供驗章金鑰（{status}；TLS {payload.get('verify_code', 'ok')}）")
            return len(payload["keys"])

        count = wait_for("CC10 HTTPS JWKS", keys, 30)
        require(self.https("GET", ISSUER + "/oauth/discovery/keys", trust=False)[0] == "untrusted",
                "未提供 lab CA 的 HTTPS 連線成功")
        self.evidence.record("GitLab JWKS 已經 HTTPS 讀取並驗證 CA", issuer=ISSUER, keys=count)

    def https(self, method, url, *, trust=True):
        script = """
import http.client, json, ssl, sys
from urllib.parse import urlsplit

method, url, trust = sys.argv[1:]
address = urlsplit(url)
context = ssl.create_default_context(cafile="/cc10/ca.crt" if trust == "yes" else None)
conn = http.client.HTTPSConnection(address.hostname, address.port, context=context, timeout=5)
headers = {"Authorization": "Bearer cc10-invalid-identity"} if method == "PUT" else {}
try:
    path = address.path + ("?" + address.query if address.query else "")
    conn.request(method, path, headers=headers)
    response = conn.getresponse()
    print(json.dumps([response.status, json.loads(response.read())]))
except ssl.SSLCertVerificationError as exc:
    print(json.dumps(["untrusted", {"verify_code": exc.verify_code}]))
finally:
    conn.close()
"""
        return json.loads(self.docker([
            "run", "--rm", "--pull", "never", "--network", self.network,
            "--mount", f"type=bind,src={self.tls / 'ca.crt'},dst=/cc10/ca.crt,readonly",
            self.settings["images"]["LAB_FAKE_IMAGE"], "python3", "-c", script, method, url, "yes" if trust else "no",
        ], "驗證 CC10 內網 HTTPS", timeout=20))

    def launch(self, image, service, networks):
        if service == "worker" and self.webhook_base:
            networks = [*networks, "--network", f"name={self.edge},gw-priority=1"]
        super().launch(image, service, [*networks, *self.mounts])

    def upload_statuses(self, operation):
        logs = self.docker(["logs", self.containers["tls"]], "讀取 CC10 收件狀態")
        path = f"/api/v1/internal/deployments/{re.escape(operation)}/artifacts"
        return re.findall(rf"^PUT {path}/[0-9a-f-]+ (20[01])$", logs, flags=re.MULTILINE)
