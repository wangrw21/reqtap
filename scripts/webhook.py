"""ReqTap 转发副本接收端（调试用）

配合 ReqTap 的「附加：转发副本」规则使用：
- 「转发请求」字段填 http://127.0.0.1:9999/req  → 收到请求副本
- 「转发响应」字段填 http://127.0.0.1:9999/resp → 收到响应副本

启动：
    python scripts/webhook.py             # 默认监听 127.0.0.1:9999
    python scripts/webhook.py 8080         # 自定义端口
"""
import http.server
import socketserver
import sys


class Handler(http.server.BaseHTTPRequestHandler):
    def _handle(self):
        ln = int(self.headers.get('Content-Length', 0) or 0)
        body = self.rfile.read(ln) if ln else b''
        sys.stdout.write(f"\n=== WEBHOOK {self.command} {self.path}\n")
        sys.stdout.write(f"Content-Length: {ln}\n")
        for k, v in self.headers.items():
            sys.stdout.write(f"  {k}: {v}\n")
        sys.stdout.write(f"BODY: {body!r}\n\n")
        sys.stdout.flush()
        self.send_response(200)
        self.send_header('Content-Type', 'text/plain')
        self.end_headers()
        self.wfile.write(b"OK")

    def do_GET(self):  self._handle()
    def do_POST(self): self._handle()
    def do_PUT(self):  self._handle()

    def log_message(self, *a): pass  # 静默默认访问日志


def main():
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 9999
    with socketserver.TCPServer(("127.0.0.1", port), Handler) as httpd:
        print(f"webhook listening on 127.0.0.1:{port}")
        try:
            httpd.serve_forever()
        except KeyboardInterrupt:
            print("\nbye")


if __name__ == "__main__":
    main()