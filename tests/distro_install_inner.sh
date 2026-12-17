#!/usr/bin/env bash
set -euo pipefail
[[ ( -f /.dockerenv || -f /run/xnv-ci-vm ) && $(cat /proc/1/comm) == systemd && -d /package ]] || exit 1
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
run_install() {
  if ! bash /src/vps/install.sh --package /package/xnvgatebox-linux-amd64.tar.gz >/tmp/install.log 2>&1; then
    tail -120 /tmp/install.log
    journalctl -u xnvgatebox-fanout --no-pager -n 40
    /usr/local/bin/xnvgatebox-fanout -check-state -dir /var/lib/xnvgatebox/fanout || true
    exit 1
  fi
}
# Reproduce Debian 11 vendor images with the pre-bullseye security suite name,
# including retrying after v0.10.0 already migrated the URL to archive.debian.org.
if [[ $(. /etc/os-release; printf '%s:%s' "$ID" "$VERSION_ID") == debian:11 ]]; then
  printf '%s\n' 'deb [check-valid-until=no] https://archive.debian.org/debian-security bullseye/updates main' > /etc/apt/sources.list.d/xnv-security-regression.list
fi
# Deterministic upstream outage: a closed loopback HTTPS port, no TLS bypass or
# public host modification. Keep it configured through install and update.
mkdir -p /etc/xnvgatebox
# Keep source-outage acceptance deterministic even with default mirror fallback.
# The test starts the source service explicitly after saving its local settings.
mkdir -p /run/systemd/system/xnvgatebox-pool.timer.d
printf '%s\n' '[Timer]' 'OnBootSec=' 'OnUnitActiveSec=' 'OnActiveSec=1d' > /run/systemd/system/xnvgatebox-pool.timer.d/fixture.conf
# Python is an installer dependency and may not exist in the pristine image.
sed -e 's#"source_urls":.*#"source_urls": ["https://127.0.0.1:9/"],#' \
    -e 's/"node_timeout_seconds": 30/"node_timeout_seconds": 2/' \
    /src/config/settings.json > /etc/xnvgatebox/pool.json
chmod 600 /etc/xnvgatebox/pool.json
system_python=$(readlink -f /usr/bin/python3 2>/dev/null || true)
system_python_version=''
[[ ! -f $system_python ]] || system_python_version=$(python3 -c 'import sys;print(sys.version_info[:2])')
run_install
if [[ -f /etc/apt/sources.list.d/xnv-security-regression.list ]]; then
  grep -q 'debian-security bullseye-security main' /etc/apt/sources.list.d/xnv-security-regression.list
  grep -q 'debian-security bullseye/updates main' /etc/apt/sources.list.d/xnv-security-regression.list.xnvgatebox-before-archive.save
fi
xnv_python=/usr/local/lib/xnvgatebox/deploy/python
if [[ -n $system_python_version ]]; then
  [[ $(readlink -f /usr/bin/python3) == "$system_python" && $(python3 -c 'import sys;print(sys.version_info[:2])') == "$system_python_version" ]] || { echo 'System Python selection was overwritten'; exit 1; }
fi
if [[ -x /tmp/xnvgatebox-tests && -f /run/xnv-ci-vm ]]; then
  (cd /src/vps/fanout && /tmp/xnvgatebox-tests -test.v -test.run='^Test(LegacyVPNGuard|OpenVPN)' -test.timeout=60s)
fi
grep -q '先完成后台安装' /tmp/install.log
test ! -e /var/lib/xnvgatebox/pool/node_pool.json
systemctl is-active --quiet xnvgatebox-fanout.service
systemctl is-enabled --quiet xnvgatebox-pool.timer
# Exercise the transient-service features used by the online updater on old
# systemd as well, without downloading another release or exposing credentials.
systemd-run --unit=xnv-ci-python --wait --collect --quiet --property=Type=exec --property=UMask=0077 --property=RuntimeMaxSec=900 --property=StandardOutput=append:/tmp/xnv-ci-python.log --property=StandardError=inherit -- "$xnv_python" -c 'import sys; assert sys.version_info >= (3,9)'
"$xnv_python" /src/tests/distro_verify.py save
ip netns add xnv-ci
ip netns exec xnv-ci ip link set lo up
ip netns exec xnv-ci ip tuntap add dev xnv-ci-tun mode tun
ip netns exec xnv-ci ip link show xnv-ci-tun >/dev/null
ip netns exec xnv-ci ip tuntap del dev xnv-ci-tun mode tun
ip netns exec xnv-ci iptables -A OUTPUT -j REJECT
ip netns exec xnv-ci iptables -C OUTPUT -j REJECT
ip netns delete xnv-ci
if command -v rpm >/dev/null; then
  rpm -q xnvgatebox-sstp-client
  sstpc --version
  getent passwd sstpc >/dev/null
  ppp_version=$(rpm -q --qf '%{VERSION}' ppp)
  # dryrun loads the real plugin without a VPN peer or kernel PPP negotiation.
  timeout 10 pppd plugin "$(rpm --eval '%{_libdir}')/pppd/$ppp_version/sstp-pppd-plugin.so" dryrun noauth notty >/tmp/ppp.log 2>&1 || { cat /tmp/ppp.log; exit 1; }
fi
if dpkg-query -W xnvgatebox-sstp-client >/dev/null 2>&1; then
  if [[ -f /run/xnv-ci-vm ]]; then
    grep '^CONFIG_PPP=' "/boot/config-$(uname -r)"
    modprobe ppp_generic
    test -c /dev/ppp
  fi
  getent passwd sstpc >/dev/null
  sstpc --version
  ppp_version=$(pppd --version 2>&1 | awk '/pppd version/{print $3}')
  timeout 10 pppd plugin "/usr/lib/pppd/$ppp_version/sstp-pppd-plugin.so" dryrun noauth notty >/tmp/ppp.log 2>&1 || { cat /tmp/ppp.log; exit 1; }
fi
run_install
"$xnv_python" /src/tests/distro_verify.py compare-empty
test ! -e /var/lib/xnvgatebox/pool/node_pool.json
"$xnv_python" - <<'PY'
import json
from pathlib import Path
status = json.loads(Path('/var/lib/xnvgatebox-deploy/status.json').read_text())
assert status['status'] == 'completed' and status['warning'] == 'pool_not_ready'
PY
# Recover through a controlled HTTPS source. Trust only its generated CI CA in
# this disposable service; TLS verification remains enabled. No live VPN claim.
# Auto-allocation may dial the synthetic profile. Keep that exact destination
# local to this disposable test; no VPN traffic goes to the public fixture IP.
iptables -I OUTPUT -d 8.8.8.8 -p tcp --dport 1194 -j REJECT
iptables -I FORWARD -d 8.8.8.8 -p tcp --dport 1194 -j REJECT
command -v openssl >/dev/null || { if command -v apt-get >/dev/null; then apt-get install -y openssl; else dnf -y install openssl; fi; }
"$xnv_python" /src/tests/pool_source_fixture.py >/tmp/source-fixture.log 2>&1 &
source_pid=$!
trap 'kill "$source_pid" 2>/dev/null || true' EXIT
for attempt in {1..30}; do
  test ! -f /tmp/xnv-ci-source/port || break
  sleep 1
done
test -f /tmp/xnv-ci-source/port || { cat /tmp/source-fixture.log; exit 1; }
"$xnv_python" - <<'PY'
import json
from pathlib import Path
config = json.loads(Path('/etc/xnvgatebox/pool.json').read_text())
config['source_urls'] = ['https://127.0.0.1:' + Path('/tmp/xnv-ci-source/port').read_text() + '/']
Path('/etc/xnvgatebox/pool.json').write_text(json.dumps(config))
PY
mkdir -p /run/systemd/system/xnvgatebox-pool.service.d
if env -u SSL_CERT_FILE -u SSL_CERT_DIR "$xnv_python" /usr/local/lib/xnvgatebox/scripts/toolbox.py --config /etc/xnvgatebox/pool.json pool --output /tmp/xnv-untrusted-source >/tmp/untrusted-source.log 2>&1; then
  echo 'FAIL: untrusted source certificate was accepted'
  exit 1
fi
test ! -e /tmp/xnv-untrusted-source/node_pool.json
printf '%s\n' '[Service]' 'Environment=SSL_CERT_FILE=/tmp/xnv-ci-source/cert.pem' > /run/systemd/system/xnvgatebox-pool.service.d/fixture.conf
systemctl daemon-reload
if ! systemctl start xnvgatebox-pool.service; then
  journalctl -u xnvgatebox-pool.service --no-pager -n 35
  systemctl show xnvgatebox-pool.service -p Result -p ExecMainStatus -p ActiveState -p SubState
  cat /tmp/source-fixture.log
  SSL_CERT_FILE=/tmp/xnv-ci-source/cert.pem "$xnv_python" - <<'PY'
import ssl,sys,urllib.request
from pathlib import Path
sys.path.insert(0,'/usr/local/lib/xnvgatebox/src')
from vpngate_toolbox.source_fetch import _get_source_bytes
url='https://127.0.0.1:'+Path('/tmp/xnv-ci-source/port').read_text()+'/'
print('Controlled source diagnostic:',sys.version.split()[0],ssl.OPENSSL_VERSION)
for name,request in [('urllib',lambda:urllib.request.urlopen(url,timeout=5).read()),('source transport',lambda:_get_source_bytes(url,5,12000000))]:
 try:print(name,'bytes',len(request()))
 except Exception as e:print(name,type(e).__name__,str(e))
PY
  exit 1
fi
"$xnv_python" - <<'PY'
import json
from pathlib import Path
p=Path('/var/lib/xnvgatebox/fanout')
Path('/tmp/xnv-ci-automation-settings').write_bytes((p/'automation.json').read_bytes())
Path('/tmp/xnv-ci-before-refresh').write_bytes((p/'refresh-state.json').read_bytes())
settings=json.loads((p/'automation.json').read_text());settings['refresh_enabled']=False
(p/'automation.json').write_text(json.dumps(settings))
PY
systemctl start xnvgatebox-pool.service
cmp /tmp/xnv-ci-before-refresh /var/lib/xnvgatebox/fanout/refresh-state.json
SSL_CERT_FILE=/tmp/xnv-ci-source/cert.pem xnvgatebox refresh >/tmp/manual-source.log
"$xnv_python" - <<'PY'
from pathlib import Path
p=Path('/var/lib/xnvgatebox/fanout')
assert (p/'refresh-state.json').read_bytes()!=Path('/tmp/xnv-ci-before-refresh').read_bytes(), 'Manual CLI refresh was gated by disabled automatic schedule'
(p/'automation.json').write_bytes(Path('/tmp/xnv-ci-automation-settings').read_bytes())
PY
"$xnv_python" - <<'PY'
import json
from pathlib import Path
pool = json.loads(Path('/var/lib/xnvgatebox/pool/node_pool.json').read_text())
assert pool['nodes'] and pool['generated_at'] and pool['source']['name'].startswith('https://')
assert pool['nodes'][0]['hostname'] == 'ci-synthetic.example.invalid'
PY
"$xnv_python" /src/tests/distro_verify.py bootstrap
run_install
"$xnv_python" /src/tests/distro_verify.py compare
"$xnv_python" /src/tests/distro_verify.py disable
run_install
"$xnv_python" /src/tests/distro_verify.py disabled
rm -rf /run/systemd/system/xnvgatebox-pool.service.d
rm -rf /run/systemd/system/xnvgatebox-pool.timer.d
systemctl daemon-reload
test -n "$(find /var/backups/xnvgatebox -name project.tar.gz -print -quit)"
xnvgatebox uninstall --yes --purge --legacy
iptables -D OUTPUT -d 8.8.8.8 -p tcp --dport 1194 -j REJECT
iptables -D FORWARD -d 8.8.8.8 -p tcp --dport 1194 -j REJECT
test ! -e /usr/local/lib/xnvgatebox
test ! -e /var/lib/xnvgatebox
test ! -e /var/backups/xnvgatebox
test ! -e /usr/local/lib/xnvgatebox-python
echo 'PASS: source outage install/update, real subscription, controlled HTTPS recovery, normal update, network isolation, uninstall'
