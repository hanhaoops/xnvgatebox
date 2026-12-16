"""Disposable HTTPS source with synthetic official-format CSV, never a live VPN."""
import base64
import csv
from http.server import BaseHTTPRequestHandler, HTTPServer
import io
from pathlib import Path
import ssl
import subprocess

assert Path('/.dockerenv').exists() or Path('/run/xnv-ci-vm').exists()
root = Path('/tmp/xnv-ci-source')
root.mkdir(mode=0o700, exist_ok=True)
(root/'ca.cnf').write_text('[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ca\n[dn]\nCN=xnvgatebox disposable source CA\n[ca]\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,keyCertSign,cRLSign\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid:always,issuer\n')
subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
                '-config',str(root/'ca.cnf'),
                '-keyout', str(root/'ca-key.pem'), '-out', str(root/'cert.pem')],
               check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
(root/'ca-key.pem').chmod(0o600)
subprocess.run(['openssl','req','-new','-newkey','rsa:2048','-nodes',
                '-config',str(root/'ca.cnf'),
                '-subj','/CN=127.0.0.1','-keyout',str(root/'key.pem'),'-out',str(root/'server.csr')],
               check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
(root/'server.ext').write_text('basicConstraints=critical,CA:FALSE\nsubjectAltName=IP:127.0.0.1\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n')
subprocess.run(['openssl','x509','-req','-in',str(root/'server.csr'),'-CA',str(root/'cert.pem'),
                '-CAkey',str(root/'ca-key.pem'),'-CAcreateserial','-days','1',
                '-extfile',str(root/'server.ext'),'-out',str(root/'server.pem')],
               check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
subprocess.run(['openssl','verify','-CAfile',str(root/'cert.pem'),str(root/'server.pem')],
               check=True)
(root/'key.pem').chmod(0o600)
csv_body = io.StringIO()
csv_body.write('*vpn_servers\n')
writer = csv.writer(csv_body)
writer.writerow(['#HostName', 'IP', 'Score', 'Ping', 'CountryShort', 'OpenVPN_ConfigData_Base64'])
profile = b'client\ndev tun\nproto tcp\nremote 8.8.8.8 1194\n'
writer.writerow(['ci-synthetic.example.invalid', '8.8.8.8', '100', '10', 'US', base64.b64encode(profile).decode()])
csv_body.write('*\n')
body = csv_body.getvalue().encode()

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header('Content-Type', 'text/csv')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass

server = HTTPServer(('127.0.0.1', 0), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(root/'server.pem', root/'key.pem')
server.socket = context.wrap_socket(server.socket, server_side=True)
(root/'port').write_text(str(server.server_port))
server.serve_forever()
