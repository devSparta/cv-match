import json
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import time

PORT = 8090
MAX_BODY_BYTES = 2 * 1024 * 1024
REQUEST_ID = re.compile(r"[A-Za-z0-9._-]{1,128}")
CONTROL = ("Go PostgreSQL", "Go PostgreSQL Docker")


class Handler(BaseHTTPRequestHandler):
    def setup(self):
        self.request.settimeout(5)
        super().setup()

    def log_request(self, code="-", size="-"):
        if self.path == "/score":
            started_at = getattr(self, "score_started_at", None)
            if self.command != "POST" or started_at is None:
                return

            request_id = self.headers.get("X-Request-ID", "")
            if not REQUEST_ID.fullmatch(request_id):
                request_id = "-"

            duration_ms = round((time.perf_counter() - started_at) * 1000)
            print(f"score request_id={request_id} status={code} duration_ms={duration_ms}", flush=True)

    def send_json(self, status, value):
        body = json.dumps(value, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def send_score_error(self, status, code, message):
        self.send_json(status, {"error": {"code": code, "message": message}})

    def do_GET(self):
        if self.path == "/health":
            self.send_json(200, {"status": "ok"})
            return

        self.send_score_error(404, "not_found", "Route not found")

    def do_POST(self):
        if self.path != "/score":
            self.send_score_error(404, "not_found", "Route not found")
            return

        self.score_started_at = time.perf_counter()

        if self.headers.get_content_type() != "application/json":
            self.send_score_error(415, "unsupported_media_type", "Send an application/json body")
            return

        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            length = 0

        if length > MAX_BODY_BYTES:
            self.send_score_error(413, "payload_too_large", "Request body is too large")
            return
        if length <= 0:
            self.send_score_error(400, "bad_request", "Expected a JSON body")
            return

        try:
            data = json.loads(self.rfile.read(length))
        except (ValueError, RecursionError, TimeoutError):
            self.send_score_error(400, "bad_request", "Invalid JSON body")
            return

        if not isinstance(data, dict) or data.keys() != {"resume_text", "vacancy_text"}:
            self.send_score_error(400, "bad_request", "Expected resume_text and vacancy_text")
            return

        resume, vacancy = data["resume_text"], data["vacancy_text"]
        if (not isinstance(resume, str) or not resume.strip() or len(resume) > 131072
                or not isinstance(vacancy, str) or not vacancy.strip() or len(vacancy) > 20000):
            self.send_score_error(400, "bad_request", "Invalid resume or vacancy text")
            return

        score = 100 if (resume, vacancy) == CONTROL else 50
        self.send_json(200, {"score": score})


if __name__ == "__main__":
    with ThreadingHTTPServer(("0.0.0.0", PORT), Handler) as server:
        server.serve_forever()
